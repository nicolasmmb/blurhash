package blurhash

import (
	"image"
	"image/color"
	"math"
	"testing"
)

// testImage builds a deterministic NRGBA image with gradients, edges and noise.
func testImage(w, h int) *image.NRGBA {
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			fx := float64(x) / float64(w)
			fy := float64(y) / float64(h)
			n := float64((x*73856093^y*19349663)&0xff) / 255
			r := 0.5 + 0.5*math.Sin(fx*7+fy*3)
			g := math.Mod(fx*1.3+fy*0.4, 1)
			b := 0.5 + 0.5*math.Cos(fx*5-fy*6)
			if (x/7+y/5)%2 == 0 {
				r = 1 - r
			}
			img.SetNRGBA(x, y, color.NRGBA{
				R: uint8((r*0.8 + n*0.2) * 255),
				G: uint8((g*0.7 + n*0.3) * 255),
				B: uint8((b*0.8 + (1-n)*0.2) * 255),
				A: 255,
			})
		}
	}
	return img
}

// TestSIMDKernelsMatchScalar checks the vector kernels (simd/archsimd) against
// the portable scalar implementations over many widths (including every tail length) and
// all component counts.
func TestSIMDKernelsMatchScalar(t *testing.T) {
	if !haveSIMD {
		t.Skip("no SIMD kernel on this architecture")
	}
	t.Logf("vector kernels active: %v", simdActive())
	widths := []int{1, 2, 3, 4, 5, 7, 8, 9, 11, 12, 15, 16, 17, 24, 31, 32, 33, 63, 64, 65, 100, 127, 257, 1000}
	for _, w := range widths {
		for nx := 1; nx <= MaxComponents; nx++ {
			cosX := make([]float32, nx*w)
			for i := 0; i < nx; i++ {
				for x := 0; x < w; x++ {
					cosX[i*w+x] = float32(math.Cos(math.Pi * float64(i) * float64(x) / float64(w)))
				}
			}
			lr, lg, lb := make([]float32, w), make([]float32, w), make([]float32, w)
			for x := 0; x < w; x++ {
				lr[x] = float32((x*37)%101) / 101
				lg[x] = float32((x*53)%97) / 97
				lb[x] = float32((x*71)%89) / 89
			}

			gotR, gotG, gotB := make([]float32, nx), make([]float32, nx), make([]float32, nx)
			wantR, wantG, wantB := make([]float32, nx), make([]float32, nx), make([]float32, nx)
			encodeRow(cosX, nx, w, lr, lg, lb, gotR, gotG, gotB)
			encodeRowScalar(cosX, nx, w, lr, lg, lb, wantR, wantG, wantB)
			for i := 0; i < nx; i++ {
				// Summation order differs between the vector and scalar
				// kernels, so allow float32 rounding noise.
				if math.Abs(float64(gotR[i]-wantR[i])) > 2e-4 {
					t.Errorf("encode w=%d nx=%d i=%d: R simd=%v scalar=%v", w, nx, i, gotR[i], wantR[i])
				}
				if math.Abs(float64(gotG[i]-wantG[i])) > 2e-4 {
					t.Errorf("encode w=%d nx=%d i=%d: G simd=%v scalar=%v", w, nx, i, gotG[i], wantG[i])
				}
				if math.Abs(float64(gotB[i]-wantB[i])) > 2e-4 {
					t.Errorf("encode w=%d nx=%d i=%d: B simd=%v scalar=%v", w, nx, i, gotB[i], wantB[i])
				}
			}

			// Decode: fake row-folded colours for the nx components.
			rr := make([]float32, nx)
			rg := make([]float32, nx)
			rb := make([]float32, nx)
			for i := 0; i < nx; i++ {
				rr[i] = float32((i*17)%23-11) / 11
				rg[i] = float32((i*29)%19-9) / 9
				rb[i] = float32((i*31)%13-6) / 6
			}
			dr, dg, db := make([]float32, w), make([]float32, w), make([]float32, w)
			er, eg, eb := make([]float32, w), make([]float32, w), make([]float32, w)
			decodeRow(cosX, rr, rg, rb, dr, dg, db, nx, w)
			decodeRowScalar(cosX, rr, rg, rb, er, eg, eb, nx, w)
			for x := 0; x < w; x++ {
				if math.Abs(float64(dr[x]-er[x])) > 2e-5 || math.Abs(float64(dg[x]-eg[x])) > 2e-5 || math.Abs(float64(db[x]-eb[x])) > 2e-5 {
					t.Errorf("decode w=%d nx=%d x=%d: simd=(%v %v %v) scalar=(%v %v %v)", w, nx, x, dr[x], dg[x], db[x], er[x], eg[x], eb[x])
					break
				}
			}
		}
	}
}

// TestForceScalarMatchesSIMD runs the full encoder/decoder with and without
// the vector kernels enabled and checks that they agree.
func TestForceScalarMatchesSIMD(t *testing.T) {
	if !simdActive() {
		t.Skip("vector kernels not active on this CPU/build")
	}
	img := testImage(333, 217)
	for _, c := range [][2]int{{1, 1}, {4, 3}, {9, 9}, {2, 7}} {
		hSIMD, err := Encode(img, c[0], c[1])
		if err != nil {
			t.Fatal(err)
		}
		forceScalarKernels = true
		hScalar, errScalar := Encode(img, c[0], c[1])
		forceScalarKernels = false
		if errScalar != nil {
			t.Fatal(errScalar)
		}
		if hSIMD != hScalar {
			t.Errorf("components %v: SIMD hash %s != scalar hash %s", c, hSIMD, hScalar)
		}

		dSIMD, err := Decode(hSIMD, 257, 131)
		if err != nil {
			t.Fatal(err)
		}
		forceScalarKernels = true
		dScalar, errScalar := Decode(hSIMD, 257, 131)
		forceScalarKernels = false
		if errScalar != nil {
			t.Fatal(errScalar)
		}
		maxDiff := 0
		for i := range dSIMD.Pix {
			d := int(dSIMD.Pix[i]) - int(dScalar.Pix[i])
			if d < 0 {
				d = -d
			}
			if d > maxDiff {
				maxDiff = d
			}
		}
		if maxDiff > 1 {
			t.Errorf("components %v: SIMD vs scalar decode max channel diff = %d", c, maxDiff)
		}
	}
}
