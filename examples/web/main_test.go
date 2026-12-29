package main

import (
	"bytes"
	"encoding/base64"
	"html"
	"image"
	"image/color"
	"image/png"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strings"
	"testing"
	"time"

	bh "github.com/nicolasmmb/blurhash"
)

func newTestServer(t *testing.T) *httptest.Server {
	t.Helper()
	ts := httptest.NewServer(newServer().routes())
	t.Cleanup(ts.Close)
	return ts
}

func gradientPNG(t *testing.T, w, h int) []byte {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.SetNRGBA(x, y, color.NRGBA{
				R: uint8(x * 255 / max(w-1, 1)),
				G: uint8(y * 255 / max(h-1, 1)),
				B: uint8((x + y) % 256),
				A: 255,
			})
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func postMultipart(t *testing.T, ts *httptest.Server, path string, fields map[string]string, filename string, file []byte) (*http.Response, string) {
	t.Helper()
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	for k, v := range fields {
		if err := mw.WriteField(k, v); err != nil {
			t.Fatal(err)
		}
	}
	if file != nil {
		fw, err := mw.CreateFormFile("image", filename)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := fw.Write(file); err != nil {
			t.Fatal(err)
		}
	}
	if err := mw.Close(); err != nil {
		t.Fatal(err)
	}
	req, err := http.NewRequest(http.MethodPost, ts.URL+path, &buf)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", mw.FormDataContentType())
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	return resp, string(body)
}

func postForm(t *testing.T, ts *httptest.Server, path string, values url.Values) (*http.Response, string) {
	t.Helper()
	resp, err := http.PostForm(ts.URL+path, values)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	return resp, string(body)
}

var hashRE = regexp.MustCompile(`id="hash-text">([^<]+)<`)

func TestIndex(t *testing.T) {
	ts := newTestServer(t)
	resp, err := http.Get(ts.URL + "/")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	html := string(body)
	if resp.StatusCode != 200 {
		t.Fatalf("status = %d", resp.StatusCode)
	}
	if ct := resp.Header.Get("Content-Type"); !strings.Contains(ct, "text/html") {
		t.Errorf("Content-Type = %q", ct)
	}
	for _, want := range []string{
		"htmx.min.js",
		`id="encode-form"`,
		`id="decode-form"`,
		"L6PZfSi_.AyE_3t7t7R**0o#DgR4",
		`hx-trigger="load"`,
		"usar imagem de exemplo",
	} {
		if !strings.Contains(html, want) {
			t.Errorf("index.html is missing %q", want)
		}
	}
	// The Go template directives must have been executed, not served raw.
	if strings.Contains(html, "{{") {
		t.Errorf("index.html still contains template directives")
	}
	if strings.Contains(html, "{{define") {
		t.Errorf("index.html leaked a template definition")
	}
}

func TestEncodeSample(t *testing.T) {
	ts := newTestServer(t)
	resp, body := postMultipart(t, ts, "/encode?sample=1", map[string]string{"x": "4", "y": "3"}, "", nil)
	if resp.StatusCode != 200 {
		t.Fatalf("status = %d, body = %s", resp.StatusCode, body)
	}
	m := hashRE.FindStringSubmatch(body)
	if m == nil {
		t.Fatalf("no hash in response: %s", body)
	}
	hash := m[1]
	if !bh.IsValid(hash) {
		t.Fatalf("invalid hash %q", hash)
	}
	x, y, _ := bh.Components(hash)
	if x != 4 || y != 3 {
		t.Errorf("components = %dx%d, want 4x3", x, y)
	}
	if len(hash) != 4+2*4*3 {
		t.Errorf("hash length = %d", len(hash))
	}
	for _, want := range []string{
		"data:image/png;base64,",
		"/img?hash=" + url.QueryEscape(hash),
		"decodificar este hash",
	} {
		if !strings.Contains(body, want) {
			t.Errorf("encode fragment is missing %q", want)
		}
	}
}

func TestEncodeUpload(t *testing.T) {
	ts := newTestServer(t)
	file := gradientPNG(t, 160, 100)
	resp, body := postMultipart(t, ts, "/encode", map[string]string{"x": "5", "y": "2"}, "grad.png", file)
	if resp.StatusCode != 200 {
		t.Fatalf("status = %d", resp.StatusCode)
	}
	m := hashRE.FindStringSubmatch(body)
	if m == nil {
		t.Fatalf("no hash in response: %s", body)
	}
	x, y, err := bh.Components(m[1])
	if err != nil || x != 5 || y != 2 {
		t.Fatalf("components = (%d,%d,%v), want 5x2", x, y, err)
	}
	// The hash must be identical to encoding the uploaded image directly.
	decoded, err := png.Decode(bytes.NewReader(file))
	if err != nil {
		t.Fatal(err)
	}
	want, err := bh.Encode(decoded, 5, 2)
	if err != nil {
		t.Fatal(err)
	}
	if m[1] != want {
		t.Errorf("hash = %q, want %q", m[1], want)
	}
	// The thumbnail data URI must be present and decode as a PNG (the
	// template HTML-escapes "+" as &#43;, which browsers decode automatically).
	_, b64, ok := strings.Cut(html.UnescapeString(body), "data:image/png;base64,")
	if !ok {
		t.Fatal("missing thumbnail data URI")
	}
	b64, _, _ = strings.Cut(b64, `"`)
	raw, err := base64.StdEncoding.DecodeString(b64)
	if err != nil {
		t.Fatalf("thumbnail base64: %v", err)
	}
	if _, err := png.Decode(bytes.NewReader(raw)); err != nil {
		t.Fatalf("thumbnail is not a PNG: %v", err)
	}
}

func TestEncodeClampsComponents(t *testing.T) {
	ts := newTestServer(t)
	// Out-of-range values are clamped instead of failing the form.
	_, body := postMultipart(t, ts, "/encode?sample=1", map[string]string{"x": "99", "y": "0"}, "", nil)
	m := hashRE.FindStringSubmatch(body)
	if m == nil {
		t.Fatalf("no hash: %s", body)
	}
	x, y, _ := bh.Components(m[1])
	if x != 9 || y != 1 {
		t.Errorf("components = %dx%d, want 9x1", x, y)
	}
}

func TestEncodeErrors(t *testing.T) {
	ts := newTestServer(t)
	// No file and no sample flag.
	_, body := postMultipart(t, ts, "/encode", map[string]string{"x": "4", "y": "3"}, "", nil)
	if !strings.Contains(body, "alert err") {
		t.Errorf("missing error box: %s", body)
	}
	if strings.Contains(body, "hash-text") {
		t.Errorf("error response should not contain a hash")
	}
	// Not an image.
	_, body = postMultipart(t, ts, "/encode", map[string]string{"x": "4", "y": "3"}, "x.png", []byte("definitely not a png"))
	if !strings.Contains(body, "alert err") {
		t.Errorf("missing error box for invalid image: %s", body)
	}
}

func TestDecode(t *testing.T) {
	ts := newTestServer(t)
	const hash = "L6PZfSi_.AyE_3t7t7R**0o#DgR4"
	resp, body := postForm(t, ts, "/decode", url.Values{
		"hash": {hash}, "w": {"64"}, "h": {"32"}, "punch": {"0.5"},
	})
	if resp.StatusCode != 200 {
		t.Fatalf("status = %d", resp.StatusCode)
	}
	for _, want := range []string{
		hash,
		"4×3",
		"64×32 px",
		"punch 0.5",
		"/img?hash=" + strings.ReplaceAll(url.QueryEscape(hash), "%2A", "%2a") + "&amp;w=64&amp;h=32&amp;punch=0.5",
		"64×32",
	} {
		if !strings.Contains(body, want) {
			t.Errorf("decode fragment is missing %q: %s", want, body)
		}
	}
}

func TestDecodeClampsAndErrors(t *testing.T) {
	ts := newTestServer(t)
	const hash = "LEHV6nWB2yk8pyo0adR*.7kCMdnj"

	// Dimensions are clamped to [8, 1024] and a bad punch falls back to 1.
	_, body := postForm(t, ts, "/decode", url.Values{
		"hash": {"  " + hash + "  "}, "w": {"99999"}, "h": {"0"}, "punch": {"abc"},
	})
	for _, want := range []string{"1024×8 px", "punch 1", hash} {
		if !strings.Contains(body, want) {
			t.Errorf("clamped decode is missing %q: %s", want, body)
		}
	}

	// Malformed hashes produce an error fragment, not a 500.
	for _, bad := range []string{"", "nope", "L6PZfSi_.AyE_3t7t7R**0o#DgR ", "L6PZfSi_.AyE_3t7t7R**0o#DgR4extra"} {
		resp, body := postForm(t, ts, "/decode", url.Values{"hash": {bad}, "w": {"64"}, "h": {"64"}})
		if resp.StatusCode != 200 {
			t.Errorf("hash %q: status = %d", bad, resp.StatusCode)
		}
		if !strings.Contains(body, "alert err") {
			t.Errorf("hash %q: expected an error box, got %s", bad, body)
		}
		if strings.Contains(body, "<img") {
			t.Errorf("hash %q: error response should not contain an image", bad)
		}
	}
}

func TestImg(t *testing.T) {
	ts := newTestServer(t)
	const hash = "L6PZfSi_.AyE_3t7t7R**0o#DgR4"

	resp, err := http.Get(ts.URL + "/img?hash=" + url.QueryEscape(hash) + "&w=48&h=24")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		t.Fatalf("status = %d", resp.StatusCode)
	}
	if ct := resp.Header.Get("Content-Type"); ct != "image/png" {
		t.Errorf("Content-Type = %q", ct)
	}
	img, err := png.Decode(resp.Body)
	if err != nil {
		t.Fatalf("png.Decode: %v", err)
	}
	if b := img.Bounds(); b.Dx() != 48 || b.Dy() != 24 {
		t.Fatalf("bounds = %v, want 48x24", b)
	}
	if _, _, _, a := img.At(0, 0).RGBA(); a != 0xffff {
		t.Errorf("decoded image is not opaque")
	}

	// The /img endpoint must agree pixel-for-pixel with the library.
	want, err := bh.Decode(hash, 48, 24)
	if err != nil {
		t.Fatal(err)
	}
	for y := 0; y < 24; y++ {
		for x := 0; x < 48; x++ {
			r1, g1, b1, _ := img.At(x, y).RGBA()
			c2 := want.RGBAAt(x, y)
			if uint8(r1>>8) != c2.R || uint8(g1>>8) != c2.G || uint8(b1>>8) != c2.B {
				t.Fatalf("pixel (%d,%d) differs from bh.Decode", x, y)
			}
		}
	}
}

func TestImgClampsAndRejects(t *testing.T) {
	ts := newTestServer(t)
	const hash = "LEHV6nWB2yk8pyo0adR*.7kCMdnj"

	for _, tc := range []struct {
		query string
		wantW int
		wantH int
	}{
		{"w=0&h=-5", 8, 8},
		{"w=5000&h=3000", 1024, 1024},
		{"w=abc&h=", 256, 160},
	} {
		resp, err := http.Get(ts.URL + "/img?hash=" + url.QueryEscape(hash) + "&" + tc.query)
		if err != nil {
			t.Fatal(err)
		}
		img, err := png.Decode(resp.Body)
		resp.Body.Close()
		if err != nil {
			t.Fatalf("%s: png.Decode: %v", tc.query, err)
		}
		if b := img.Bounds(); b.Dx() != tc.wantW || b.Dy() != tc.wantH {
			t.Errorf("%s: bounds = %dx%d, want %dx%d", tc.query, b.Dx(), b.Dy(), tc.wantW, tc.wantH)
		}
	}

	for _, query := range []string{"", "hash=nope&w=32&h=32", "hash=%20%20&w=32&h=32"} {
		resp, err := http.Get(ts.URL + "/img?" + query)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != http.StatusBadRequest {
			t.Errorf("query %q: status = %d, want 400", query, resp.StatusCode)
		}
	}
}

func TestSampleImage(t *testing.T) {
	img := sampleImage()
	if b := img.Bounds(); b.Dx() != 640 || b.Dy() != 400 {
		t.Fatalf("sample bounds = %v, want 640x400", b)
	}
	hash, err := bh.Encode(img, 4, 3)
	if err != nil {
		t.Fatal(err)
	}
	if !bh.IsValid(hash) {
		t.Fatalf("sample hash %q is invalid", hash)
	}
}

func TestResizeToWidth(t *testing.T) {
	src := image.NewNRGBA(image.Rect(0, 0, 800, 400))
	for y := 0; y < 400; y++ {
		for x := 0; x < 800; x++ {
			src.SetNRGBA(x, y, color.NRGBA{R: 200, G: 200, B: 200, A: 255})
		}
	}
	thumb := resizeToWidth(src, 200)
	if b := thumb.Bounds(); b.Dx() != 200 || b.Dy() != 100 {
		t.Fatalf("thumb bounds = %v, want 200x100", b)
	}
	if got := color.NRGBAModel.Convert(thumb.At(50, 50)).(color.NRGBA); got.R != 200 || got.A != 255 {
		t.Errorf("thumb pixel = %v, want opaque 200", got)
	}
	// Smaller than the limit: kept as is.
	small := resizeToWidth(image.NewNRGBA(image.Rect(0, 0, 50, 20)), 200)
	if b := small.Bounds(); b.Dx() != 50 || b.Dy() != 20 {
		t.Errorf("small bounds = %v, want 50x20", b)
	}
}

func TestFadeFragment(t *testing.T) {
	ts := newTestServer(t)
	resp, err := http.Get(ts.URL + "/fade")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	html := string(body)
	if resp.StatusCode != 200 {
		t.Fatalf("status = %d", resp.StatusCode)
	}

	if got := strings.Count(html, `class="loadtile"`); got != len(demos) {
		t.Errorf("tiles = %d, want %d", got, len(demos))
	}
	for _, want := range []string{
		`class="ph"`,
		`class="real"`,
		`onload="fadeIn(this)"`,
		`onerror="fadeErr(this)"`,
		"/real?name=sunset&amp;w=640&amp;h=400&amp;delay=1500&amp;v=",
		"/real?name=ocean&amp;w=640&amp;h=400&amp;delay=1500&amp;v=",
		"/real?name=city&amp;w=640&amp;h=400&amp;delay=1500&amp;v=",
		"1.5 s",
	} {
		if !strings.Contains(html, want) {
			t.Errorf("fade fragment is missing %q", want)
		}
	}

	// Every placeholder hash must be a valid blurhash and its /img must load.
	re := regexp.MustCompile(`/img\?hash=([^&"]+)&amp;w=64&amp;h=40`)
	ms := re.FindAllStringSubmatch(html, -1)
	if len(ms) != len(demos) {
		t.Fatalf("placeholder images = %d, want %d", len(ms), len(demos))
	}
	for _, m := range ms {
		hash, _ := url.QueryUnescape(m[1])
		if !bh.IsValid(hash) {
			t.Errorf("placeholder hash %q is invalid", hash)
		}
		r, err := http.Get(ts.URL + "/img?hash=" + m[1] + "&w=64&h=40")
		if err != nil {
			t.Fatal(err)
		}
		img, err := png.Decode(r.Body)
		r.Body.Close()
		if err != nil {
			t.Fatalf("placeholder /img (hash=%q raw=%q): %v", hash, m[1], err)
		}
		if b := img.Bounds(); b.Dx() != 64 || b.Dy() != 40 {
			t.Errorf("placeholder bounds = %v, want 64x40", b)
		}
	}

	// The nonce must change between renders so "reiniciar" really reloads.
	r2, err := http.Get(ts.URL + "/fade")
	if err != nil {
		t.Fatal(err)
	}
	b2, _ := io.ReadAll(r2.Body)
	r2.Body.Close()
	if string(b2) == html {
		t.Error("two renders produced identical fragments (no cache-busting nonce)")
	}
}

func TestFadeDelayClampAndFormat(t *testing.T) {
	ts := newTestServer(t)
	get := func(q string) string {
		resp, err := http.Get(ts.URL + "/fade?" + q)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		b, _ := io.ReadAll(resp.Body)
		return string(b)
	}
	if b := get("delay=999999"); !strings.Contains(b, "delay=10000&amp;v=") || !strings.Contains(b, "10.0 s") {
		t.Errorf("delay=999999 was not clamped to 10 s: %s", b)
	}
	if b := get("delay=-50"); !strings.Contains(b, "delay=0&amp;v=") || !strings.Contains(b, "0 ms") {
		t.Errorf("delay=-50 was not clamped to 0: %s", b)
	}
	if b := get("delay=abc"); !strings.Contains(b, "delay=1500&amp;v=") {
		t.Errorf("invalid delay did not fall back to 1500: %s", b)
	}
	if b := get("delay=600"); !strings.Contains(b, "delay=600&amp;v=") || !strings.Contains(b, "600 ms") {
		t.Errorf("delay=600 not rendered as 600 ms: %s", b)
	}
}

func TestReal(t *testing.T) {
	ts := newTestServer(t)
	get := func(q string) (*http.Response, image.Image) {
		t.Helper()
		resp, err := http.Get(ts.URL + "/real?" + q)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		if resp.StatusCode != 200 {
			t.Fatalf("%s: status = %d", q, resp.StatusCode)
		}
		if ct := resp.Header.Get("Content-Type"); ct != "image/png" {
			t.Errorf("%s: Content-Type = %q", q, ct)
		}
		if cc := resp.Header.Get("Cache-Control"); cc != "no-store" {
			t.Errorf("%s: Cache-Control = %q, want no-store", q, cc)
		}
		img, err := png.Decode(resp.Body)
		if err != nil {
			t.Fatalf("%s: png.Decode: %v", q, err)
		}
		return resp, img
	}

	for _, name := range []string{"sunset", "ocean", "city"} {
		_, img := get("name=" + name + "&delay=0")
		if b := img.Bounds(); b.Dx() != 640 || b.Dy() != 400 {
			t.Errorf("%s: bounds = %v, want 640x400", name, b)
		}
	}

	// Requested size is honored (and clamped to [8, 1024]).
	if _, img := get("name=city&w=320&h=200&delay=0"); img.Bounds().Dx() != 320 || img.Bounds().Dy() != 200 {
		t.Errorf("resized bounds = %v, want 320x200", img.Bounds())
	}
	if _, img := get("name=city&w=5000&h=1&delay=0"); img.Bounds().Dx() != 1024 || img.Bounds().Dy() != 8 {
		t.Errorf("clamped bounds = %v, want 1024x8", img.Bounds())
	}

	// The artificial delay must actually be applied.
	start := time.Now()
	get("name=sunset&w=64&h=40&delay=150")
	if d := time.Since(start); d < 130*time.Millisecond {
		t.Errorf("delay=150 returned after %v, expected >= 130ms", d)
	}

	// Unknown demo name is a 404.
	resp, err := http.Get(ts.URL + "/real?name=nope&delay=0")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusNotFound {
		t.Errorf("unknown name: status = %d, want 404", resp.StatusCode)
	}
}

func TestDemoImages(t *testing.T) {
	seen := map[string]string{}
	for _, d := range demos {
		img := d.draw()
		if b := img.Bounds(); b.Dx() != 640 || b.Dy() != 400 {
			t.Errorf("%s: bounds = %v, want 640x400", d.name, b)
		}
		hash, err := bh.Encode(img, d.x, d.y)
		if err != nil {
			t.Fatalf("%s: %v", d.name, err)
		}
		if !bh.IsValid(hash) {
			t.Errorf("%s: invalid hash %q", d.name, hash)
		}
		if other, dup := seen[hash]; dup {
			t.Errorf("%s and %s produce the same hash %q", d.name, other, hash)
		}
		seen[hash] = d.name
	}
}

func TestFormatDelay(t *testing.T) {
	for _, tc := range []struct {
		ms   int
		want string
	}{{0, "0 ms"}, {600, "600 ms"}, {1000, "1.0 s"}, {1500, "1.5 s"}, {10000, "10.0 s"}} {
		if got := formatDelay(tc.ms); got != tc.want {
			t.Errorf("formatDelay(%d) = %q, want %q", tc.ms, got, tc.want)
		}
	}
}

func TestResizeTo(t *testing.T) {
	src := image.NewNRGBA(image.Rect(0, 0, 80, 40))
	for y := 0; y < 40; y++ {
		for x := 0; x < 80; x++ {
			src.SetNRGBA(x, y, color.NRGBA{R: 10, G: 120, B: 240, A: 255})
		}
	}
	dst := resizeTo(src, 16, 8)
	if b := dst.Bounds(); b.Dx() != 16 || b.Dy() != 8 {
		t.Fatalf("bounds = %v, want 16x8", b)
	}
	if c := dst.NRGBAAt(3, 3); c.R != 10 || c.G != 120 || c.B != 240 || c.A != 255 {
		t.Errorf("pixel = %v", c)
	}
}
