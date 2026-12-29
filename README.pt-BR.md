# blurhash

[![CI](https://github.com/nicolasmmb/blurhash/actions/workflows/ci.yml/badge.svg)](https://github.com/nicolasmmb/blurhash/actions/workflows/ci.yml)

[English](README.md) | **Português (Brasil)**

Implementação completa de [BlurHash](https://blurhash.com) em **Go puro, sem CGO**:

- **Encode** — imagem → string blurhash (`Encode`, `Encoder`).
- **Decode** — string blurhash → imagem (`Decode`, `DecodePunch`, `DecodeInto`, `Decoder`).
- **SIMD opcional** — no `amd64` compilado com `GOEXPERIMENT=simd` usa o pacote experimental `simd/archsimd` do time do Go (AVX2 + FMA); em todo o resto usa kernels escalares em Go puro, com DCT separável, `float32`, tabelas de consulta e paralelismo por linhas.
- **Compatível com a referência** — o hash gerado é byte-a-byte idêntico ao `bbrks/go-blurhash`; o decode difere no máximo 1 nível por canal.
- **Rápido** — 11–47× mais rápido que o `bbrks` no encode (até 211× em 9×9) e 32–67× que o `buckket`; 8–10× mais rápido que o `bbrks` no decode. Veja [Performance](#performance).

Repositório: <https://github.com/nicolasmmb/blurhash>

---

## Sumário

- [Instalação](#instalação)
- [Início rápido](#início-rápido)
- [Exemplos de uso](#exemplos-de-uso)
- [API](#api)
- [Performance](#performance)
- [SIMD explicado de forma simples](#simd-explicado-de-forma-simples)
- [Qualidade e testes](#qualidade-e-testes)
- [Estrutura do repositório](#estrutura-do-repositório)
- [Limitações e notas](#limitações-e-notas)

---

## Instalação

```sh
go get github.com/nicolasmmb/blurhash@latest
```

Requisitos:

- **Go 1.21+** para a biblioteca em si (somente stdlib, funciona com `CGO_ENABLED=0`).
- **SIMD opcional (amd64)**: Go 1.26+ compilado com `GOEXPERIMENT=simd` e CPU com AVX2 + FMA. Sem isso a biblioteca continua compilando e simplesmente usa o caminho escalar. No `arm64` não existe caminho vetorial hoje (o pacote `simd/archsimd` é amd64-only).

---

## Início rápido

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

Todos os trechos abaixo compilam como estão. As versões executáveis e verificadas
pelo `go test` ficam em [`example_test.go`](example_test.go) (em inglês, como é
padrão em documentação Go).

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

`Encode` aceita qualquer `image.Image`. Tem caminho rápido para `*image.NRGBA`,
`*image.RGBA`, `*image.Gray`, `*image.Gray16`, `*image.NRGBA64`, `*image.RGBA64`,
`*image.YCbCr` e `*image.Paletted`; outros tipos passam pelo caminho genérico via `At`.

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

`DecodeInto` aceita qualquer `draw.Image`. `*image.RGBA` e `*image.NRGBA` são
preenchidos diretamente; os demais tipos passam por uma imagem temporária.

### 4. Punch: controlar o contraste do placeholder

```go
flat, _ := bh.DecodePunch(hash, 32, 32, 0)     // só a cor média (só o DC)
normal, _ := bh.DecodePunch(hash, 32, 32, 1)   // padrão
contrast, _ := bh.DecodePunch(hash, 32, 32, 2) // mais contraste
```

`punch` escala os componentes AC: `0` achata a imagem na cor média, `1` é o padrão
e valores maiores aumentam o contraste. O termo DC não é afetado.

### 5. Reutilizar `Encoder` / `Decoder` em lote

```go
enc := bh.NewEncoder() // o zero value já está pronto para uso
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
	// os erros são embrulhados com %w: use errors.Is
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
`ErrInvalidHash`, `ErrInvalidPunch`, `ErrNilImage` — verifique sempre com `errors.Is`.

### 7. Servindo placeholders num handler HTTP

```go
func placeholderHandler(w http.ResponseWriter, r *http.Request) {
	hash := r.URL.Query().Get("hash")
	img, err := bh.Decode(hash, 64, 40) // ~10 µs para decodificar 64x40
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	w.Header().Set("Content-Type", "image/png")
	w.Header().Set("Cache-Control", "public, max-age=3600")
	_ = png.Encode(w, img)
}
```

O decode é barato o bastante (64×40 em ~10 µs) para gerar placeholders sob
demanda e cachear por hash; em serviços com muitas requisições, mantenha um
`Decoder` por worker e use `DecodeInto`.

### 8. Exemplos executáveis (`go doc` / `go test`)

```sh
go test -run Example -v .     # roda os 10 exemplos e compara a saída
go doc github.com/nicolasmmb/blurhash
```

| Exemplo | Mostra |
|---|---|
| `ExampleEncode` | encode de um gradiente 64×48 com 4×3 componentes, componentes e tamanho do hash |
| `ExampleEncode_components` | tamanho do hash para 1×1 (6), 4×3 (28) e 9×9 (166) |
| `ExampleDecode` | decode de um hash conhecido: bounds, opacidade e pixel central |
| `ExampleDecodePunch` | `punch` 0 (cor média) vs 2 (mais contraste) |
| `ExampleDecodeInto` | reutilizar o mesmo canvas para dois hashes |
| `ExampleEncoder` | reuso de um `Encoder` com `Workers = 4` |
| `ExampleDecoder` | reuso de um `Decoder` com `DecodeInto` |
| `ExampleComponents` | `Components`, `IsValid` e `errors.Is(err, ErrInvalidHash)` |
| `ExampleDecode_png` | `*image.RGBA` indo direto para `png.Encode` |
| `ExampleEncode_error` | `ErrInvalidComponents` e `ErrInvalidDimensions` |

---

## API

```go
// Funções de pacote (seguras para uso concorrente; usam sync.Pool).
func Encode(img image.Image, xComponents, yComponents int) (string, error)
func Decode(hash string, width, height int) (*image.RGBA, error)
func DecodePunch(hash string, width, height int, punch float64) (*image.RGBA, error)
func DecodeInto(dst draw.Image, hash string, punch float64) error
func Components(hash string) (x, y int, err error)
func IsValid(hash string) bool

// Valores reutilizáveis (não seguros para uso concorrente simultâneo).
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
| Componentes X/Y | `1..9` por eixo; fora disso `ErrInvalidComponents` (`Encode`, `Encoder.Encode`) |
| Dimensões do decode | `width > 0` e `height > 0`; fora disso `ErrInvalidDimensions` |
| `punch` | finito e `>= 0`; `NaN`, `Inf` ou negativo → `ErrInvalidPunch` |
| Hash inválido | tamanho errado, flag de tamanho inválido ou caracteres fora do base83 → `ErrInvalidHash` |
| Alpha | ignorado, como na referência: usa a cor sRGB *straight* (`*image.RGBA`/`RGBA64` são des-pré-multiplicados antes); a saída é sempre opaca (alpha 255) |
| Imagem de saída | `Decode`/`DecodePunch` retornam `*image.RGBA` (atribuível a `image.Image`) |
| Imagem vazia / `nil` | `ErrNilImage` |

---

## Performance

O que deixa rápido:

1. **DCT separável** — em vez de `O(W·H·nx·ny)` como as implementações de referência, o encode aplica a transformada 1D em X por linha (`O(W·nx)`) e depois dobra as linhas em Y (`O(nx·ny)` por linha). O decode dobra Y nas cores dos componentes uma vez por linha (`O(nx·ny)`) e avalia X com `O(nx)` por pixel.
2. **Kernels de linha** (`kernels_scalar.go`) desenrolados 4× no encode e com acumulação em linha no decode, tudo em `float32`. No `amd64` com `GOEXPERIMENT=simd` e AVX2+FMA, os mesmos laços usam `simd/archsimd` (`Float32x8`, `MulAdd`) em `kernels_amd64_simd.go`. Não há assembly escrito à mão.
3. **`float32` no caminho quente** com tabelas `cos` em float32; a soma final entre linhas é feita em float64, o que mantém o hash idêntico ao de referência.
4. **Tabelas de consulta** — `sRGB → linear` (256 entradas) no encode; `linear → sRGB` (16384 entradas, construída uma vez com `sync.OnceValue`) no decode.
5. **Paralelismo por linhas** com goroutines (automático acima de 32k pixels; controlado por `Workers`). Imagens pequenas rodam sequencialmente sem overhead.
6. **Leitura direta de pixels** para os tipos de imagem mais comuns, com fallback genérico via `At` para o resto.
7. **Pools e reuso** — funções de pacote usam `sync.Pool`; `Encoder`/`Decoder` reutilizam tabelas, buffers de linha e buffers de saída.

### Resumo dos ganhos

| Comparação | Encode | Decode |
|---|---|---|
| **vs `bbrks/go-blurhash`** (mesma run) | **11–47×** no amd64 (1080p 4×3: 34,4×; 4K: 46,9×); até **211×** em 9×9; 14–55× no arm64 Linux; 20–79× num M2 local | **8–10×** no amd64 (1080p: 10,1×); 11,1× no arm64 Linux; 14,5× num M2 local |
| **vs `buckket/go-blurhash`** | **32–67×** no amd64 (1080p: 67,2×); até **216×** em 9×9; 46–130× no arm64 Linux; 56–155× num M2 local | **124–147×** no amd64 (1080p: 146,6×); 172× no arm64 Linux; 219× num M2 local |
| **SIMD vs escalar (kernel de linha)** | **8,7–8,8×** (AVX2+FMA, amd64) | **19,8–26,4×** (AVX2+FMA, amd64) |
| **SIMD vs escalar (ponta a ponta, amd64)** | **3,1×** (1080p 4×3) | **3,0×** (1080p) |

### Kernels de linha (linha de 1920 px, uma linha, sem goroutines nem I/O)

| Plataforma | Kernel | vetorial | escalar | ganho |
|---|---|---:|---:|---:|
| amd64 AVX2+FMA (`archsimd`, runner `ubuntu-latest`) | Encode, 4 comp. | 736 ns | 6,43 µs | **8,7×** |
| | Encode, 9 comp. | 1,60 µs | 14,0 µs | **8,8×** |
| | Decode, 4 comp. | 894 ns | 17,7 µs | **19,8×** |
| | Decode, 9 comp. | 1,85 µs | 48,7 µs | **26,4×** |
| arm64 NEON (branch `exp/neon-arm64`, **fora do `main`**) | Encode, 4 / 9 comp. | 1,16 / 2,62 µs | 4,29 / 9,65 µs | 3,7× |
| | Decode, 4 / 9 comp. | 1,32 / 2,75 µs | 5,46 / 12,6 µs | 4,1–4,6× |

### Ponta a ponta — 1080p 4×3 (mesma run)

| Plataforma | mine | `Workers=1` | bbrks | buckket | vs bbrks | vs buckket |
|---|---:|---:|---:|---:|---:|---:|
| **runner amd64 (AVX2)**, encode | **1,32 ms** | 4,06 ms | 45,2 ms | 88,4 ms | **34,4×** | **67,2×** |
| **runner amd64 (AVX2)**, decode | **4,61 ms** | 14,0 ms | 46,5 ms | 675 ms | **10,1×** | **146,6×** |
| runner arm64 Linux, encode | 2,61 ms | 10,5 ms | 37,0 ms | 119 ms | 14,2× | 45,6× |
| runner arm64 Linux, decode | 4,68 ms | 15,6 ms | 52,1 ms | 805 ms | 11,1× | 172,2× |
| Apple M2 Pro (local), encode | 1,49 ms | 7,56 ms | 29,7 ms | 83,4 ms | 19,9× | 56,0× |
| Apple M2 Pro (local), decode | 2,45 ms | 11,5 ms | 35,5 ms | 535 ms | 14,5× | 218,7× |

Outros pontos no runner amd64 (mesma run): **9×9 1080p encode 2,07 ms vs 437 ms = 211×**; **4K encode 5,06 ms vs 237 ms = 47×**; decode 256² 173 µs vs 1,39 ms = 8,0×; decode 32² 13,6 µs vs 24,4 µs = 1,8×. Alocações: `Encode` ~1,3–4,0 kB (23 allocs); `Decode` é essencialmente o buffer da imagem de saída (24–25 allocs); `DecodeInto` com `Decoder` reutilizado aloca ~1–17 kB por chamada.

### Como o caminho SIMD do amd64 evoluiu (runner AVX2+FMA)

| Versão | Encode linha nx=4 | Decode linha nx=4 | Encode 1080p 4×3 | Decode 1080p |
|---|---:|---:|---:|---:|
| Escalar (fallback / base) | 6,43 µs | 17,7 µs | 4,06 ms | 14,0 ms |
| SIMD com `LoadFloat32x8Slice` (1ª tentativa) | 7,20 µs | 2,56 µs | 4,32 ms | 6,41 ms |
| **SIMD com ponteiros `*[8]float32` (final)** | **736 ns** | **894 ns** | **1,32 ms** | **4,61 ms** |

A primeira versão pagava uma checagem de bounds por acesso (`LoadFloat32x8Slice`/`StoreSlice`), o que deixava o laço do encode com ~150 instruções por bloco de 16 e só 1,2× sobre o escalar. Trocando por `LoadFloat32x8`/`Store` em `*[8]float32` obtido via `unsafe.Pointer` (sempre `base + offset`, com a janela de 8 floats dentro da alocação para o checkptr do `-race` aceitar), o kernel de encode foi de 7,20 µs para **736 ns** (9,8×). O código `unsafe` fica confinado a `kernels_amd64_simd.go`.

### Dados completos e reprodução

- [`benchmarks/SUMMARY.md`](benchmarks/SUMMARY.md) — dados finais consolidados (todas as plataformas, kernels, progressão e níveis de ganho).
- [`benchmarks/`](benchmarks/) — saída bruta de `go test -bench` dos runners do GitHub Actions (última run).
- Runner: [GitHub Actions run 52572894902](https://github.com/nicolasmmb/blurhash/actions/runs/52572894902) (Go 1.26.12).

```sh
go test -bench . -benchtime=1s        # benchmarks comparativos (bbrks/buckket são dependências só de teste)
go test -run '^$' -bench 'Rows' .     # kernels vetoriais vs escalares (amd64 + GOEXPERIMENT=simd)
./scripts/test-alpine.sh --bench      # suíte em Alpine + validação AVX2 sob QEMU + benchmarks (arm64)
```

Runners de CI são compartilhados e ruidosos (o `bbrks` no encode 1080p variou 42–45 ms entre runs); compare sempre dentro da mesma run.

---

## SIMD explicado de forma simples

### Onde o tempo é gasto

O BlurHash resume uma imagem numa grade pequena de médias ponderadas por cossenos
e consegue reconstruir uma imagem borrada a partir dessa grade. Dois laços fazem
quase todo o trabalho:

- **Encode, por linha da imagem:** para cada componente `i`, multiplica os pixels
  da linha por `cos(i·π·x/width)` e soma tudo (separadamente para R, G e B).
- **Decode, por linha da imagem:** para cada pixel `x`, multiplica as cores dos
  componentes por `cos(i·π·x/width)` e soma tudo.

Os dois laços são o mesmo tipo de trabalho: *multiplicar uma lista de floats por
uma tabela de cossenos e somar os resultados*. É exatamente o que SIMD (Single
Instruction, Multiple Data) faz bem: uma instrução da CPU soma ou multiplica 4 ou
8 floats de uma vez, em vez de um por vez.

### O que este repositório usa

Existe um único arquivo de SIMD: [`kernels_amd64_simd.go`](kernels_amd64_simd.go).
Ele é compilado **somente** quando o build é para `amd64` **e** `GOEXPERIMENT=simd`
está ligado. Usa o pacote experimental `simd/archsimd` do time do Go, com vetores
de 8 floats (`Float32x8`), que viram instruções AVX2 + FMA. Não há assembly
escrito à mão.

Todo o resto usa os kernels portáveis em Go de
[`kernels_scalar.go`](kernels_scalar.go), que fazem a mesma aritmética um float
por vez.

### Qual caminho roda? (decidido a cada linha)

1. **O arquivo SIMD foi compilado?** (`amd64` + `GOEXPERIMENT=simd`). Se não →
   escalar, fim.
2. **Esta CPU tem AVX2 e FMA?** Verificado uma vez na inicialização com
   `archsimd.X86.AVX2() && archsimd.X86.FMA()`. Se não → escalar.
3. **A linha tem pelo menos 8 pixels de largura?** Se não → escalar (mantém
   imagens minúsculas simples).
4. Caso contrário, o kernel vetorial roda. Os últimos 0–7 pixels de uma linha,
   quando a largura não é múltipla de 8, continuam sendo tratados pelo código
   escalar.

O paralelismo (`Workers`) é outra coisa: divide as linhas entre núcleos da CPU e
funciona igual para os kernels escalar e vetorial.

### O que o SIMD entrega — e o que não entrega

| Camada | Escalar | AVX2+FMA | Ganho |
|---|---:|---:|---:|
| Kernel de linha, encode (4 componentes) | 6,43 µs | **736 ns** | **8,7×** |
| Kernel de linha, decode (4 componentes) | 17,7 µs | **894 ns** | **19,8×** |
| Encode completo, 1080p 4×3 | 4,06 ms | **1,32 ms** | **3,1×** |
| Decode completo, 1080p | 14,0 ms | **4,61 ms** | **3,0×** |

Os kernels ficam 8,7–26,4× mais rápidos, mas a operação inteira fica cerca de 3×
mais rápida: ler e converter pixels, a tabela sRGB e escrever a imagem de saída
são trabalho escalar que o SIMD daqui não toca (e vários núcleos já escondem parte
do tempo dos kernels).

Num Mac com Apple Silicon (arm64) o pacote `archsimd` não existe no Go 1.26, então
os números lá são todos escalares. Os ganhos grandes sobre as outras bibliotecas
no arm64 vêm do algoritmo (DCT separável, tabelas de consulta, `float32`,
paralelismo), não do SIMD.

### Qual código roda em cada plataforma

| Build | Kernel de linha usado |
|---|---|
| `amd64` + `GOEXPERIMENT=simd` + CPU com AVX2+FMA | `kernels_amd64_simd.go` (`simd/archsimd`) |
| `amd64` + `GOEXPERIMENT=simd` + CPU sem AVX2/FMA | escalar (checagem em runtime) |
| `amd64` sem `GOEXPERIMENT=simd` | escalar |
| `arm64` (Linux ou macOS, com ou sem o experimento) | escalar |
| qualquer outra arquitetura | escalar |

Para testar o caminho AVX2 você mesmo:

- Numa máquina x86_64 de verdade com AVX2: `GOEXPERIMENT=simd go test ./...` e
  `GOEXPERIMENT=simd go test -run '^$' -bench 'Rows' .`
- Em Apple Silicon: `./scripts/test-alpine.sh` roda o binário amd64 de teste sob
  `qemu-x86_64-static -cpu max`, que expõe AVX2+FMA; o log imprime
  `vector kernels active: true`. Desempenho sob QEMU não significa nada (ele
  emula cada instrução AVX em software), então use só para correção.

### Três lições que moldaram o código

- **As helpers de slice checam bounds.** `LoadFloat32x8Slice` e `StoreSlice` do
  `archsimd` fazem uma checagem de bounds a cada acesso. Isso deixou a primeira
  versão do kernel de encode só 1,2× mais rápida que o escalar, apesar da
  matemática vetorial. Carregar e guardar através de ponteiros `*[8]float32`
  eliminou as checagens e levou o kernel de encode a 9,8× sobre o escalar.
- **Ponteiros precisam ficar dentro da alocação.** `go test -race` liga o
  `checkptr`, que rejeita aritmética de ponteiro que cai fora do array original.
  Por isso os kernels sempre calculam `base + offset` (nunca avançam um ponteiro
  além do fim), o que mantém o `-race` limpo.
- **NEON foi testado e descartado.** Assembly NEON escrito à mão para arm64
  funcionava (kernels de linha 3,7–4,6× mais rápidos, 1,5–2,6× ponta a ponta num
  M2), mas optamos por manter só o pacote experimental do time do Go para limitar
  o custo de manutenção. Ficou preservado no branch local `exp/neon-arm64` caso o
  `archsimd` ganhe arm64.

O caminho SIMD custa ~120 linhas num arquivo, uma checagem de recurso de CPU por
processo e um branch previsível por linha. Se AVX2/FMA faltar, ou o experimento
não estiver ligado, a biblioteca compila e roda exatamente igual, só que escalar.

---

## Qualidade e testes

- **O encode é byte-a-byte idêntico** ao `bbrks/go-blurhash` para todas as
  combinações de componentes de 1×1 até 9×9 em 11 tipos/formas de imagem (NRGBA
  opaca e com alpha, RGBA, Gray, Gray16, NRGBA64, YCbCr 4:2:0 e 4:4:4, Paletted,
  CMYK no caminho genérico), tamanhos de 1×1 a 257×129, incluindo `SubImage` com
  bounds não nulos.
- **O decode difere no máximo 1 nível por canal** do `bbrks/go-blurhash`.
- **Fuzz**: `FuzzDecode` rodou 5,7 milhões de execuções sem panic (achou e
  corrigiu um índice fora de faixa no campo DC quando o valor base83 de 4
  caracteres passa de 2²⁴).
- **Kernels vetoriais** (`kernels_test.go`): comparados com os kernels escalares
  para toda largura de 1 a 1000 (todos os restos de bloco) e todos os componentes
  1..9, mais encode/decode completo com e sem vetorização (`forceScalarKernels`),
  exigindo hashes idênticos e diferença de decode ≤ 1. Pulados automaticamente
  onde o `archsimd` não é compilado ou a CPU não tem AVX2+FMA.
- **Concorrência**: `go test -race` passa, incluindo uso concorrente das funções
  de pacote.
- **Caminho AVX2 executado de verdade**: `vector kernels active: true` no runner
  `ubuntu-latest` (AVX2+FMA real, `-race` com checkptr) e sob
  `qemu-x86_64-static -cpu max` no Alpine (suíte completa + `-d=checkptr` + testes
  de equivalência vetorial×escalar).
- **Notas de memória**: um `Decoder` reutilizável guarda buffers de linha
  (`3·w·4` bytes por worker, ~0,5 MB para 4K com 10 workers) além das tabelas de
  cosseno; `Encode`/`Decode` de pacote usam `sync.Pool` e podem manter esses
  buffers no maior tamanho já visto.

```sh
go test ./...                                 # testes unitários, exemplos e compatibilidade com as referências
go test -race ./...
go test -run '^$' -fuzz FuzzDecode -fuzztime=15s
go test -run '^$' -bench 'Rows' .             # kernels vetoriais vs escalares (amd64 + GOEXPERIMENT=simd)

# build amd64 com o experimento SIMD (precisa de CPU com AVX2+FMA para exercitar os kernels)
GOARCH=amd64 GOEXPERIMENT=simd go vet ./...
GOARCH=amd64 GOEXPERIMENT=simd go test -c -o /tmp/bh_amd64.test . && /tmp/bh_amd64.test
```

### GitHub Actions

[`.github/workflows/ci.yml`](.github/workflows/ci.yml) roda a cada push/PR (e em
`workflow_dispatch`):

- **`test`** — `ubuntu-latest` com `GOEXPERIMENT=simd` (+ `-race`), `ubuntu-latest`
  sem o experimento (fallback escalar), `ubuntu-24.04-arm` e `macos-latest`
  (arm64). O job amd64 com SIMD registra `vector kernels active: true`.
- **`benchmark`** — `ubuntu-latest` (amd64, AVX2+FMA), `ubuntu-24.04-arm` e
  `macos-latest` rodam `go test -bench . -benchtime=1s`; a saída bruta vai para o
  **job summary** da run e para os artefatos `bench-<runner>` (30 dias). Cópia da
  última run em [`benchmarks/`](benchmarks/).

### Testes em Alpine (Docker) e validação do caminho AVX2

[`scripts/test-alpine.sh`](scripts/test-alpine.sh) compila binários de teste
estáticos (`CGO_ENABLED=0`), roda a suíte numa imagem mínima `alpine:3.22` e
valida o caminho vetorial do amd64 sob QEMU; o [`Dockerfile`](Dockerfile) faz o
mesmo em duas etapas (`golang:1.26-alpine` → `alpine:3.22`):

```sh
./scripts/test-alpine.sh          # testes (arm64 nativo, fallback amd64, amd64 AVX2 via QEMU)
./scripts/test-alpine.sh --bench  # + benchmarks comparativos no arm64 nativo

docker build -t blurhash-alpine . && docker run --rm blurhash-alpine
docker build --platform linux/amd64 --build-arg GOEXPERIMENT=simd -t blurhash-alpine-amd64 . \
  && docker run --rm --platform linux/amd64 blurhash-alpine-amd64
```

A execução no QEMU valida que os kernels AVX2 produzem os mesmos resultados que o
escalar (incluindo hashes byte-a-byte iguais ao `bbrks`); ela não mede velocidade.

---

## Estrutura do repositório

| Arquivo | Conteúdo |
|---|---|
| `blurhash.go` | doc do pacote, erros, base83, `Components`, `IsValid` |
| `srgb.go` | conversões sRGB↔linear e tabelas de consulta |
| `source.go` | leitura de linhas por tipo de imagem e conversão para luz linear |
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

- O BlurHash não carrega alpha; imagens decodificadas são sempre opacas (alpha 255).
- `Decode` retorna `*image.RGBA` (opaca); atribua a `image.Image` se precisar.
- Componentes X/Y válidos são `1..9`; hashes fora do formato base83 retornam `ErrInvalidHash`.
- Tabelas de cosseno e buffers são proporcionais à largura (e altura para Y) da
  imagem; uma imagem 4K usa poucos MB num `Encoder`/`Decoder` reutilizável.
- No `arm64` não há caminho SIMD hoje (o pacote `archsimd` é amd64-only).
- Dependências só de teste (`bbrks/go-blurhash` e `buckket/go-blurhash`) nunca são
  importadas pela biblioteca; ela depende apenas da stdlib.
- `kernels_amd64_simd.go` usa aritmética de ponteiro com `unsafe` (`base + offset`)
  para evitar as checagens de bounds por acesso das helpers de slice do `archsimd`;
  é coberto pelos testes de equivalência vetorial×escalar e pelo `-race`/checkptr.
