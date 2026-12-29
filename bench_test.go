package blurhash_test

import (
	"fmt"
	"image"
	"testing"

	bbrks "github.com/bbrks/go-blurhash"
	buckket "github.com/buckket/go-blurhash"
	bh "github.com/nicolasmmb/blurhash"
)

func benchImage(w, h int) *image.NRGBA {
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.SetNRGBA(x, y, pattern(x, y, w, h))
		}
	}
	return img
}

const benchHash = "L6PZfSi_.AyE_3t7t7R**0o#DgR4"

var benchSizes = [][2]int{
	{256, 256},
	{1024, 768},
	{1920, 1080},
	{3840, 2160},
}

func BenchmarkEncode(b *testing.B) {
	for _, sz := range benchSizes {
		img := benchImage(sz[0], sz[1])
		for _, c := range [][2]int{{4, 3}, {9, 9}} {
			if c[0] == 9 && sz[0] != 1920 {
				continue
			}
			suffix := fmt.Sprintf("%dx%d/%dx%d", sz[0], sz[1], c[0], c[1])

			b.Run("mine/"+suffix, func(b *testing.B) {
				b.ReportAllocs()
				for i := 0; i < b.N; i++ {
					if _, err := bh.Encode(img, c[0], c[1]); err != nil {
						b.Fatal(err)
					}
				}
			})
			b.Run("mine-seq/"+suffix, func(b *testing.B) {
				b.ReportAllocs()
				e := bh.NewEncoder()
				e.Workers = 1
				for i := 0; i < b.N; i++ {
					if _, err := e.Encode(img, c[0], c[1]); err != nil {
						b.Fatal(err)
					}
				}
			})
			b.Run("bbrks/"+suffix, func(b *testing.B) {
				b.ReportAllocs()
				for i := 0; i < b.N; i++ {
					if _, err := bbrks.Encode(c[0], c[1], img); err != nil {
						b.Fatal(err)
					}
				}
			})
			b.Run("buckket/"+suffix, func(b *testing.B) {
				b.ReportAllocs()
				for i := 0; i < b.N; i++ {
					if _, err := buckket.Encode(c[0], c[1], img); err != nil {
						b.Fatal(err)
					}
				}
			})
		}
	}
}

func BenchmarkDecode(b *testing.B) {
	for _, sz := range [][2]int{{32, 32}, {256, 256}, {1024, 576}, {1920, 1080}} {
		suffix := fmt.Sprintf("%dx%d", sz[0], sz[1])

		b.Run("mine/"+suffix, func(b *testing.B) {
			b.ReportAllocs()
			for i := 0; i < b.N; i++ {
				if _, err := bh.Decode(benchHash, sz[0], sz[1]); err != nil {
					b.Fatal(err)
				}
			}
		})
		b.Run("mine-seq/"+suffix, func(b *testing.B) {
			b.ReportAllocs()
			d := bh.NewDecoder()
			d.Workers = 1
			for i := 0; i < b.N; i++ {
				if _, err := d.Decode(benchHash, sz[0], sz[1]); err != nil {
					b.Fatal(err)
				}
			}
		})
		b.Run("mine-reuse/"+suffix, func(b *testing.B) {
			b.ReportAllocs()
			d := bh.NewDecoder()
			dst := image.NewRGBA(image.Rect(0, 0, sz[0], sz[1]))
			for i := 0; i < b.N; i++ {
				if err := d.DecodeInto(dst, benchHash, 1); err != nil {
					b.Fatal(err)
				}
			}
		})
		b.Run("bbrks/"+suffix, func(b *testing.B) {
			b.ReportAllocs()
			for i := 0; i < b.N; i++ {
				if _, err := bbrks.Decode(benchHash, sz[0], sz[1], 1); err != nil {
					b.Fatal(err)
				}
			}
		})
		b.Run("buckket/"+suffix, func(b *testing.B) {
			b.ReportAllocs()
			for i := 0; i < b.N; i++ {
				if _, err := buckket.Decode(benchHash, sz[0], sz[1], 1); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}
