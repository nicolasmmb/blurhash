//go:build amd64 && goexperiment.simd

package blurhash

import (
	"simd/archsimd"
	"unsafe"
)

// This file uses the experimental simd/archsimd package (GOEXPERIMENT=simd),
// which currently only supports amd64 (AVX/AVX2/AVX-512). The kernels use
// 8-wide float32 vectors (AVX2) and FMA. Without the GOEXPERIMENT or on CPUs
// lacking AVX2+FMA the build falls back to the scalar kernels.
//
// The hot loops load and store vectors through *[8]float32 obtained from
// unsafe.Pointer arithmetic instead of archsimd's Load*/StoreSlice helpers:
// the slice helpers carry a bounds check (and a panic branch) per access,
// which made the loop body ~5x larger and cost most of the speedup.
//
// Every pointer is derived as base + offset where the resulting 8-element
// window is guaranteed to lie inside the base allocation, and no pointer is
// ever advanced to one past the end. That keeps -race's checkptr happy (the
// race detector enables pointer checking, which rejects out-of-allocation
// pointer arithmetic).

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
	n16 := w &^ 15 // elements handled by the 16-wide main loop
	n8 := w &^ 7   // elements handled by the vector loops (16 + optional 8)
	cBase0 := unsafe.Pointer(&cosX[0])
	rBase := unsafe.Pointer(&lr[0])
	gBase := unsafe.Pointer(&lg[0])
	bBase := unsafe.Pointer(&lb[0])
	for i := 0; i < nx; i++ {
		// cosX is one slice, so component i starts at element i*w.
		cBase := unsafe.Add(cBase0, uintptr(i*w)*4)

		var r0, r1, g0, g1, b0, b1 archsimd.Float32x8
		x := 0
		for ; x < n16; x += 16 {
			off := uintptr(x) * 4
			c0 := archsimd.LoadFloat32x8((*[8]float32)(unsafe.Add(cBase, off)))
			c1 := archsimd.LoadFloat32x8((*[8]float32)(unsafe.Add(cBase, off+32)))
			r0 = c0.MulAdd(archsimd.LoadFloat32x8((*[8]float32)(unsafe.Add(rBase, off))), r0)
			g0 = c0.MulAdd(archsimd.LoadFloat32x8((*[8]float32)(unsafe.Add(gBase, off))), g0)
			b0 = c0.MulAdd(archsimd.LoadFloat32x8((*[8]float32)(unsafe.Add(bBase, off))), b0)
			r1 = c1.MulAdd(archsimd.LoadFloat32x8((*[8]float32)(unsafe.Add(rBase, off+32))), r1)
			g1 = c1.MulAdd(archsimd.LoadFloat32x8((*[8]float32)(unsafe.Add(gBase, off+32))), g1)
			b1 = c1.MulAdd(archsimd.LoadFloat32x8((*[8]float32)(unsafe.Add(bBase, off+32))), b1)
		}
		if x < n8 {
			off := uintptr(x) * 4
			c0 := archsimd.LoadFloat32x8((*[8]float32)(unsafe.Add(cBase, off)))
			r0 = c0.MulAdd(archsimd.LoadFloat32x8((*[8]float32)(unsafe.Add(rBase, off))), r0)
			g0 = c0.MulAdd(archsimd.LoadFloat32x8((*[8]float32)(unsafe.Add(gBase, off))), g0)
			b0 = c0.MulAdd(archsimd.LoadFloat32x8((*[8]float32)(unsafe.Add(bBase, off))), b0)
			x += 8
		}

		sr := sum8(r0.Add(r1))
		sg := sum8(g0.Add(g1))
		sb := sum8(b0.Add(b1))
		cx := cosX[i*w : i*w+w : i*w+w]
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
	n16 := w &^ 15
	n8 := w &^ 7

	cBase := unsafe.Pointer(&cosX[0])
	dRBase := unsafe.Pointer(&dr[0])
	dGBase := unsafe.Pointer(&dg[0])
	dBBase := unsafe.Pointer(&db[0])

	x := 0
	for ; x < n16; x += 16 {
		var r0, r1, g0, g1, b0, b1 archsimd.Float32x8
		for i := 0; i < nx; i++ {
			pCos := unsafe.Add(cBase, uintptr(i*w+x)*4)
			c0 := archsimd.LoadFloat32x8((*[8]float32)(pCos))
			c1 := archsimd.LoadFloat32x8((*[8]float32)(unsafe.Add(pCos, 32)))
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
		// r0/g0/b0 hold pixels x..x+7 and r1/g1/b1 hold x+8..x+15: store
		// them as two consecutive vectors, do not add them together.
		off := uintptr(x) * 4
		r0.Store((*[8]float32)(unsafe.Add(dRBase, off)))
		g0.Store((*[8]float32)(unsafe.Add(dGBase, off)))
		b0.Store((*[8]float32)(unsafe.Add(dBBase, off)))
		r1.Store((*[8]float32)(unsafe.Add(dRBase, off+32)))
		g1.Store((*[8]float32)(unsafe.Add(dGBase, off+32)))
		b1.Store((*[8]float32)(unsafe.Add(dBBase, off+32)))
	}
	if x < n8 {
		var r0, g0, b0 archsimd.Float32x8
		for i := 0; i < nx; i++ {
			pCos := unsafe.Add(cBase, uintptr(i*w+x)*4)
			c0 := archsimd.LoadFloat32x8((*[8]float32)(pCos))
			r0 = c0.MulAdd(archsimd.BroadcastFloat32x8(rr[i]), r0)
			g0 = c0.MulAdd(archsimd.BroadcastFloat32x8(rg[i]), g0)
			b0 = c0.MulAdd(archsimd.BroadcastFloat32x8(rb[i]), b0)
		}
		off := uintptr(x) * 4
		r0.Store((*[8]float32)(unsafe.Add(dRBase, off)))
		g0.Store((*[8]float32)(unsafe.Add(dGBase, off)))
		b0.Store((*[8]float32)(unsafe.Add(dBBase, off)))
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
