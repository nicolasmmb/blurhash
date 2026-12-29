# Benchmarks — dados finais consolidados

Saída bruta de `go test -bench . -benchtime=1s` nos runners do GitHub Actions
(run [52572894902](https://github.com/nicolasmmb/blurhash/actions/runs/52572894902), Go 1.26.12)
e no Mac local (Go 1.26.3, commit `829af36`). Runners são compartilhados e ruidosos
(variação de 5–10% entre runs); compare sempre dentro da mesma run.

Arquivos brutos: `github-actions-linux-amd64-simd.txt`, `github-actions-linux-arm64.txt`,
`github-actions-macos-arm64.txt`.


## 1. Kernels de linha: vetorial vs escalar (1920 px, 1 linha, sem goroutines/I-O)

| Plataforma | Kernel | vetorial | escalar | ganho |
|---|---|---:|---:|---:|
| amd64 AVX2+FMA (`archsimd`) | Encode, 4 comp. | 736 ns | 6,43 µs | **8,7×** |
| amd64 AVX2+FMA (`archsimd`) | Encode, 9 comp. | 1,60 µs | 14,0 µs | **8,8×** |
| amd64 AVX2+FMA (`archsimd`) | Decode, 4 comp. | 894 ns | 17,7 µs | **19,8×** |
| amd64 AVX2+FMA (`archsimd`) | Decode, 9 comp. | 1,85 µs | 48,7 µs | **26,4×** |

NEON arm64 (assembly próprio, branch `exp/neon-arm64`, medido no M2 Pro; **não está no `main`**):

| Plataforma | Kernel | vetorial | escalar | ganho |
|---|---|---:|---:|---:|
| arm64 NEON (M2 Pro) | Encode, 4 comp. | 1,16 µs | 4,29 µs | 3,7× |
| arm64 NEON (M2 Pro) | Encode, 9 comp. | 2,62 µs | 9,65 µs | 3,7× |
| arm64 NEON (M2 Pro) | Decode, 4 comp. | 1,32 µs | 5,46 µs | 4,1× |
| arm64 NEON (M2 Pro) | Decode, 9 comp. | 2,75 µs | 12,6 µs | 4,6× |

## 2. Ponta a ponta por plataforma

`mine` = paralelo (GOMAXPROCS), `seq` = `Workers=1`, `reuse` = `DecodeInto` num `Decoder` reutilizado.


### GitHub `ubuntu-latest` (amd64, 4 vCPUs, AVX2+FMA)

| Caso | mine | seq | reuse | bbrks | buckket | vs bbrks | vs buckket |
|---|---:|---:|---:|---:|---:|---:|---:|
| Encode 1080p 4x3 | 1,32 ms | 4,06 ms | — | 45,22 ms | 88,40 ms | **34,4×** | **67,2×** |
| Encode 1080p 9x9 | 2,07 ms | 6,18 ms | — | 436,79 ms | 448,71 ms | **210,7×** | **216,4×** |
| Encode 4K 4x3 | 5,06 ms | 15,72 ms | — | 237,47 ms | 336,61 ms | **46,9×** | **66,5×** |
| Decode 1080p | 4,61 ms | 13,99 ms | 3,90 ms | 46,53 ms | 675,47 ms | **10,1×** | **146,6×** |
| Decode 256x256 | 173,4 µs | 473,8 µs | 155,2 µs | 1,39 ms | 21,43 ms | **8,0×** | **123,6×** |
| Decode 32x32 | 13,6 µs | 13,3 µs | 12,7 µs | 24,4 µs | 365,2 µs | **1,8×** | **26,9×** |

### GitHub `ubuntu-24.04-arm` (arm64, 4 vCPUs)

| Caso | mine | seq | reuse | bbrks | buckket | vs bbrks | vs buckket |
|---|---:|---:|---:|---:|---:|---:|---:|
| Encode 1080p 4x3 | 2,61 ms | 10,53 ms | — | 37,03 ms | 119,11 ms | **14,2×** | **45,6×** |
| Encode 1080p 9x9 | 4,52 ms | 17,84 ms | — | 249,59 ms | 585,23 ms | **55,2×** | **129,5×** |
| Encode 4K 4x3 | 9,94 ms | 38,45 ms | — | 148,48 ms | 477,60 ms | **14,9×** | **48,0×** |
| Decode 1080p | 4,68 ms | 15,58 ms | 3,86 ms | 52,13 ms | 805,07 ms | **11,1×** | **172,2×** |
| Decode 256x256 | 197,0 µs | 510,8 µs | 160,5 µs | 1,64 ms | 25,34 ms | **8,3×** | **128,6×** |
| Decode 32x32 | 11,0 µs | 11,1 µs | 10,2 µs | 28,6 µs | 412,7 µs | **2,6×** | **37,4×** |

### Local Apple M2 Pro (macOS arm64, 10 cores, Go 1.26.3)

| Caso | mine | seq | reuse | bbrks | buckket | vs bbrks | vs buckket |
|---|---:|---:|---:|---:|---:|---:|---:|
| Encode 1080p 4x3 | 1,49 ms | 7,56 ms | — | 29,69 ms | 83,41 ms | **19,9×** | **56,0×** |
| Encode 1080p 9x9 | 2,57 ms | 13,55 ms | — | 202,16 ms | 398,77 ms | **78,5×** | **154,9×** |
| Encode 4K 4x3 | 5,29 ms | 30,27 ms | — | 119,61 ms | 337,17 ms | **22,6×** | **63,7×** |
| Decode 1080p | 2,45 ms | 11,49 ms | 2,14 ms | 35,51 ms | 535,01 ms | **14,5×** | **218,7×** |
| Decode 256x256 | 158,2 µs | 380,2 µs | 136,0 µs | 1,16 ms | 17,22 ms | **7,3×** | **108,9×** |
| Decode 32x32 | 7,58 µs | 7,59 µs | 7,12 µs | 19,7 µs | 288,9 µs | **2,6×** | **38,1×** |

### GitHub `macos-latest` (arm64)

| Caso | mine | seq | reuse | bbrks | buckket | vs bbrks | vs buckket |
|---|---:|---:|---:|---:|---:|---:|---:|
| Encode 1080p 4x3 | 5,84 ms | 12,44 ms | — | 43,65 ms | 135,37 ms | **7,5×** | **23,2×** |
| Encode 1080p 9x9 | 10,91 ms | 21,04 ms | — | 320,16 ms | 583,33 ms | **29,3×** | **53,5×** |
| Encode 4K 4x3 | 18,90 ms | 57,80 ms | — | 198,40 ms | 570,74 ms | **10,5×** | **30,2×** |
| Decode 1080p | 7,51 ms | 16,91 ms | 8,17 ms | 64,16 ms | 848,32 ms | **8,5×** | **113,0×** |
| Decode 256x256 | 436,6 µs | 497,2 µs | 258,6 µs | 1,55 ms | 26,65 ms | **3,5×** | **61,0×** |
| Decode 32x32 | 10,3 µs | 11,4 µs | 10,5 µs | 28,7 µs | 453,4 µs | **2,8×** | **43,9×** |

## 3. Progressão do caminho SIMD amd64 (runner AVX2+FMA)

| Etapa | Encode linha nx=4 | Encode linha nx=9 | Decode linha nx=4 | Decode linha nx=9 | Encode 1080p 4x3 | Encode 1080p 9x9 | Decode 1080p |
|---|---:|---:|---:|---:|---:|---:|---:|
| Escalar (fallback / base) | 6,43 µs | 14,0 µs | 17,7 µs | 48,7 µs | 4,06 ms* | 6,18 ms* | 14,0 ms* |
| SIMD via `LoadFloat32x8Slice` (1ª versão) | 7,20 µs | 16,2 µs | 2,56 µs | 4,71 µs | 4,32 ms | 8,06 ms | 6,41 ms |
| SIMD via ponteiro `*[8]float32` (final) | **736 ns** | **1,60 µs** | **894 ns** | **1,85 µs** | **1,32 ms** | **2,07 ms** | **4,61 ms** |

\* `mine-seq` e `mine` escalares da run final (mesmo caminho escalar da base). O ganho do SIMD
ponta a ponta no amd64 é **3,1× no encode 1080p** e **3,0× no decode 1080p**; no kernel de
encode chega a **9,8×** (7,20 µs → 736 ns) e no de decode a **2,9×** (2,56 µs → 894 ns).


## 4. Nível de ganho consolidado

| Comparação | Encode | Decode |
|---|---|---|
| **vs `bbrks/go-blurhash`** (mesma run) | **11–47×** no amd64 (1080p 4x3: 34,4×; 4K: 46,9×); até **211×** em 9x9; 14–55× no arm64 Linux; 20–79× no M2 local | **8–10×** no amd64 (1080p: 10,1×); 11,1× no arm64 Linux; 14,5× no M2 local |
| **vs `buckket/go-blurhash`** | **32–67×** no amd64 (1080p: 67,2×); até **216×** em 9x9; 46–130× no arm64 Linux; 56–155× no M2 local | **124–147×** no amd64 (1080p: 146,6×); 172× no arm64 Linux; 219× no M2 local |
| **SIMD vs escalar (kernel de linha)** | **8,7–8,8×** (AVX2+FMA, amd64) | **19,8–26,4×** (AVX2+FMA, amd64) |
| **SIMD vs escalar (ponta a ponta, amd64)** | **3,1×** (1080p 4x3) | **3,0×** (1080p) |
| **Commit base → final no arm64 (M2 local)** | 1,63 ms → 1,49 ms (1,1×) | 2,25 ms → 2,45 ms (0,92×, −9%) |

Notas:
- O ganho no arm64 local vem do algoritmo (DCT separável, float32+LUTs, paralelismo); o caminho SIMD
  atual só existe em amd64 (`simd/archsimd` é amd64-only). O decode escalar regrediu ~9% no arm64 ao
  adotar o layout i-major exigido pelo kernel vetorial.
- No runner macOS (hardware mais lento e ruidoso que o M2 local) o ganho vs `bbrks` foi 7,5× no encode
  1080p e 8,5× no decode; `reuse` lá ficou dentro do ruído (8,17 ms vs 7,51 ms).
- Todos os números com `mine` incluem a alocação do `image.RGBA` no decode; `reuse` mostra o custo sem
  essa alocação.

