# Pixelmatch Go

A standard-library-only Go port of [Mapbox Pixelmatch](https://github.com/mapbox/pixelmatch). It compares two equally sized `image.Image` values and returns a perceptual difference count, a rendered diff image, and a per-pixel mask. It supports anti-alias detection, transparent pixels, ignore masks, and windowed difference counts.

## Usage

```sh
go get github.com/yuantongkang/pixelmatch-go@v0.1.0
```

```go
import pixelmatch "github.com/yuantongkang/pixelmatch-go"

result, err := pixelmatch.Compare(before, after, pixelmatch.Options{})
if err != nil {
    return err
}
fmt.Printf("%d pixels differ\n", result.DiffPixels)
```

`Options{}` uses the default perceptual threshold of `0.1`. `DiffPixels` counts differences across the whole image. In windowed mode, `MismatchCount` reports the largest count in any window. The comparison quantizes the input to eight-bit RGBA and can exclude anti-aliased pixels.

## Tests

Run `go test -race ./...`. The regression vectors are small synthetic RGBA images and exercise the Go port against expected output from the upstream algorithm.

## License and Attribution

The Go port uses the ISC License and preserves the original Mapbox notice in `LICENSE`. `UpstreamSourceSHA256` identifies the upstream source used for the port and regression vectors. See [ISC License](LICENSE).
