package pixelmatch_test

import (
	"fmt"
	"image"
	"image/color"

	pixelmatch "github.com/yuantongkang/pixelmatch-go"
)

func ExampleCompare() {
	before := image.NewNRGBA(image.Rect(0, 0, 1, 1))
	after := image.NewNRGBA(before.Bounds())
	before.SetNRGBA(0, 0, color.NRGBA{A: 255})
	after.SetNRGBA(0, 0, color.NRGBA{R: 255, G: 255, B: 255, A: 255})

	result, err := pixelmatch.Compare(before, after, pixelmatch.Options{})
	if err != nil {
		panic(err)
	}
	fmt.Println(result.DiffPixels)
	// Output: 1
}
