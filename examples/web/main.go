// Command web is a small proof of concept (Go + htmx) for the blurhash
// package: upload an image to get its blurhash, watch the blurhash placeholder
// fade into the uploaded image (with a simulated network delay), or paste a
// blurhash to see it decoded. All encoding/decoding happens on the server with
// the library; htmx only swaps HTML fragments.
package main

import (
	"bytes"
	"crypto/rand"
	"embed"
	"encoding/hex"
	"flag"
	"fmt"
	"html/template"
	"image"
	"image/color"
	_ "image/gif"
	"image/jpeg"
	"image/png"
	"log"
	"math"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	bh "github.com/nicolasmmb/blurhash"
)

//go:embed index.html
var assets embed.FS

const (
	maxUploadBytes  = 24 << 20 // 24 MB
	maxDim          = 1024
	minDim          = 8
	previewWidth    = 360  // width of the blurhash placeholder preview
	realMaxWidth    = 1280 // the uploaded image is stored resized to at most this width
	maxStoredImages = 16   // how many uploads the in-memory store keeps
	defaultDelayMs  = 1500
	maxDelayMs      = 10000
)

var tmpl = template.Must(template.ParseFS(assets, "index.html"))

// ---------- in-memory store for uploaded images (used by the fade demo) ----------

type storedImage struct {
	hash     string
	previewW int
	previewH int
	realJPEG []byte
	realW    int
	realH    int
}

// imageStore keeps the last maxStoredImages uploads in memory, keyed by a
// random id, so /real can serve the "real" (non-blurred) image after the
// simulated delay. Uploads are kept as resized JPEG bytes; anything older
// than the last maxStoredImages uploads is evicted.
type imageStore struct {
	mu    sync.Mutex
	items map[string]storedImage
	order []string
}

func newImageStore() *imageStore {
	return &imageStore{items: make(map[string]storedImage)}
}

func newID() string {
	var b [8]byte
	if _, err := rand.Read(b[:]); err != nil {
		return strconv.FormatInt(time.Now().UnixNano(), 36)
	}
	return hex.EncodeToString(b[:])
}

func (s *imageStore) put(it storedImage) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	id := newID()
	for {
		if _, exists := s.items[id]; !exists {
			break
		}
		id = newID()
	}
	s.items[id] = it
	s.order = append(s.order, id)
	for len(s.order) > maxStoredImages {
		oldest := s.order[0]
		s.order = s.order[1:]
		delete(s.items, oldest)
	}
	return id
}

func (s *imageStore) get(id string) (storedImage, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	it, ok := s.items[id]
	return it, ok
}

func (s *imageStore) count() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.items)
}

// ---------- server ----------

type server struct {
	store *imageStore
}

func newServer() *server { return &server{store: newImageStore()} }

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

// fadeData is everything the "fade on load" fragment needs.
type fadeData struct {
	ID             string
	Delay          int
	DelayStr       string
	PreviewW       int
	PreviewH       int
	PlaceholderURL string // blurhash placeholder (decoded by /img)
	RealURL        string // uploaded image, delivered after Delay ms
	RealLink       string // same image without delay (opens in a new tab)
}

type encodeResult struct {
	Err        string
	Hash       string
	X, Y       int
	Len        int
	Elapsed    string
	SrcW, SrcH int
	Fade       fadeData
}

type decodeResult struct {
	Err      string
	Hash     string
	X, Y     int
	W, H     int
	PunchStr string
	Elapsed  string
}

func newNonce() string { return strconv.FormatInt(time.Now().UnixNano(), 36) }

func makeFade(id string, it storedImage, delay int, nonce string) fadeData {
	return fadeData{
		ID:             id,
		Delay:          delay,
		DelayStr:       formatDelay(delay),
		PreviewW:       it.previewW,
		PreviewH:       it.previewH,
		PlaceholderURL: fmt.Sprintf("/img?hash=%s&w=%d&h=%d&punch=1", url.QueryEscape(it.hash), it.previewW, it.previewH),
		RealURL:        fmt.Sprintf("/real?id=%s&delay=%d&v=%s", id, delay, nonce),
		RealLink:       fmt.Sprintf("/real?id=%s&delay=0", id),
	}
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

	file, _, err := r.FormFile("image")
	if err != nil {
		fail(fmt.Errorf("escolha uma imagem (PNG, JPEG ou GIF) para gerar o hash"))
		return
	}
	defer file.Close()
	img, _, err := image.Decode(file)
	if err != nil {
		fail(fmt.Errorf("formato de imagem não reconhecido: %v", err))
		return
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

	// The uploaded picture is stored server-side (resized to at most
	// realMaxWidth px wide, JPEG) so /real can deliver it after the simulated
	// delay whenever the fade is (re)played.
	real := resizeToWidth(img, realMaxWidth)
	var jpg bytes.Buffer
	if err := jpeg.Encode(&jpg, real, &jpeg.Options{Quality: 85}); err != nil {
		fail(err)
		return
	}
	thumb := resizeToWidth(real, previewWidth)
	it := storedImage{
		hash:     hash,
		previewW: thumb.Bounds().Dx(),
		previewH: thumb.Bounds().Dy(),
		realJPEG: jpg.Bytes(),
		realW:    real.Bounds().Dx(),
		realH:    real.Bounds().Dy(),
	}
	id := s.store.put(it)

	res.Hash = hash
	res.Len = len(hash)
	res.Elapsed = formatDuration(elapsed)
	res.Fade = makeFade(id, it, defaultDelayMs, newNonce())
	s.renderEncode(w, res)
}

// handleFade re-renders the "fade on load" area for a stored upload with a new
// nonce (so the browser really reloads the image) and the requested delay.
func (s *server) handleFade(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	delay := clampInt(atoiDefault(q.Get("delay"), defaultDelayMs), 0, maxDelayMs)
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	it, ok := s.store.get(q.Get("id"))
	if !ok {
		_, _ = fmt.Fprint(w, `<div class="alert err">imagem expirada (o servidor guarda só os últimos 16 envios) — envie a imagem de novo.</div>`)
		return
	}
	_ = tmpl.ExecuteTemplate(w, "fade_area", makeFade(q.Get("id"), it, delay, newNonce()))
}

// handleReal serves the uploaded image after an artificial server-side delay,
// simulating a slow network so the blurhash placeholder is visible first.
func (s *server) handleReal(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	it, ok := s.store.get(q.Get("id"))
	if !ok {
		http.Error(w, "unknown or expired image id", http.StatusNotFound)
		return
	}
	delay := clampInt(atoiDefault(q.Get("delay"), 0), 0, maxDelayMs)
	if delay > 0 {
		timer := time.NewTimer(time.Duration(delay) * time.Millisecond)
		defer timer.Stop()
		select {
		case <-timer.C:
		case <-r.Context().Done():
			return
		}
	}
	w.Header().Set("Content-Type", "image/jpeg")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write(it.realJPEG)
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

/* ---------- helpers ---------- */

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

func formatDelay(ms int) string {
	if ms >= 1000 {
		return fmt.Sprintf("%.1f s", float64(ms)/1000)
	}
	return fmt.Sprintf("%d ms", ms)
}

// resizeToWidth returns a box-filtered copy of img no wider than maxW, keeping
// the aspect ratio.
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
