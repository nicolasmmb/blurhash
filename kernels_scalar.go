package blurhash

// forceScalarKernels disables the SIMD kernels when true. It exists for
// tests and benchmarks that compare the vector and scalar implementations.
var forceScalarKernels bool

// encodeRowScalar projects one linearised row onto the X basis:
//
//	rowR[i] = Σ_x cosX[i*w+x] * lr[x]   (and likewise for G and B)
//
// The x loop is unrolled 4x with independent accumulators per channel so that
// each FMA chain is four instructions apart, hiding FMA latency.
func encodeRowScalar(cosX []float32, nx, w int, lr, lg, lb, rowR, rowG, rowB []float32) {
	// Bounds-check elimination hints for the inner loops.
	_ = lr[w-1]
	_ = lg[w-1]
	_ = lb[w-1]
	_ = cosX[nx*w-1]
	_ = rowR[nx-1]

	for i := 0; i < nx; i++ {
		cx := cosX[i*w : i*w+w : i*w+w]
		var r0, r1, r2, r3 float32
		var g0, g1, g2, g3 float32
		var b0, b1, b2, b3 float32
		x := 0
		for ; x+3 < w; x += 4 {
			c0, c1, c2, c3 := cx[x], cx[x+1], cx[x+2], cx[x+3]
			r0 += c0 * lr[x]
			g0 += c0 * lg[x]
			b0 += c0 * lb[x]
			r1 += c1 * lr[x+1]
			g1 += c1 * lg[x+1]
			b1 += c1 * lb[x+1]
			r2 += c2 * lr[x+2]
			g2 += c2 * lg[x+2]
			b2 += c2 * lb[x+2]
			r3 += c3 * lr[x+3]
			g3 += c3 * lg[x+3]
			b3 += c3 * lb[x+3]
		}
		for ; x < w; x++ {
			c := cx[x]
			r0 += c * lr[x]
			g0 += c * lg[x]
			b0 += c * lb[x]
		}
		rowR[i] = (r0 + r1) + (r2 + r3)
		rowG[i] = (g0 + g1) + (g2 + g3)
		rowB[i] = (b0 + b1) + (b2 + b3)
	}
}

// decodeRowScalar accumulates the X basis for one row into dr/dg/db (which
// must be zeroed by the caller). cosX is i-major: cosX[i*w+x].
func decodeRowScalar(cosX []float32, rr, rg, rb, dr, dg, db []float32, nx, w int) {
	_ = cosX[nx*w-1]
	_ = dr[w-1]
	_ = dg[w-1]
	_ = db[w-1]
	for i := 0; i < nx; i++ {
		cx := cosX[i*w : i*w+w : i*w+w]
		cr, cg, cb := rr[i], rg[i], rb[i]
		for x, c := range cx {
			dr[x] += c * cr
			dg[x] += c * cg
			db[x] += c * cb
		}
	}
}
