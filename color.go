package pixelmatch

import "math"

const (
	oklabCacheBits  = 12
	oklabCacheShift = 32 - oklabCacheBits
	oklabCacheSize  = 1 << oklabCacheBits

	toeK1 = 0.206
	toeK2 = 0.03
)

var (
	toeK3 = (1 + toeK1) / (1 + toeK2)

	linearTable [257]float64

	lR [256]float64
	lG [256]float64
	lB [256]float64
	mR [256]float64
	mG [256]float64
	mB [256]float64
	sR [256]float64
	sG [256]float64
	sB [256]float64

	cbrtTable [cbrtSamples + 2]float64
)

const (
	cbrtSamples = 4096
	cbrtExact   = 8
)

type oklabCache struct {
	keys   [oklabCacheSize]uint32
	values [oklabCacheSize * 4]float64
}

func init() {
	for index := 0; index < 256; index++ {
		channel := float64(index) / 255
		if channel <= 0.04045 {
			linearTable[index] = channel / 12.92
		} else {
			linearTable[index] = math.Pow((channel+0.055)/1.055, 2.4)
		}
	}
	linearTable[256] = linearTable[255]
	for index := 0; index < 256; index++ {
		linear := linearTable[index]
		lR[index] = 0.4122214708 * linear
		mR[index] = 0.2119034982 * linear
		sR[index] = 0.0883024619 * linear
		lG[index] = 0.5363325363 * linear
		mG[index] = 0.6806995451 * linear
		sG[index] = 0.2817188376 * linear
		lB[index] = 0.0514459929 * linear
		mB[index] = 0.1073969566 * linear
		sB[index] = 0.6299787005 * linear
	}
	for index := 0; index <= cbrtSamples+1; index++ {
		cbrtTable[index] = math.Cbrt(float64(index) / cbrtSamples)
	}
}

func linearLUT(value float64) float64 {
	index := int(value)
	return linearTable[index] + (linearTable[index+1]-linearTable[index])*(value-float64(index))
}

func cbrtLUT(value float64) float64 {
	scaled := value * cbrtSamples
	index := int(scaled)
	if index < cbrtExact {
		return math.Cbrt(value)
	}
	return cbrtTable[index] + (cbrtTable[index+1]-cbrtTable[index])*(scaled-float64(index))
}

func colorDeltaOpaque(cache *oklabCache, r1, g1, b1, r2, g2, b2 uint8, maxDelta float64) int {
	l1, m1, s1, lg1 := cachedOklab(cache, r1, g1, b1)
	l2, m2, s2, lg2 := cachedOklab(cache, r2, g2, b2)
	return oklabHyabDelta(lg1-lg2, l1-l2, m1-m2, s1-s2, maxDelta)
}

func cachedOklab(cache *oklabCache, r, g, b uint8) (float64, float64, float64, float64) {
	key := uint32(r)<<16 | uint32(g)<<8 | uint32(b)
	slot := (key * uint32(0x9e3779b1)) >> oklabCacheShift
	stored := key + 1
	offset := int(slot) * 4
	if cache.keys[slot] == stored {
		return cache.values[offset], cache.values[offset+1], cache.values[offset+2], cache.values[offset+3]
	}
	l := cbrtLUT(lR[r] + lG[g] + lB[b])
	m := cbrtLUT(mR[r] + mG[g] + mB[b])
	s := cbrtLUT(sR[r] + sG[g] + sB[b])
	light := lightness(l, m, s)
	cache.keys[slot] = stored
	cache.values[offset] = l
	cache.values[offset+1] = m
	cache.values[offset+2] = s
	cache.values[offset+3] = light
	return l, m, s, light
}

func colorDeltaTransparent(r1, g1, b1, a1, r2, g2, b2, a2 uint8, index int, checkerboard bool, maxDelta float64) int {
	redBackground, greenBackground, blueBackground := 255.0, 255.0, 255.0
	if checkerboard {
		hash := uint32(index) * uint32(0x9e3779b1)
		redBackground = 48 + 159*float64((hash>>31)&1)
		greenBackground = 48 + 159*float64((hash>>30)&1)
		blueBackground = 48 + 159*float64((hash>>29)&1)
	}
	blend := func(channel, alpha uint8, background float64) float64 {
		return (float64(channel)*float64(alpha) + background*(255-float64(alpha))) / 255
	}
	lr1 := linearLUT(blend(r1, a1, redBackground))
	lg1 := linearLUT(blend(g1, a1, greenBackground))
	lb1 := linearLUT(blend(b1, a1, blueBackground))
	lr2 := linearLUT(blend(r2, a2, redBackground))
	lg2 := linearLUT(blend(g2, a2, greenBackground))
	lb2 := linearLUT(blend(b2, a2, blueBackground))

	l1 := cbrtLUT(0.4122214708*lr1 + 0.5363325363*lg1 + 0.0514459929*lb1)
	m1 := cbrtLUT(0.2119034982*lr1 + 0.6806995451*lg1 + 0.1073969566*lb1)
	s1 := cbrtLUT(0.0883024619*lr1 + 0.2817188376*lg1 + 0.6299787005*lb1)
	l2 := cbrtLUT(0.4122214708*lr2 + 0.5363325363*lg2 + 0.0514459929*lb2)
	m2 := cbrtLUT(0.2119034982*lr2 + 0.6806995451*lg2 + 0.1073969566*lb2)
	s2 := cbrtLUT(0.0883024619*lr2 + 0.2817188376*lg2 + 0.6299787005*lb2)
	light1 := lightness(l1, m1, s1)
	light2 := lightness(l2, m2, s2)
	return oklabHyabDelta(light1-light2, l1-l2, m1-m2, s1-s2, maxDelta)
}

func oklabHyabDelta(deltaLight, deltaL, deltaM, deltaS, maxDelta float64) int {
	rest := maxDelta - math.Abs(deltaLight)
	if rest >= 0 {
		deltaA := 1.9779984951*deltaL - 2.4285922050*deltaM + 0.4505937099*deltaS
		deltaB := 0.0259040371*deltaL + 0.7827717662*deltaM - 0.8086757660*deltaS
		if deltaA*deltaA+deltaB*deltaB <= rest*rest {
			return 0
		}
	}
	if deltaLight > 0 {
		return -1
	}
	return 1
}

func lightness(l, m, s float64) float64 {
	value := 0.2104542553*l + 0.7936177850*m - 0.0040720468*s
	x := toeK3*value - toeK1
	return 0.5 * (x + math.Sqrt(x*x+4*toeK2*toeK3*value))
}
