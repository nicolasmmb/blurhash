//go:build amd64 && goexperiment.simd

package blurhash

import "simd/archsimd"

// This file uses the experimental simd/archsimd package (GOEXPERIMENT=simd),
// which currently only supports amd64 (AVX/AVX2/AVX-512). The kernels use
// 8-wide float32 vectors (AVX2) and FMA. Without the GOEXPERIMENT or on CPUs
// lacking AVX2+FMA the build falls back to the scalar kernels.

const haveSIMD = true

// useSIMD reports whether the CPU supports the instructions the kernels use.
var useSIMD = archsimd.X86.AVX2() && archsimd.X86.FMA()

// simdActive reports whether the vector kernels are actually used.
func simdActive() bool { return useSIMD && !forceScalarKernels }

// sum8 adds the eight lanes of v in a pairwise tree.
func sum8(v archsimd.Float32x8) float32 {
	var a [8]float32
	v.Store(&a)
	return ((a[0] + a[1]) + (a[2] + a[3])) + ((a[4] + a[5]) + (a[6] + a[7]))
}

// encodeRow projects one row onto the X basis with AVX2+FMA.
func encodeRow(cosX []float32, nx, w int, lr, lg, lb, rowR, rowG, rowB []float32) {
	if forceScalarKernels || !useSIMD || w < 8 {
		encodeRowScalar(cosX, nx, w, lr, lg, lb, rowR, rowG, rowB)
		return
	}
	for i := 0; i < nx; i++ {
		cx := cosX[i*w : i*w+w : i*w+w]
		var r0, r1, g0, g1, b0, b1 archsimd.Float32x8
		x := 0
		for ; x+15 < w; x += 16 {
			c0 := archsimd.LoadFloat32x8Slice(cx[x:])
			c1 := archsimd.LoadFloat32x8Slice(cx[x+8:])
			r0 = c0.MulAdd(archsimd.LoadFloat32x8Slice(lr[x:]), r0)
			g0 = c0.MulAdd(archsimd.LoadFloat32x8Slice(lg[x:]), g0)
			b0 = c0.MulAdd(archsimd.LoadFloat32x8Slice(lb[x:]), b0)
			r1 = c1.MulAdd(archsimd.LoadFloat32x8Slice(lr[x+8:]), r1)
			g1 = c1.MulAdd(archsimd.LoadFloat32x8Slice(lg[x+8:]), g1)
			b1 = c1.MulAdd(archsimd.LoadFloat32x8Slice(lb[x+8:]), b1)
		}
		if x+7 < w {
			c0 := archsimd.LoadFloat32x8Slice(cx[x:])
			r0 = c0.MulAdd(archsimd.LoadFloat32x8Slice(lr[x:]), r0)
			g0 = c0.MulAdd(archsimd.LoadFloat32x8Slice(lg[x:]), g0)
			b0 = c0.MulAdd(archsimd.LoadFloat32x8Slice(lb[x:]), b0)
			x += 8
		}
		sr, sg, sb := sum8(r0)+sum8(r1), sum8(g0)+sum8(g1), sum8(b0)+sum8(b1)
		for ; x < w; x++ {
			c := cx[x]
			sr += c * lr[x]
			sg += c * lg[x]
			sb += c * lb[x]
		}
		rowR[i], rowG[i], rowB[i] = sr, sg, sb
	}
}

// decodeRow accumulates the X basis for one row with AVX2+FMA.
func decodeRow(cosX []float32, rr, rg, rb, dr, dg, db []float32, nx, w int) {
	if forceScalarKernels || !useSIMD || w < 8 {
		decodeRowScalar(cosX, rr, rg, rb, dr, dg, db, nx, w)
		return
	}
	x := 0
	for ; x+15 < w; x += 16 {
		var r0, r1, g0, g1, b0, b1 archsimd.Float32x8
		for i := 0; i < nx; i++ {
			cx := cosX[i*w+x : i*w+w]
			c0 := archsimd.LoadFloat32x8Slice(cx)
			c1 := archsimd.LoadFloat32x8Slice(cx[8:])
			vr := archsimd.BroadcastFloat32x8(rr[i])
			vg := archsimd.BroadcastFloat32x8(rg[i])
			vb := archsimd.BroadcastFloat32x8(rb[i])
			r0 = c0.MulAdd(vr, r0)
			g0 = c0.MulAdd(vg, g0)
			b0 = c0.MulAdd(vb, b0)
			r1 = c1.MulAdd(vr, r1)
			g1 = c1.MulAdd(vg, g1)
			b1 = c1.MulAdd(vb, b1)
		}
		r0.StoreSlice(dr[x:])
		g0.StoreSlice(dg[x:])
		b0.StoreSlice(db[x:])
		r1.StoreSlice(dr[x+8:])
		g1.StoreSlice(dg[x+8:])
		b1.StoreSlice(db[x+8:])
	}
	if x+7 < w {
		var r0, g0, b0 archsimd.Float32x8
		for i := 0; i < nx; i++ {
			c0 := archsimd.LoadFloat32x8Slice(cosX[i*w+x:])
			r0 = c0.MulAdd(archsimd.BroadcastFloat32x8(rr[i]), r0)
			g0 = c0.MulAdd(archsimd.BroadcastFloat32x8(rg[i]), g0)
			b0 = c0.MulAdd(archsimd.BroadcastFloat32x8(rb[i]), b0)
		}
		r0.StoreSlice(dr[x:])
		g0.StoreSlice(dg[x:])
		b0.StoreSlice(db[x:])
		x += 8
	}
	for ; x < w; x++ {
		var r, g, b float32
		for i := 0; i < nx; i++ {
			c := cosX[i*w+x]
			r += c * rr[i]
			g += c * rg[i]
			b += c * rb[i]
		}
		dr[x], dg[x], db[x] = r, g, b
	}
}
