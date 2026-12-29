package blurhash

import (
	"fmt"
	"testing"
)

// BenchmarkRowsEncode and BenchmarkRowsDecode compare the vector row kernels
// with the portable scalar ones directly (no goroutines, no pixel I/O).
func BenchmarkEncodeRows(b *testing.B) {
	if !haveSIMD {
		b.Skip("simd/archsimd kernels not compiled in (needs amd64 + GOEXPERIMENT=simd)")
	}
	const w = 1920
	for _, nx := range []int{4, 9} {
		cosX := make([]float32, nx*w)
		for i := range cosX {
			cosX[i] = 0.5
		}
		lr, lg, lb := make([]float32, w), make([]float32, w), make([]float32, w)
		for x := 0; x < w; x++ {
			lr[x], lg[x], lb[x] = 0.25, 0.5, 0.75
		}
		rowR, rowG, rowB := make([]float32, nx), make([]float32, nx), make([]float32, nx)
		for _, mode := range []struct {
			name   string
			scalar bool
		}{{"vector", false}, {"scalar", true}} {
			b.Run(fmt.Sprintf("%s/nx=%d", mode.name, nx), func(b *testing.B) {
				forceScalarKernels = mode.scalar
				defer func() { forceScalarKernels = false }()
				for i := 0; i < b.N; i++ {
					encodeRow(cosX, nx, w, lr, lg, lb, rowR, rowG, rowB)
				}
			})
		}
	}
}

func BenchmarkDecodeRows(b *testing.B) {
	if !haveSIMD {
		b.Skip("simd/archsimd kernels not compiled in (needs amd64 + GOEXPERIMENT=simd)")
	}
	const w = 1920
	for _, nx := range []int{4, 9} {
		cosX := make([]float32, nx*w)
		for i := range cosX {
			cosX[i] = 0.5
		}
		rr, rg, rb := make([]float32, nx), make([]float32, nx), make([]float32, nx)
		for i := 0; i < nx; i++ {
			rr[i], rg[i], rb[i] = 0.25, 0.5, 0.75
		}
		dr, dg, db := make([]float32, w), make([]float32, w), make([]float32, w)
		for _, mode := range []struct {
			name   string
			scalar bool
		}{{"vector", false}, {"scalar", true}} {
			b.Run(fmt.Sprintf("%s/nx=%d", mode.name, nx), func(b *testing.B) {
				forceScalarKernels = mode.scalar
				defer func() { forceScalarKernels = false }()
				for i := 0; i < b.N; i++ {
					decodeRow(cosX, rr, rg, rb, dr, dg, db, nx, w)
				}
			})
		}
	}
}
