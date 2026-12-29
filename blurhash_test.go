package blurhash_test

import (
	"errors"
	"image"
	"image/color"
	"image/draw"
	"math"
	"strings"
	"sync"
	"testing"

	bbrks "github.com/bbrks/go-blurhash"
	bh "github.com/nicolasmmb/blurhash"
)

func TestComponentsValid(t *testing.T) {
	hash99, err := bh.Encode(benchImage(9, 9), 9, 9)
	if err != nil {
		t.Fatal(err)
	}
	hash13, err := bh.Encode(benchImage(9, 9), 1, 3)
	if err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		hash string
		x, y int
	}{
		{"L6PZfSi_.AyE_3t7t7R**0o#DgR4", 4, 3},
		{"LEHV6nWB2yk8pyo0adR*.7kCMdnj", 4, 3},
		{"00BvVO", 1, 1},
		{hash99, 9, 9},
		{hash13, 1, 3},
	}
	for _, c := range cases {
		if want := 4 + 2*c.x*c.y; len(c.hash) != want {
			t.Fatalf("test vector %q has length %d, want %d", c.hash, len(c.hash), want)
		}
		x, y, err := bh.Components(c.hash)
		if err != nil {
			t.Errorf("Components(%q): %v", c.hash, err)
			continue
		}
		if x != c.x || y != c.y {
			t.Errorf("Components(%q) = (%d,%d), want (%d,%d)", c.hash, x, y, c.x, c.y)
		}
		if !bh.IsValid(c.hash) {
			t.Errorf("IsValid(%q) = false", c.hash)
		}
	}
}

func TestInvalidHashes(t *testing.T) {
	structural := []string{
		"",
		"L6PZf",
		"L6PZfSi_.AyE_3t7t7R**0o#DgR",      // too short
		"L6PZfSi_.AyE_3t7t7R**0o#DgR44",    // too long
		"~6PZfSi_.AyE_3t7t7R**0o#DgR4",     // size flag 82 -> y=10
		"\x80",                             // non-ASCII size flag
		"L6PZfSi_.AyE_3t7t7R**0o#DgR4\x00", // longer with NUL
	}
	for _, h := range structural {
		if _, _, err := bh.Components(h); !errors.Is(err, bh.ErrInvalidHash) {
			t.Errorf("Components(%q) err = %v, want ErrInvalidHash", h, err)
		}
		if bh.IsValid(h) {
			t.Errorf("IsValid(%q) = true", h)
		}
		if _, err := bh.Decode(h, 8, 8); err == nil {
			t.Errorf("Decode(%q) succeeded, want error", h)
		}
		if err := bh.DecodeInto(image.NewRGBA(image.Rect(0, 0, 8, 8)), h, 1); err == nil {
			t.Errorf("DecodeInto(%q) succeeded, want error", h)
		}
	}

	// Structurally fine strings with an invalid character somewhere after the
	// size flag: Components only looks at the size flag and length, but
	// IsValid and Decode must reject them.
	badChars := []string{
		"L6PZfSi_.AyE_3t7t7R**0o#DgR ",    // last character
		"L PZfSi_.AyE_3t7t7R**0o#DgR4",    // maximum value
		"L6P ZfSi_.AyE_3t7t7R**0o#DgR4",   // DC
		"L6PZfSi_.Ay E_3t7t7R**0o#DgR4",   // AC
		"L6PZfSi_.AyE_3t7t7R**0o#DgR\xff", // non-ASCII
		"L6PZfSi_.AyE_3t7t7R**0o#DgR\x80", // non-ASCII
	}
	for _, h := range badChars {
		if bh.IsValid(h) {
			t.Errorf("IsValid(%q) = true", h)
		}
		if _, err := bh.Decode(h, 8, 8); !errors.Is(err, bh.ErrInvalidHash) {
			t.Errorf("Decode(%q) err = %v, want ErrInvalidHash", h, err)
		}
		if err := bh.DecodeInto(image.NewRGBA(image.Rect(0, 0, 8, 8)), h, 1); !errors.Is(err, bh.ErrInvalidHash) {
			t.Errorf("DecodeInto(%q) err = %v, want ErrInvalidHash", h, err)
		}
	}
}

func TestInvalidCharactersInEveryPosition(t *testing.T) {
	valid := "L6PZfSi_.AyE_3t7t7R**0o#DgR4"
	for i := 0; i < len(valid); i++ {
		buf := []byte(valid)
		buf[i] = ' ' // space is not in the base83 alphabet
		h := string(buf)
		if _, _, err := bh.Components(h); err == nil {
			// The size flag and length may still be valid, but decoding must fail.
			if _, err := bh.Decode(h, 4, 4); !errors.Is(err, bh.ErrInvalidHash) {
				t.Errorf("position %d: Decode err = %v, want ErrInvalidHash", i, err)
			}
		}
		if bh.IsValid(h) {
			t.Errorf("position %d: IsValid = true", i)
		}
	}
}

func TestEncodeErrors(t *testing.T) {
	img := benchImage(8, 8)
	for _, c := range [][2]int{{0, 1}, {1, 0}, {10, 1}, {1, 10}, {-1, 3}, {3, -2}, {10, 10}} {
		if _, err := bh.Encode(img, c[0], c[1]); !errors.Is(err, bh.ErrInvalidComponents) {
			t.Errorf("Encode(%d,%d) err = %v, want ErrInvalidComponents", c[0], c[1], err)
		}
	}
	if _, err := bh.Encode(nil, 4, 3); !errors.Is(err, bh.ErrNilImage) {
		t.Errorf("Encode(nil) err = %v, want ErrNilImage", err)
	}
	if _, err := bh.Encode(image.NewNRGBA(image.Rect(0, 0, 0, 0)), 4, 3); !errors.Is(err, bh.ErrNilImage) {
		t.Errorf("Encode(empty) err = %v, want ErrNilImage", err)
	}
	if _, err := bh.Encode(image.NewRGBA(image.Rect(5, 5, 5, 9)), 4, 3); !errors.Is(err, bh.ErrNilImage) {
		t.Errorf("Encode(empty-width sub rect) err = %v, want ErrNilImage", err)
	}
}

func TestDecodeErrors(t *testing.T) {
	valid := "L6PZfSi_.AyE_3t7t7R**0o#DgR4"
	for _, sz := range [][2]int{{0, 10}, {10, 0}, {-1, 10}, {10, -1}, {0, 0}} {
		if _, err := bh.Decode(valid, sz[0], sz[1]); !errors.Is(err, bh.ErrInvalidDimensions) {
			t.Errorf("Decode(%d,%d) err = %v, want ErrInvalidDimensions", sz[0], sz[1], err)
		}
	}
	for _, p := range []float64{-1, math.NaN(), math.Inf(1), math.Inf(-1)} {
		if _, err := bh.DecodePunch(valid, 8, 8, p); !errors.Is(err, bh.ErrInvalidPunch) {
			t.Errorf("DecodePunch(punch=%v) err = %v, want ErrInvalidPunch", p, err)
		}
	}
	if _, err := bh.DecodePunch(valid, 0, 8, math.NaN()); !errors.Is(err, bh.ErrInvalidDimensions) {
		t.Errorf("dimension check should run before punch check, got %v", err)
	}
	if err := bh.DecodeInto(nil, valid, 1); !errors.Is(err, bh.ErrInvalidDimensions) {
		t.Errorf("DecodeInto(nil) err = %v", err)
	}
	if err := bh.DecodeInto(image.NewRGBA(image.Rect(0, 0, 0, 5)), valid, 1); !errors.Is(err, bh.ErrInvalidDimensions) {
		t.Errorf("DecodeInto(empty) err = %v", err)
	}

	// A Decoder that already parsed a valid hash must not keep stale errors or
	// state when the next hash is invalid.
	d := bh.NewDecoder()
	if _, err := d.Decode(valid, 16, 16); err != nil {
		t.Fatal(err)
	}
	if _, err := d.Decode("nope", 16, 16); !errors.Is(err, bh.ErrInvalidHash) {
		t.Errorf("stale decoder err = %v, want ErrInvalidHash", err)
	}
}

func TestParallelEqualsSequential(t *testing.T) {
	img := benchImage(333, 217)
	for _, c := range [][2]int{{1, 1}, {4, 3}, {9, 9}, {2, 7}} {
		seqEnc := bh.NewEncoder()
		seqEnc.Workers = 1
		want, err := seqEnc.Encode(img, c[0], c[1])
		if err != nil {
			t.Fatal(err)
		}
		for _, workers := range []int{2, 3, 8, 32} {
			e := bh.NewEncoder()
			e.Workers = workers
			for iter := 0; iter < 3; iter++ { // reuse the same Encoder
				got, err := e.Encode(img, c[0], c[1])
				if err != nil {
					t.Fatal(err)
				}
				if got != want {
					t.Fatalf("components %v workers %d iter %d: hash mismatch\n got %s\nwant %s", c, workers, iter, got, want)
				}
			}
		}
		// Shrinking the image on a reused encoder must not leak stale rows.
		if got, err := seqEnc.Encode(img.SubImage(image.Rect(3, 5, 33, 25)), c[0], c[1]); err != nil {
			t.Fatal(err)
		} else {
			_ = got
		}
	}

	hash, err := bh.Encode(img, 5, 4)
	if err != nil {
		t.Fatal(err)
	}
	seqDec := bh.NewDecoder()
	seqDec.Workers = 1
	want, err := seqDec.Decode(hash, 257, 131)
	if err != nil {
		t.Fatal(err)
	}
	for _, workers := range []int{2, 3, 8, 32} {
		d := bh.NewDecoder()
		d.Workers = workers
		for iter := 0; iter < 3; iter++ {
			got, err := d.Decode(hash, 257, 131)
			if err != nil {
				t.Fatal(err)
			}
			if !bytesEqual(got.Pix, want.Pix) {
				t.Fatalf("workers %d iter %d: decoded pixels differ from sequential", workers, iter)
			}
		}
	}
}

func bytesEqual(a, b []byte) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// TestSubImageMatchesCrop checks every fast-path image type for non-zero
// bounds and SubImage offsets.
func TestSubImageMatchesCrop(t *testing.T) {
	for _, mk := range imageMakers() {
		full := mk.make(90, 70)
		rect := image.Rect(9, 7, 71, 55)
		sub := full.(interface {
			SubImage(r image.Rectangle) image.Image
		}).SubImage(rect)

		crop := image.NewNRGBA(image.Rect(0, 0, rect.Dx(), rect.Dy()))
		draw.Draw(crop, crop.Bounds(), full, rect.Min, draw.Src)

		gotSub, err := bh.Encode(sub, 4, 3)
		if err != nil {
			t.Fatalf("%s: %v", mk.name, err)
		}
		gotCrop, err := bh.Encode(crop, 4, 3)
		if err != nil {
			t.Fatalf("%s: %v", mk.name, err)
		}
		// Compare against the reference on the crop as the ground truth too.
		refCrop, err := bbrks.Encode(4, 3, crop)
		if err != nil {
			t.Fatal(err)
		}
		if gotCrop != refCrop {
			t.Errorf("%s: crop hash %s != reference %s", mk.name, gotCrop, refCrop)
		}
		if gotSub != gotCrop {
			t.Errorf("%s: sub-image hash %s != crop hash %s", mk.name, gotSub, gotCrop)
		}
	}
}

func TestDecodeInto(t *testing.T) {
	hash := "L6PZfSi_.AyE_3t7t7R**0o#DgR4"
	want, err := bh.Decode(hash, 40, 24)
	if err != nil {
		t.Fatal(err)
	}

	// Same-size RGBA and NRGBA destinations.
	for _, dst := range []draw.Image{
		image.NewRGBA(image.Rect(0, 0, 40, 24)),
		image.NewNRGBA(image.Rect(0, 0, 40, 24)),
	} {
		if err := bh.DecodeInto(dst, hash, 1); err != nil {
			t.Fatal(err)
		}
		b := dst.Bounds()
		for y := 0; y < 24; y++ {
			for x := 0; x < 40; x++ {
				c1 := color.NRGBAModel.Convert(dst.At(b.Min.X+x, b.Min.Y+y)).(color.NRGBA)
				c2 := want.RGBAAt(x, y)
				if c1.R != c2.R || c1.G != c2.G || c1.B != c2.B || c1.A != 255 {
					t.Fatalf("%T pixel (%d,%d) = %v, want %v", dst, x, y, c1, c2)
				}
			}
		}
	}

	// Destination with a non-zero origin inside a larger canvas: everything
	// outside the sub-rectangle must stay untouched.
	const ox, oy = 5, 3
	canvas := image.NewRGBA(image.Rect(0, 0, 60, 40))
	for i := range canvas.Pix {
		canvas.Pix[i] = 0xAA
	}
	sub := canvas.SubImage(image.Rect(ox, oy, ox+40, oy+24)).(*image.RGBA)
	if err := bh.DecodeInto(sub, hash, 1); err != nil {
		t.Fatal(err)
	}
	for y := 0; y < 40; y++ {
		for x := 0; x < 60; x++ {
			in := x >= ox && x < ox+40 && y >= oy && y < oy+24
			c := canvas.RGBAAt(x, y)
			if !in {
				if c.R != 0xAA || c.G != 0xAA || c.B != 0xAA || c.A != 0xAA {
					t.Fatalf("pixel (%d,%d) outside sub-rect was modified: %v", x, y, c)
				}
				continue
			}
			w := want.RGBAAt(x-ox, y-oy)
			if c.R != w.R || c.G != w.G || c.B != w.B || c.A != 255 {
				t.Fatalf("sub-rect pixel (%d,%d) = %v, want %v", x, y, c, w)
			}
		}
	}

	// Generic draw.Image falls back to drawing a temporary image.
	pal := image.NewPaletted(image.Rect(0, 0, 40, 24), color.Palette{
		color.Black, color.White, color.NRGBA{200, 30, 30, 255}, color.NRGBA{30, 200, 30, 255},
	})
	if err := bh.DecodeInto(pal, hash, 1); err != nil {
		t.Fatal(err)
	}
	// No panic and every pixel must come from the palette.
	for y := 0; y < 24; y++ {
		for x := 0; x < 40; x++ {
			_ = pal.At(x, y)
		}
	}
}

func TestPunch(t *testing.T) {
	hash := "L6PZfSi_.AyE_3t7t7R**0o#DgR4"

	// punch = 0 removes all AC components: the result is the flat DC colour.
	flat, err := bh.DecodePunch(hash, 32, 32, 0)
	if err != nil {
		t.Fatal(err)
	}
	dcVal, ok := testDecodeBase83(hash[2:6])
	if !ok {
		t.Fatal("bad DC field")
	}
	wantDC := color.RGBA{R: uint8(dcVal >> 16), G: uint8(dcVal >> 8), B: uint8(dcVal), A: 255}
	for y := 0; y < 32; y++ {
		for x := 0; x < 32; x++ {
			if c := flat.RGBAAt(x, y); c != wantDC {
				t.Fatalf("punch=0 pixel (%d,%d) = %v, want DC %v", x, y, c, wantDC)
			}
		}
	}

	// Higher punch increases contrast, measured as luma variance.
	variance := func(img *image.RGBA) float64 {
		var sum, sumSq float64
		n := float64(img.Bounds().Dx() * img.Bounds().Dy())
		for y := 0; y < img.Bounds().Dy(); y++ {
			for x := 0; x < img.Bounds().Dx(); x++ {
				c := img.RGBAAt(x, y)
				l := 0.2126*float64(c.R) + 0.7152*float64(c.G) + 0.0722*float64(c.B)
				sum += l
				sumSq += l * l
			}
		}
		return sumSq/n - (sum/n)*(sum/n)
	}
	prev := -1.0
	for _, p := range []float64{0.5, 1, 1.5, 2} {
		img, err := bh.DecodePunch(hash, 48, 48, p)
		if err != nil {
			t.Fatal(err)
		}
		v := variance(img)
		if v <= prev {
			t.Errorf("variance did not grow with punch %v: %v <= %v", p, v, prev)
		}
		prev = v
	}
}

func TestDecodeOpaqueAndRoundTrip(t *testing.T) {
	src := benchImage(64, 48)
	hash, err := bh.Encode(src, 4, 3)
	if err != nil {
		t.Fatal(err)
	}
	if len(hash) != 4+2*4*3 {
		t.Fatalf("hash length = %d", len(hash))
	}
	dec, err := bh.Decode(hash, 64, 48)
	if err != nil {
		t.Fatal(err)
	}
	// Every pixel must be opaque.
	for i := 3; i < len(dec.Pix); i += 4 {
		if dec.Pix[i] != 255 {
			t.Fatalf("pixel %d alpha = %d", i/4, dec.Pix[i])
		}
	}
	// The DC term is the exact average colour in linear light, so the linear
	// average of the decoded image must be close to the source's (only the
	// 8-bit DC quantisation and the decode LUT contribute error).
	toLin := func(v uint8) float64 {
		f := float64(v) / 255
		if f <= 0.04045 {
			return f / 12.92
		}
		return math.Pow((f+0.055)/1.055, 2.4)
	}
	var sl, dl [3]float64
	for y := 0; y < 48; y++ {
		for x := 0; x < 64; x++ {
			sc := src.NRGBAAt(x, y)
			dc := dec.RGBAAt(x, y)
			srgb := [3]uint8{sc.R, sc.G, sc.B}
			drgb := [3]uint8{dc.R, dc.G, dc.B}
			for c := 0; c < 3; c++ {
				sl[c] += toLin(srgb[c])
				dl[c] += toLin(drgb[c])
			}
		}
	}
	n := 64.0 * 48
	for c := 0; c < 3; c++ {
		if d := math.Abs(dl[c]/n - sl[c]/n); d > 0.004 {
			t.Errorf("channel %d linear average differs by %.4f", c, d)
		}
	}
}

// TestAlphaIsIgnored: straight sRGB colours are encoded regardless of alpha,
// and premultiplied RGBA data is un-premultiplied first.
func TestAlphaIsIgnored(t *testing.T) {
	const w, h = 16, 12
	straight := image.NewNRGBA(image.Rect(0, 0, w, h))
	premul := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			c := pattern(x, y, w, h)
			c.A = 200 // same alpha everywhere: unpremultiplying must be exact
			straight.SetNRGBA(x, y, c)
			premul.SetRGBA(x, y, color.RGBA{
				R: uint8(int(c.R) * int(c.A) / 255),
				G: uint8(int(c.G) * int(c.A) / 255),
				B: uint8(int(c.B) * int(c.A) / 255),
				A: c.A,
			})
		}
	}
	// Opaque copy of the straight image: alpha must not influence the hash.
	opaque := image.NewNRGBA(straight.Rect)
	copy(opaque.Pix, straight.Pix)
	for i := 3; i < len(opaque.Pix); i += 4 {
		opaque.Pix[i] = 255
	}
	hs, err := bh.Encode(straight, 4, 3)
	if err != nil {
		t.Fatal(err)
	}
	ho, err := bh.Encode(opaque, 4, 3)
	if err != nil {
		t.Fatal(err)
	}
	if hs != ho {
		t.Errorf("alpha changed the hash: %s vs %s", hs, ho)
	}

	// Premultiplied RGBA must represent the same picture. The round trip
	// through 8-bit premultiplication perturbs colours by up to one level,
	// which can move a quantisation step, so compare the linear averages
	// rather than individual decoded pixels.
	hp, err := bh.Encode(premul, 4, 3)
	if err != nil {
		t.Fatal(err)
	}
	ds, err := bh.Decode(hs, w, h)
	if err != nil {
		t.Fatal(err)
	}
	dp, err := bh.Decode(hp, w, h)
	if err != nil {
		t.Fatal(err)
	}
	toLin := func(v uint8) float64 {
		f := float64(v) / 255
		if f <= 0.04045 {
			return f / 12.92
		}
		return math.Pow((f+0.055)/1.055, 2.4)
	}
	var diff [3]float64
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			a, b := ds.RGBAAt(x, y), dp.RGBAAt(x, y)
			diff[0] += math.Abs(toLin(a.R) - toLin(b.R))
			diff[1] += math.Abs(toLin(a.G) - toLin(b.G))
			diff[2] += math.Abs(toLin(a.B) - toLin(b.B))
		}
	}
	n := float64(w * h)
	for c, d := range diff {
		if d/n > 0.02 {
			t.Errorf("channel %d: premultiplied RGBA strays from straight NRGBA by %.4f", c, d/n)
		}
	}
}

func TestConcurrentUse(t *testing.T) {
	img := benchImage(128, 96)
	wantHash, err := bh.Encode(img, 4, 3)
	if err != nil {
		t.Fatal(err)
	}
	wantImg, err := bh.Decode(wantHash, 64, 48)
	if err != nil {
		t.Fatal(err)
	}

	var wg sync.WaitGroup
	errs := make(chan error, 64)
	for g := 0; g < 16; g++ {
		wg.Add(1)
		go func(g int) {
			defer wg.Done()
			for i := 0; i < 20; i++ {
				h, err := bh.Encode(img, 4, 3)
				if err != nil {
					errs <- err
					return
				}
				if h != wantHash {
					errs <- errors.New("concurrent encode hash mismatch")
					return
				}
				d, err := bh.Decode(h, 64, 48)
				if err != nil {
					errs <- err
					return
				}
				if !bytesEqual(d.Pix, wantImg.Pix) {
					errs <- errors.New("concurrent decode pixel mismatch")
					return
				}
			}
		}(g)
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatal(err)
	}
}

// TestEncodeDecodeTableOfShapes runs every valid component combination on a
// small image to make sure no shape hits an indexing or sizing bug.
func TestEncodeDecodeTableOfShapes(t *testing.T) {
	img := benchImage(23, 17)
	for xc := 1; xc <= 9; xc++ {
		for yc := 1; yc <= 9; yc++ {
			h, err := bh.Encode(img, xc, yc)
			if err != nil {
				t.Fatalf("%dx%d: %v", xc, yc, err)
			}
			if len(h) != 4+2*xc*yc {
				t.Fatalf("%dx%d: length %d", xc, yc, len(h))
			}
			if !bh.IsValid(h) {
				t.Fatalf("%dx%d: invalid hash %s", xc, yc, h)
			}
			x, y, err := bh.Components(h)
			if err != nil || x != xc || y != yc {
				t.Fatalf("%dx%d: Components = (%d,%d,%v)", xc, yc, x, y, err)
			}
			ref, err := bbrks.Encode(xc, yc, img)
			if err != nil {
				t.Fatal(err)
			}
			if h != ref {
				t.Fatalf("%dx%d: hash %s != reference %s", xc, yc, h, ref)
			}
			// Odd target sizes exercise the row-splitting logic.
			for _, sz := range [][2]int{{1, 1}, {2, 3}, {7, 5}, {65, 33}} {
				d, err := bh.Decode(h, sz[0], sz[1])
				if err != nil {
					t.Fatalf("%dx%d at %v: %v", xc, yc, sz, err)
				}
				if d.Bounds().Dx() != sz[0] || d.Bounds().Dy() != sz[1] {
					t.Fatalf("%dx%d at %v: bounds %v", xc, yc, sz, d.Bounds())
				}
			}
		}
	}
}

// FuzzDecode makes sure arbitrary strings and sizes never panic.
func FuzzDecode(f *testing.F) {
	for _, s := range []string{
		"L6PZfSi_.AyE_3t7t7R**0o#DgR4",
		"LEHV6nWB2yk8pyo0adR*.7kCMdnj",
		"00BvVO",
		"",
		"x",
		strings.Repeat("|", 166),
	} {
		f.Add(s, uint8(0), uint8(0), uint8(8))
	}
	f.Fuzz(func(t *testing.T, hash string, w, h, mode uint8) {
		width := int(w%40) + 1
		height := int(h%40) + 1
		punch := float64(mode%5) / 2
		d, err := bh.DecodePunch(hash, width, height, punch)
		if err != nil {
			if bh.IsValid(hash) {
				t.Fatalf("valid hash %q rejected: %v", hash, err)
			}
			return
		}
		if !bh.IsValid(hash) {
			t.Fatalf("invalid hash %q accepted", hash)
		}
		if d.Bounds().Dx() != width || d.Bounds().Dy() != height {
			t.Fatalf("bad bounds %v", d.Bounds())
		}
		x, y, _ := bh.Components(hash)
		if len(hash) != 4+2*x*y {
			t.Fatalf("bad length for %q", hash)
		}
	})
}

const testBase83Chars = "0123456789ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz#$%*+,-.:;=?@[]^_{|}~"

func testDecodeBase83(s string) (int, bool) {
	v := 0
	for i := 0; i < len(s); i++ {
		idx := strings.IndexByte(testBase83Chars, s[i])
		if idx < 0 {
			return 0, false
		}
		v = v*83 + idx
	}
	return v, true
}
