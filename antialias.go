package pixelmatch

func antialiased(img []byte, x1, y1, width, height int, pixels, otherPixels []uint32) bool {
	x0 := 0
	if x1 > 0 {
		x0 = x1 - 1
	}
	y0 := 0
	if y1 > 0 {
		y0 = y1 - 1
	}
	x2 := width - 1
	if x1 < width-1 {
		x2 = x1 + 1
	}
	y2 := height - 1
	if y1 < height-1 {
		y2 = y1 + 1
	}
	center := (y1*width + x1) * 4
	centerR := img[center]
	centerG := img[center+1]
	centerB := img[center+2]
	centerA := img[center+3]
	zeroes := 0
	if x1 == x0 || x1 == x2 || y1 == y0 || y1 == y2 {
		zeroes = 1
	}
	minDelta := 0.0
	maxDelta := 0.0
	minX, minY := 0, 0
	maxX, maxY := 0, 0
	rowStep := width * 4
	for x := x0; x <= x2; x++ {
		offset := (y0*width + x) * 4
		for y := y0; y <= y2; y++ {
			if x == x1 && y == y1 {
				offset += rowStep
				continue
			}
			delta := brightnessDelta(img, offset, centerR, centerG, centerB, centerA)
			switch {
			case delta == 0:
				zeroes++
				if zeroes > 2 {
					return false
				}
			case delta < minDelta:
				minDelta = delta
				minX, minY = x, y
			case delta > maxDelta:
				maxDelta = delta
				maxX, maxY = x, y
			}
			offset += rowStep
		}
	}
	if minDelta == 0 || maxDelta == 0 {
		return false
	}
	return (hasManySiblings(pixels, minX, minY, width, height) &&
		hasManySiblings(otherPixels, minX, minY, width, height)) ||
		(hasManySiblings(pixels, maxX, maxY, width, height) &&
			hasManySiblings(otherPixels, maxX, maxY, width, height))
}

func hasManySiblings(pixels []uint32, x1, y1, width, height int) bool {
	position := y1*width + x1
	value := pixels[position]
	if x1 > 0 && x1 < width-1 && y1 > 0 && y1 < height-1 {
		count := 0
		for _, offset := range []int{
			-width - 1,
			-1,
			width - 1,
			-width,
			width,
			-width + 1,
			1,
			width + 1,
		} {
			if value == pixels[position+offset] {
				count++
			}
		}
		return count > 2
	}
	x0 := 0
	if x1 > 0 {
		x0 = x1 - 1
	}
	y0 := 0
	if y1 > 0 {
		y0 = y1 - 1
	}
	x2 := width - 1
	if x1 < width-1 {
		x2 = x1 + 1
	}
	y2 := height - 1
	if y1 < height-1 {
		y2 = y1 + 1
	}
	zeroes := 0
	if x1 == x0 || x1 == x2 || y1 == y0 || y1 == y2 {
		zeroes = 1
	}
	for x := x0; x <= x2; x++ {
		position := y0*width + x
		for y := y0; y <= y2; y++ {
			if x == x1 && y == y1 {
				position += width
				continue
			}
			if value == pixels[position] {
				zeroes++
				if zeroes > 2 {
					return true
				}
			}
			position += width
		}
	}
	return false
}

func brightnessDelta(img []byte, offset int, r1, g1, b1, a1 uint8) float64 {
	r2 := img[offset]
	g2 := img[offset+1]
	b2 := img[offset+2]
	a2 := img[offset+3]
	deltaR := float64(r1) - float64(r2)
	deltaG := float64(g1) - float64(g2)
	deltaB := float64(b1) - float64(b2)
	deltaA := int(a1) - int(a2)
	if deltaR == 0 && deltaG == 0 && deltaB == 0 && deltaA == 0 {
		return 0
	}
	if a1 < 255 || a2 < 255 {
		alphaDelta := float64(deltaA)
		deltaR = (float64(r1)*float64(a1) - float64(r2)*float64(a2) - 255*alphaDelta) / 255
		deltaG = (float64(g1)*float64(a1) - float64(g2)*float64(a2) - 255*alphaDelta) / 255
		deltaB = (float64(b1)*float64(a1) - float64(b2)*float64(a2) - 255*alphaDelta) / 255
		delta := deltaR*0.29889531 + deltaG*0.58662247 + deltaB*0.11448223
		if delta == 0 && deltaA != 0 {
			return alphaDelta / 2
		}
		return delta
	}
	return deltaR*0.29889531 + deltaG*0.58662247 + deltaB*0.11448223
}
