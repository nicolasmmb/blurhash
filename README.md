# blurhash (Go puro, sem CGO)

Implementação completa de [BlurHash](https://blurhash.com) em Go puro:

- **Encode**: imagem → string blurhash (`Encode`, `Encoder`).
- **Decode**: string blurhash → imagem `*image.RGBA` (`Decode`, `DecodePunch`, `DecodeInto`, `Decoder`).
- Utilitários: `Components`, `IsValid`, `Encode`/`Decode` com pools internos (seguros para uso concorrente).

O módulo está em `blurhash/` (módulo `github.com/nicolasmmb/blurhash` — troque o path no `go.mod` se for publicar em outro lugar).

## Uso

```go
package main

import (
	"fmt"
	"image/jpeg"
	"image/png"
	"os"

	bh "github.com/nicolasmmb/blurhash"
)

func main() {
	// --- Encode: imagem -> string ---
	f, _ := os.Open("foto.jpg")
	defer f.Close()
	img, _ := jpeg.Decode(f) // ou png.Decode, etc.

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
	out, _ := os.Create("placeholder.png")
	defer out.Close()
	png.Encode(out, placeholder)
}
```

### Reutilizando buffers (lotes)

```go
enc := bh.NewEncoder() // zero value também funciona
for _, img := range imagens {
	hash, err := enc.Encode(img, 4, 3) // sem realocar cos/srgb a cada chamada
	_ = hash
	_ = err
}

// Decodificando direto num canvas que você já tem (evita alocar a imagem):
dec := bh.NewDecoder()
err := dec.DecodeInto(canvasRGBA, hash, 1) // canvasRGBA pode ser *image.RGBA ou *image.NRGBA
```

`Encoder` e `Decoder` não são seguros para uso concorrente simultâneo; use um por goroutine ou as funções de pacote (`bh.Encode`, `bh.Decode`, `bh.DecodePunch`, `bh.DecodeInto`), que usam `sync.Pool`.

### API

```go
func Encode(img image.Image, xComponents, yComponents int) (string, error)
func Decode(hash string, width, height int) (*image.RGBA, error)
func DecodePunch(hash string, width, height int, punch float64) (*image.RGBA, error)
func DecodeInto(dst draw.Image, hash string, punch float64) error
func Components(hash string) (x, y int, err error)
func IsValid(hash string) bool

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
```

- `punch`: escala os componentes AC. `1` = padrão; `0` = cor média lisa (só DC); `> 1` = mais contraste.
- Componentes: `1..9` por eixo. `xComponents`/`yComponents` fora disso retornam `ErrInvalidComponents`.
- Erros são sentinelas (`ErrInvalidHash`, `ErrInvalidDimensions`, `ErrInvalidPunch`, `ErrNilImage`) — use `errors.Is`.
- `DecodeInto` aceita qualquer `draw.Image`; `*image.RGBA` e `*image.NRGBA` são preenchidos diretamente (sem imagem temporária).

## Performance

O que foi feito para ser rápido:

1. **DCT separável**: em vez de `O(W·H·nx·ny)` como as libs de referência, o encode faz a transformada 1D em X por linha (`O(W·nx)`) e só então acumula em Y (`O(nx·ny)` por linha). Decode idem: dobra o eixo Y em `O(nx·ny)` por linha e avalia X com `O(nx)` por pixel.
2. **float32 no caminho quente** com tabelas `cos` em float32; a soma final entre linhas é feita em float64 (mantém a precisão e o hash idêntico ao de referência).
3. **LUTs**: `sRGB → linear` (256 entradas) no encode; `linear → sRGB` (16384 entradas, construída uma única vez via `sync.OnceValue`) no decode.
4. **Laço de encode desenrolado 4x** (12 acumuladores independentes) para esconder a latência do FMA; no decode o laço de componentes é desenrolado 2x.
5. **Paralelismo por linhas** com goroutines (automático acima de 32k pixels; `Workers` controla). Imagens pequenas rodam sequencialmente sem overhead.
6. **Leitura direta de pixels** para `*image.NRGBA`, `*image.RGBA`, `*image.Gray`, `*image.Gray16`, `*image.NRGBA64`, `*image.RGBA64`, `*image.YCbCr` e `*image.Paletted`; outros tipos caem num caminho genérico via `At`.
7. **Pools e reuso**: funções de pacote usam `sync.Pool`; `Encoder`/`Decoder` reutilizam tabelas, buffers de linha e buffers de saída.

### Benchmarks

Apple M2 Pro (10 cores), macOS arm64, Go 1.26.3, `go test -bench . -benchtime=1s`.
Comparação com `github.com/bbrks/go-blurhash v1.2.0` (também Go puro, já otimizada) e `github.com/buckket/go-blurhash v1.1.0` (porte direto da referência).

**Encode** (imagem NRGBA sintética, 4x3 componentes):

| Tamanho | mine (paralelo) | mine (`Workers=1`) | bbrks | buckket | vs bbrks | vs buckket |
|---|---:|---:|---:|---:|---:|---:|
| 256×256 | 101 µs | 255 µs | 956 µs | 2,68 ms | 9,5× | 26,6× |
| 1024×768 | 630 µs | 2,93 ms | 11,7 ms | 33,4 ms | 18,6× | 53,0× |
| 1920×1080 | 1,63 ms | 8,35 ms | 30,7 ms | 88,1 ms | 18,8× | 54,1× |
| 3840×2160 | 5,54 ms | 30,3 ms | 120 ms | 335 ms | 21,7× | 60,5× |
| 1920×1080, 9x9 | 3,40 ms | 14,2 ms | 201 ms | 399 ms | 59,2× | 117× |

**Decode** (hash `L6PZfSi_.AyE_3t7t7R**0o#DgR4`, 4x3 componentes):

| Tamanho | mine | mine (`Workers=1`) | mine reuso (`DecodeInto`) | bbrks | buckket | vs bbrks | vs buckket |
|---|---:|---:|---:|---:|---:|---:|---:|
| 32×32 | 7,3 µs | 7,4 µs | 6,7 µs | 19,7 µs | 292 µs | 2,7× | 40× |
| 256×256 | 141 µs | 360 µs | 126 µs | 1,15 ms | 17,4 ms | 8,2× | 123× |
| 1024×576 | 800 µs | 3,11 ms | 627 µs | 10,2 ms | 157 ms | 12,7× | 196× |
| 1920×1080 | 2,25 ms | 10,8 ms | 2,05 ms | 35,8 ms | 538 ms | 15,9× | 239× |

Alocações por operação: `Encode` ~1,3–4,2 kB (23 allocs, quase todas das goroutines/workers), `Decode` ~264 kB a 8,3 MB = praticamente só o buffer da imagem de saída (24–25 allocs); `DecodeInto` com `Decoder` reutilizado faz ~1–16 kB por chamada.

Para reproduzir:

```sh
cd blurhash
go test -bench . -benchtime=1s
```

## Correção e compatibilidade

O comportamento foi validado contra as duas libs de referência em Go:

- **Encode é byte-a-byte idêntico** ao `bbrks/go-blurhash` para todas as combinações de 1x1 até 9x9 em 11 tipos/formas de imagem (NRGBA opaca e com alpha, RGBA, Gray, Gray16, NRGBA64, YCbCr 4:2:0 e 4:4:4, Paletted, CMYK no caminho genérico), tamanhos de 1×1 a 257×129, incluindo `SubImage` com bounds não nulos.
- **Decode difere no máximo 1 nível por canal** do `bbrks/go-blurhash` (hash de teste, hashes gerados, todos os tamanhos, incl. ímpares e 1×1).
- **Alpha é ignorado**, como manda a referência: usa-se a cor sRGB "straight" (não pré-multiplicada). Em `*image.RGBA`/`*image.RGBA64` os canais são des-pré-multiplicados antes de linearizar; o `buckket` pré-multiplica e por isso diverge nesse caso (os testes contra ele cobrem só imagens opacas).
- **Fuzz**: `FuzzDecode` rodou 5,7 milhões de execuções sem panic (achou e corrigiu um índice fora de faixa no campo DC quando a base83 de 4 chars passa de 2²⁴ — os bytes agora são mascarados).
- `go test -race` passa, incluindo uso concorrente das funções de pacote.

```sh
go test ./...          # unitários + compatibilidade com as referências
go test -race ./...
go test -run '^$' -fuzz FuzzDecode -fuzztime=15s
```

## Estrutura

| Arquivo | Conteúdo |
|---|---|
| `blurhash.go` | doc do pacote, erros, base83, `Components`, `IsValid` |
| `srgb.go` | conversões sRGB↔linear e LUTs |
| `source.go` | leitura de linhas por tipo de imagem e conversão para linear |
| `encode.go` | `Encoder`, DCT separável paralelo, quantização e montagem do hash |
| `decode.go` | `Decoder`, parsing, tabelas de cosseno, render paralelo |
| `compat_test.go` | testes de compatibilidade com bbrks e buckket |
| `blurhash_test.go` | erros, punch, sub-imagens, concorrência, determinismo, fuzz |
| `bench_test.go` | benchmarks comparativos |

## Limitações / notas

- O BlurHash não carrega alpha; a imagem decodificada é sempre opaca (alpha 255).
- Tabelas de cosseno e buffers são proporcionais à largura (e altura para Y); uma imagem 4K usa poucos MB no `Encoder`/`Decoder` reutilizável.
- `Decode` retorna `*image.RGBA` (opaca). Se precisar de `image.Image` é só atribuir.
- Dependências de teste (`bbrks/go-blurhash` e `buckket/go-blurhash`) só são usadas em `_test.go`.
