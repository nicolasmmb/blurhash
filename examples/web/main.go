// Command web is a small proof of concept (Go + htmx) for the blurhash
// package: upload an image to get its blurhash, or paste a blurhash to see it
// decoded. All encoding/decoding happens on the server with the library; htmx
// only swaps HTML fragments.
package main

import (
	"bytes"
	"embed"
	"encoding/base64"
	"flag"
	"fmt"
	"html/template"
	"image"
	"image/color"
	_ "image/gif"
	_ "image/jpeg"
	"image/png"
	"log"
	"math"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	bh "github.com/nicolasmmb/blurhash"
)

//go:embed index.html
var assets embed.FS

const (
	maxUploadBytes = 24 << 20 // 24 MB
	maxDim         = 1024
	minDim         = 8
	previewWidth   = 360
)

var tmpl = template.Must(template.ParseFS(assets, "index.html"))

type server struct{}

func newServer() *server { return &server{} }

func (s *server) routes() *http.ServeMux {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /{$}", s.handleIndex)
	mux.HandleFunc("POST /encode", s.handleEncode)
	mux.HandleFunc("POST /decode", s.handleDecode)
	mux.HandleFunc("GET /img", s.handleImg)
	mux.HandleFunc("GET /fade", s.handleFade)
	mux.HandleFunc("GET /real", s.handleReal)
	return mux
}

type pageData struct {
	Seq []int
}

type encodeResult struct {
	Err        string
	Hash       string
	X, Y       int
	Len        int
	Elapsed    string
	SrcW, SrcH int
	Source     template.URL // data URI of the thumbnail
	PreviewW   int
	PreviewH   int
}

type decodeResult struct {
	Err      string
	Hash     string
	X, Y     int
	W, H     int
	PunchStr string
	Elapsed  string
}

type fadeItem struct {
	Name           string
	Label          string
	Hash           string
	X, Y           int
	PlaceholderURL string
	RealURL        string
}

type fadePage struct {
	Delay    int
	DelayStr string
	Items    []fadeItem
}

func (s *server) handleIndex(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_ = tmpl.ExecuteTemplate(w, "index.html", pageData{Seq: []int{1, 2, 3, 4, 5, 6, 7, 8, 9}})
}

func (s *server) renderEncode(w http.ResponseWriter, res encodeResult) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_ = tmpl.ExecuteTemplate(w, "encode_result", res)
}

func (s *server) renderDecode(w http.ResponseWriter, res decodeResult) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_ = tmpl.ExecuteTemplate(w, "decode_result", res)
}

func (s *server) handleEncode(w http.ResponseWriter, r *http.Request) {
	res := encodeResult{X: 4, Y: 3}
	fail := func(err error) { res.Err = err.Error(); s.renderEncode(w, res) }

	r.Body = http.MaxBytesReader(w, r.Body, maxUploadBytes)
	if err := r.ParseMultipartForm(maxUploadBytes); err != nil {
		fail(fmt.Errorf("não consegui ler o formulário (limite de 24 MB): %v", err))
		return
	}
	res.X = clampInt(atoiDefault(r.FormValue("x"), 4), bh.MinComponents, bh.MaxComponents)
	res.Y = clampInt(atoiDefault(r.FormValue("y"), 3), bh.MinComponents, bh.MaxComponents)

	var img image.Image
	if r.URL.Query().Get("sample") == "1" {
		img = sampleImage()
	} else {
		file, _, err := r.FormFile("image")
		if err != nil {
			fail(fmt.Errorf("escolha uma imagem (PNG, JPEG ou GIF) ou use a imagem de exemplo"))
			return
		}
		defer file.Close()
		img, _, err = image.Decode(file)
		if err != nil {
			fail(fmt.Errorf("formato de imagem não reconhecido: %v", err))
			return
		}
	}

	b := img.Bounds()
	res.SrcW, res.SrcH = b.Dx(), b.Dy()

	start := time.Now()
	hash, err := bh.Encode(img, res.X, res.Y)
	elapsed := time.Since(start)
	if err != nil {
		fail(err)
		return
	}
	res.Hash = hash
	res.Len = len(hash)
	res.Elapsed = formatDuration(elapsed)

	thumb := resizeToWidth(img, previewWidth)
	var buf bytes.Buffer
	if err := png.Encode(&buf, thumb); err != nil {
		fail(err)
		return
	}
	res.Source = template.URL("data:image/png;base64," + base64.StdEncoding.EncodeToString(buf.Bytes()))
	res.PreviewW, res.PreviewH = thumb.Bounds().Dx(), thumb.Bounds().Dy()
	s.renderEncode(w, res)
}

func (s *server) handleDecode(w http.ResponseWriter, r *http.Request) {
	res := decodeResult{}
	fail := func(err error) { res.Err = err.Error(); s.renderDecode(w, res) }

	if err := r.ParseForm(); err != nil {
		fail(err)
		return
	}
	hash := strings.TrimSpace(r.FormValue("hash"))
	res.Hash = hash
	res.W = clampInt(atoiDefault(r.FormValue("w"), 256), minDim, maxDim)
	res.H = clampInt(atoiDefault(r.FormValue("h"), 160), minDim, maxDim)
	punch := parsePunch(r.FormValue("punch"))
	res.PunchStr = strconv.FormatFloat(punch, 'f', -1, 64)

	start := time.Now()
	_, err := bh.DecodePunch(hash, res.W, res.H, punch)
	elapsed := time.Since(start)
	if err != nil {
		fail(err)
		return
	}
	res.X, res.Y, _ = bh.Components(hash)
	res.Elapsed = formatDuration(elapsed)
	s.renderDecode(w, res)
}

func (s *server) handleImg(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	hash := strings.TrimSpace(q.Get("hash"))
	width := clampInt(atoiDefault(q.Get("w"), 256), minDim, maxDim)
	height := clampInt(atoiDefault(q.Get("h"), 160), minDim, maxDim)
	punch := parsePunch(q.Get("punch"))

	img, err := bh.DecodePunch(hash, width, height, punch)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	w.Header().Set("Content-Type", "image/png")
	w.Header().Set("Cache-Control", "public, max-age=3600")
	_ = png.Encode(w, img)
}

// demo is one of the procedural pictures used by the fade simulation.
type demo struct {
	name  string
	label string
	x, y  int // components for the placeholder hash
	draw  func() image.Image
}

var demos = []demo{
	{"sunset", "Pôr do sol", 4, 3, sampleImage},
	{"ocean", "Oceano", 3, 3, oceanImage},
	{"city", "Cidade à noite", 5, 4, cityImage},
}

func findDemo(name string) (demo, bool) {
	for _, d := range demos {
		if d.name == name {
			return d, true
		}
	}
	return demo{}, false
}

// handleFade renders the simulated "blurhash placeholder -> real image" tiles.
func (s *server) handleFade(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	delay := clampInt(atoiDefault(q.Get("delay"), 1500), 0, 10000)
	nonce := strconv.FormatInt(time.Now().UnixNano(), 36)

	page := fadePage{Delay: delay, DelayStr: formatDelay(delay)}
	for _, d := range demos {
		hash, err := bh.Encode(d.draw(), d.x, d.y)
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		page.Items = append(page.Items, fadeItem{
			Name:  d.name,
			Label: d.label,
			Hash:  hash,
			X:     d.x,
			Y:     d.y,
			// 64x40 keeps the 16:10 aspect of the 640x400 demo images.
			PlaceholderURL: "/img?hash=" + url.QueryEscape(hash) + "&w=64&h=40&punch=1",
			RealURL:        fmt.Sprintf("/real?name=%s&w=640&h=400&delay=%d&v=%s", d.name, delay, nonce),
		})
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_ = tmpl.ExecuteTemplate(w, "fade", page)
}

// handleReal serves the "real" picture after an artificial server-side delay,
// simulating a slow network so the blurhash placeholder is visible first.
func (s *server) handleReal(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	d, ok := findDemo(q.Get("name"))
	if !ok {
		http.Error(w, "unknown demo image", http.StatusNotFound)
		return
	}
	width := clampInt(atoiDefault(q.Get("w"), 640), minDim, maxDim)
	height := clampInt(atoiDefault(q.Get("h"), 400), minDim, maxDim)
	delay := clampInt(atoiDefault(q.Get("delay"), 1500), 0, 10000)

	if delay > 0 {
		timer := time.NewTimer(time.Duration(delay) * time.Millisecond)
		defer timer.Stop()
		select {
		case <-timer.C:
		case <-r.Context().Done():
			return
		}
	}

	img := d.draw()
	if b := img.Bounds(); b.Dx() != width || b.Dy() != height {
		img = resizeTo(img, width, height)
	}
	w.Header().Set("Content-Type", "image/png")
	w.Header().Set("Cache-Control", "no-store")
	_ = png.Encode(w, img)
}

func formatDelay(ms int) string {
	if ms >= 1000 {
		return fmt.Sprintf("%.1f s", float64(ms)/1000)
	}
	return fmt.Sprintf("%d ms", ms)
}

// resizeTo scales img to exactly w x h with a box filter.
func resizeTo(img image.Image, w, h int) *image.NRGBA {
	b := img.Bounds()
	sw, sh := b.Dx(), b.Dy()
	dst := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		y0, y1 := y*sh/h, (y+1)*sh/h
		if y1 <= y0 {
			y1 = y0 + 1
		}
		for x := 0; x < w; x++ {
			x0, x1 := x*sw/w, (x+1)*sw/w
			if x1 <= x0 {
				x1 = x0 + 1
			}
			var sr, sg, sb, sa uint64
			for sy := y0; sy < y1; sy++ {
				for sx := x0; sx < x1; sx++ {
					r, g, bl, a := img.At(b.Min.X+sx, b.Min.Y+sy).RGBA()
					sr += uint64(r)
					sg += uint64(g)
					sb += uint64(bl)
					sa += uint64(a)
				}
			}
			n := uint64((x1 - x0) * (y1 - y0))
			dst.Set(x, y, color.RGBA64{
				R: uint16(sr / n), G: uint16(sg / n), B: uint16(sb / n), A: uint16(sa / n),
			})
		}
	}
	return dst
}

/* ---------- procedural demo images (640x400) ---------- */

func hash01(n int) float64 {
	v := uint32(n)*2654435761 + 0x9e3779b9
	v ^= v >> 15
	v *= 2246822519
	v ^= v >> 13
	return float64(v&0xffff) / 65535
}

func rgba8(r, g, b float64) color.NRGBA {
	return color.NRGBA{
		R: uint8(clamp01(r)*255 + 0.5),
		G: uint8(clamp01(g)*255 + 0.5),
		B: uint8(clamp01(b)*255 + 0.5),
		A: 255,
	}
}

// oceanImage draws a bright sky with a few clouds over a turquoise sea.
func oceanImage() image.Image {
	const w, h = 640, 400
	const horizon = 0.44
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	clouds := [][3]float64{{0.24, 0.17, 0.15}, {0.62, 0.11, 0.19}, {0.83, 0.25, 0.11}}
	for y := 0; y < h; y++ {
		fy := float64(y) / float64(h)
		for x := 0; x < w; x++ {
			fx := float64(x) / float64(w)
			var r, g, b float64
			if fy < horizon {
				t := fy / horizon
				r, g, b = lerp(0.26, 0.86, t), lerp(0.55, 0.94, t), lerp(0.92, 1.0, t)
				for _, c := range clouds {
					dx := (fx - c[0]) / c[2]
					dy := (fy - c[1]) / (c[2] * 0.34)
					if d := dx*dx + dy*dy; d < 1 {
						k := (1 - d) * 0.8
						r, g, b = lerp(r, 1, k), lerp(g, 1, k), lerp(b, 1, k)
					}
				}
			} else {
				t := clamp01((fy - horizon) / (1 - horizon))
				r, g, b = lerp(0.08, 0.01, t), lerp(0.62, 0.17, t), lerp(0.74, 0.40, t)
				wave := math.Sin(fx*26+fy*34+math.Sin(fx*9)*2.0)*0.5 + 0.5
				k := (wave - 0.5) * 0.18 * (1 - t*0.6)
				r, g, b = r+k*0.8, g+k, b+k
			}
			img.SetNRGBA(x, y, rgba8(r, g, b))
		}
	}
	return img
}

// cityImage draws a night skyline with lit windows.
func cityImage() image.Image {
	const w, h = 640, 400
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	// night sky: deep indigo at the top to violet near the roofs
	for y := 0; y < h; y++ {
		t := float64(y) / float64(h)
		sky := rgba8(lerp(0.03, 0.20, t), lerp(0.04, 0.10, t), lerp(0.16, 0.34, t))
		for x := 0; x < w; x++ {
			img.SetNRGBA(x, y, sky)
		}
	}
	// stars
	for i := 0; i < 160; i++ {
		x := int(hash01(i*2+1) * (w - 1))
		y := int(hash01(i*2+2) * h * 0.5)
		b := 0.55 + 0.45*hash01(i*3)
		img.SetNRGBA(x, y, rgba8(b, b, b*1.05))
	}
	// buildings with windows
	seed := 7
	for x := 0; x < w; {
		bw := 44 + int(hash01(seed)*42)
		bh := 130 + int(hash01(seed+1)*180)
		top := h - bh
		body := rgba8(0.05+0.03*hash01(seed+2), 0.06, 0.14+0.04*hash01(seed+3))
		for yy := top; yy < h; yy++ {
			for xx := x; xx < x+bw && xx < w; xx++ {
				c := body
				wx, wy := (xx-x-4)%10, (yy-top-6)%12
				if wx >= 0 && wx < 5 && wy >= 0 && wy < 6 && hash01(seed*131+xx*7+yy*13) > 0.45 {
					warm := hash01(seed*17 + xx*3 + yy*5)
					c = rgba8(1.0, 0.70+0.25*warm, 0.35+0.25*warm)
				}
				img.SetNRGBA(xx, yy, c)
			}
		}
		x += bw + 3
		seed += 5
	}
	return img
}

func atoiDefault(s string, def int) int {
	n, err := strconv.Atoi(strings.TrimSpace(s))
	if err != nil {
		return def
	}
	return n
}

func clampInt(v, lo, hi int) int {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

func parsePunch(s string) float64 {
	p, err := strconv.ParseFloat(strings.TrimSpace(s), 64)
	if err != nil || math.IsNaN(p) || math.IsInf(p, 0) || p < 0 {
		return 1
	}
	if p > 5 {
		return 5
	}
	return p
}

func formatDuration(d time.Duration) string {
	if d < time.Millisecond {
		return fmt.Sprintf("%.0f µs", float64(d.Microseconds()))
	}
	return fmt.Sprintf("%.2f ms", float64(d)/float64(time.Millisecond))
}

// resizeToWidth returns a box-filtered copy of img no wider than maxW.
func resizeToWidth(img image.Image, maxW int) *image.NRGBA {
	b := img.Bounds()
	sw, sh := b.Dx(), b.Dy()
	tw := maxW
	if sw < tw {
		tw = sw
	}
	th := int(math.Round(float64(sh) * float64(tw) / float64(sw)))
	if th < 1 {
		th = 1
	}
	dst := image.NewNRGBA(image.Rect(0, 0, tw, th))
	for y := 0; y < th; y++ {
		y0, y1 := y*sh/th, (y+1)*sh/th
		if y1 <= y0 {
			y1 = y0 + 1
		}
		for x := 0; x < tw; x++ {
			x0, x1 := x*sw/tw, (x+1)*sw/tw
			if x1 <= x0 {
				x1 = x0 + 1
			}
			var sr, sg, sb, sa uint64
			for sy := y0; sy < y1; sy++ {
				for sx := x0; sx < x1; sx++ {
					r, g, bl, a := img.At(b.Min.X+sx, b.Min.Y+sy).RGBA()
					sr += uint64(r)
					sg += uint64(g)
					sb += uint64(bl)
					sa += uint64(a)
				}
			}
			n := uint64((x1 - x0) * (y1 - y0))
			dst.Set(x, y, color.RGBA64{
				R: uint16(sr / n), G: uint16(sg / n), B: uint16(sb / n), A: uint16(sa / n),
			})
		}
	}
	return dst
}

func lerp(a, b, t float64) float64 { return a + (b-a)*t }

func clamp01(v float64) float64 {
	if v < 0 {
		return 0
	}
	if v > 1 {
		return 1
	}
	return v
}

// sampleImage draws a procedural sunset so the demo works without an upload.
func sampleImage() image.Image {
	const w, h = 640, 400
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		fy := float64(y) / float64(h)
		for x := 0; x < w; x++ {
			fx := float64(x) / float64(w)
			var r, g, b float64
			if fy < 0.62 {
				t := clamp01(fy / 0.62)
				r = lerp(0.08, 0.98, t*t)
				g = lerp(0.10, 0.46, t*t)
				b = lerp(0.34, 0.22, t)
				// sol
				dx := (fx - 0.67) * 1.9
				dy := (fy - 0.43) * 1.15
				if d := math.Sqrt(dx*dx + dy*dy); d < 0.16 {
					k := clamp01((0.16 - d) / 0.05)
					r, g, b = lerp(r, 1.0, k), lerp(g, 0.88, k), lerp(b, 0.52, k)
				}
			} else {
				t := clamp01((fy - 0.62) / 0.38)
				r, g, b = lerp(0.17, 0.02, t), lerp(0.12, 0.05, t), lerp(0.20, 0.09, t)
				// reflexo do sol na água
				if ww := 0.20 * (1 - t) * (1 - t); ww > 0.005 {
					if d := math.Abs(fx-0.67) / ww; d < 1 {
						k := (1 - d) * (1 - t) * 0.9
						r, g, b = lerp(r, 1.0, k), lerp(g, 0.72, k), lerp(b, 0.38, k)
					}
				}
			}
			img.SetNRGBA(x, y, color.NRGBA{
				R: uint8(clamp01(r)*255 + 0.5),
				G: uint8(clamp01(g)*255 + 0.5),
				B: uint8(clamp01(b)*255 + 0.5),
				A: 255,
			})
		}
	}
	return img
}

func main() {
	addr := flag.String("addr", "127.0.0.1:8787", "endereço HTTP")
	flag.Parse()

	srv := &http.Server{
		Addr:              *addr,
		Handler:           logRequests(newServer().routes()),
		ReadHeaderTimeout: 10 * time.Second,
	}
	log.Printf("BlurHash POC (htmx) em http://%s", *addr)
	log.Fatal(srv.ListenAndServe())
}

func logRequests(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		next.ServeHTTP(w, r)
		log.Printf("%s %s %s", r.Method, r.URL.Path, time.Since(start).Round(time.Microsecond))
	})
}
