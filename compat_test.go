package blurhash_test

import (
	"fmt"
	"image"
	"image/color"
	"math"
	"testing"

	bbrks "github.com/bbrks/go-blurhash"
	buckket "github.com/buckket/go-blurhash"
	bh "github.com/nicolasmmb/blurhash"
)

// pattern produces a deterministic mix of smooth gradients, hard edges and
// noise so the DCT exercises both low and high frequencies.
func pattern(x, y, w, h int) color.NRGBA {
	fx := float64(x) / float64(w)
	fy := float64(y) / float64(h)
	r := 0.5 + 0.5*math.Sin(fx*7+fy*3)
	g := math.Mod(fx*1.3+fy*0.4, 1)
	b := 0.5 + 0.5*math.Cos(fx*5-fy*6)
	if (x/7+y/5)%2 == 0 {
		r = 1 - r
	}
	n := float64((x*73856093^y*19349663)&0xff) / 255
	r = clamp01(r*0.8 + n*0.2)
	g = clamp01(g*0.7 + n*0.3)
	b = clamp01(b*0.8 + (1-n)*0.2)
	return color.NRGBA{
		R: uint8(r * 255),
		G: uint8(g * 255),
		B: uint8(b * 255),
		A: 255,
	}
}

func clamp01(v float64) float64 {
	if v < 0 {
		return 0
	}
	if v > 1 {
		return 1
	}
	return v
}

type imageMaker struct {
	name string
	make func(w, h int) image.Image
}

// imageMakers covers every image type that the encoder has a dedicated path
// for, plus one type that goes through the generic path.
func imageMakers() []imageMaker {
	return []imageMaker{
		{"NRGBA-opaque", func(w, h int) image.Image {
			img := image.NewNRGBA(image.Rect(0, 0, w, h))
			for y := 0; y < h; y++ {
				for x := 0; x < w; x++ {
					img.SetNRGBA(x, y, pattern(x, y, w, h))
				}
			}
			return img
		}},
		{"NRGBA-alpha", func(w, h int) image.Image {
			img := image.NewNRGBA(image.Rect(0, 0, w, h))
			for y := 0; y < h; y++ {
				for x := 0; x < w; x++ {
					c := pattern(x, y, w, h)
					c.A = uint8((x*31 + y*17) % 256)
					img.SetNRGBA(x, y, c)
				}
			}
			return img
		}},
		{"RGBA-opaque", func(w, h int) image.Image {
			img := image.NewRGBA(image.Rect(0, 0, w, h))
			for y := 0; y < h; y++ {
				for x := 0; x < w; x++ {
					c := pattern(x, y, w, h)
					img.SetRGBA(x, y, color.RGBA{R: c.R, G: c.G, B: c.B, A: 255})
				}
			}
			return img
		}},
		{"Gray", func(w, h int) image.Image {
			img := image.NewGray(image.Rect(0, 0, w, h))
			for y := 0; y < h; y++ {
				for x := 0; x < w; x++ {
					img.SetGray(x, y, color.Gray{Y: pattern(x, y, w, h).R})
				}
			}
			return img
		}},
		{"Gray16", func(w, h int) image.Image {
			img := image.NewGray16(image.Rect(0, 0, w, h))
			for y := 0; y < h; y++ {
				for x := 0; x < w; x++ {
					img.SetGray16(x, y, color.Gray16{Y: uint16(pattern(x, y, w, h).R) * 0x101})
				}
			}
			return img
		}},
		{"NRGBA64", func(w, h int) image.Image {
			img := image.NewNRGBA64(image.Rect(0, 0, w, h))
			for y := 0; y < h; y++ {
				for x := 0; x < w; x++ {
					c := pattern(x, y, w, h)
					img.SetNRGBA64(x, y, color.NRGBA64{
						R: uint16(c.R)*0x101 + uint16((x*7+y)%3),
						G: uint16(c.G) * 0x101,
						B: uint16(c.B)*0x101 + uint16((x+y*5)%3),
						A: 0xffff,
					})
				}
			}
			return img
		}},
		{"YCbCr-420", func(w, h int) image.Image {
			src := imageMakers()[0].make(w, h)
			return ycbcrFrom(src, image.YCbCrSubsampleRatio420)
		}},
		{"YCbCr-444", func(w, h int) image.Image {
			src := imageMakers()[0].make(w, h)
			return ycbcrFrom(src, image.YCbCrSubsampleRatio444)
		}},
		{"Paletted", func(w, h int) image.Image {
			pal := color.Palette{
				color.NRGBA{0, 0, 0, 255},
				color.NRGBA{255, 0, 0, 255},
				color.NRGBA{0, 255, 0, 255},
				color.NRGBA{0, 0, 255, 255},
				color.NRGBA{200, 180, 40, 255},
				color.NRGBA{20, 200, 220, 255},
				color.NRGBA{255, 255, 255, 255},
				color.NRGBA{128, 64, 255, 128},
			}
			img := image.NewPaletted(image.Rect(0, 0, w, h), pal)
			for y := 0; y < h; y++ {
				for x := 0; x < w; x++ {
					img.SetColorIndex(x, y, uint8((x*3+y*5+x*y)%len(pal)))
				}
			}
			return img
		}},
		{"CMYK-generic", func(w, h int) image.Image {
			img := image.NewCMYK(image.Rect(0, 0, w, h))
			for y := 0; y < h; y++ {
				for x := 0; x < w; x++ {
					c := pattern(x, y, w, h)
					img.SetCMYK(x, y, color.CMYK{C: c.R, M: c.G, Y: c.B, K: uint8((x * y) % 100)})
				}
			}
			return img
		}},
	}
}

func ycbcrFrom(src image.Image, ratio image.YCbCrSubsampleRatio) *image.YCbCr {
	b := src.Bounds()
	dst := image.NewYCbCr(b, ratio)
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			r, g, bl, _ := src.At(x, y).RGBA()
			yy, cb, cr := color.RGBToYCbCr(uint8(r>>8), uint8(g>>8), uint8(bl>>8))
			dst.Y[dst.YOffset(x, y)] = yy
			if ratio == image.YCbCrSubsampleRatio444 {
				dst.Cb[dst.COffset(x, y)] = cb
				dst.Cr[dst.COffset(x, y)] = cr
			} else {
				// Copy only on the subsampled top-left sample positions.
				if x%2 == 0 && y%2 == 0 {
					dst.Cb[dst.COffset(x, y)] = cb
					dst.Cr[dst.COffset(x, y)] = cr
				}
			}
		}
	}
	return dst
}

// TestEncodeMatchesReference checks that our hashes are byte-identical to the
// established pure-Go implementation (bbrks/go-blurhash) for all image types
// and a wide spread of component counts.
func TestEncodeMatchesReference(t *testing.T) {
	sizes := [][2]int{{1, 1}, {2, 3}, {7, 5}, {32, 32}, {100, 63}, {257, 129}}
	comps := [][2]int{
		{1, 1}, {2, 2}, {3, 4}, {4, 3}, {5, 5}, {8, 6}, {9, 9}, {1, 9}, {9, 1},
	}
	for _, mk := range imageMakers() {
		for _, sz := range sizes {
			img := mk.make(sz[0], sz[1])
			for _, c := range comps {
				name := fmt.Sprintf("%s/%dx%d/%dx%d", mk.name, sz[0], sz[1], c[0], c[1])
				got, err := bh.Encode(img, c[0], c[1])
				if err != nil {
					t.Fatalf("%s: Encode: %v", name, err)
				}
				want, err := bbrks.Encode(c[0], c[1], img)
				if err != nil {
					t.Fatalf("%s: reference Encode: %v", name, err)
				}
				if got != want {
					t.Errorf("%s: hash mismatch\n got %s\nwant %s", name, got, want)
				}
			}
		}
	}
}

// TestEncodeBuckket agrees with the second reference implementation on plain
// 8-bit images.
func TestEncodeBuckket(t *testing.T) {
	// Images carrying alpha are skipped: buckket premultiplies (At().RGBA())
	// while the reference algorithm (and bbrks, and this package) ignores alpha.
	var opaque []imageMaker
	for _, mk := range imageMakers() {
		if mk.name != "NRGBA-alpha" && mk.name != "Paletted" {
			opaque = append(opaque, mk)
		}
	}
	for _, mk := range opaque {
		img := mk.make(97, 61)
		for _, c := range [][2]int{{1, 1}, {4, 3}, {9, 9}, {3, 7}} {
			got, err := bh.Encode(img, c[0], c[1])
			if err != nil {
				t.Fatal(err)
			}
			want, err := buckket.Encode(c[0], c[1], img)
			if err != nil {
				t.Fatal(err)
			}
			if got != want {
				t.Errorf("%s %v: hash mismatch\n got %s\nwant %s", mk.name, c, got, want)
			}
		}
	}
}

// TestDecodeMatchesReference compares decoded pixels against bbrks.
func TestDecodeMatchesReference(t *testing.T) {
	hashes := []string{
		"L6PZfSi_.AyE_3t7t7R**0o#DgR4",
		"LEHV6nWB2yk8pyo0adR*.7kCMdnj",
		"LKO2?U%2Tw=w]~RBVZRi};RPxuwH",
		"L21LrO,Ti]tR~WRjRjRjRjRjRjRj",
		"L00000fQfQfQfQfQfQfQfQfQfQfQ",
		"L%3n=.t7t7t7t7t7t7t7t7t7t7t7",
	}
	// Add hashes generated from our test images with all component shapes.
	for _, c := range [][2]int{{1, 1}, {2, 5}, {5, 2}, {4, 4}, {9, 9}, {9, 1}, {1, 9}} {
		img := imageMakers()[0].make(80, 50)
		h, err := bh.Encode(img, c[0], c[1])
		if err != nil {
			t.Fatal(err)
		}
		hashes = append(hashes, h)
	}
	for _, hash := range hashes {
		for _, sz := range [][2]int{{1, 1}, {17, 9}, {64, 64}, {100, 37}} {
			got, err := bh.Decode(hash, sz[0], sz[1])
			if err != nil {
				t.Fatalf("%s %v: %v", hash, sz, err)
			}
			ref, err := bbrks.Decode(hash, sz[0], sz[1], 1)
			if err != nil {
				t.Fatalf("reference decode %s: %v", hash, err)
			}
			if got.Bounds() != image.Rect(0, 0, sz[0], sz[1]) {
				t.Fatalf("%s: bounds %v", hash, got.Bounds())
			}
			maxDiff := compareOpaque(t, got, ref)
			if maxDiff > 1 {
				t.Errorf("%s %v: max channel diff vs reference = %d (want <= 1)", hash, sz, maxDiff)
			}
		}
	}
}

// compareOpaque returns the largest per-channel difference between two opaque
// images of the same size.
func compareOpaque(t *testing.T, a image.Image, b image.Image) int {
	t.Helper()
	ab, bb := a.Bounds(), b.Bounds()
	if ab.Dx() != bb.Dx() || ab.Dy() != bb.Dy() {
		t.Fatalf("size mismatch: %v vs %v", ab, bb)
	}
	maxDiff := 0
	for y := 0; y < ab.Dy(); y++ {
		for x := 0; x < ab.Dx(); x++ {
			r1, g1, b1, a1 := a.At(ab.Min.X+x, ab.Min.Y+y).RGBA()
			r2, g2, b2, a2 := b.At(bb.Min.X+x, bb.Min.Y+y).RGBA()
			if a1 != 0xffff || a2 != 0xffff {
				t.Fatalf("pixel (%d,%d) not opaque: %x vs %x", x, y, a1, a2)
			}
			for _, d := range []int{
				int(r1>>8) - int(r2>>8),
				int(g1>>8) - int(g2>>8),
				int(b1>>8) - int(b2>>8),
			} {
				if d < 0 {
					d = -d
				}
				if d > maxDiff {
					maxDiff = d
				}
			}
		}
	}
	return maxDiff
}

// TestEncodeMatchesReferenceWithSubImage makes sure non-zero bounds and
// sub-images read the right pixels.
func TestEncodeMatchesReferenceWithSubImage(t *testing.T) {
	full := image.NewNRGBA(image.Rect(0, 0, 120, 90))
	for y := 0; y < 90; y++ {
		for x := 0; x < 120; x++ {
			full.SetNRGBA(x, y, pattern(x, y, 120, 90))
		}
	}
	sub := full.SubImage(image.Rect(11, 7, 97, 71))
	got, err := bh.Encode(sub, 5, 4)
	if err != nil {
		t.Fatal(err)
	}
	want, err := bbrks.Encode(5, 4, sub)
	if err != nil {
		t.Fatal(err)
	}
	if got != want {
		t.Errorf("sub-image hash mismatch\n got %s\nwant %s", got, want)
	}

	bounds := sub.Bounds()
	ref, _ := bbrks.Decode(got, bounds.Dx(), bounds.Dy(), 1)
	mine, err := bh.Decode(got, bounds.Dx(), bounds.Dy())
	if err != nil {
		t.Fatal(err)
	}
	if d := compareOpaque(t, mine, ref); d > 1 {
		t.Errorf("sub-image decode max diff = %d", d)
	}
}
