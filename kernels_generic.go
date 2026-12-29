//go:build !amd64 || !goexperiment.simd

package blurhash

// haveSIMD is false when the experimental simd/archsimd kernels are not
// compiled in: non-amd64 architectures, builds without GOEXPERIMENT=simd, or
// CPUs without AVX2+FMA at runtime.
const haveSIMD = false

// simdActive reports whether the vector kernels are actually used.
func simdActive() bool { return false }

// encodeRow projects one row onto the X basis with the scalar kernels.
func encodeRow(cosX []float32, nx, w int, lr, lg, lb, rowR, rowG, rowB []float32) {
	encodeRowScalar(cosX, nx, w, lr, lg, lb, rowR, rowG, rowB)
}

// decodeRow accumulates the X basis for one row with the scalar kernels.
func decodeRow(cosX []float32, rr, rg, rb, dr, dg, db []float32, nx, w int) {
	decodeRowScalar(cosX, rr, rg, rb, dr, dg, db, nx, w)
}
