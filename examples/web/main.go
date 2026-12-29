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
