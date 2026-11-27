package pixelmatch

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"math"
	"os"
	"path/filepath"
	"testing"
)

func TestDefaultOptionsMatchUpstream(t *testing.T) {
	left := testImage(2, 2, color.NRGBA{R: 20, G: 30, B: 40, A: 255})
	right := cloneNRGBA(left)
	right.SetNRGBA(1, 1, color.NRGBA{R: 21, G: 30, B: 40, A: 255})
	result, err := Compare(left, right, Options{})
	if err != nil {
		t.Fatal(err)
	}
	if result.Settings.Threshold != 0.1 || result.Settings.Alpha != 0.1 ||
		!result.Settings.Checkerboard || result.Settings.IncludeAA ||
		result.Settings.AAColor != (RGB{R: 255, G: 255}) ||
		result.Settings.DiffColor != (RGB{R: 255}) {
		t.Fatalf("默认 Options 未对齐 pixelmatch：%+v", result.Settings)
	}
}

func TestDiffMaskModeAndAltColor(t *testing.T) {
	left := image.NewNRGBA(image.Rect(0, 0, 2, 1))
	right := image.NewNRGBA(image.Rect(0, 0, 2, 1))
	left.SetNRGBA(0, 0, color.NRGBA{R: 255, G: 255, B: 255, A: 255})
	left.SetNRGBA(1, 0, color.NRGBA{R: 255, G: 255, B: 255, A: 255})
	right.SetNRGBA(0, 0, color.NRGBA{A: 255})
	right.SetNRGBA(1, 0, color.NRGBA{R: 255, G: 255, B: 255, A: 255})
	result, err := Compare(left, right, Options{
		Threshold:       0.1,
		ThresholdSet:    true,
		DiffColor:       &RGB{R: 255},
		DiffColorAlt:    &RGB{B: 255},
		DiffMask:        true,
		Alpha:           0,
		AlphaSet:        true,
		Checkerboard:    true,
		CheckerboardSet: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if result.MismatchCount != 1 || result.DiffPixels != 1 || result.AAExcludedCount != 0 {
		t.Fatalf("差异计数错误：%+v", result)
	}
	if got := result.DiffMask.GrayAt(0, 0).Y; got != MaskDiff {
		t.Fatalf("diff mask = %d, want %d", got, MaskDiff)
	}
	if got := result.DiffMask.GrayAt(1, 0).Y; got != MaskSame {
		t.Fatalf("same mask = %d, want %d", got, MaskSame)
	}
	if got := result.Output.NRGBAAt(0, 0); got != (color.NRGBA{B: 255, A: 255}) {
		t.Fatalf("diffMask 输出必须使用 alt 色且透明背景：%#v", got)
	}
	if got := result.Output.NRGBAAt(1, 0); got != (color.NRGBA{}) {
		t.Fatalf("diffMask 的相同像素必须保持透明：%#v", got)
	}
}

func TestExplicitZeroWindowSizeClampsToOne(t *testing.T) {
	left := image.NewNRGBA(image.Rect(0, 0, 1, 1))
	right := image.NewNRGBA(image.Rect(0, 0, 1, 1))
	right.SetNRGBA(0, 0, color.NRGBA{R: 255, G: 255, B: 255, A: 255})
	result, err := Compare(left, right, Options{WindowSize: 0, WindowSizeSet: true})
	if err != nil {
		t.Fatal(err)
	}
	if !result.Settings.Windowed || result.EffectiveWindowSize != 1 || result.MismatchCount != 1 || result.DiffPixels != 1 {
		t.Fatalf("显式 windowSize=0 必须按 JS 语义夹到 1：%+v", result)
	}
}

func TestIdenticalFastPathReportsEffectiveWindowSize(t *testing.T) {
	left := testImage(5, 4, color.NRGBA{R: 20, G: 30, B: 40, A: 255})
	right := cloneNRGBA(left)
	result, err := Compare(left, right, Options{WindowSize: 2, WindowSizeSet: true})
	if err != nil {
		t.Fatal(err)
	}
	if !result.Settings.Windowed || result.EffectiveWindowSize != 2 || result.MismatchCount != 0 {
		t.Fatalf("同图快路径也必须报告有效窗口：%+v", result)
	}
}

func TestGrayOutputUsesBufferTruncation(t *testing.T) {
	pixels := []byte{200, 100, 50, 255}
	output := make([]byte, 4)
	drawGrayPixel(output, 0, pixels, 0.5)
	if output[0] != 189 || output[1] != 189 || output[2] != 189 || output[3] != 255 {
		t.Fatalf("灰色输出必须对齐 Buffer/Uint8Array 截断语义：%v", output)
	}
}

func TestValidation(t *testing.T) {
	left := testImage(2, 2, color.NRGBA{A: 255})
	right := cloneNRGBA(left)
	right.SetNRGBA(0, 0, color.NRGBA{R: 1, A: 255})
	tests := []struct {
		name    string
		left    image.Image
		right   image.Image
		options Options
	}{
		{name: "nil-left", left: nil, right: right},
		{name: "nil-right", left: left, right: nil},
		{name: "dimension-mismatch", left: left, right: image.NewNRGBA(image.Rect(0, 0, 3, 2))},
		{name: "ignore-size", left: left, right: right, options: Options{IgnoreMask: []byte{1}}},
		{name: "negative-window", left: left, right: right, options: Options{WindowSize: -1}},
		{name: "threshold-nan", left: left, right: right, options: Options{Threshold: math.NaN(), ThresholdSet: true}},
		{name: "alpha-range", left: left, right: right, options: Options{Alpha: 2, AlphaSet: true}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if _, err := Compare(test.left, test.right, test.options); err == nil {
				t.Fatal("必须返回错误")
			}
		})
	}
}

func TestJSMainVectors(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("testdata", "js-vectors.json"))
	if err != nil {
		t.Fatal(err)
	}
	var fixture jsVectorFile
	if err := json.Unmarshal(raw, &fixture); err != nil {
		t.Fatal(err)
	}
	if fixture.SourceSHA256 != UpstreamSourceSHA256 {
		t.Fatalf("JS 向量来源哈希 = %s, want %s", fixture.SourceSHA256, UpstreamSourceSHA256)
	}
	for _, vector := range fixture.Vectors {
		t.Run(vector.Name, func(t *testing.T) {
			left := decodeVectorImage(t, vector.Left, vector.Width, vector.Height)
			right := decodeVectorImage(t, vector.Right, vector.Width, vector.Height)
			options := Options{
				Threshold:       vector.Options.Threshold,
				ThresholdSet:    true,
				IncludeAA:       vector.Options.IncludeAA,
				Alpha:           vector.Options.Alpha,
				AlphaSet:        true,
				AAColor:         rgbFromInts(vector.Options.AAColor),
				DiffColor:       rgbFromInts(vector.Options.DiffColor),
				DiffColorAlt:    rgbFromInts(vector.Options.DiffColorAlt),
				DiffMask:        vector.Options.DiffMask,
				Checkerboard:    vector.Options.Checkerboard,
				CheckerboardSet: true,
			}
			if vector.Options.WindowSize != nil {
				options.WindowSize = *vector.Options.WindowSize
				options.WindowSizeSet = true
			}
			if vector.IgnoreMask != "" {
				options.IgnoreMask = decodeBase64(t, vector.IgnoreMask)
			}
			result, err := Compare(left, right, options)
			if err != nil {
				t.Fatal(err)
			}
			if result.MismatchCount != vector.Expected.MismatchCount ||
				result.DiffPixels != vector.Expected.DiffPixels ||
				result.AAExcludedCount != vector.Expected.AAExcludedCount ||
				result.ComparedPixels != vector.Expected.ComparedPixels ||
				result.IgnoredPixels != vector.Expected.IgnoredPixels {
				t.Fatalf(
					"计数不匹配：got=(mismatch=%d diff=%d aa=%d compared=%d ignored=%d) want=(mismatch=%d diff=%d aa=%d compared=%d ignored=%d)",
					result.MismatchCount,
					result.DiffPixels,
					result.AAExcludedCount,
					result.ComparedPixels,
					result.IgnoredPixels,
					vector.Expected.MismatchCount,
					vector.Expected.DiffPixels,
					vector.Expected.AAExcludedCount,
					vector.Expected.ComparedPixels,
					vector.Expected.IgnoredPixels,
				)
			}
			wantOutput := decodeBase64(t, vector.Expected.Output)
			if !bytes.Equal(result.Output.Pix, wantOutput) {
				t.Fatalf("diff 输出与 JS 不一致：%s", firstByteDifference(result.Output.Pix, wantOutput))
			}
			wantMask := decodeBase64(t, vector.Expected.Mask)
			if !bytes.Equal(result.DiffMask.Pix, wantMask) {
				t.Fatalf("diff mask 与 JS 派生结果不一致：%s", firstByteDifference(result.DiffMask.Pix, wantMask))
			}
		})
	}
}

type jsVectorFile struct {
	SourceSHA256 string     `json:"sourceSHA256"`
	Vectors      []jsVector `json:"vectors"`
}

type jsVector struct {
	Name       string        `json:"name"`
	Width      int           `json:"width"`
	Height     int           `json:"height"`
	Left       string        `json:"left"`
	Right      string        `json:"right"`
	IgnoreMask string        `json:"ignoreMask"`
	Options    jsVectorOpts  `json:"options"`
	Expected   jsVectorWants `json:"expected"`
}

type jsVectorOpts struct {
	Threshold    float64 `json:"threshold"`
	IncludeAA    bool    `json:"includeAA"`
	Alpha        float64 `json:"alpha"`
	AAColor      []int   `json:"aaColor"`
	DiffColor    []int   `json:"diffColor"`
	DiffColorAlt []int   `json:"diffColorAlt"`
	DiffMask     bool    `json:"diffMask"`
	Checkerboard bool    `json:"checkerboard"`
	WindowSize   *int    `json:"windowSize"`
}

type jsVectorWants struct {
	MismatchCount   int    `json:"mismatchCount"`
	DiffPixels      int    `json:"diffPixels"`
	AAExcludedCount int    `json:"aaExcludedCount"`
	ComparedPixels  int    `json:"comparedPixels"`
	IgnoredPixels   int    `json:"ignoredPixels"`
	Output          string `json:"output"`
	Mask            string `json:"mask"`
}

func decodeVectorImage(t *testing.T, raw string, width, height int) *image.NRGBA {
	t.Helper()
	data := decodeBase64(t, raw)
	if len(data) != width*height*4 {
		t.Fatalf("向量 RGBA 长度 = %d, want %d", len(data), width*height*4)
	}
	img := image.NewNRGBA(image.Rect(0, 0, width, height))
	copy(img.Pix, data)
	return img
}

func decodeBase64(t *testing.T, raw string) []byte {
	t.Helper()
	data, err := base64.StdEncoding.DecodeString(raw)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func rgbFromInts(values []int) *RGB {
	if len(values) != 3 {
		return nil
	}
	return &RGB{R: uint8(values[0]), G: uint8(values[1]), B: uint8(values[2])}
}

func testImage(width, height int, value color.NRGBA) *image.NRGBA {
	img := image.NewNRGBA(image.Rect(0, 0, width, height))
	for y := 0; y < height; y++ {
		for x := 0; x < width; x++ {
			img.SetNRGBA(x, y, value)
		}
	}
	return img
}

func cloneNRGBA(source *image.NRGBA) *image.NRGBA {
	target := image.NewNRGBA(source.Bounds())
	copy(target.Pix, source.Pix)
	return target
}

func firstByteDifference(left, right []byte) string {
	limit := len(left)
	if len(right) < limit {
		limit = len(right)
	}
	for index := 0; index < limit; index++ {
		if left[index] != right[index] {
			return fmt.Sprintf("index=%d got=%d want=%d", index, left[index], right[index])
		}
	}
	if len(left) != len(right) {
		return fmt.Sprintf("length got=%d want=%d", len(left), len(right))
	}
	return "none"
}
