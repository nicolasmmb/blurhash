package blurhash

import (
	"fmt"
	"image"
	"image/draw"
	"math"
	"sync"
)

// Decoder converts BlurHash strings to images, reusing its buffers between
// calls. The zero value is ready to use. A Decoder must not be used from
// multiple goroutines at the same time and must not be copied after first use.
type Decoder struct {
	// Workers is the number of goroutines used per decode.
	// Values below 1 mean runtime.GOMAXPROCS(0). Small images always run
	// sequentially.
	Workers int

	cosX, cosY []float32
	rowBufs    []rowBuf
	colors     [MaxComponents * MaxComponents][3]float32
}

// NewDecoder returns a new reusable Decoder.
func NewDecoder() *Decoder { return &Decoder{} }

// parse validates hash and fills d.colors. It returns the component counts.
func (d *Decoder) parse(hash string, punch float64) (nx, ny int, err error) {
	if punch < 0 || math.IsNaN(punch) || math.IsInf(punch, 0) {
		return 0, 0, ErrInvalidPunch
	}
	nx, ny, err = Components(hash)
	if err != nil {
		return 0, 0, err
	}
	q, ok := decodeBase83(hash, 1, 1)
	if !ok {
		return 0, 0, fmt.Errorf("%w: invalid maximum value character", ErrInvalidHash)
	}
	maxVal := float64(q+1) / 166 * punch

	dc, ok := decodeBase83(hash, 2, 4)
	if !ok {
		return 0, 0, fmt.Errorf("%w: invalid DC character", ErrInvalidHash)
	}
	d.colors[0] = [3]float32{
		// The 4-character base83 field can hold values above 2^24, so mask
		// every byte instead of trusting the top one to be empty.
		srgbToLinearLUT[(dc>>16)&0xff],
		srgbToLinearLUT[(dc>>8)&0xff],
		srgbToLinearLUT[dc&0xff],
	}

	for k := 1; k < nx*ny; k++ {
		v, ok := decodeBase83(hash, 4+k*2, 2)
		if !ok {
			return 0, 0, fmt.Errorf("%w: invalid AC character", ErrInvalidHash)
		}
		d.colors[k] = decodeAC(v, maxVal)
	}
	return nx, ny, nil
}

func decodeAC(value int, maxVal float64) [3]float32 {
	qr := value / 361
	qg := (value / 19) % 19
	qb := value % 19
	rn := float64(qr-9) / 9
	gn := float64(qg-9) / 9
	bn := float64(qb-9) / 9
	return [3]float32{
		float32(rn * math.Abs(rn) * maxVal),
		float32(gn * math.Abs(gn) * maxVal),
		float32(bn * math.Abs(bn) * maxVal),
	}
}

// rgbaTarget describes where decoded 4-bytes-per-pixel opaque output is written.
type rgbaTarget struct {
	pix    []byte
	stride int
	base   int // offset of the first pixel written
	width  int
	height int
}

// DecodePunch decodes hash into a new *image.RGBA of the given size, scaling
// the AC components by punch (1 is the standard, 0 flattens to the average
// colour, larger values increase contrast).
func (d *Decoder) DecodePunch(hash string, width, height int, punch float64) (*image.RGBA, error) {
	if width <= 0 || height <= 0 {
		return nil, fmt.Errorf("%w: got width=%d height=%d", ErrInvalidDimensions, width, height)
	}
	nx, ny, err := d.parse(hash, punch)
	if err != nil {
		return nil, err
	}
	img := image.NewRGBA(image.Rect(0, 0, width, height))
	d.render(&rgbaTarget{pix: img.Pix, stride: img.Stride, width: width, height: height}, nx, ny)
	return img, nil
}

// Decode decodes hash into a new *image.RGBA of the given size.
func (d *Decoder) Decode(hash string, width, height int) (*image.RGBA, error) {
	return d.DecodePunch(hash, width, height, 1)
}

// DecodeInto draws the decoded placeholder into dst, scaling the AC
// components by punch (1 is the standard value). *image.RGBA and *image.NRGBA
// destinations are filled directly; other draw.Image implementations go
// through a temporary RGBA image.
func (d *Decoder) DecodeInto(dst draw.Image, hash string, punch float64) error {
	if dst == nil {
		return fmt.Errorf("%w: nil destination", ErrInvalidDimensions)
	}
	bounds := dst.Bounds()
	w, h := bounds.Dx(), bounds.Dy()
	if w <= 0 || h <= 0 {
		return fmt.Errorf("%w: destination bounds %v", ErrInvalidDimensions, bounds)
	}
	nx, ny, err := d.parse(hash, punch)
	if err != nil {
		return err
	}
	switch img := dst.(type) {
	case *image.RGBA:
		d.render(&rgbaTarget{
			pix: img.Pix, stride: img.Stride,
			base:  img.PixOffset(bounds.Min.X, bounds.Min.Y),
			width: w, height: h,
		}, nx, ny)
	case *image.NRGBA:
		d.render(&rgbaTarget{
			pix: img.Pix, stride: img.Stride,
			base:  img.PixOffset(bounds.Min.X, bounds.Min.Y),
			width: w, height: h,
		}, nx, ny)
	default:
		tmp := image.NewRGBA(image.Rect(0, 0, w, h))
		d.render(&rgbaTarget{pix: tmp.Pix, stride: tmp.Stride, width: w, height: h}, nx, ny)
		draw.Draw(dst, bounds, tmp, image.Point{}, draw.Src)
	}
	return nil
}

// render builds the cosine tables and fills target row by row.
func (d *Decoder) render(target *rgbaTarget, nx, ny int) {
	w, h := target.width, target.height
	n := nx * ny
	d.cosX = growF32(d.cosX, w*nx)
	d.cosY = growF32(d.cosY, h*ny)

	// cosX is stored i-major (cosX[i*w+x]) so the vector kernel reads
	// consecutive pixels contiguously for each component.
	for i := 0; i < nx; i++ {
		cx := d.cosX[i*w : i*w+w : i*w+w]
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
	// cosY is stored y-major as well.
	for j := 0; j < ny; j++ {
		if j == 0 {
			for y := 0; y < h; y++ {
				d.cosY[y*ny] = 1
			}
			continue
		}
		step := math.Pi * float64(j) / float64(h)
		for y := 0; y < h; y++ {
			d.cosY[y*ny+j] = float32(math.Cos(step * float64(y)))
		}
	}

	lut := srgbLUT()
	workers := workerCount(d.Workers, w, h)
	if cap(d.rowBufs) < workers {
		d.rowBufs = make([]rowBuf, workers)
	}
	d.rowBufs = d.rowBufs[:workers]
	for k := 0; k < workers; k++ {
		rb := &d.rowBufs[k]
		rb.r = growF32(rb.r, w)
		rb.g = growF32(rb.g, w)
		rb.b = growF32(rb.b, w)
	}
	if workers == 1 {
		job := decodeJob{
			dst: target, cosX: d.cosX, cosY: d.cosY, colors: d.colors[:n],
			nx: nx, ny: ny, w: w, h: h, y0: 0, y1: h, lut: lut, row: d.rowBufs[0],
		}
		job.run()
		return
	}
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
			job := decodeJob{
				dst: target, cosX: d.cosX, cosY: d.cosY, colors: d.colors[:n],
				nx: nx, ny: ny, w: w, h: h, y0: y0, y1: y1, lut: lut, row: d.rowBufs[k],
			}
			job.run()
		}(k, y0, y1)
	}
	wg.Wait()
}

type decodeJob struct {
	dst        *rgbaTarget
	cosX, cosY []float32
	colors     [][3]float32
	nx, ny     int
	w, h       int
	y0, y1     int
	lut        *[srgbLUTSize]uint8
	row        rowBuf
}

func (j *decodeJob) run() {
	nx, ny, w := j.nx, j.ny, j.w
	cosX, cosY, colors := j.cosX, j.cosY, j.colors
	pix, stride, base := j.dst.pix, j.dst.stride, j.dst.base
	lut := j.lut
	// Bounds-check elimination hints for the inner loops.
	_ = cosX[w*nx-1]
	_ = cosY[j.y1*ny-1]
	_ = pix[base+(j.y1-1)*stride+w*4-1]

	for y := j.y0; y < j.y1; y++ {
		// Fold the Y basis into the component colours: O(nx*ny) per row.
		cy := cosY[y*ny : y*ny+ny : y*ny+ny]
		var rrA, rgA, rbA [MaxComponents]float32
		rr, rg, rb := rrA[:nx], rgA[:nx], rbA[:nx]
		_ = rr[nx-1]
		_ = rg[nx-1]
		_ = rb[nx-1]
		for jj, cyv := range cy {
			cs := colors[jj*nx : jj*nx+nx : jj*nx+nx]
			for i, c := range cs {
				rr[i] += c[0] * cyv
				rg[i] += c[1] * cyv
				rb[i] += c[2] * cyv
			}
		}

		// Accumulate the X basis into row buffers (simd/archsimd on amd64 with
		// GOEXPERIMENT=simd, scalar elsewhere), then convert to 8-bit sRGB.
		dr, dg, db := j.row.r[:w], j.row.g[:w], j.row.b[:w]
		clear(dr)
		clear(dg)
		clear(db)
		decodeRow(cosX, rr, rg, rb, dr, dg, db, nx, w)

		off := base + y*stride
		for x, r := range dr {
			p := pix[off+x*4 : off+x*4+4 : off+x*4+4]
			p[0] = srgbByte(lut, r)
			p[1] = srgbByte(lut, dg[x])
			p[2] = srgbByte(lut, db[x])
			p[3] = 255
		}
	}
}

var decoderPool = sync.Pool{New: func() any { return new(Decoder) }}

// Decode decodes hash into a new *image.RGBA of the given size. It uses a
// pooled Decoder internally and is safe for concurrent use.
func Decode(hash string, width, height int) (*image.RGBA, error) {
	return DecodePunch(hash, width, height, 1)
}

// DecodePunch is like Decode but scales the AC components by punch
// (1 is the standard value).
func DecodePunch(hash string, width, height int, punch float64) (*image.RGBA, error) {
	d := decoderPool.Get().(*Decoder)
	img, err := d.DecodePunch(hash, width, height, punch)
	decoderPool.Put(d)
	return img, err
}

// DecodeInto draws the decoded placeholder into dst. It uses a pooled Decoder
// internally and is safe for concurrent use.
func DecodeInto(dst draw.Image, hash string, punch float64) error {
	d := decoderPool.Get().(*Decoder)
	err := d.DecodeInto(dst, hash, punch)
	decoderPool.Put(d)
	return err
}
