# blurhash

[![CI](https://github.com/nicolasmmb/blurhash/actions/workflows/ci.yml/badge.svg)](https://github.com/nicolasmmb/blurhash/actions/workflows/ci.yml)

Implementação completa de [BlurHash](https://blurhash.com) em **Go puro, sem CGO**:

- **Encode** — imagem → string blurhash (`Encode`, `Encoder`).
- **Decode** — string blurhash → imagem (`Decode`, `DecodePunch`, `DecodeInto`, `Decoder`).
- **Kernels SIMD** — no `amd64` com `GOEXPERIMENT=simd` usa o pacote experimental `simd/archsimd` (AVX2+FMA); em todo o resto usa kernels escalares em Go puro, com DCT separável, `float32`, LUTs e paralelismo por linhas.
- **Compatível com a referência** — o hash gerado é byte-a-byte idêntico ao `bbrks/go-blurhash`; o decode difere no máximo 1 nível por canal.
- **Rápido** — 11–47× mais rápido que o `bbrks` no encode (até 211× em 9×9) e 32–67× que o `buckket`; 8–10× mais rápido que o `bbrks` no decode (detalhes em [Performance](#performance)).

Repositório: <https://github.com/nicolasmmb/blurhash>

---

## Sumário

- [Instalação](#instalação)
- [Uso rápido](#uso-rápido)
- [Exemplos de uso](#exemplos-de-uso)
- [API](#api)
- [Performance](#performance)
- [SIMD e portabilidade](#simd-e-portabilidade)
- [Qualidade e testes](#qualidade-e-testes)
- [Estrutura do repositório](#estrutura-do-repositório)
- [Limitações e notas](#limitações-e-notas)

---

## Instalação

```sh
go get github.com/nicolasmmb/blurhash@latest
```

Requisitos:

- **Go 1.21+** para a biblioteca (somente stdlib, funciona com `CGO_ENABLED=0`).
- **SIMD opcional (amd64)**: Go 1.26+ com `GOEXPERIMENT=simd` e CPU com AVX2+FMA. Sem isso a biblioteca compila e usa o caminho escalar automaticamente. Em `arm64` não há caminho vetorial (o `simd/archsimd` ainda é amd64-only).

---

## Uso rápido

```go
package main

import (
	"fmt"
	"image"
	"image/png"
	"os"

	_ "image/jpeg" // registra o decoder de JPEG
	bh "github.com/nicolasmmb/blurhash"
)

func main() {
	// --- Encode: imagem -> string ---
	f, err := os.Open("foto.jpg")
	if err != nil {
		panic(err)
	}
	defer f.Close()
	img, _, err := image.Decode(f)
	if err != nil {
		panic(err)
	}

	hash, err := bh.Encode(img, 4, 3) // 4x3 componentes é o padrão usual
	if err != nil {
		panic(err)
	}
	fmt.Println(hash) // ex.: "L6PZfSi_.AyE_3t7t7R**0o#DgR4"

	// --- Decode: string -> imagem ---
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

## Exemplos de uso

Todos os exemplos abaixo são independentes e compilam como estão. A versão
executável (verificada pelo `go test`) está em [`example_test.go`](example_test.go).

### 1. Gerar o hash direto de um arquivo (JPEG/PNG/GIF)

```go
func hashDoArquivo(caminho string) (string, error) {
	f, err := os.Open(caminho)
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

`Encode` aceita qualquer `image.Image`, com caminho rápido para `*image.NRGBA`,
`*image.RGBA`, `*image.Gray`, `*image.Gray16`, `*image.NRGBA64`, `*image.RGBA64`,
`*image.YCbCr` e `*image.Paletted`; outros tipos caem no caminho genérico via `At`.

### 2. Decodificar e salvar como PNG

```go
img, err := bh.Decode("L6PZfSi_.AyE_3t7t7R**0o#DgR4", 64, 32)
if err != nil {
	panic(err)
}

var buf bytes.Buffer
if err := png.Encode(&buf, img); err != nil { // *image.RGBA é um image.Image comum
	panic(err)
}
os.WriteFile("placeholder.png", buf.Bytes(), 0o644)
```

### 3. Decodificar direto num canvas existente (sem alocar imagem)

```go
canvas := image.NewRGBA(image.Rect(0, 0, 64, 32)) // ou *image.NRGBA
if err := bh.DecodeInto(canvas, hash, 1); err != nil {
	panic(err)
}
```

`DecodeInto` aceita qualquer `draw.Image`; `*image.RGBA` e `*image.NRGBA` são
preenchidos diretamente, os demais tipos passam por uma imagem temporária.

### 4. Punch: controlar o contraste do placeholder

```go
flat, _ := bh.DecodePunch(hash, 32, 32, 0)     // só a cor média (só o DC)
normal, _ := bh.DecodePunch(hash, 32, 32, 1)   // padrão
contrast, _ := bh.DecodePunch(hash, 32, 32, 2) // mais contraste
```

`punch` escala os componentes AC: `0` achata na cor média, `1` é o padrão e
valores maiores aumentam o contraste. O `punch` é ignorado para o DC.

### 5. Reutilizar `Encoder` / `Decoder` em lote

```go
enc := bh.NewEncoder() // zero value pronto para uso
enc.Workers = 4        // 1 = sequencial; < 1 = runtime.GOMAXPROCS(0)

for _, img := range imagens {
	hash, err := enc.Encode(img, 4, 3) // reutiliza tabelas e buffers
	...
}

dec := bh.NewDecoder()
dec.Workers = 4
canvas := image.NewRGBA(image.Rect(0, 0, 64, 32))
for _, h := range hashes {
	if err := dec.DecodeInto(canvas, h, 1); err != nil { // sem alocar imagem
		...
	}
}
```

`Encoder` e `Decoder` **não** são seguros para uso concorrente simultâneo (use um
por goroutine). As funções de pacote (`Encode`, `Decode`, `DecodePunch`,
`DecodeInto`) usam `sync.Pool` internamente e são seguras para uso concorrente.

### 6. Validar hashes e tratar erros

```go
x, y, err := bh.Components(hash) // quantos componentes X e Y o hash tem
if err != nil {
	// erro embrulhado com %w: use errors.Is
	if errors.Is(err, bh.ErrInvalidHash) {
		fmt.Println("hash malformado")
	}
}

if !bh.IsValid(hash) {
	fmt.Println("hash inválido")
}

_, err = bh.Decode(hash, 0, 32)
fmt.Println(errors.Is(err, bh.ErrInvalidDimensions)) // true
```

Erros sentinela: `ErrInvalidComponents`, `ErrInvalidDimensions`,
`ErrInvalidHash`, `ErrInvalidPunch`, `ErrNilImage` — sempre verifique com
`errors.Is`.

### 7. Servindo o placeholder num handler HTTP

```go
func placeholderHandler(w http.ResponseWriter, r *http.Request) {
	hash := r.URL.Query().Get("hash")
	img, err := bh.Decode(hash, 64, 40) // decodifica 64x40 (custa ~10 µs)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	w.Header().Set("Content-Type", "image/png")
	w.Header().Set("Cache-Control", "public, max-age=3600")
	_ = png.Encode(w, img)
}
```

Como o decode é barato (64×40 em ~10 µs), dá para gerar o placeholder sob
demanda e cachear pelo hash; para serviços com muitas requisições, reutilize um
`Decoder` por worker com `DecodeInto`.

### 8. Exemplos executáveis (`go doc` / `go test`)

```sh
go test -run Example -v .     # roda os 10 exemplos e compara a saída
go doc github.com/nicolasmmb/blurhash
```

| Exemplo | Mostra |
|---|---|
| `ExampleEncode` | encode de um gradiente 64×48 com 4×3 componentes, componentes e tamanho do hash |
| `ExampleEncode_components` | tamanho do hash para 1×1 (6), 4×3 (28) e 9×9 (166) |
| `ExampleDecode` | decode de um hash conhecido, bounds, opacidade e cor do centro |
| `ExampleDecodePunch` | efeito de `punch` 0 (cor média) vs 2 (mais contraste) |
| `ExampleDecodeInto` | reutilizar o mesmo canvas para dois hashes |
| `ExampleEncoder` | reuso de um `Encoder` com `Workers = 4` |
| `ExampleDecoder` | reuso de um `Decoder` com `DecodeInto` |
| `ExampleComponents` | `Components`, `IsValid` e `errors.Is(err, ErrInvalidHash)` |
| `ExampleDecode_png` | `*image.RGBA` indo direto para `png.Encode` |
| `ExampleEncode_error` | `ErrInvalidComponents` e `ErrInvalidDimensions` |

---

## API

```go
// Funções de pacote (seguras para uso concorrente, usam sync.Pool).
func Encode(img image.Image, xComponents, yComponents int) (string, error)
func Decode(hash string, width, height int) (*image.RGBA, error)
func DecodePunch(hash string, width, height int, punch float64) (*image.RGBA, error)
func DecodeInto(dst draw.Image, hash string, punch float64) error
func Components(hash string) (x, y int, err error)
func IsValid(hash string) bool

// Reutilizáveis (não seguros para uso concorrente simultâneo).
type Encoder struct {
	Workers int // < 1 = runtime.GOMAXPROCS(0); 1 = sequencial
}
func NewEncoder() *Encoder
func (e *Encoder) Encode(img image.Image, xComponents, yComponents int) (string, error)

type Decoder struct {
	Workers int // < 1 = runtime.GOMAXPROCS(0); 1 = sequencial
}
func NewDecoder() *Decoder
func (d *Decoder) Decode(hash string, width, height int) (*image.RGBA, error)
func (d *Decoder) DecodePunch(hash string, width, height int, punch float64) (*image.RGBA, error)
func (d *Decoder) DecodeInto(dst draw.Image, hash string, punch float64) error

// Constantes e erros sentinela.
const MinComponents = 1
const MaxComponents = 9
var ErrInvalidComponents, ErrInvalidDimensions, ErrInvalidHash, ErrInvalidPunch, ErrNilImage
```

Regras e semântica:

| Item | Comportamento |
|---|---|
| Componentes X/Y | `1..9` por eixo; fora disso `ErrInvalidComponents` (`Encode` e `Encoder.Encode`) |
| Dimensões do decode | `width > 0` e `height > 0`; fora disso `ErrInvalidDimensions` |
| `punch` | finito e `>= 0`; `NaN`/`Inf`/negativo → `ErrInvalidPunch` |
| Hash inválido | tamanho errado, flag de tamanho inválido, caracteres fora do base83 → `ErrInvalidHash` |
| Alpha | ignorado, como na referência: usa a cor sRGB *straight* (em `*image.RGBA`/`RGBA64` des-pré-multiplica); a saída é sempre opaca (alpha 255) |
| Imagem de saída | `Decode`/`DecodePunch` retornam `*image.RGBA` (pode atribuir a `image.Image`) |
| Imagem vazia / `nil` | `ErrNilImage` |

---

## Performance

O que foi feito para ser rápido:

1. **DCT separável**: em vez de `O(W·H·nx·ny)` como as libs de referência, o encode faz a transformada 1D em X por linha (`O(W·nx)`) e só então acumula em Y (`O(nx·ny)` por linha). O decode dobra o eixo Y em `O(nx·ny)` por linha e avalia X com `O(nx)` por pixel.
2. **Kernels de linha** (`kernels_scalar.go`) desenrolados 4× (encode) e com acumulação em linha (decode) sobre `float32`. No `amd64` com `GOEXPERIMENT=simd` e CPU com AVX2+FMA, os mesmos laços usam `simd/archsimd` (`Float32x8`, `MulAdd`), em `kernels_amd64_simd.go`. **Não há assembly escrito à mão**: o único código SIMD é o do pacote experimental do Go.
3. **float32 no caminho quente** com tabelas `cos` em float32; a soma final entre linhas é feita em float64 (mantém a precisão e o hash idêntico ao de referência).
4. **LUTs**: `sRGB → linear` (256 entradas) no encode; `linear → sRGB` (16384 entradas, construída uma única vez via `sync.OnceValue`) no decode.
5. **Paralelismo por linhas** com goroutines (automático acima de 32k pixels; `Workers` controla). Imagens pequenas rodam sequencialmente sem overhead.
6. **Leitura direta de pixels** para os tipos de imagem mais comuns; genérico via `At` para o resto.
7. **Pools e reuso**: funções de pacote usam `sync.Pool`; `Encoder`/`Decoder` reutilizam tabelas, buffers de linha e buffers de saída.

### Nível de ganho (resumo)

| Comparação | Encode | Decode |
|---|---|---|
| **vs `bbrks/go-blurhash`** (mesma run) | **11–47×** no amd64 (1080p 4×3: 34,4×; 4K: 46,9×); até **211×** em 9×9; 14–55× no arm64 Linux; 20–79× no M2 local | **8–10×** no amd64 (1080p: 10,1×); 11,1× no arm64 Linux; 14,5× no M2 local |
| **vs `buckket/go-blurhash`** | **32–67×** no amd64 (1080p: 67,2×); até **216×** em 9×9; 46–130× no arm64 Linux; 56–155× no M2 local | **124–147×** no amd64 (1080p: 146,6×); 172× no arm64 Linux; 219× no M2 local |
| **SIMD vs escalar (kernel de linha)** | **8,7–8,8×** (AVX2+FMA, amd64) | **19,8–26,4×** (AVX2+FMA, amd64) |
| **SIMD vs escalar (ponta a ponta, amd64)** | **3,1×** (1080p 4×3) | **3,0×** (1080p) |

### Kernels de linha (1920 px, 1 linha, sem goroutines/I-O)

| Plataforma | Kernel | vetorial | escalar | ganho |
|---|---|---:|---:|---:|
| amd64 AVX2+FMA (`archsimd`, runner `ubuntu-latest`) | Encode 4 comp. | 736 ns | 6,43 µs | **8,7×** |
| | Encode 9 comp. | 1,60 µs | 14,0 µs | **8,8×** |
| | Decode 4 comp. | 894 ns | 17,7 µs | **19,8×** |
| | Decode 9 comp. | 1,85 µs | 48,7 µs | **26,4×** |
| arm64 NEON (branch `exp/neon-arm64`, **fora do `main`**) | Encode 4 / 9 comp. | 1,16 / 2,62 µs | 4,29 / 9,65 µs | 3,7× |
| | Decode 4 / 9 comp. | 1,32 / 2,75 µs | 5,46 / 12,6 µs | 4,1–4,6× |

### Ponta a ponta — 1080p 4×3 (mesma run)

| Plataforma | mine | `Workers=1` | bbrks | buckket | vs bbrks | vs buckket |
|---|---:|---:|---:|---:|---:|---:|
| **amd64 runner (AVX2)** encode | **1,32 ms** | 4,06 ms | 45,2 ms | 88,4 ms | **34,4×** | **67,2×** |
| **amd64 runner (AVX2)** decode | **4,61 ms** | 14,0 ms | 46,5 ms | 675 ms | **10,1×** | **146,6×** |
| arm64 Linux runner encode | 2,61 ms | 10,5 ms | 37,0 ms | 119 ms | 14,2× | 45,6× |
| arm64 Linux runner decode | 4,68 ms | 15,6 ms | 52,1 ms | 805 ms | 11,1× | 172,2× |
| Apple M2 Pro local encode | 1,49 ms | 7,56 ms | 29,7 ms | 83,4 ms | 19,9× | 56,0× |
| Apple M2 Pro local decode | 2,45 ms | 11,5 ms | 35,5 ms | 535 ms | 14,5× | 218,7× |

Outros pontos no runner amd64 (mesma run): **9×9 1080p encode 2,07 ms vs 437 ms = 211×**; **4K encode 5,06 ms vs 237 ms = 47×**; decode 256² 173 µs vs 1,39 ms = 8,0×; decode 32² 13,6 µs vs 24,4 µs = 1,8×. Alocações: `Encode` ~1,3–4,0 kB (23 allocs); `Decode` = basicamente o buffer da imagem de saída (24–25 allocs); `DecodeInto` com `Decoder` reutilizado ~1–17 kB por chamada.

### Progressão do caminho SIMD amd64 (runner AVX2+FMA)

| Etapa | Encode linha nx=4 | Decode linha nx=4 | Encode 1080p 4×3 | Decode 1080p |
|---|---:|---:|---:|---:|
| Escalar (fallback / base) | 6,43 µs | 17,7 µs | 4,06 ms | 14,0 ms |
| SIMD com `LoadFloat32x8Slice` (1ª versão) | 7,20 µs | 2,56 µs | 4,32 ms | 6,41 ms |
| **SIMD com ponteiro `*[8]float32` (final)** | **736 ns** | **894 ns** | **1,32 ms** | **4,61 ms** |

A primeira versão pagava uma checagem de bounds por acesso (`LoadFloat32x8Slice`/`StoreSlice`), deixando o laço do encode com ~150 instruções por bloco de 16 e só 1,2× sobre o escalar. Trocando por `LoadFloat32x8`/`Store` em `*[8]float32` via `unsafe.Pointer` (sempre `base + offset`, com a janela de 8 dentro da alocação para o `checkptr` do `-race` aceitar), o kernel de encode foi de 7,20 µs para **736 ns** (9,8×). O `unsafe` fica confinado a `kernels_amd64_simd.go`.

### Dados completos e reprodução

- [`benchmarks/SUMMARY.md`](benchmarks/SUMMARY.md) — dados finais consolidados (todas as plataformas, kernels, progressão e níveis de ganho).
- [`benchmarks/`](benchmarks/) — saída bruta de `go test -bench` dos runners do GitHub Actions (última run).
- Runner: [GitHub Actions run 52572894902](https://github.com/nicolasmmb/blurhash/actions/runs/52572894902) (Go 1.26.12).

```sh
go test -bench . -benchtime=1s              # benchmarks comparativos (bbrks/buckket como dependências de teste)
go test -run '^$' -bench 'Rows' .           # kernels vetoriais vs escalares (amd64 + GOEXPERIMENT=simd)
./scripts/test-alpine.sh --bench            # suíte em Alpine + validação AVX2 sob QEMU + benchmarks (arm64)
```

Runners de CI são compartilhados e ruidosos (o `bbrks` variou 42–45 ms no encode 1080p entre runs); compare sempre dentro da mesma run.

---

## SIMD e portabilidade

| Build | Kernel de linha usado |
|---|---|
| `amd64` + `GOEXPERIMENT=simd` + CPU com AVX2+FMA | `kernels_amd64_simd.go` (`simd/archsimd`, `Float32x8`, FMA) |
| `amd64` + `GOEXPERIMENT=simd` + CPU sem AVX2/FMA | escalar (checagem `archsimd.X86.AVX2() && archsimd.X86.FMA()` em runtime) |
| `amd64` sem `GOEXPERIMENT=simd` | escalar |
| `arm64` (Linux ou macOS, com ou sem o experimento) | escalar (o `archsimd` do Go 1.26 não suporta arm64) |
| qualquer outra arquitetura | escalar |

Notas:

- O único código SIMD é o do pacote experimental `simd/archsimd` (build tag `amd64 && goexperiment.simd`); fora dessa combinação o arquivo nem é compilado. Zero assembly, zero CGO, zero dependências de terceiros em runtime.
- Custo do caminho SIMD: ~120 linhas em um arquivo, uma checagem de feature por processo e uma checagem previsível por linha; requer AVX2+FMA, senão cai no escalar.
- O experimento `simd/archsimd` é experimental e não tem promessa de compatibilidade do Go; sem o experimento a biblioteca continua compilando e usando o fallback escalar.
- Kernels NEON em assembly Go para arm64 foram avaliados (3,7–4,6× nos kernels de linha; 1,5–2,6× ponta a ponta no M2) e **descartados** para manter o custo baixo — ficaram preservados no branch local `exp/neon-arm64` caso o `archsimd` ganhe arm64.

---

## Qualidade e testes

- **Encode byte-a-byte idêntico** ao `bbrks/go-blurhash` para todas as combinações de 1×1 até 9×9 em 11 tipos/formas de imagem (NRGBA opaca e com alpha, RGBA, Gray, Gray16, NRGBA64, YCbCr 4:2:0 e 4:4:4, Paletted, CMYK no caminho genérico), tamanhos de 1×1 a 257×129, incluindo `SubImage` com bounds não nulos.
- **Decode difere no máximo 1 nível por canal** do `bbrks/go-blurhash` (hash de teste, hashes gerados, todos os tamanhos, incl. ímpares e 1×1).
- **Fuzz**: `FuzzDecode` rodou 5,7 milhões de execuções sem panic (achou e corrigiu um índice fora de faixa no campo DC quando a base83 de 4 chars passa de 2²⁴ — os bytes agora são mascarados).
- **Kernels vetoriais** (`kernels_test.go`): comparação com os escalares para todas as larguras de 1 a 1000 (todos os restos de bloco) e todos os componentes 1..9, e encode/decode completo com e sem vetorização (`forceScalarKernels`), exigindo hashes idênticos e decode com diferença ≤ 1. Pulados automaticamente onde o `archsimd` não está compilado ou a CPU não tem AVX2+FMA.
- **Concorrência**: `go test -race` passa, incluindo uso concorrente das funções de pacote.
- **Validação do caminho AVX2 em execução**: `vector kernels active: true` no runner `ubuntu-latest` (AVX2+FMA real, `-race` com checkptr) e sob `qemu-x86_64-static -cpu max` em Alpine (suíte completa + `-d=checkptr` + testes de equivalência vetorial×escalar).
- **Ciência de custo**: `Decoder` reutilizável mantém buffers de linha (`3·w·4` bytes por worker, ~0,5 MB para 4K com 10 workers) além das tabelas de cosseno; `Decode`/`Encode` de pacote usam `sync.Pool` e podem reter esses buffers para o maior tamanho já processado.

```sh
go test ./...                                 # unitários, exemplos e compatibilidade com as referências
go test -race ./...
go test -run '^$' -fuzz FuzzDecode -fuzztime=15s
go test -run '^$' -bench 'Rows' .             # kernels vetoriais vs escalares (amd64 + GOEXPERIMENT=simd)

# build amd64 com o experimento SIMD (precisa de CPU com AVX2+FMA para exercitar os kernels)
GOARCH=amd64 GOEXPERIMENT=simd go vet ./...
GOARCH=amd64 GOEXPERIMENT=simd go test -c -o /tmp/bh_amd64.test . && /tmp/bh_amd64.test
```

### GitHub Actions

O workflow [`.github/workflows/ci.yml`](.github/workflows/ci.yml) roda a cada push/PR (e em `workflow_dispatch`):

- **`test`** — `ubuntu-latest` com `GOEXPERIMENT=simd` (+ `-race`), `ubuntu-latest` sem o experimento (fallback), `ubuntu-24.04-arm` e `macos-latest` (arm64). No job amd64 com SIMD o log mostra `vector kernels active: true`.
- **`benchmark`** — `ubuntu-latest` (amd64, AVX2+FMA), `ubuntu-24.04-arm` e `macos-latest` rodam `go test -bench . -benchtime=1s`; o resultado bruto vai para o **job summary** de cada run e para os artefatos `bench-<runner>` (30 dias). Cópia da última run em [`benchmarks/`](benchmarks/).

### Testes em Alpine (Docker) e validação do caminho AVX2

[`scripts/test-alpine.sh`](scripts/test-alpine.sh) compila binários de teste estáticos (`CGO_ENABLED=0`), roda a suíte em `alpine:3.22` mínimo e valida o caminho vetorial do `amd64` sob QEMU; o [`Dockerfile`](Dockerfile) faz o equivalente em duas etapas (`golang:1.26-alpine` → `alpine:3.22`):

```sh
./scripts/test-alpine.sh          # testes (arm64 nativo, amd64 fallback, amd64 AVX2 via QEMU)
./scripts/test-alpine.sh --bench  # + benchmarks comparativos no arm64 nativo

docker build -t blurhash-alpine . && docker run --rm blurhash-alpine
docker build --platform linux/amd64 --build-arg GOEXPERIMENT=simd -t blurhash-alpine-amd64 . \
  && docker run --rm --platform linux/amd64 blurhash-alpine-amd64
```

Resultado (Go 1.26.12, `alpine:3.22`): arm64 nativo **PASS**; amd64 com emulação padrão (Rosetta, sem AVX2) **PASS** com fallback escalar; amd64 sob `qemu-x86_64-static -cpu max` **PASS** com `vector kernels active: true`. Desempenho sob QEMU TCG não é representativo (ele emula cada instrução AVX via helper; os kernels vetoriais medem ~6× mais lento que o escalar ali) — o QEMU valida correção, e o ganho real é medido no runner `ubuntu-latest`.

---

## Estrutura do repositório

| Arquivo | Conteúdo |
|---|---|
| `blurhash.go` | doc do pacote, erros, base83, `Components`, `IsValid` |
| `srgb.go` | conversões sRGB↔linear e LUTs |
| `source.go` | leitura de linhas por tipo de imagem e conversão para linear |
| `encode.go` | `Encoder`, DCT separável paralelo, quantização e montagem do hash |
| `decode.go` | `Decoder`, parsing, tabelas de cosseno, render paralelo |
| `kernels_scalar.go` | kernels de linha escalares (fallback e referência dos testes) |
| `kernels_amd64_simd.go` | kernels AVX2+FMA com `simd/archsimd` (`amd64 && goexperiment.simd`) |
| `kernels_generic.go` | dispatch escalar para todo o resto (inclui arm64) |
| `example_test.go` | 10 exemplos executáveis verificados pelo `go test` |
| `compat_test.go` | compatibilidade com `bbrks` e `buckket` (hashes e pixels) |
| `blurhash_test.go` | erros, punch, sub-imagens, concorrência, determinismo, fuzz |
| `kernels_test.go` / `bench_kernels_test.go` | equivalência vetorial×escalar e benchmarks dos kernels |
| `bench_test.go` | benchmarks comparativos (`Encode`, `Decode`, `DecodeInto`) |
| `benchmarks/` | saída bruta dos runners + `SUMMARY.md` consolidado |
| `Dockerfile` | build multi-stage (`golang:1.26-alpine` → `alpine:3.22`) para rodar os testes |
| `scripts/test-alpine.sh` | suíte em Alpine + validação AVX2 sob QEMU + benchmarks opcionais |
| `.github/workflows/ci.yml` | CI: testes (amd64 SIMD+race, amd64 scalar, arm64 Linux, macOS arm64) e benchmarks com artefatos |

---

## Limitações e notas

- O BlurHash não carrega alpha; a imagem decodificada é sempre opaca (alpha 255).
- `Decode` retorna `*image.RGBA` (opaca). Se precisar de `image.Image` é só atribuir.
- Componentes X/Y válidos são `1..9`; hashes fora do formato base83 retornam `ErrInvalidHash`.
- Tabelas de cosseno e buffers são proporcionais à largura (e altura para Y); uma imagem 4K usa poucos MB no `Encoder`/`Decoder` reutilizável.
- Em `arm64` não há caminho SIMD (o `archsimd` é amd64-only); o ganho vem do algoritmo + paralelismo. O decode escalar usa layout de cosseno i-major preparado para o kernel vetorial (custo ~9% vs a primeira versão escalar no arm64).
- Dependências de teste (`bbrks/go-blurhash` e `buckket/go-blurhash`) só são usadas em `_test.go`; a biblioteca em si depende apenas da stdlib.
- O arquivo `kernels_amd64_simd.go` usa `unsafe` (aritmética de ponteiro `base + offset`) para evitar as checagens de bounds por acesso das helpers de slice do `archsimd`; é coberto pelos testes de equivalência vetorial×escalar e pelo `-race`/checkptr.
