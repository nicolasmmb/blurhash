package blurhash

import (
	"fmt"
	"image"
	"image/color"
)

// sourceKind identifies how a pixel row is read from an image.Image.
type sourceKind uint8

const (
	srcNRGBA sourceKind = iota
	srcRGBA
	srcGray
	srcGray16
	srcNRGBA64
	srcRGBA64
	srcYCbCr
	srcPaletted
	srcGeneric
)

// pixelSource reads rows of an image and converts them to linear RGB float32
// using the shared sRGB lookup table. Alpha is ignored, matching the BlurHash
// reference implementations: colours are taken as straight (non-premultiplied)
// sRGB values.
type pixelSource struct {
	img                       image.Image
	kind                      sourceKind
	minX, minY, width, height int

	pix    []byte
	stride int
	base   int

	ycbcr  *image.YCbCr
	pal    *image.Paletted
	palLin [][3]float32
}

func newPixelSource(img image.Image) (*pixelSource, error) {
	if img == nil {
		return nil, ErrNilImage
	}
	bounds := img.Bounds()
	w, h := bounds.Dx(), bounds.Dy()
	if w <= 0 || h <= 0 {
		return nil, fmt.Errorf("%w: bounds %v", ErrNilImage, bounds)
	}
	p := &pixelSource{
		img:    img,
		minX:   bounds.Min.X,
		minY:   bounds.Min.Y,
		width:  w,
		height: h,
	}
	switch src := img.(type) {
	case *image.NRGBA:
		p.kind = srcNRGBA
		p.pix = src.Pix
		p.stride = src.Stride
		p.base = src.PixOffset(p.minX, p.minY)
	case *image.RGBA:
		p.kind = srcRGBA
		p.pix = src.Pix
		p.stride = src.Stride
		p.base = src.PixOffset(p.minX, p.minY)
	case *image.Gray:
		p.kind = srcGray
		p.pix = src.Pix
		p.stride = src.Stride
		p.base = src.PixOffset(p.minX, p.minY)
	case *image.Gray16:
		p.kind = srcGray16
		p.pix = src.Pix
		p.stride = src.Stride
		p.base = src.PixOffset(p.minX, p.minY)
	case *image.NRGBA64:
		p.kind = srcNRGBA64
		p.pix = src.Pix
		p.stride = src.Stride
		p.base = src.PixOffset(p.minX, p.minY)
	case *image.RGBA64:
		p.kind = srcRGBA64
		p.pix = src.Pix
		p.stride = src.Stride
		p.base = src.PixOffset(p.minX, p.minY)
	case *image.YCbCr:
		p.kind = srcYCbCr
		p.ycbcr = src
	case *image.Paletted:
		p.kind = srcPaletted
		p.pix = src.Pix
		p.stride = src.Stride
		p.base = src.PixOffset(p.minX, p.minY)
		p.pal = src
		p.palLin = make([][3]float32, len(src.Palette))
		for i, c := range src.Palette {
			r, g, b := colorToRGB8(c)
			p.palLin[i] = [3]float32{srgbToLinearLUT[r], srgbToLinearLUT[g], srgbToLinearLUT[b]}
		}
	default:
		p.kind = srcGeneric
	}
	return p, nil
}

// colorToRGB8 converts any color to straight 8-bit sRGB components, ignoring alpha.
func colorToRGB8(c color.Color) (r, g, b uint8) {
	r16, g16, b16, a16 := c.RGBA()
	if a16 == 0 {
		return 0, 0, 0
	}
	if a16 == 0xffff {
		return uint8(r16 >> 8), uint8(g16 >> 8), uint8(b16 >> 8)
	}
	// Un-premultiply: RGBA() returns alpha-premultiplied 16-bit components.
	r16 = r16 * 0xffff / a16
	g16 = g16 * 0xffff / a16
	b16 = b16 * 0xffff / a16
	return uint8(r16 >> 8), uint8(g16 >> 8), uint8(b16 >> 8)
}

// unpremul8 converts a premultiplied 8-bit component back to straight sRGB.
func unpremul8(c, a uint8) uint8 {
	if a == 0xff {
		return c
	}
	if a == 0 {
		return 0
	}
	return uint8((uint32(c)*255 + uint32(a)/2) / uint32(a))
}

// linearRow fills lr, lg and lb (len == width) with linear-light values for row y.
func (p *pixelSource) linearRow(y int, lr, lg, lb []float32) {
	w := p.width
	lut := &srgbToLinearLUT
	switch p.kind {
	case srcNRGBA:
		off := p.base + y*p.stride
		row := p.pix[off : off+4*w : off+4*w]
		for x, j := 0, 0; x < w; x, j = x+1, j+4 {
			lr[x] = lut[row[j]]
			lg[x] = lut[row[j+1]]
			lb[x] = lut[row[j+2]]
		}
	case srcRGBA:
		off := p.base + y*p.stride
		row := p.pix[off : off+4*w : off+4*w]
		for x, j := 0, 0; x < w; x, j = x+1, j+4 {
			a := row[j+3]
			if a == 0xff {
				lr[x] = lut[row[j]]
				lg[x] = lut[row[j+1]]
				lb[x] = lut[row[j+2]]
			} else {
				lr[x] = lut[unpremul8(row[j], a)]
				lg[x] = lut[unpremul8(row[j+1], a)]
				lb[x] = lut[unpremul8(row[j+2], a)]
			}
		}
	case srcGray:
		off := p.base + y*p.stride
		row := p.pix[off : off+w : off+w]
		for x := 0; x < w; x++ {
			v := lut[row[x]]
			lr[x], lg[x], lb[x] = v, v, v
		}
	case srcGray16:
		off := p.base + y*p.stride
		row := p.pix[off : off+2*w : off+2*w]
		for x := 0; x < w; x++ {
			v := lut[row[2*x]]
			lr[x], lg[x], lb[x] = v, v, v
		}
	case srcNRGBA64:
		off := p.base + y*p.stride
		row := p.pix[off : off+8*w : off+8*w]
		for x, j := 0, 0; x < w; x, j = x+1, j+8 {
			lr[x] = lut[row[j]]
			lg[x] = lut[row[j+2]]
			lb[x] = lut[row[j+4]]
		}
	case srcRGBA64:
		off := p.base + y*p.stride
		row := p.pix[off : off+8*w : off+8*w]
		for x, j := 0, 0; x < w; x, j = x+1, j+8 {
			a := row[j+6]
			if a == 0xff {
				lr[x] = lut[row[j]]
				lg[x] = lut[row[j+2]]
				lb[x] = lut[row[j+4]]
			} else {
				lr[x] = lut[unpremul8(row[j], a)]
				lg[x] = lut[unpremul8(row[j+2], a)]
				lb[x] = lut[unpremul8(row[j+4], a)]
			}
		}
	case srcYCbCr:
		src := p.ycbcr
		for x := 0; x < w; x++ {
			c := src.YCbCrAt(p.minX+x, p.minY+y)
			r, g, b := color.YCbCrToRGB(c.Y, c.Cb, c.Cr)
			lr[x] = lut[r]
			lg[x] = lut[g]
			lb[x] = lut[b]
		}
	case srcPaletted:
		off := p.base + y*p.stride
		row := p.pix[off : off+w : off+w]
		pal := p.palLin
		for x := 0; x < w; x++ {
			c := pal[row[x]]
			lr[x], lg[x], lb[x] = c[0], c[1], c[2]
		}
	default:
		for x := 0; x < w; x++ {
			r, g, b := colorToRGB8(p.img.At(p.minX+x, p.minY+y))
			lr[x] = lut[r]
			lg[x] = lut[g]
			lb[x] = lut[b]
		}
	}
}
