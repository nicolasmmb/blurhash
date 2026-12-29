package blurhash

import (
	"math"
	"sync"
)

// srgbToLinearLUT maps the 256 possible 8-bit sRGB channel values to linear
// light. BlurHash math happens in linear space, so this is applied per channel.
var srgbToLinearLUT = func() (t [256]float32) {
	for i := range t {
		t[i] = float32(srgbToLinearFloat(float64(i)))
	}
	return t
}()

func srgbToLinearFloat(v float64) float64 {
	v /= 255
	if v <= 0.04045 {
		return v / 12.92
	}
	return math.Pow((v+0.055)/1.055, 2.4)
}

func linearToSRGBFloat(v float64) float64 {
	if v <= 0 {
		return 0
	}
	if v >= 1 {
		return 1
	}
	if v <= 0.0031308 {
		return v * 12.92
	}
	return 1.055*math.Pow(v, 1/2.4) - 0.055
}

// linearToSRGBByte converts a linear-light value to an 8-bit sRGB value using
// the exact transfer function (used only for the few DC/quantisation values).
func linearToSRGBByte(v float64) byte {
	return byte(linearToSRGBFloat(v)*255 + 0.5)
}

// srgbLUTSize is the resolution of the linear -> sRGB byte lookup table used
// in the per-pixel decode loop. 16384 entries keep the error well below half
// an 8-bit step across the whole range, including the steep dark end.
const srgbLUTSize = 1 << 14

// srgbLUT is built lazily so programs that only encode never pay for it.
var srgbLUT = sync.OnceValue(func() *[srgbLUTSize]uint8 {
	t := new([srgbLUTSize]uint8)
	for i := range t {
		v := float64(i) / float64(srgbLUTSize-1)
		t[i] = uint8(linearToSRGBFloat(v)*255 + 0.5)
	}
	return t
})

// srgbByte converts a linear-light value to an 8-bit sRGB value in O(1).
func srgbByte(lut *[srgbLUTSize]uint8, v float32) byte {
	if v <= 0 {
		return 0
	}
	if v >= 1 {
		return 255
	}
	return lut[int(v*(srgbLUTSize-1)+0.5)]
}
