# blurhash

[![CI](https://github.com/nicolasmmb/blurhash/actions/workflows/ci.yml/badge.svg)](https://github.com/nicolasmmb/blurhash/actions/workflows/ci.yml)

**English** | [Português (Brasil)](README.pt-BR.md)

A complete [BlurHash](https://blurhash.com) implementation in **pure Go, no CGO**:

- **Encode** — image → blurhash string (`Encode`, `Encoder`).
- **Decode** — blurhash string → image (`Decode`, `DecodePunch`, `DecodeInto`, `Decoder`).
- **Optional SIMD** — on `amd64` built with `GOEXPERIMENT=simd` it uses the Go team's experimental `simd/archsimd` package (AVX2 + FMA); everywhere else it uses portable scalar Go kernels with a separable DCT, `float32`, lookup tables and row parallelism.
- **Reference-compatible** — the generated hash is byte-for-byte identical to `bbrks/go-blurhash`; decoded pixels differ by at most 1 level per channel.
- **Fast** — 11–47× faster than `bbrks` for encoding (up to 211× at 9×9) and 32–67× faster than `buckket`; 8–10× faster than `bbrks` for decoding. See [Performance](#performance).

Repository: <https://github.com/nicolasmmb/blurhash>

---

## Contents

- [Installation](#installation)
- [Quick start](#quick-start)
- [Usage examples](#usage-examples)
- [API](#api)
- [Performance](#performance)
- [SIMD, explained simply](#simd-explained-simply)
- [Quality and tests](#quality-and-tests)
- [Repository layout](#repository-layout)
- [Limitations and notes](#limitations-and-notes)

---

## Installation

```sh
go get github.com/nicolasmmb/blurhash@latest
```

Requirements:

- **Go 1.21+** for the library itself (standard library only, works with `CGO_ENABLED=0`).
- **Optional SIMD (amd64)**: Go 1.26+ built with `GOEXPERIMENT=simd` and a CPU with AVX2 + FMA. Without that the library still compiles and simply uses the scalar path. On `arm64` there is no vector path today (the `simd/archsimd` package is amd64-only).

---

## Quick start

```go
package main

import (
	"fmt"
	"image"
	"image/png"
	"os"

	_ "image/jpeg" // register the JPEG decoder
	bh "github.com/nicolasmmb/blurhash"
)

func main() {
	// --- Encode: image -> string ---
	f, err := os.Open("photo.jpg")
	if err != nil {
		panic(err)
	}
	defer f.Close()
	img, _, err := image.Decode(f)
	if err != nil {
		panic(err)
	}

	hash, err := bh.Encode(img, 4, 3) // 4x3 components is the usual default
	if err != nil {
		panic(err)
	}
	fmt.Println(hash) // e.g. "L6PZfSi_.AyE_3t7t7R**0o#DgR4"

	// --- Decode: string -> image ---
	placeholder, err := bh.Decode(hash, 32, 32) // *image.RGBA, 32x32
	if err != nil {
		panic(err)
	}
	out, err := os.Create("placeholder.png")
	if err != nil {
		panic(err)
	}
	defer out.Close()
	if err := png.Encode(out, placeholder); err != nil {
		panic(err)
	}
}
```

---

## Usage examples

Every snippet below compiles as is. The runnable, test-verified versions live in
[`example_test.go`](example_test.go).

### 1. Hash an image file (JPEG/PNG/GIF)

```go
func hashFile(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()

	img, _, err := image.Decode(f)
	if err != nil {
		return "", err
	}
	return bh.Encode(img, 4, 3)
}
```

`Encode` accepts any `image.Image`. It has fast paths for `*image.NRGBA`,
`*image.RGBA`, `*image.Gray`, `*image.Gray16`, `*image.NRGBA64`, `*image.RGBA64`,
`*image.YCbCr` and `*image.Paletted`; other types go through a generic `At` path.

### 2. Decode and save as PNG

```go
img, err := bh.Decode("L6PZfSi_.AyE_3t7t7R**0o#DgR4", 64, 32)
if err != nil {
	panic(err)
}

var buf bytes.Buffer
if err := png.Encode(&buf, img); err != nil { // *image.RGBA is a regular image.Image
	panic(err)
}
os.WriteFile("placeholder.png", buf.Bytes(), 0o644)
```

### 3. Decode straight into an existing canvas (no allocation)

```go
canvas := image.NewRGBA(image.Rect(0, 0, 64, 32)) // or *image.NRGBA
if err := bh.DecodeInto(canvas, hash, 1); err != nil {
	panic(err)
}
```

`DecodeInto` accepts any `draw.Image`. `*image.RGBA` and `*image.NRGBA` are
filled directly; other types go through a temporary image.

### 4. Punch: control the placeholder contrast

```go
flat, _ := bh.DecodePunch(hash, 32, 32, 0)     // average colour only (DC only)
normal, _ := bh.DecodePunch(hash, 32, 32, 1)   // default
contrast, _ := bh.DecodePunch(hash, 32, 32, 2) // more contrast
```

`punch` scales the AC components: `0` flattens the image to its average colour,
`1` is the default and larger values increase contrast. It does not affect the DC term.

### 5. Reuse `Encoder` / `Decoder` in batches

```go
enc := bh.NewEncoder() // the zero value is ready to use
enc.Workers = 4        // 1 = sequential; < 1 = runtime.GOMAXPROCS(0)

for _, img := range images {
	hash, err := enc.Encode(img, 4, 3) // reuses tables and buffers
	...
}

dec := bh.NewDecoder()
dec.Workers = 4
canvas := image.NewRGBA(image.Rect(0, 0, 64, 32))
for _, h := range hashes {
	if err := dec.DecodeInto(canvas, h, 1); err != nil { // no image allocation
		...
	}
}
```

`Encoder` and `Decoder` are **not** safe for concurrent use by multiple
goroutines (use one per goroutine). The package-level functions (`Encode`,
`Decode`, `DecodePunch`, `DecodeInto`) use `sync.Pool` internally and are safe
for concurrent use.

### 6. Validate hashes and handle errors

```go
x, y, err := bh.Components(hash) // how many X and Y components the hash has
if err != nil {
	// errors are wrapped with %w: use errors.Is
	if errors.Is(err, bh.ErrInvalidHash) {
		fmt.Println("malformed hash")
	}
}

if !bh.IsValid(hash) {
	fmt.Println("invalid hash")
}

_, err = bh.Decode(hash, 0, 32)
fmt.Println(errors.Is(err, bh.ErrInvalidDimensions)) // true
```

Sentinel errors: `ErrInvalidComponents`, `ErrInvalidDimensions`,
`ErrInvalidHash`, `ErrInvalidPunch`, `ErrNilImage` — always check with `errors.Is`.

### 7. Serving placeholders from an HTTP handler

```go
func placeholderHandler(w http.ResponseWriter, r *http.Request) {
	hash := r.URL.Query().Get("hash")
	img, err := bh.Decode(hash, 64, 40) // ~10 µs to decode 64x40
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	w.Header().Set("Content-Type", "image/png")
	w.Header().Set("Cache-Control", "public, max-age=3600")
	_ = png.Encode(w, img)
}
```

Decoding is cheap enough (64×40 in ~10 µs) to render placeholders on demand and
cache them by hash; for high request rates, keep one `Decoder` per worker and
use `DecodeInto`.

### 8. Runnable examples (`go doc` / `go test`)

```sh
go test -run Example -v .     # runs the 10 examples and checks their output
go doc github.com/nicolasmmb/blurhash
```

| Example | Shows |
|---|---|
| `ExampleEncode` | encoding a 64×48 gradient with 4×3 components, hash components and length |
| `ExampleEncode_components` | hash length for 1×1 (6), 4×3 (28) and 9×9 (166) |
| `ExampleDecode` | decoding a known hash: bounds, opacity and center pixel |
| `ExampleDecodePunch` | `punch` 0 (average colour) vs 2 (more contrast) |
| `ExampleDecodeInto` | reusing the same canvas for two hashes |
| `ExampleEncoder` | reusing an `Encoder` with `Workers = 4` |
| `ExampleDecoder` | reusing a `Decoder` with `DecodeInto` |
| `ExampleComponents` | `Components`, `IsValid` and `errors.Is(err, ErrInvalidHash)` |
| `ExampleDecode_png` | `*image.RGBA` going straight into `png.Encode` |
| `ExampleEncode_error` | `ErrInvalidComponents` and `ErrInvalidDimensions` |

---

## API

```go
// Package-level functions (safe for concurrent use; they use sync.Pool).
func Encode(img image.Image, xComponents, yComponents int) (string, error)
func Decode(hash string, width, height int) (*image.RGBA, error)
func DecodePunch(hash string, width, height int, punch float64) (*image.RGBA, error)
func DecodeInto(dst draw.Image, hash string, punch float64) error
func Components(hash string) (x, y int, err error)
func IsValid(hash string) bool

// Reusable values (not safe for concurrent use by multiple goroutines).
type Encoder struct {
	Workers int // < 1 = runtime.GOMAXPROCS(0); 1 = sequential
}
func NewEncoder() *Encoder
func (e *Encoder) Encode(img image.Image, xComponents, yComponents int) (string, error)

type Decoder struct {
	Workers int // < 1 = runtime.GOMAXPROCS(0); 1 = sequential
}
func NewDecoder() *Decoder
func (d *Decoder) Decode(hash string, width, height int) (*image.RGBA, error)
func (d *Decoder) DecodePunch(hash string, width, height int, punch float64) (*image.RGBA, error)
func (d *Decoder) DecodeInto(dst draw.Image, hash string, punch float64) error

// Constants and sentinel errors.
const MinComponents = 1
const MaxComponents = 9
var ErrInvalidComponents, ErrInvalidDimensions, ErrInvalidHash, ErrInvalidPunch, ErrNilImage
```

Rules and semantics:

| Item | Behaviour |
|---|---|
| X/Y components | `1..9` per axis; anything else returns `ErrInvalidComponents` (`Encode`, `Encoder.Encode`) |
| Decode dimensions | `width > 0` and `height > 0`; otherwise `ErrInvalidDimensions` |
| `punch` | finite and `>= 0`; `NaN`, `Inf` or negative → `ErrInvalidPunch` |
| Invalid hash | wrong length, invalid size flag or characters outside base83 → `ErrInvalidHash` |
| Alpha | ignored, as in the reference: straight sRGB colours are used (`*image.RGBA`/`RGBA64` are un-premultiplied first); output is always opaque (alpha 255) |
| Output image | `Decode`/`DecodePunch` return `*image.RGBA` (assignable to `image.Image`) |
| Empty / `nil` image | `ErrNilImage` |

---

## Performance

What makes it fast:

1. **Separable DCT** — instead of `O(W·H·nx·ny)` like the reference implementations, encoding applies the 1D transform along X per row (`O(W·nx)`) and then folds the rows into Y (`O(nx·ny)` per row). Decoding folds Y into the component colours once per row (`O(nx·ny)`) and evaluates X with `O(nx)` per pixel.
2. **Row kernels** (`kernels_scalar.go`) unrolled 4× for encoding and accumulating rows for decoding, all in `float32`. On `amd64` with `GOEXPERIMENT=simd` and AVX2+FMA, the same loops use `simd/archsimd` (`Float32x8`, `MulAdd`) in `kernels_amd64_simd.go`. There is no hand-written assembly.
3. **`float32` on the hot path** with `cos` tables in float32; the final sum across rows is done in float64, which keeps the hash identical to the reference.
4. **Lookup tables** — `sRGB → linear` (256 entries) for encoding; `linear → sRGB` (16384 entries, built once with `sync.OnceValue`) for decoding.
5. **Row parallelism** with goroutines (automatic above 32k pixels; controlled by `Workers`). Small images run sequentially with no overhead.
6. **Direct pixel access** for the common image types, generic `At` fallback for the rest.
7. **Pools and reuse** — package functions use `sync.Pool`; `Encoder`/`Decoder` reuse tables, row buffers and output buffers.

### Gain summary

| Comparison | Encode | Decode |
|---|---|---|
| **vs `bbrks/go-blurhash`** (same run) | **11–47×** on amd64 (1080p 4×3: 34.4×; 4K: 46.9×); up to **211×** at 9×9; 14–55× on arm64 Linux; 20–79× on a local M2 | **8–10×** on amd64 (1080p: 10.1×); 11.1× on arm64 Linux; 14.5× on a local M2 |
| **vs `buckket/go-blurhash`** | **32–67×** on amd64 (1080p: 67.2×); up to **216×** at 9×9; 46–130× on arm64 Linux; 56–155× on a local M2 | **124–147×** on amd64 (1080p: 146.6×); 172× on arm64 Linux; 219× on a local M2 |
| **SIMD vs scalar (row kernel)** | **8.7–8.8×** (AVX2+FMA, amd64) | **19.8–26.4×** (AVX2+FMA, amd64) |
| **SIMD vs scalar (end to end, amd64)** | **3.1×** (1080p 4×3) | **3.0×** (1080p) |

### Row kernels (1920 px row, single line, no goroutines or I/O)

| Platform | Kernel | vector | scalar | speedup |
|---|---|---:|---:|---:|
| amd64 AVX2+FMA (`archsimd`, `ubuntu-latest` runner) | Encode, 4 comp. | 736 ns | 6.43 µs | **8.7×** |
| | Encode, 9 comp. | 1.60 µs | 14.0 µs | **8.8×** |
| | Decode, 4 comp. | 894 ns | 17.7 µs | **19.8×** |
| | Decode, 9 comp. | 1.85 µs | 48.7 µs | **26.4×** |
| arm64 NEON (branch `exp/neon-arm64`, **not on `main`**) | Encode, 4 / 9 comp. | 1.16 / 2.62 µs | 4.29 / 9.65 µs | 3.7× |
| | Decode, 4 / 9 comp. | 1.32 / 2.75 µs | 5.46 / 12.6 µs | 4.1–4.6× |

### End to end — 1080p 4×3 (same run)

| Platform | mine | `Workers=1` | bbrks | buckket | vs bbrks | vs buckket |
|---|---:|---:|---:|---:|---:|---:|
| **amd64 runner (AVX2)**, encode | **1.32 ms** | 4.06 ms | 45.2 ms | 88.4 ms | **34.4×** | **67.2×** |
| **amd64 runner (AVX2)**, decode | **4.61 ms** | 14.0 ms | 46.5 ms | 675 ms | **10.1×** | **146.6×** |
| arm64 Linux runner, encode | 2.61 ms | 10.5 ms | 37.0 ms | 119 ms | 14.2× | 45.6× |
| arm64 Linux runner, decode | 4.68 ms | 15.6 ms | 52.1 ms | 805 ms | 11.1× | 172.2× |
| Apple M2 Pro (local), encode | 1.49 ms | 7.56 ms | 29.7 ms | 83.4 ms | 19.9× | 56.0× |
| Apple M2 Pro (local), decode | 2.45 ms | 11.5 ms | 35.5 ms | 535 ms | 14.5× | 218.7× |

Other points on the amd64 runner (same run): **9×9 1080p encode 2.07 ms vs 437 ms = 211×**; **4K encode 5.06 ms vs 237 ms = 47×**; decode 256² 173 µs vs 1.39 ms = 8.0×; decode 32² 13.6 µs vs 24.4 µs = 1.8×. Allocations: `Encode` ~1.3–4.0 kB (23 allocs); `Decode` is essentially the output image buffer (24–25 allocs); `DecodeInto` with a reused `Decoder` allocates ~1–17 kB per call.

### How the amd64 SIMD path evolved (AVX2+FMA runner)

| Version | Encode row nx=4 | Decode row nx=4 | Encode 1080p 4×3 | Decode 1080p |
|---|---:|---:|---:|---:|
| Scalar (fallback / base) | 6.43 µs | 17.7 µs | 4.06 ms | 14.0 ms |
| SIMD with `LoadFloat32x8Slice` (first try) | 7.20 µs | 2.56 µs | 4.32 ms | 6.41 ms |
| **SIMD with `*[8]float32` pointers (final)** | **736 ns** | **894 ns** | **1.32 ms** | **4.61 ms** |

The first version paid a bounds check on every access (`LoadFloat32x8Slice`/`StoreSlice`), which left the encode loop with ~150 instructions per 16-element block and only 1.2× over scalar. Switching to `LoadFloat32x8`/`Store` on `*[8]float32` obtained via `unsafe.Pointer` (always `base + offset`, with the 8-float window inside the allocation so `-race`'s checkptr accepts it) took the encode kernel from 7.20 µs to **736 ns** (9.8×). The `unsafe` code is confined to `kernels_amd64_simd.go`.

### Full data and reproduction

- [`benchmarks/SUMMARY.md`](benchmarks/SUMMARY.md) — consolidated final data (all platforms, kernels, progression and gain levels).
- [`benchmarks/`](benchmarks/) — raw `go test -bench` output from the GitHub Actions runners (latest run).
- Runner: [GitHub Actions run 52572894902](https://github.com/nicolasmmb/blurhash/actions/runs/52572894902) (Go 1.26.12).

```sh
go test -bench . -benchtime=1s        # comparative benchmarks (bbrks/buckket are test-only dependencies)
go test -run '^$' -bench 'Rows' .     # vector vs scalar kernels (amd64 + GOEXPERIMENT=simd)
./scripts/test-alpine.sh --bench      # Alpine suite + AVX2 validation under QEMU + benchmarks (arm64)
```

CI runners are shared and noisy (the `bbrks` encode 1080p time varied 42–45 ms between runs); always compare within the same run.

---

## SIMD, explained simply

### Where the time goes

BlurHash boils an image down to a small grid of cosine-weighted averages and can
rebuild a blurry image from that grid. Two loops do almost all the work:

- **Encode, per image row:** for each component `i`, multiply the row's pixels by
  `cos(i·π·x/width)` and add them up (for R, G and B separately).
- **Decode, per image row:** for each pixel `x`, multiply the component colours by
  `cos(i·π·x/width)` and add them up.

Both loops are the same kind of work: *multiply a list of floats by a table of
cosines and sum the results*. That is exactly what SIMD (Single Instruction,
Multiple Data) does well: one CPU instruction adds or multiplies 4 or 8 floats at
once instead of one.

### What this repository uses

There is only one SIMD file: [`kernels_amd64_simd.go`](kernels_amd64_simd.go).
It is compiled **only** when the build is for `amd64` **and** `GOEXPERIMENT=simd`
is set. It uses the Go team's experimental `simd/archsimd` package, with 8-wide
float vectors (`Float32x8`), which compile to AVX2 + FMA instructions. No
hand-written assembly is involved.

Everything else uses the portable Go kernels in
[`kernels_scalar.go`](kernels_scalar.go), which do the same arithmetic one float
at a time.

### Which path runs? (decided for each row)

1. **Was the SIMD file compiled in?** (`amd64` + `GOEXPERIMENT=simd`). If not →
   scalar, done.
2. **Does this CPU have AVX2 and FMA?** Checked once at startup with
   `archsimd.X86.AVX2() && archsimd.X86.FMA()`. If not → scalar.
3. **Is the row at least 8 pixels wide?** If not → scalar (keeps tiny images simple).
4. Otherwise the vector kernel runs. The last 0–7 pixels of a row, when the width
   is not a multiple of 8, are still handled by scalar code.

Parallelism (`Workers`) is a separate thing: it splits rows across CPU cores, and
works the same for the scalar and the vector kernels.

### What SIMD buys, and what it does not

| Layer | Scalar | AVX2+FMA | Speedup |
|---|---:|---:|---:|
| Row kernel, encode (4 components) | 6.43 µs | **736 ns** | **8.7×** |
| Row kernel, decode (4 components) | 17.7 µs | **894 ns** | **19.8×** |
| Whole encode, 1080p 4×3 | 4.06 ms | **1.32 ms** | **3.1×** |
| Whole decode, 1080p | 14.0 ms | **4.61 ms** | **3.0×** |

The kernels get 8.7–26.4× faster, but the whole operation gets about 3× faster:
reading and converting pixels, the sRGB lookup table and writing the output image
are scalar work that SIMD here does not touch (and multiple cores already hide
part of the kernel time).

On an Apple Silicon Mac (arm64) the `archsimd` package does not exist in Go
1.26, so the numbers there are scalar throughout. The large gains over the other
libraries on arm64 come from the algorithm (separable DCT, lookup tables,
`float32`, parallelism), not from SIMD.

### Which code runs on which platform

| Build | Row kernel used |
|---|---|
| `amd64` + `GOEXPERIMENT=simd` + CPU with AVX2+FMA | `kernels_amd64_simd.go` (`simd/archsimd`) |
| `amd64` + `GOEXPERIMENT=simd` + CPU without AVX2/FMA | scalar (runtime check) |
| `amd64` without `GOEXPERIMENT=simd` | scalar |
| `arm64` (Linux or macOS, with or without the experiment) | scalar |
| any other architecture | scalar |

To try the AVX2 path yourself:

- On a real x86_64 machine with AVX2: `GOEXPERIMENT=simd go test ./...` and
  `GOEXPERIMENT=simd go test -run '^$' -bench 'Rows' .`
- On Apple Silicon: `./scripts/test-alpine.sh` runs the amd64 test binary under
  `qemu-x86_64-static -cpu max`, which exposes AVX2+FMA; the log prints
  `vector kernels active: true`. Performance under QEMU is not meaningful (it
  emulates each AVX instruction in software), so use it only for correctness.

### Three lessons that shaped the code

- **Slice helpers are checked.** `archsimd`'s `LoadFloat32x8Slice` and
  `StoreSlice` do a bounds check on every access. That made the first version of
  the encode kernel only 1.2× faster than scalar despite the vector math. Loading
  and storing through `*[8]float32` pointers removed the checks and took the
  encode kernel to 9.8× over scalar.
- **Pointers must stay inside the allocation.** `go test -race` enables
  `checkptr`, which rejects pointer arithmetic that lands outside the underlying
  array. The kernels therefore always compute `base + offset` (never advancing a
  pointer past the end), which keeps `-race` clean.
- **NEON was tried and dropped.** Hand-written arm64 NEON assembly worked
  (3.7–4.6× faster row kernels, 1.5–2.6× end to end on an M2), but we chose to
  keep only the Go team's experimental package to limit maintenance cost. It is
  preserved in the local branch `exp/neon-arm64` in case `archsimd` adds arm64.

The SIMD path costs ~120 lines in one file, one CPU feature check per process and
one predictable branch per row. If AVX2/FMA is missing, or the experiment is not
enabled, the library builds and runs exactly the same, just scalar.

---

## Quality and tests

- **Encode is byte-for-byte identical** to `bbrks/go-blurhash` for every component
  combination from 1×1 to 9×9 across 11 image types/shapes (NRGBA opaque and with
  alpha, RGBA, Gray, Gray16, NRGBA64, YCbCr 4:2:0 and 4:4:4, Paletted, CMYK on the
  generic path), sizes from 1×1 to 257×129, including `SubImage` with non-zero bounds.
- **Decode differs by at most 1 level per channel** from `bbrks/go-blurhash`.
- **Fuzz**: `FuzzDecode` ran 5.7 million executions without a panic (it found and
  fixed an out-of-range index in the DC field when the 4-character base83 value
  exceeds 2²⁴).
- **Vector kernels** (`kernels_test.go`): compared against the scalar kernels for
  every width from 1 to 1000 (all block remainders) and all component counts 1..9,
  plus full encode/decode with and without vectorization (`forceScalarKernels`),
  requiring identical hashes and decode difference ≤ 1. Skipped automatically
  where the `archsimd` path is not compiled or the CPU lacks AVX2+FMA.
- **Concurrency**: `go test -race` passes, including concurrent use of the
  package-level functions.
- **AVX2 path executed for real**: `vector kernels active: true` on the
  `ubuntu-latest` runner (real AVX2+FMA, `-race` with checkptr) and under
  `qemu-x86_64-static -cpu max` on Alpine (full suite + `-d=checkptr` + the
  vector-vs-scalar tests).
- **Memory notes**: a reusable `Decoder` keeps row buffers (`3·w·4` bytes per
  worker, ~0.5 MB for 4K with 10 workers) on top of the cosine tables;
  package-level `Encode`/`Decode` use `sync.Pool` and may keep those buffers
  around at the largest size seen so far.

```sh
go test ./...                                 # unit, example and reference-compatibility tests
go test -race ./...
go test -run '^$' -fuzz FuzzDecode -fuzztime=15s
go test -run '^$' -bench 'Rows' .             # vector vs scalar kernels (amd64 + GOEXPERIMENT=simd)

# amd64 build with the SIMD experiment (needs an AVX2+FMA CPU to exercise the kernels)
GOARCH=amd64 GOEXPERIMENT=simd go vet ./...
GOARCH=amd64 GOEXPERIMENT=simd go test -c -o /tmp/bh_amd64.test . && /tmp/bh_amd64.test
```

### GitHub Actions

[`.github/workflows/ci.yml`](.github/workflows/ci.yml) runs on every push/PR (and
on `workflow_dispatch`):

- **`test`** — `ubuntu-latest` with `GOEXPERIMENT=simd` (+ `-race`), `ubuntu-latest`
  without the experiment (scalar fallback), `ubuntu-24.04-arm` and `macos-latest`
  (arm64). The amd64 SIMD job logs `vector kernels active: true`.
- **`benchmark`** — `ubuntu-latest` (amd64, AVX2+FMA), `ubuntu-24.04-arm` and
  `macos-latest` run `go test -bench . -benchtime=1s`; the raw output goes to the
  run's **job summary** and to the `bench-<runner>` artifacts (30 days). A copy of
  the latest run is in [`benchmarks/`](benchmarks/).

### Alpine (Docker) tests and AVX2 validation

[`scripts/test-alpine.sh`](scripts/test-alpine.sh) builds static test binaries
(`CGO_ENABLED=0`), runs the suite on a minimal `alpine:3.22` image and validates
the amd64 vector path under QEMU; the [`Dockerfile`](Dockerfile) does the same in
two stages (`golang:1.26-alpine` → `alpine:3.22`):

```sh
./scripts/test-alpine.sh          # tests (native arm64, amd64 fallback, amd64 AVX2 via QEMU)
./scripts/test-alpine.sh --bench  # + comparative benchmarks on native arm64

docker build -t blurhash-alpine . && docker run --rm blurhash-alpine
docker build --platform linux/amd64 --build-arg GOEXPERIMENT=simd -t blurhash-alpine-amd64 . \
  && docker run --rm --platform linux/amd64 blurhash-alpine-amd64
```

The QEMU run validates that the AVX2 kernels produce the same results as scalar
(including byte-identical hashes against `bbrks`); it does not measure speed.

---

## Repository layout

| File | Contents |
|---|---|
| `blurhash.go` | package docs, errors, base83, `Components`, `IsValid` |
| `srgb.go` | sRGB↔linear conversions and lookup tables |
| `source.go` | per-image-type row reading and conversion to linear light |
| `encode.go` | `Encoder`, parallel separable DCT, quantisation and hash assembly |
| `decode.go` | `Decoder`, parsing, cosine tables, parallel rendering |
| `kernels_scalar.go` | scalar row kernels (fallback and test reference) |
| `kernels_amd64_simd.go` | AVX2+FMA kernels using `simd/archsimd` (`amd64 && goexperiment.simd`) |
| `kernels_generic.go` | scalar dispatch for everything else (including arm64) |
| `example_test.go` | 10 runnable examples checked by `go test` |
| `compat_test.go` | compatibility with `bbrks` and `buckket` (hashes and pixels) |
| `blurhash_test.go` | errors, punch, sub-images, concurrency, determinism, fuzz |
| `kernels_test.go` / `bench_kernels_test.go` | vector-vs-scalar equivalence and kernel benchmarks |
| `bench_test.go` | comparative benchmarks (`Encode`, `Decode`, `DecodeInto`) |
| `benchmarks/` | raw runner output + consolidated `SUMMARY.md` |
| `Dockerfile` | multi-stage build (`golang:1.26-alpine` → `alpine:3.22`) to run the tests |
| `scripts/test-alpine.sh` | Alpine suite + QEMU AVX2 validation + optional benchmarks |
| `.github/workflows/ci.yml` | CI: tests (amd64 SIMD+race, amd64 scalar, arm64 Linux, macOS arm64) and benchmarks with artifacts |

---

## Limitations and notes

- BlurHash carries no alpha; decoded images are always opaque (alpha 255).
- `Decode` returns `*image.RGBA` (opaque); assign it to `image.Image` if needed.
- Valid X/Y components are `1..9`; hashes outside the base83 format return `ErrInvalidHash`.
- Cosine tables and buffers are proportional to the image width (and height for
  Y); a 4K image uses a few MB in a reusable `Encoder`/`Decoder`.
- On `arm64` there is no SIMD path today (the `archsimd` package is amd64-only).
- Test-only dependencies (`bbrks/go-blurhash` and `buckket/go-blurhash`) are
  never imported by the library itself; it depends only on the standard library.
- `kernels_amd64_simd.go` uses `unsafe` pointer arithmetic (`base + offset`) to
  avoid the per-access bounds checks of `archsimd`'s slice helpers; it is covered
  by the vector-vs-scalar tests and by `-race`/checkptr.
