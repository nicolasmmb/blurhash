package main

import (
	"bytes"
	"image"
	"image/color"
	"image/jpeg"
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

func getBody(t *testing.T, rawURL string) (*http.Response, string) {
	t.Helper()
	resp, err := http.Get(rawURL)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	return resp, string(body)
}

var (
	hashRE  = regexp.MustCompile(`id="hash-text">([^<]+)<`)
	idRE    = regexp.MustCompile(`name="id" value="([^"]+)"`)
	nonceRE = regexp.MustCompile(`delay=\d+&amp;v=([a-z0-9]+)`)
)

// uploadImage posts an image to /encode and returns the response body, the
// hash and the fade simulation id.
func uploadImage(t *testing.T, ts *httptest.Server, w, h, x, y int) (body, hash, id string) {
	t.Helper()
	file := gradientPNG(t, w, h)
	resp, body := postMultipart(t, ts, "/encode", map[string]string{"x": itoa(x), "y": itoa(y)}, "img.png", file)
	if resp.StatusCode != 200 {
		t.Fatalf("encode status = %d", resp.StatusCode)
	}
	if strings.Contains(body, "alert err") {
		t.Fatalf("encode returned an error: %s", body)
	}
	m := hashRE.FindStringSubmatch(body)
	if m == nil {
		t.Fatalf("no hash in encode response: %s", body)
	}
	im := idRE.FindStringSubmatch(body)
	if im == nil {
		t.Fatalf("no fade id in encode response: %s", body)
	}
	return body, m[1], im[1]
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	neg := n < 0
	if neg {
		n = -n
	}
	var b []byte
	for n > 0 {
		b = append([]byte{byte('0' + n%10)}, b...)
		n /= 10
	}
	if neg {
		b = append([]byte{'-'}, b...)
	}
	return string(b)
}

func TestIndex(t *testing.T) {
	ts := newTestServer(t)
	resp, body := getBody(t, ts.URL+"/")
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
		`type="file" name="image"`,
		"Gerar hash e ver fade",
	} {
		if !strings.Contains(body, want) {
			t.Errorf("index.html is missing %q", want)
		}
	}
	// The procedural examples were removed: no sample button, no demo panel.
	for _, unwanted := range []string{"usar imagem de exemplo", "sunset", "oceano\"", "Pôr do sol", "Cidade à noite", "fade-form\""} {
		if strings.Contains(body, unwanted) {
			t.Errorf("index.html still contains %q", unwanted)
		}
	}
	if strings.Contains(body, "{{") {
		t.Errorf("index.html still contains template directives")
	}
}

func TestEncodeUploadShowsHashAndFade(t *testing.T) {
	ts := newTestServer(t)
	body, hash, id := uploadImage(t, ts, 160, 100, 5, 2)

	x, y, err := bh.Components(hash)
	if err != nil || x != 5 || y != 2 {
		t.Fatalf("components = (%d,%d,%v), want 5x2", x, y, err)
	}
	if want, _ := bh.Encode(decodePNG(t, gradientPNG(t, 160, 100)), 5, 2); hash != want {
		t.Errorf("hash = %q, want %q", hash, want)
	}

	// The result carries the fade simulation for the uploaded image.
	for _, want := range []string{
		`class="ph"`,
		`class="real"`,
		`onload="fadeIn(this)"`,
		`onerror="fadeErr(this)"`,
		`name="id" value="` + id + `"`,
		`/real?id=` + id + `&amp;delay=1500&amp;v=`,
		`/real?id=` + id + `&amp;delay=0`,
		"1.5 s",
		`aspect-ratio: 160 / 100`,
		// preview placeholder: 160x100 image, so the preview is 160x100 too
		`/img?hash=`,
		`&amp;w=160&amp;h=100&amp;punch=1`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("encode result is missing %q", want)
		}
	}

	// The placeholder <img> must be a real PNG of the right size.
	phRE := regexp.MustCompile(`class="ph" src="([^"]+)"`)
	ph := phRE.FindStringSubmatch(body)
	if ph == nil {
		t.Fatal("no placeholder src")
	}
	resp, err := http.Get(ts.URL + strings.ReplaceAll(ph[1], "&amp;", "&"))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	img, err := png.Decode(resp.Body)
	if err != nil {
		t.Fatalf("placeholder is not a PNG: %v", err)
	}
	if b := img.Bounds(); b.Dx() != 160 || b.Dy() != 100 {
		t.Errorf("placeholder bounds = %v, want 160x100", b)
	}
}

func TestEncodePreviewCapsAt360(t *testing.T) {
	ts := newTestServer(t)
	body, _, _ := uploadImage(t, ts, 800, 500, 4, 3)
	if !strings.Contains(body, `aspect-ratio: 360 / 225`) {
		t.Errorf("800x500 should give a 360x225 preview, got: %s", firstLineWith(body, "aspect-ratio"))
	}
	if !strings.Contains(body, `&amp;w=360&amp;h=225&amp;punch=1`) {
		t.Errorf("placeholder URL should request 360x225: %s", firstLineWith(body, "class=\"ph\""))
	}
}

func firstLineWith(s, sub string) string {
	for _, line := range strings.Split(s, "\n") {
		if strings.Contains(line, sub) {
			return strings.TrimSpace(line)
		}
	}
	return ""
}

func decodePNG(t *testing.T, raw []byte) image.Image {
	t.Helper()
	img, err := png.Decode(bytes.NewReader(raw))
	if err != nil {
		t.Fatalf("png.Decode: %v", err)
	}
	return img
}

func TestEncodeClampsComponents(t *testing.T) {
	ts := newTestServer(t)
	body, hash, _ := uploadImage(t, ts, 64, 48, 99, 0)
	x, y, _ := bh.Components(hash)
	if x != 9 || y != 1 {
		t.Errorf("components = %dx%d, want 9x1", x, y)
	}
	if strings.Contains(body, "alert err") {
		t.Errorf("clamped encode should not error: %s", body)
	}
}

func TestEncodeErrors(t *testing.T) {
	ts := newTestServer(t)

	// No file.
	_, body := postMultipart(t, ts, "/encode", map[string]string{"x": "4", "y": "3"}, "", nil)
	if !strings.Contains(body, "alert err") {
		t.Errorf("missing error box for no file: %s", body)
	}
	if strings.Contains(body, "hash-text") || strings.Contains(body, "fade-area") {
		t.Errorf("error response should not contain a hash or fade area")
	}

	// Not an image.
	_, body = postMultipart(t, ts, "/encode", map[string]string{"x": "4", "y": "3"}, "x.png", []byte("definitely not a png"))
	if !strings.Contains(body, "alert err") {
		t.Errorf("missing error box for invalid image: %s", body)
	}
	if strings.Contains(body, "fade-area") {
		t.Errorf("invalid image should not produce a fade area")
	}
}

func TestFadeEndpoint(t *testing.T) {
	ts := newTestServer(t)
	_, hash, id := uploadImage(t, ts, 800, 500, 4, 3)

	resp, body := getBody(t, ts.URL+"/fade?id="+id+"&delay=600")
	if resp.StatusCode != 200 {
		t.Fatalf("status = %d", resp.StatusCode)
	}
	for _, want := range []string{
		`id="fade-area"`,
		`name="id" value="` + id + `"`,
		`/real?id=` + id + `&amp;delay=600&amp;v=`,
		"600 ms",
		`aspect-ratio: 360 / 225`,
		`<option value="600" selected>`,
		`class="ph"`,
		`class="real"`,
		`src="/img?hash=` + url.QueryEscape(hash) + `&amp;w=360&amp;h=225&amp;punch=1"`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("fade fragment is missing %q", want)
		}
	}
	if !strings.Contains(body, `hx-get="/fade"`) || !strings.Contains(body, `hx-target="#fade-area"`) {
		t.Errorf("fade fragment lost its htmx wiring")
	}

	// A second render must use a new nonce so the browser really reloads.
	_, body2 := getBody(t, ts.URL+"/fade?id="+id+"&delay=600")
	n1, n2 := nonceRE.FindStringSubmatch(body), nonceRE.FindStringSubmatch(body2)
	if n1 == nil || n2 == nil {
		t.Fatalf("no nonce found in fade output")
	}
	if n1[1] == n2[1] {
		t.Errorf("nonce did not change between renders (%q)", n1[1])
	}

	// Delay clamping and formatting.
	for _, tc := range []struct {
		query string
		want  []string
	}{
		{"delay=999999", []string{"delay=10000&amp;v=", "10.0 s"}},
		{"delay=-5", []string{"delay=0&amp;v=", "0 ms", `<option value="600">`}},
		{"delay=abc", []string{"delay=1500&amp;v=", "1.5 s", `<option value="1500" selected>`}},
		{"delay=3000", []string{"delay=3000&amp;v=", "3.0 s", `<option value="3000" selected>`}},
	} {
		_, b := getBody(t, ts.URL+"/fade?id="+id+"&"+tc.query)
		for _, want := range tc.want {
			if !strings.Contains(b, want) {
				t.Errorf("%s: fade output is missing %q", tc.query, want)
			}
		}
	}

	// Unknown or missing id -> friendly error fragment.
	for _, q := range []string{"?id=deadbeef", "", "?id="} {
		resp, b := getBody(t, ts.URL+"/fade"+q)
		if resp.StatusCode != 200 {
			t.Errorf("/fade%s: status = %d, want 200", q, resp.StatusCode)
		}
		if !strings.Contains(b, "alert err") {
			t.Errorf("/fade%s: expected an error box, got %s", q, b)
		}
		if strings.Contains(b, `class="real"`) {
			t.Errorf("/fade%s: expired id should not render a tile", q)
		}
	}
}

func TestReal(t *testing.T) {
	ts := newTestServer(t)

	// The stored "real" image is the uploaded picture, capped at 1280 wide.
	_, _, idBig := uploadImage(t, ts, 1600, 1000, 4, 3)
	resp, err := http.Get(ts.URL + "/real?id=" + idBig + "&delay=0")
	if err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != 200 {
		t.Fatalf("status = %d", resp.StatusCode)
	}
	if ct := resp.Header.Get("Content-Type"); ct != "image/jpeg" {
		t.Errorf("Content-Type = %q, want image/jpeg", ct)
	}
	if cc := resp.Header.Get("Cache-Control"); cc != "no-store" {
		t.Errorf("Cache-Control = %q, want no-store", cc)
	}
	img, err := jpeg.Decode(resp.Body)
	resp.Body.Close()
	if err != nil {
		t.Fatalf("jpeg.Decode: %v", err)
	}
	if b := img.Bounds(); b.Dx() != 1280 || b.Dy() != 800 {
		t.Errorf("stored image bounds = %v, want 1280x800", b)
	}

	// Small uploads are stored at their original size.
	_, _, idSmall := uploadImage(t, ts, 80, 60, 4, 3)
	resp, err = http.Get(ts.URL + "/real?id=" + idSmall + "&delay=0")
	if err != nil {
		t.Fatal(err)
	}
	img, err = jpeg.Decode(resp.Body)
	resp.Body.Close()
	if err != nil {
		t.Fatalf("jpeg.Decode: %v", err)
	}
	if b := img.Bounds(); b.Dx() != 80 || b.Dy() != 60 {
		t.Errorf("stored image bounds = %v, want 80x60", b)
	}

	// The artificial delay must actually be applied.
	start := time.Now()
	resp, err = http.Get(ts.URL + "/real?id=" + idSmall + "&delay=150")
	if err != nil {
		t.Fatal(err)
	}
	_, _ = io.Copy(io.Discard, resp.Body)
	resp.Body.Close()
	if d := time.Since(start); d < 130*time.Millisecond {
		t.Errorf("delay=150 returned after %v, expected >= 130ms", d)
	}

	// Unknown id is a 404.
	resp, err = http.Get(ts.URL + "/real?id=nope&delay=0")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusNotFound {
		t.Errorf("unknown id: status = %d, want 404", resp.StatusCode)
	}
}

func TestImageStoreEvictsOldest(t *testing.T) {
	st := newImageStore()
	var ids []string
	for i := 0; i < maxStoredImages+4; i++ {
		ids = append(ids, st.put(storedImage{hash: "h"}))
	}
	if got := st.count(); got != maxStoredImages {
		t.Fatalf("count = %d, want %d", got, maxStoredImages)
	}
	for i, id := range ids {
		_, ok := st.get(id)
		want := i >= 4
		if ok != want {
			t.Errorf("id #%d present = %v, want %v", i, ok, want)
		}
	}
	if _, ok := st.get(""); ok {
		t.Error("empty id should not be found")
	}
	if _, ok := st.get("missing"); ok {
		t.Error("unknown id should not be found")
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
	if got := thumb.NRGBAAt(50, 50); got.R != 200 || got.G != 200 || got.B != 200 || got.A != 255 {
		t.Errorf("thumb pixel = %v, want opaque 200", got)
	}
	// Smaller than the limit: kept as is.
	small := resizeToWidth(image.NewNRGBA(image.Rect(0, 0, 50, 20)), 200)
	if b := small.Bounds(); b.Dx() != 50 || b.Dy() != 20 {
		t.Errorf("small bounds = %v, want 50x20", b)
	}
	// Odd aspect ratios keep a sensible height.
	tall := resizeToWidth(image.NewNRGBA(image.Rect(0, 0, 300, 999)), 100)
	if b := tall.Bounds(); b.Dx() != 100 || b.Dy() != 333 {
		t.Errorf("tall bounds = %v, want 100x333", b)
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
