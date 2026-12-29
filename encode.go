package blurhash

import (
	"fmt"
	"image"
	"math"
	"runtime"
	"sync"
)

// parallelThreshold is the minimum pixel count before work is spread over
// multiple goroutines. Below it, goroutine overhead outweighs the gain.
const parallelThreshold = 1 << 15

// partialStride is the number of float64 accumulators each worker keeps:
// MaxComponents*MaxComponents components times 3 channels.
const partialStride = MaxComponents * MaxComponents * 3

// workerCount decides how many goroutines to use for a w x h job.
func workerCount(requested, w, h int) int {
	if w*h < parallelThreshold || h < 2 {
		return 1
	}
	n := requested
	if n < 1 {
		n = runtime.GOMAXPROCS(0)
	}
	if n > h {
		n = h
	}
	if n < 1 {
		n = 1
	}
	return n
}

// Encoder converts images to BlurHash strings, reusing its buffers between
// calls. The zero value is ready to use. An Encoder must not be used from
// multiple goroutines at the same time and must not be copied after first use.
type Encoder struct {
	// Workers is the number of goroutines used per encode.
	// Values below 1 mean runtime.GOMAXPROCS(0). Small images always run
	// sequentially.
	Workers int

	cosX, cosY []float32
	rowBufs    []rowBuf
	partial    []float64
	factors    [MaxComponents * MaxComponents][3]float64
	out        []byte
}

type rowBuf struct {
	r, g, b []float32
}

// NewEncoder returns a new reusable Encoder.
func NewEncoder() *Encoder { return &Encoder{} }

// Encode returns the BlurHash string for img using xComponents and yComponents
// (each in [1, 9]). Alpha is ignored; colours are read as straight sRGB.
func (e *Encoder) Encode(img image.Image, xComponents, yComponents int) (string, error) {
	if xComponents < MinComponents || xComponents > MaxComponents ||
		yComponents < MinComponents || yComponents > MaxComponents {
		return "", fmt.Errorf("%w: got x=%d y=%d", ErrInvalidComponents, xComponents, yComponents)
	}
	src, err := newPixelSource(img)
	if err != nil {
		return "", err
	}
	w, h := src.width, src.height
	nx, ny := xComponents, yComponents

	workers := workerCount(e.Workers, w, h)
	e.prepare(w, h, nx, ny, workers)
	e.buildCosTables(w, h, nx, ny)

	if cap(e.partial) < workers*partialStride {
		e.partial = make([]float64, workers*partialStride)
	}
	e.partial = e.partial[:workers*partialStride]
	clear(e.partial)

	if workers == 1 {
		job := encodeJob{
			src: src, cosX: e.cosX, cosY: e.cosY,
			nx: nx, ny: ny, w: w, h: h, y1: h,
			row: e.rowBufs[0], out: e.partial[:partialStride],
		}
		job.run()
	} else {
		var wg sync.WaitGroup
		rowsPer := (h + workers - 1) / workers
		for k := 0; k < workers; k++ {
			y0 := k * rowsPer
			y1 := y0 + rowsPer
			if y1 > h {
				y1 = h
			}
			if y0 >= y1 {
				break
			}
			wg.Add(1)
			go func(k, y0, y1 int) {
				defer wg.Done()
				job := encodeJob{
					src: src, cosX: e.cosX, cosY: e.cosY,
					nx: nx, ny: ny, w: w, h: h,
					y0: y0, y1: y1,
					row: e.rowBufs[k], out: e.partial[k*partialStride : (k+1)*partialStride],
				}
				job.run()
			}(k, y0, y1)
		}
		wg.Wait()
	}

	// Sum the per-worker accumulators and normalise.
	scale := 1.0 / (float64(w) * float64(h))
	for j := 0; j < ny; j++ {
		for i := 0; i < nx; i++ {
			norm := 2.0
			if i == 0 && j == 0 {
				norm = 1.0
			}
			base := (j*nx + i) * 3
			var r, g, b float64
			for k := 0; k < workers; k++ {
				off := k*partialStride + base
				r += e.partial[off]
				g += e.partial[off+1]
				b += e.partial[off+2]
			}
			f := norm * scale
			e.factors[j*nx+i] = [3]float64{r * f, g * f, b * f}
		}
	}

	return e.quantise(nx, ny), nil
}

// quantise turns the DCT factors into the base83 blurhash string.
func (e *Encoder) quantise(nx, ny int) string {
	n := nx * ny
	out := e.out[:0]

	// Size flag: (nx-1) + (ny-1)*9.
	out = appendBase83(out, (nx-1)+(ny-1)*9, 1)

	// Quantised maximum AC value.
	qMax := 0
	maxVal := 1.0
	if n > 1 {
		actualMax := 0.0
		for k := 1; k < n; k++ {
			for c := 0; c < 3; c++ {
				if a := math.Abs(e.factors[k][c]); a > actualMax {
					actualMax = a
				}
			}
		}
		q := math.Floor(actualMax*166 - 0.5)
		if q < 0 {
			q = 0
		} else if q > 82 {
			q = 82
		}
		qMax = int(q)
		maxVal = (float64(qMax) + 1) / 166
	}
	out = appendBase83(out, qMax, 1)

	// DC component.
	dc := e.factors[0]
	dcVal := int(linearToSRGBByte(dc[0]))<<16 | int(linearToSRGBByte(dc[1]))<<8 | int(linearToSRGBByte(dc[2]))
	out = appendBase83(out, dcVal, 4)

	// AC components.
	for k := 1; k < n; k++ {
		f := e.factors[k]
		out = appendBase83(out, encodeAC(f[0], f[1], f[2], maxVal), 2)
	}
	e.out = out
	return string(out)
}

func (e *Encoder) prepare(w, h, nx, ny, workers int) {
	e.cosX = growF32(e.cosX, nx*w)
	e.cosY = growF32(e.cosY, ny*h)
	if cap(e.rowBufs) < workers {
		e.rowBufs = make([]rowBuf, workers)
	}
	e.rowBufs = e.rowBufs[:workers]
	for k := 0; k < workers; k++ {
		rb := &e.rowBufs[k]
		rb.r = growF32(rb.r, w)
		rb.g = growF32(rb.g, w)
		rb.b = growF32(rb.b, w)
	}
	if cap(e.out) < 4+2*MaxComponents*MaxComponents {
		e.out = make([]byte, 0, 4+2*MaxComponents*MaxComponents)
	}
}

func (e *Encoder) buildCosTables(w, h, nx, ny int) {
	for i := 0; i < nx; i++ {
		off := i * w
		cx := e.cosX[off : off+w : off+w]
		if i == 0 {
			for x := range cx {
				cx[x] = 1
			}
			continue
		}
		step := math.Pi * float64(i) / float64(w)
		for x := range cx {
			cx[x] = float32(math.Cos(step * float64(x)))
		}
	}
	for j := 0; j < ny; j++ {
		off := j * h
		cy := e.cosY[off : off+h : off+h]
		if j == 0 {
			for y := range cy {
				cy[y] = 1
			}
			continue
		}
		step := math.Pi * float64(j) / float64(h)
		for y := range cy {
			cy[y] = float32(math.Cos(step * float64(y)))
		}
	}
}

func growF32(s []float32, n int) []float32 {
	if cap(s) >= n {
		return s[:n]
	}
	return make([]float32, n)
}

// encodeJob computes a partial 2D DCT over rows [y0, y1).
type encodeJob struct {
	src        *pixelSource
	cosX, cosY []float32
	nx, ny     int
	w, h       int
	y0, y1     int
	row        rowBuf
	out        []float64 // len == partialStride, pre-zeroed
}

func (j *encodeJob) run() {
	nx, ny, w := j.nx, j.ny, j.w
	cosX, cosY := j.cosX, j.cosY
	lr, lg, lb := j.row.r, j.row.g, j.row.b
	out := j.out
	// Bounds-check elimination hints for the inner loops.
	_ = lr[w-1]
	_ = lg[w-1]
	_ = lb[w-1]
	_ = cosX[nx*w-1]

	// Separable DCT: transform each row along X into rowR/G/B, then fold the
	// row results into the 2D accumulators weighted by the Y basis.
	//
	// The x loop is unrolled 4x with independent accumulators per channel so
	// that each FMA chain is four instructions apart, hiding FMA latency.
	for y := j.y0; y < j.y1; y++ {
		j.src.linearRow(y, lr, lg, lb)

		var rowRA, rowGA, rowBA [MaxComponents]float32
		rowR, rowG, rowB := rowRA[:nx], rowGA[:nx], rowBA[:nx]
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

		for jj := 0; jj < ny; jj++ {
			cy := float64(cosY[jj*j.h+y])
			off := jj * nx * 3
			acc := out[off : off+nx*3 : off+nx*3]
			for i, k := 0, 0; i < nx; i, k = i+1, k+3 {
				acc[k] += float64(rowR[i]) * cy
				acc[k+1] += float64(rowG[i]) * cy
				acc[k+2] += float64(rowB[i]) * cy
			}
		}
	}
}

func encodeAC(r, g, b, maxVal float64) int {
	return quantAC(r, maxVal)*361 + quantAC(g, maxVal)*19 + quantAC(b, maxVal)
}

func quantAC(v, maxVal float64) int {
	q := math.Floor(signSqrt(v/maxVal)*9 + 9.5)
	if q < 0 {
		return 0
	}
	if q > 18 {
		return 18
	}
	return int(q)
}

// signSqrt returns sign(v) * sqrt(|v|).
func signSqrt(v float64) float64 {
	return math.Copysign(math.Sqrt(math.Abs(v)), v)
}

var encoderPool = sync.Pool{New: func() any { return new(Encoder) }}

// Encode returns the BlurHash string for img using xComponents and yComponents
// (each in [1, 9]). It uses a pooled Encoder internally and is safe for
// concurrent use.
func Encode(img image.Image, xComponents, yComponents int) (string, error) {
	e := encoderPool.Get().(*Encoder)
	s, err := e.Encode(img, xComponents, yComponents)
	encoderPool.Put(e)
	return s, err
}
