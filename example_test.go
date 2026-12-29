package blurhash_test

import (
	"bytes"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/png"

	bh "github.com/nicolasmmb/blurhash"
)

// exampleImage builds a small deterministic gradient for the examples.
func exampleImage(w, h int) *image.NRGBA {
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.SetNRGBA(x, y, color.NRGBA{
				R: uint8(x * 255 / max(w-1, 1)),
				G: uint8(y * 255 / max(h-1, 1)),
				B: 128,
				A: 255,
			})
		}
	}
	return img
}

func ExampleEncode() {
	img := exampleImage(64, 48)

	hash, err := bh.Encode(img, 4, 3)
	if err != nil {
		panic(err)
	}
	x, y, _ := bh.Components(hash)
	fmt.Printf("%s (%d chars, %dx%d components)\n", hash, len(hash), x, y)
	// Output: L$HVCg2Y$5Sgl|azjtf7gcfjfQfj (28 chars, 4x3 components)
}

func ExampleEncode_components() {
	img := exampleImage(64, 48)

	// 1x1 keeps only the average colour (6 chars); 9x9 keeps the most detail (166).
	for _, c := range [][2]int{{1, 1}, {4, 3}, {9, 9}} {
		hash, _ := bh.Encode(img, c[0], c[1])
		fmt.Printf("%dx%d -> %d chars\n", c[0], c[1], len(hash))
	}
	// Output:
	// 1x1 -> 6 chars
	// 4x3 -> 28 chars
	// 9x9 -> 166 chars
}

func ExampleDecode() {
	img, err := bh.Decode("L6PZfSi_.AyE_3t7t7R**0o#DgR4", 64, 32)
	if err != nil {
		panic(err)
	}
	c := img.RGBAAt(32, 16)
	fmt.Printf("%dx%d, opaque=%v, center=rgb(%d,%d,%d)\n",
		img.Bounds().Dx(), img.Bounds().Dy(), c.A == 255, c.R, c.G, c.B)
	// Output: 64x32, opaque=true, center=rgb(214,205,194)
}

func ExampleDecodePunch() {
	const hash = "L6PZfSi_.AyE_3t7t7R**0o#DgR4"

	// punch scales the AC components: 0 flattens to the average colour (DC only),
	// 1 is the default and larger values increase contrast.
	flat, _ := bh.DecodePunch(hash, 32, 32, 0)
	contrast, _ := bh.DecodePunch(hash, 32, 32, 2)

	c0 := flat.RGBAAt(0, 0)
	c1 := contrast.RGBAAt(0, 0)
	fmt.Printf("punch 0: rgb(%d,%d,%d)\n", c0.R, c0.G, c0.B)
	fmt.Printf("punch 2: rgb(%d,%d,%d)\n", c1.R, c1.G, c1.B)
	// Output:
	// punch 0: rgb(221,217,213)
	// punch 2: rgb(236,238,238)
}

func ExampleDecodeInto() {
	canvas := image.NewRGBA(image.Rect(0, 0, 48, 32))

	// Decode straight into the canvas, without allocating a new image.
	if err := bh.DecodeInto(canvas, "L6PZfSi_.AyE_3t7t7R**0o#DgR4", 1); err != nil {
		panic(err)
	}
	fmt.Println("first: ", canvas.RGBAAt(0, 0))

	// Reusing the same canvas overwrites every pixel.
	if err := bh.DecodeInto(canvas, "LEHV6nWB2yk8pyo0adR*.7kCMdnj", 1.5); err != nil {
		panic(err)
	}
	fmt.Println("second:", canvas.RGBAAt(0, 0))
	// Output:
	// first:  {229 228 226 255}
	// second: {126 170 189 255}
}

func ExampleEncoder() {
	enc := bh.NewEncoder() // the zero value is ready to use
	enc.Workers = 4        // 1 = sequential; < 1 = GOMAXPROCS

	// The same Encoder reuses cosine tables and buffers across calls.
	h1, err := enc.Encode(exampleImage(64, 48), 4, 3)
	if err != nil {
		panic(err)
	}
	h2, err := enc.Encode(exampleImage(32, 32), 4, 3)
	if err != nil {
		panic(err)
	}
	fmt.Println(h1)
	fmt.Println(h2)
	// Output:
	// L$HVCg2Y$5Sgl|azjtf7gcfjfQfj
	// L$Het82swxX8l}WDjte;gJfjfQfj
}

func ExampleDecoder() {
	dec := bh.NewDecoder() // the zero value is ready to use
	dec.Workers = 4

	canvas := image.NewRGBA(image.Rect(0, 0, 64, 32))
	if err := dec.DecodeInto(canvas, "L6PZfSi_.AyE_3t7t7R**0o#DgR4", 1); err != nil {
		panic(err)
	}
	fmt.Println(canvas.Bounds(), "alpha:", canvas.RGBAAt(0, 0).A)
	// Output: (0,0)-(64,32) alpha: 255
}

func ExampleComponents() {
	const hash = "L6PZfSi_.AyE_3t7t7R**0o#DgR4"

	x, y, err := bh.Components(hash)
	fmt.Println("components:", x, y, "error:", err)
	fmt.Println("valid:", bh.IsValid(hash), bh.IsValid("nope"))

	// Decode rejects the invalid hash; errors are sentinels wrapped with %w.
	_, err = bh.Decode("nope", 32, 32)
	fmt.Println("is ErrInvalidHash:", errors.Is(err, bh.ErrInvalidHash))
	fmt.Println("error:", err)
	// Output:
	// components: 4 3 error: <nil>
	// valid: true false
	// is ErrInvalidHash: true
	// error: blurhash: invalid hash: too short (4 bytes)
}

func ExampleDecode_png() {
	img, err := bh.Decode("L6PZfSi_.AyE_3t7t7R**0o#DgR4", 32, 20)
	if err != nil {
		panic(err)
	}

	// *image.RGBA is a regular image.Image: it can go straight to png.Encode,
	// jpeg.Encode, draw.Draw, and so on.
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		panic(err)
	}
	fmt.Printf("PNG magic % x, %dx%d\n", buf.Bytes()[:4], img.Bounds().Dx(), img.Bounds().Dy())
	// Output: PNG magic 89 50 4e 47, 32x20
}

func ExampleEncode_error() {
	// Components outside 1..9 are rejected (use errors.Is with the sentinels).
	_, err := bh.Encode(exampleImage(32, 32), 10, 3)
	fmt.Println("is ErrInvalidComponents:", errors.Is(err, bh.ErrInvalidComponents))
	fmt.Println(err)

	// Decode also validates its dimensions.
	_, err = bh.Decode("L6PZfSi_.AyE_3t7t7R**0o#DgR4", 0, 32)
	fmt.Println("is ErrInvalidDimensions:", errors.Is(err, bh.ErrInvalidDimensions))
	fmt.Println(err)
	// Output:
	// is ErrInvalidComponents: true
	// blurhash: components must be between 1 and 9: got x=10 y=3
	// is ErrInvalidDimensions: true
	// blurhash: dimensions must be positive: got width=0 height=32
}
