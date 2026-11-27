// Package pixelmatch implements the mapbox/pixelmatch image comparison
// algorithm for Go images. It intentionally remains separate from the strict
// raw screenshot gate: this algorithm is a perceptual diagnostic by default.
package pixelmatch

import (
	"fmt"
	"image"
	"image/color"
	"math"
)

const (
	Algorithm = "pixelmatch-oklab-hyab-v1"

	// UpstreamSourceSHA256 identifies the reviewed mapbox/pixelmatch main
	// snapshot used for the algorithm port.
	UpstreamSourceSHA256 = "5b8583627704b4e1fe4fea472c283c8ca03d10ae4c94e5e029ea3b271a998ee6"

	maxComparablePixels int64 = 16 * 1024 * 1024

	MaskSame byte = 0 // equal or explicitly ignored
	MaskDiff byte = 1 // counted pixelmatch difference
	MaskAA   byte = 2 // detected anti-aliasing, excluded from the count
)

// RGB is an opaque diff-output color.
type RGB struct {
	R uint8 `json:"r"`
	G uint8 `json:"g"`
	B uint8 `json:"b"`
}

// Options mirrors mapbox/pixelmatch options. Zero-value Options uses the
// upstream defaults: threshold=0.1, alpha=0.1, checkerboard=true.
// ThresholdSet and AlphaSet are needed to make an explicit zero distinguishable
// from the default. CheckerboardSet selects an explicit checkerboard=false;
// WindowSizeSet selects a finite windowSize (including the upstream clamp of 0 to 1).
type Options struct {
	Threshold       float64
	ThresholdSet    bool
	IncludeAA       bool
	Alpha           float64
	AlphaSet        bool
	AAColor         *RGB
	DiffColor       *RGB
	DiffColorAlt    *RGB
	DiffMask        bool
	Checkerboard    bool
	CheckerboardSet bool
	WindowSize      int
	WindowSizeSet   bool
	IgnoreMask      []byte
}

// Settings is the resolved option set used for a comparison.
type Settings struct {
	Threshold    float64 `json:"threshold"`
	IncludeAA    bool    `json:"includeAA"`
	Alpha        float64 `json:"alpha"`
	AAColor      RGB     `json:"aaColor"`
	DiffColor    RGB     `json:"diffColor"`
	DiffColorAlt RGB     `json:"diffColorAlt"`
	DiffMask     bool    `json:"diffMask"`
	Checkerboard bool    `json:"checkerboard"`
	WindowSize   int     `json:"windowSize"`
	Windowed     bool    `json:"windowed"`
}

// Result contains pixelmatch's return value plus explicit evidence that the
// upstream API does not expose. MismatchCount matches pixelmatch's return:
// total diff pixels, or the maximum diff count in any NxN window when
// WindowSize is finite. DiffPixels always remains the total.
type Result struct {
	Algorithm           string       `json:"algorithm"`
	Width               int          `json:"width"`
	Height              int          `json:"height"`
	Settings            Settings     `json:"settings"`
	MismatchCount       int          `json:"mismatchCount"`
	DiffPixels          int          `json:"diffPixels"`
	AAExcludedCount     int          `json:"aaExcludedCount"`
	ComparedPixels      int          `json:"comparedPixels"`
	IgnoredPixels       int          `json:"ignoredPixels"`
	EffectiveWindowSize int          `json:"effectiveWindowSize"`
	DiffMask            *image.Gray  `json:"-"`
	Output              *image.NRGBA `json:"-"`
}

// DefaultOptions returns the upstream defaults with explicit set markers.
func DefaultOptions() Options {
	return Options{
		Threshold:       0.1,
		ThresholdSet:    true,
		Alpha:           0.1,
		AlphaSet:        true,
		Checkerboard:    true,
		CheckerboardSet: true,
	}
}

// Compare runs pixelmatch over two equally sized images. Images are quantized
// to straight 8-bit RGBA before comparison, matching pixelmatch's byte input.
func Compare(left, right image.Image, options Options) (Result, error) {
	if left == nil || right == nil {
		return Result{}, fmt.Errorf("pixelmatch 比较图像不能为空")
	}
	leftBounds, rightBounds := left.Bounds(), right.Bounds()
	if leftBounds.Empty() || rightBounds.Empty() {
		return Result{}, fmt.Errorf("pixelmatch 比较图像尺寸不能为零")
	}
	width, height := leftBounds.Dx(), leftBounds.Dy()
	if rightBounds.Dx() != width || rightBounds.Dy() != height {
		return Result{}, fmt.Errorf("pixelmatch 图像必须同尺寸：%dx%d vs %dx%d", width, height, rightBounds.Dx(), rightBounds.Dy())
	}
	if int64(width) > maxComparablePixels/int64(height) {
		return Result{}, fmt.Errorf("pixelmatch 图像像素数超过上限：%dx%d", width, height)
	}
	settings, err := resolveOptions(options)
	if err != nil {
		return Result{}, err
	}
	pixelCount := width * height
	if options.IgnoreMask != nil && len(options.IgnoreMask) != pixelCount {
		return Result{}, fmt.Errorf("pixelmatch ignoreMask 长度必须为 %d，实际 %d", pixelCount, len(options.IgnoreMask))
	}

	leftPixels, leftWords, err := rgba8(left, width, height)
	if err != nil {
		return Result{}, fmt.Errorf("pixelmatch 读取左图：%w", err)
	}
	rightPixels, rightWords, err := rgba8(right, width, height)
	if err != nil {
		return Result{}, fmt.Errorf("pixelmatch 读取右图：%w", err)
	}
	output := image.NewNRGBA(image.Rect(0, 0, width, height))
	mask := image.NewGray(image.Rect(0, 0, width, height))
	ignoredPixels := countIgnored(options.IgnoreMask)
	comparedPixels := pixelCount - ignoredPixels
	effectiveWindowSize := 0
	if settings.Windowed {
		effectiveWindowSize = minInt(maxInt(settings.WindowSize, 1), width, height)
		if effectiveWindowSize < 1 {
			effectiveWindowSize = 1
		}
	}

	identical := true
	for index, leftWord := range leftWords {
		if leftWord != rightWords[index] && !ignored(options.IgnoreMask, index) {
			identical = false
			break
		}
	}
	if identical {
		if !settings.DiffMask {
			for index := 0; index < pixelCount; index++ {
				drawGrayPixel(output.Pix, index*4, leftPixels, settings.Alpha)
			}
		}
		return Result{
			Algorithm:           Algorithm,
			Width:               width,
			Height:              height,
			Settings:            settings,
			ComparedPixels:      comparedPixels,
			IgnoredPixels:       ignoredPixels,
			EffectiveWindowSize: effectiveWindowSize,
			DiffMask:            mask,
			Output:              output,
			MismatchCount:       0,
			DiffPixels:          0,
			AAExcludedCount:     0,
		}, nil
	}

	comparator := pixelComparator{
		width:       width,
		height:      height,
		leftPixels:  leftPixels,
		rightPixels: rightPixels,
		leftWords:   leftWords,
		rightWords:  rightWords,
		settings:    settings,
		ignoreMask:  options.IgnoreMask,
		output:      output.Pix,
		mask:        mask.Pix,
	}
	diffPixels, aaExcluded, firstDiffY, lastDiffY := comparator.compare()
	mismatchCount := diffPixels
	if settings.Windowed {
		mismatchCount = maxWindowDiff(mask.Pix, width, height, effectiveWindowSize, firstDiffY, lastDiffY)
	}
	return Result{
		Algorithm:           Algorithm,
		Width:               width,
		Height:              height,
		Settings:            settings,
		MismatchCount:       mismatchCount,
		DiffPixels:          diffPixels,
		AAExcludedCount:     aaExcluded,
		ComparedPixels:      comparedPixels,
		IgnoredPixels:       ignoredPixels,
		EffectiveWindowSize: effectiveWindowSize,
		DiffMask:            mask,
		Output:              output,
	}, nil
}

func resolveOptions(options Options) (Settings, error) {
	threshold := 0.1
	if options.ThresholdSet {
		threshold = options.Threshold
	}
	alpha := 0.1
	if options.AlphaSet {
		alpha = options.Alpha
	}
	checkerboard := true
	if options.CheckerboardSet {
		checkerboard = options.Checkerboard
	}
	if math.IsNaN(threshold) || math.IsInf(threshold, 0) || threshold < 0 || threshold > 1 {
		return Settings{}, fmt.Errorf("pixelmatch threshold 必须是 0..1 的有限数")
	}
	if math.IsNaN(alpha) || math.IsInf(alpha, 0) || alpha < 0 || alpha > 1 {
		return Settings{}, fmt.Errorf("pixelmatch alpha 必须是 0..1 的有限数")
	}
	if options.WindowSize < 0 {
		return Settings{}, fmt.Errorf("pixelmatch windowSize 必须是非负整数")
	}
	aaColor := RGB{R: 255, G: 255, B: 0}
	if options.AAColor != nil {
		aaColor = *options.AAColor
	}
	diffColor := RGB{R: 255}
	if options.DiffColor != nil {
		diffColor = *options.DiffColor
	}
	diffColorAlt := diffColor
	if options.DiffColorAlt != nil {
		diffColorAlt = *options.DiffColorAlt
	}
	return Settings{
		Threshold:    threshold,
		IncludeAA:    options.IncludeAA,
		Alpha:        alpha,
		AAColor:      aaColor,
		DiffColor:    diffColor,
		DiffColorAlt: diffColorAlt,
		DiffMask:     options.DiffMask,
		Checkerboard: checkerboard,
		WindowSize:   options.WindowSize,
		Windowed:     options.WindowSizeSet,
	}, nil
}

type pixelComparator struct {
	width       int
	height      int
	leftPixels  []byte
	rightPixels []byte
	leftWords   []uint32
	rightWords  []uint32
	settings    Settings
	ignoreMask  []byte
	output      []byte
	mask        []byte
	cache       oklabCache
	diffPixels  int
	aaExcluded  int
	firstDiffY  int
	lastDiffY   int
}

func (comparator *pixelComparator) compare() (int, int, int, int) {
	comparator.firstDiffY = -1
	for index := 0; index < comparator.width*comparator.height; index++ {
		offset := index * 4
		delta := 0
		if comparator.leftWords[index] != comparator.rightWords[index] && !ignored(comparator.ignoreMask, index) {
			delta = comparator.colorDelta(offset, index)
		}
		if delta != 0 {
			x := index % comparator.width
			y := index / comparator.width
			isExcludedAA := !comparator.settings.IncludeAA &&
				(comparator.antialiased(comparator.leftPixels, x, y, comparator.leftWords, comparator.rightWords) ||
					comparator.antialiased(comparator.rightPixels, x, y, comparator.rightWords, comparator.leftWords))
			if isExcludedAA {
				if !comparator.settings.DiffMask {
					drawPixel(comparator.output, offset, comparator.settings.AAColor)
				}
				comparator.mask[index] = MaskAA
				comparator.aaExcluded++
			} else {
				color := comparator.settings.DiffColor
				if delta < 0 {
					color = comparator.settings.DiffColorAlt
				}
				drawPixel(comparator.output, offset, color)
				comparator.mask[index] = MaskDiff
				if comparator.firstDiffY < 0 {
					comparator.firstDiffY = y
				}
				comparator.lastDiffY = y
				comparator.diffPixels++
			}
		} else if !comparator.settings.DiffMask {
			drawGrayPixel(comparator.output, offset, comparator.leftPixels, comparator.settings.Alpha)
		}
	}
	return comparator.diffPixels, comparator.aaExcluded, comparator.firstDiffY, comparator.lastDiffY
}

func (comparator *pixelComparator) colorDelta(offset, index int) int {
	r1, g1, b1, a1 := rgbaAt(comparator.leftPixels, offset)
	r2, g2, b2, a2 := rgbaAt(comparator.rightPixels, offset)
	if a1 == 255 && a2 == 255 {
		return colorDeltaOpaque(&comparator.cache, r1, g1, b1, r2, g2, b2, comparator.settings.Threshold)
	}
	return colorDeltaTransparent(r1, g1, b1, a1, r2, g2, b2, a2, index, comparator.settings.Checkerboard, comparator.settings.Threshold)
}

func (comparator *pixelComparator) antialiased(img []byte, x, y int, words, otherWords []uint32) bool {
	return antialiased(img, x, y, comparator.width, comparator.height, words, otherWords)
}

func rgbaAt(pixels []byte, offset int) (uint8, uint8, uint8, uint8) {
	return pixels[offset], pixels[offset+1], pixels[offset+2], pixels[offset+3]
}

func rgba8(img image.Image, width, height int) ([]byte, []uint32, error) {
	bounds := img.Bounds()
	pixels := make([]byte, width*height*4)
	words := make([]uint32, width*height)
	index := 0
	for y := 0; y < height; y++ {
		for x := 0; x < width; x++ {
			pixel, ok := color.NRGBAModel.Convert(img.At(bounds.Min.X+x, bounds.Min.Y+y)).(color.NRGBA)
			if !ok {
				return nil, nil, fmt.Errorf("无法转换为 NRGBA")
			}
			offset := index * 4
			pixels[offset] = pixel.R
			pixels[offset+1] = pixel.G
			pixels[offset+2] = pixel.B
			pixels[offset+3] = pixel.A
			words[index] = uint32(pixel.R) | uint32(pixel.G)<<8 | uint32(pixel.B)<<16 | uint32(pixel.A)<<24
			index++
		}
	}
	return pixels, words, nil
}

func ignored(mask []byte, index int) bool {
	return mask != nil && mask[index] != 0
}

func countIgnored(mask []byte) int {
	count := 0
	for _, value := range mask {
		if value != 0 {
			count++
		}
	}
	return count
}

func drawPixel(output []byte, offset int, value RGB) {
	output[offset] = value.R
	output[offset+1] = value.G
	output[offset+2] = value.B
	output[offset+3] = 255
}

func drawGrayPixel(output []byte, offset int, pixels []byte, alpha float64) {
	luma := float64(pixels[offset])*0.29889531 +
		float64(pixels[offset+1])*0.58662247 +
		float64(pixels[offset+2])*0.11448223
	value := 255 + (luma-255)*alpha*float64(pixels[offset+3])/255
	gray := RGB{R: clampByte(value), G: clampByte(value), B: clampByte(value)}
	drawPixel(output, offset, gray)
}

func clampByte(value float64) uint8 {
	if value <= 0 {
		return 0
	}
	if value >= 255 {
		return 255
	}
	return uint8(value)
}

func minInt(values ...int) int {
	result := values[0]
	for _, value := range values[1:] {
		if value < result {
			result = value
		}
	}
	return result
}

func maxInt(left, right int) int {
	if left > right {
		return left
	}
	return right
}

func maxWindowDiff(mask []byte, width, height, windowSize, firstDiffY, lastDiffY int) int {
	if firstDiffY < 0 {
		return 0
	}
	columnSums := make([]int, width)
	maxCount := 0
	bandTotal := 0
	yEnd := lastDiffY + windowSize - 1
	if yEnd > height-1 {
		yEnd = height - 1
	}
	for y := firstDiffY; y <= yEnd; y++ {
		rowStart := y * width
		leaving := y - windowSize
		if leaving >= 0 {
			leavingStart := leaving * width
			for x := 0; x < width; x++ {
				delta := int(mask[rowStart+x]&1) - int(mask[leavingStart+x]&1)
				columnSums[x] += delta
				bandTotal += delta
			}
		} else {
			for x := 0; x < width; x++ {
				value := int(mask[rowStart+x] & 1)
				columnSums[x] += value
				bandTotal += value
			}
			if y < windowSize-1 {
				continue
			}
		}
		if bandTotal <= maxCount {
			continue
		}
		windowSum := 0
		for x := 0; x < windowSize-1; x++ {
			windowSum += columnSums[x]
		}
		for x := windowSize - 1; x < width; x++ {
			windowSum += columnSums[x]
			if windowSum > maxCount {
				maxCount = windowSum
			}
			windowSum -= columnSums[x-windowSize+1]
		}
	}
	return maxCount
}
