// Package blurhash implements the BlurHash algorithm in pure Go.
//
// BlurHash encodes an image into a short ASCII string that can later be
// decoded back into a blurred placeholder image. This package provides both
// directions:
//
//	hash, err := blurhash.Encode(img, 4, 3)
//	placeholder, err := blurhash.Decode(hash, 32, 32)
//
// The implementation is written in pure Go (no CGO) and is tuned for speed:
// the 2D DCT is evaluated as two separable 1D transforms using float32 lookup
// tables, per-worker buffers and multi-core row parallelism. On amd64 builds
// with GOEXPERIMENT=simd the row kernels use the experimental simd/archsimd
// package (AVX2+FMA); every other platform (including arm64, which archsimd
// does not support yet) uses the portable scalar kernels. Reusable
// [Encoder] / [Decoder] values avoid re-allocating buffers between calls.
package blurhash

import (
	"errors"
	"fmt"
)

const (
	// MinComponents is the minimum number of components per axis.
	MinComponents = 1
	// MaxComponents is the maximum number of components per axis.
	MaxComponents = 9
)

var (
	// ErrInvalidComponents is returned when the component counts are outside
	// [MinComponents, MaxComponents].
	ErrInvalidComponents = errors.New("blurhash: components must be between 1 and 9")
	// ErrInvalidDimensions is returned when a target width or height is not positive.
	ErrInvalidDimensions = errors.New("blurhash: dimensions must be positive")
	// ErrInvalidHash is returned when a blurhash string is malformed.
	ErrInvalidHash = errors.New("blurhash: invalid hash")
	// ErrInvalidPunch is returned when the punch value is NaN, infinite or negative.
	ErrInvalidPunch = errors.New("blurhash: punch must be a finite non-negative number")
	// ErrNilImage is returned when Encode receives a nil image or one with
	// non-positive bounds.
	ErrNilImage = errors.New("blurhash: nil or empty image")
)

const base83Chars = "0123456789ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz#$%*+,-.:;=?@[]^_{|}~"

// pow83 holds 83^i for the lengths this package encodes (1, 2 and 4 chars).
var pow83 = [...]int{1, 83, 6889, 571787, 47458321}

// base83Rev maps an ASCII byte to its base83 digit, or -1 when invalid.
var base83Rev = func() (t [128]int8) {
	for i := range t {
		t[i] = -1
	}
	for i := 0; i < len(base83Chars); i++ {
		t[base83Chars[i]] = int8(i)
	}
	return t
}()

// decodeBase83 decodes exactly n base83 characters starting at s[start].
func decodeBase83(s string, start, n int) (int, bool) {
	v := 0
	for k := 0; k < n; k++ {
		c := s[start+k]
		if c >= 128 {
			return 0, false
		}
		d := base83Rev[c]
		if d < 0 {
			return 0, false
		}
		v = v*83 + int(d)
	}
	return v, true
}

// appendBase83 appends value encoded as exactly length base83 characters.
func appendBase83(dst []byte, value, length int) []byte {
	for i := length - 1; i >= 0; i-- {
		d := (value / pow83[i]) % 83
		dst = append(dst, base83Chars[d])
	}
	return dst
}

// Components returns the number of components (x, y) encoded in a blurhash.
// It also validates the hash length and the size flag.
func Components(hash string) (x, y int, err error) {
	if len(hash) < 6 {
		return 0, 0, fmt.Errorf("%w: too short (%d bytes)", ErrInvalidHash, len(hash))
	}
	sizeFlag, ok := decodeBase83(hash, 0, 1)
	if !ok {
		return 0, 0, fmt.Errorf("%w: invalid size flag character", ErrInvalidHash)
	}
	x = sizeFlag%9 + 1
	y = sizeFlag/9 + 1
	if x < MinComponents || x > MaxComponents || y < MinComponents || y > MaxComponents {
		return 0, 0, fmt.Errorf("%w: invalid components x=%d y=%d", ErrInvalidHash, x, y)
	}
	if want := 4 + 2*x*y; len(hash) != want {
		return 0, 0, fmt.Errorf("%w: length is %d, want %d", ErrInvalidHash, len(hash), want)
	}
	return x, y, nil
}

// IsValid reports whether hash is a syntactically valid blurhash string.
func IsValid(hash string) bool {
	if _, _, err := Components(hash); err != nil {
		return false
	}
	for i := 0; i < len(hash); i++ {
		c := hash[i]
		if c >= 128 || base83Rev[c] < 0 {
			return false
		}
	}
	return true
}
