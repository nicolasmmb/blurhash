# blurhash (Go puro, sem CGO)

Implementação completa de [BlurHash](https://blurhash.com) em Go puro:

- **Encode**: imagem → string blurhash (`Encode`, `Encoder`).
- **Decode**: string blurhash → imagem `*image.RGBA` (`Decode`, `DecodePunch`, `DecodeInto`, `Decoder`).
- Utilitários: `Components`, `IsValid`, `Encode`/`Decode` com pools internos (seguros para uso concorrente).
- **SIMD sem CGO e sem assembly próprio**: usa somente o pacote experimental `simd/archsimd` (AVX2+FMA) em builds `amd64` com `GOEXPERIMENT=simd`; todo o resto (arm64, amd64 sem o experimento, CPUs sem AVX2/FMA) usa kernels escalares em Go puro.

O módulo é `github.com/nicolasmmb/blurhash` (Go 1.22+; os kernels SIMD em amd64 exigem Go 1.26+ com `GOEXPERIMENT=simd`).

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

## Exemplo web (htmx)

`examples/web` é uma POC em Go + htmx (sem build de frontend): envie uma imagem e veja o hash gerado junto com a **simulação de fade ao carregar usando a própria imagem enviada** — o placeholder do blurhash aparece na hora e a sua imagem chega depois de um atraso simulado no servidor, entrando com `opacity: 0 → 1` em 0,8 s (atraso configurável em 0,6 / 1,5 / 3 s e botão para reiniciar o fade). Há também o painel para colar qualquer hash e decodificá-lo com largura, altura e punch.

```sh
go run ./examples/web          # http://127.0.0.1:8787
go run ./examples/web -addr :9000
```

O htmx (via CDN) só faz `hx-post`/`hx-get` e troca fragmentos HTML; `Encode`/`DecodePunch` rodam no servidor com esta lib. A imagem enviada fica em memória (últimos 16 envios, JPEG ≤1280 px) e é servida por `GET /real?id=…&delay=…` após o atraso; `GET /fade?id=…&delay=…` re-renderiza a área de fade com um nonce novo. Demais rotas: `GET /`, `POST /encode` (multipart `image`, `x`, `y`), `POST /decode` (`hash`, `w`, `h`, `punch`), `GET /img?hash=…&w=…&h=…&punch=…` (PNG). Detalhes em [`examples/web/README.md`](examples/web/README.md).

## Performance

O que foi feito para ser rápido:

1. **DCT separável**: em vez de `O(W·H·nx·ny)` como as libs de referência, o encode faz a transformada 1D em X por linha (`O(W·nx)`) e só então acumula em Y (`O(nx·ny)` por linha). Decode idem: dobra o eixo Y em `O(nx·ny)` por linha e avalia X com `O(nx)` por pixel.
2. **Kernels de linha** (`kernels_scalar.go`) desenrolados 4x (encode) e com acumulação em linha (decode) sobre `float32`. No `amd64` com `GOEXPERIMENT=simd` e CPU com AVX2+FMA, os mesmos laços usam `simd/archsimd` (`Float32x8`, `MulAdd`), em `kernels_amd64_simd.go`. **Não há assembly escrito à mão**: o único código SIMD é o do pacote experimental do Go.
3. **float32 no caminho quente** com tabelas `cos` em float32; a soma final entre linhas é feita em float64 (mantém a precisão e o hash idêntico ao de referência).
4. **LUTs**: `sRGB → linear` (256 entradas) no encode; `linear → sRGB` (16384 entradas, construída uma única vez via `sync.OnceValue`) no decode.
5. **Paralelismo por linhas** com goroutines (automático acima de 32k pixels; `Workers` controla). Imagens pequenas rodam sequencialmente sem overhead.
6. **Leitura direta de pixels** para `*image.NRGBA`, `*image.RGBA`, `*image.Gray`, `*image.Gray16`, `*image.NRGBA64`, `*image.RGBA64`, `*image.YCbCr` e `*image.Paletted`; outros tipos caem num caminho genérico via `At`.
7. **Pools e reuso**: funções de pacote usam `sync.Pool`; `Encoder`/`Decoder` reutilizam tabelas, buffers de linha e buffers de saída.

### Benchmarks

Apple M2 Pro (10 cores), macOS arm64, Go 1.26.3, `go test -bench . -benchtime=1s`.
Comparação com `github.com/bbrks/go-blurhash v1.2.0` (também Go puro, já otimizada) e `github.com/buckket/go-blurhash v1.1.0` (porte direto da referência). **Neste Mac (arm64) o caminho vetorial do `archsimd` não existe no Go 1.26.3, então estes números são do fallback escalar**; o mesmo código roda mais rápido em amd64 com AVX2+FMA.

**Encode** (imagem NRGBA sintética, 4x3 componentes):

| Tamanho | mine (paralelo) | mine (`Workers=1`) | bbrks | buckket | vs bbrks | vs buckket |
|---|---:|---:|---:|---:|---:|---:|
| 256×256 | 101 µs | 249 µs | 930 µs | 2,63 ms | 9,2× | 26× |
| 1024×768 | 646 µs | 2,88 ms | 11,2 ms | 31,7 ms | 17,3× | 49× |
| 1920×1080 | 1,49 ms | 7,56 ms | 29,7 ms | 83,4 ms | 19,9× | 56× |
| 3840×2160 | 5,29 ms | 30,3 ms | 120 ms | 337 ms | 22,6× | 64× |
| 1920×1080, 9x9 | 2,57 ms | 13,6 ms | 202 ms | 399 ms | 78,5× | 155× |

**Decode** (hash `L6PZfSi_.AyE_3t7t7R**0o#DgR4`, 4x3 componentes):

| Tamanho | mine | mine (`Workers=1`) | mine reuso (`DecodeInto`) | bbrks | buckket | vs bbrks | vs buckket |
|---|---:|---:|---:|---:|---:|---:|---:|
| 32×32 | 7,6 µs | 7,6 µs | 7,1 µs | 19,7 µs | 289 µs | 2,6× | 38× |
| 256×256 | 158 µs | 380 µs | 136 µs | 1,16 ms | 17,2 ms | 7,3× | 109× |
| 1024×576 | 909 µs | 3,31 ms | 812 µs | 10,2 ms | 153 ms | 11,2× | 168× |
| 1920×1080 | 2,45 ms | 11,5 ms | 2,14 ms | 35,5 ms | 535 ms | 14,5× | 219× |

Alocações por operação: `Encode` ~1,3–4,0 kB (23 allocs, quase todas das goroutines/workers), `Decode` ~264 kB a 8,3 MB = praticamente só o buffer da imagem de saída (24–25 allocs); `DecodeInto` com `Decoder` reutilizado faz ~1–17 kB por chamada.

Para reproduzir:

```sh
cd blurhash
go test -bench . -benchtime=1s
go test -run '^$' -bench 'Rows' .      # kernels vetoriais vs escalares (amd64 + GOEXPERIMENT=simd)
```

### Sobre SIMD no Go (decisão e custo)

- **Somente a lib experimental.** O único código SIMD da lib é `kernels_amd64_simd.go`, com build tag `amd64 && goexperiment.simd`, usando `simd/archsimd` (`Float32x8`, `MulAdd`, `LoadFloat32x8Slice`, `BroadcastFloat32x8`, `StoreSlice`). Fora dessa combinação o arquivo nem é compilado: `kernels_generic.go` chama os kernels escalares. Zero assembly, zero CGO, zero dependências de terceiros em runtime.
- **O experimento é amd64-only.** Em Go 1.26.3 o `simd/archsimd` não tem tipos NEON para arm64 (só arquivos `*_amd64.go`). Por isso, neste Mac (arm64) os benchmarks acima são escalares.
- **Custo do caminho SIMD:** ~120 linhas em um arquivo, uma checagem de feature por processo (`archsimd.X86.AVX2() && archsimd.X86.FMA()`), uma checagem por linha (`useSIMD`/`forceScalarKernels`/`w < 8` — 2 loads e branches previsíveis, < 0,2% de uma linha de 1920 px). Requer AVX2+FMA; se faltar, cai automaticamente no escalar.
- **O que foi avaliado e descartado:** kernels NEON em assembly Go escritos à mão para arm64. Funcionavam (hashes idênticos; 3,7–4,6× nos kernels de linha e 1,5–2,6× ponta a ponta neste Mac), mas foram removidos para manter o custo baixo: ~230 linhas de `.s`/wrapper e três pegadinhas do assembler arm64 do Go (não há `VFADD`/`VFADDP` vetoriais; `VADD .S4` e `VADDV .S4` são inteiros; escrita escalar em `F0` zera os outros lanes de `V0`). Ficou preservado no branch local `exp/neon-arm64` caso o `archsimd` ganhe arm64.
- **O que foi executado localmente:** em arm64, todos os testes (unitários, compatibilidade byte-a-byte com `bbrks`, race, fuzz seeds) e os benchmarks. Para `amd64 && goexperiment.simd`: `go vet`, compilação e suíte completa sob `qemu-x86_64-static -cpu max` (AVX2+FMA), incluindo `-d=checkptr`; o Rosetta deste Mac não tem AVX2, então localmente o binário amd64 sem QEMU roda o fallback.
- **O que foi validado nos runners do GitHub Actions:** `vector kernels active: true` no `ubuntu-latest` (amd64 com AVX2+FMA real), suíte completa + `-race` (com checkptr) passando, e benchmarks reais de amd64/arm64/macOS — ver “GitHub Actions” abaixo.

## Correção e compatibilidade

O comportamento foi validado contra as duas libs de referência em Go:

- **Encode é byte-a-byte idêntico** ao `bbrks/go-blurhash` para todas as combinações de 1x1 até 9x9 em 11 tipos/formas de imagem (NRGBA opaca e com alpha, RGBA, Gray, Gray16, NRGBA64, YCbCr 4:2:0 e 4:4:4, Paletted, CMYK no caminho genérico), tamanhos de 1×1 a 257×129, incluindo `SubImage` com bounds não nulos.
- **Decode difere no máximo 1 nível por canal** do `bbrks/go-blurhash` (hash de teste, hashes gerados, todos os tamanhos, incl. ímpares e 1×1).
- **Alpha é ignorado**, como manda a referência: usa-se a cor sRGB "straight" (não pré-multiplicada). Em `*image.RGBA`/`*image.RGBA64` os canais são des-pré-multiplicados antes de linearizar; o `buckket` pré-multiplica e por isso diverge nesse caso (os testes contra ele cobrem só imagens opacas).
- **Fuzz**: `FuzzDecode` rodou 5,7 milhões de execuções sem panic (achou e corrigiu um índice fora de faixa no campo DC quando a base83 de 4 chars passa de 2²⁴ — os bytes agora são mascarados).
- `go test -race` passa, incluindo uso concorrente das funções de pacote.
- `kernels_test.go` compara os kernels vetoriais com os escalares para todas as larguras de 1 a 1000 (todos os restos de bloco) e todos os componentes 1..9, e roda encode/decode completo com e sem vetorização (`forceScalarKernels`), exigindo hashes idênticos e decode com diferença ≤ 1. Esses testes são pulados automaticamente onde o `archsimd` não está compilado (arm64, amd64 sem `GOEXPERIMENT=simd`) ou a CPU não tem AVX2+FMA.

```sh
go test ./...          # unitários + compatibilidade com as referências
go test -race ./...
go test -run '^$' -fuzz FuzzDecode -fuzztime=15s
go test -run '^$' -bench 'Rows' .   # kernels vetoriais vs escalares (amd64 + GOEXPERIMENT=simd)

# amd64 com o experimento SIMD (precisa de CPU com AVX2+FMA para exercitar os kernels)
GOARCH=amd64 GOEXPERIMENT=simd go vet ./...
GOARCH=amd64 GOEXPERIMENT=simd go test -c -o /tmp/bh_amd64.test . && /tmp/bh_amd64.test
```

### GitHub Actions: testes e benchmarks em runners reais

Repositório: <https://github.com/nicolasmmb/blurhash>. O workflow `.github/workflows/ci.yml` roda a cada push/PR (e em `workflow_dispatch`):

- **`test`** — `ubuntu-latest` com `GOEXPERIMENT=simd` (+ `-race`), `ubuntu-latest` sem o experimento (fallback), `ubuntu-24.04-arm` e `macos-latest` (arm64). Todos passam; no job amd64 com SIMD o log mostra `vector kernels active: true`.
- **`benchmark`** — `ubuntu-latest` (amd64, AVX2+FMA), `ubuntu-24.04-arm` e `macos-latest` rodam `go test -bench . -benchtime=1s`; o resultado bruto vai para o **job summary** de cada run e para os artefatos `bench-<runner>` (30 dias). Os arquivos da última run estão em [`benchmarks/`](benchmarks/).

Dados da run [52572894902](https://github.com/nicolasmmb/blurhash/actions/runs/52572894902) (Go 1.26.12, runner `ubuntu-latest` com 4 vCPUs, AVX2+FMA ativo):

**Kernels de linha (1920 px, 1 linha, AVX2 vetorial vs escalar):**

| Kernel | AVX2 | escalar | ganho |
|---|---:|---:|---:|
| Encode, 4 componentes | 736 ns | 6,43 µs | 8,7× |
| Encode, 9 componentes | 1,60 µs | 14,0 µs | 8,8× |
| Decode, 4 componentes | 894 ns | 17,7 µs | 19,8× |
| Decode, 9 componentes | 1,85 µs | 48,7 µs | 26,4× |

**Ponta a ponta (amd64, 4 vCPUs):**

| Caso | mine | mine (`Workers=1`) | bbrks | buckket | vs bbrks | vs buckket |
|---|---:|---:|---:|---:|---:|---:|
| Encode 1080p, 4x3 | 1,32 ms | 4,06 ms | 45,2 ms | 88,4 ms | 34,4× | 67× |
| Encode 1080p, 9x9 | 2,07 ms | 6,18 ms | 437 ms | 449 ms | 211× | 216× |
| Encode 4K, 4x3 | 5,06 ms | 15,7 ms | 237 ms | 337 ms | 47× | 66,5× |
| Decode 1080p | 4,61 ms | 14,0 ms | 46,5 ms | 675 ms | 10,1× | 147× |
| Decode 1080p (reuso) | 3,90 ms | — | — | — | — | — |

Runners são compartilhados e ruidosos (o `bbrks` variou 42–45 ms no encode 1080p entre runs); compare sempre dentro da mesma run.

**Lição de desempenho do caminho AVX2:** a primeira versão usava `archsimd.LoadFloat32x8Slice`/`StoreSlice`; cada acesso carrega uma checagem de bounds e um branch de panic, e o laço do encode compilou com ~150 instruções por bloco de 16 (só 1,2× sobre o escalar no runner). Trocando por `LoadFloat32x8`/`Store` em `*[8]float32` obtido de `unsafe.Pointer` (sempre `base + offset`, janela de 8 dentro da alocação, para o `checkptr` do `-race` aceitar), o kernel de encode foi de 7,20 µs para **736 ns** (9,8×) e o encode 1080p de 4,32 ms para **1,32 ms**; o decode 1080p foi de 6,41 ms para **4,61 ms**. O código `unsafe` fica confinado a `kernels_amd64_simd.go` e é coberto pelos testes de equivalência vetorial×escalar.

### Testes em Alpine (Docker) e validação do caminho AVX2

O script `scripts/test-alpine.sh` compila binários de teste estáticos (`CGO_ENABLED=0`), roda a suíte em `alpine:3.22` mínimo e valida o caminho vetorial do `amd64` sob QEMU:

```sh
./scripts/test-alpine.sh          # testes (arm64 nativo, amd64 fallback, amd64 AVX2 via QEMU)
./scripts/test-alpine.sh --bench  # + benchmarks comparativos no arm64 nativo
```

O `Dockerfile` faz o equivalente em duas etapas (`golang:1.26-alpine` → `alpine:3.22`):

```sh
docker build -t blurhash-alpine . && docker run --rm blurhash-alpine
docker build --platform linux/amd64 --build-arg GOEXPERIMENT=simd -t blurhash-alpine-amd64 . \
  && docker run --rm --platform linux/amd64 blurhash-alpine-amd64
```

Resultado (Go 1.26.12, `alpine:3.22`, Docker Desktop em Apple M2 Pro):

| Etapa | Resultado |
|---|---|
| arm64 nativo, suíte completa | **PASS** |
| amd64, emulação padrão (Rosetta, sem AVX2) | **PASS** — fallback escalar |
| amd64 sob `qemu-x86_64-static -cpu max` (AVX2+FMA) | **PASS**, `vector kernels active: true` — suíte completa, incluindo hashes byte-a-byte iguais ao `bbrks`, `TestSIMDKernelsMatchScalar` (larguras 1..1000 × componentes 1..9) e `TestForceScalarMatchesSIMD` |

O QEMU com `-cpu max` (v7.2+) expõe AVX2/FMA ao binário Go, então o `archsimd` é realmente exercitado — é a primeira validação **funcional** do caminho AVX2 (antes só havia compilação/vet). Desempenho sob QEMU TCG não é representativo (ele emula cada instrução AVX via helper: os kernels vetoriais medem ~6× mais lento que o escalar ali); o ganho de velocidade em amd64 real ainda precisa ser medido em hardware x86_64 com AVX2.

Benchmarks no Alpine arm64 (container, 10 vCPUs; o paralelismo rende um pouco menos que no macOS por causa da VM, e os refs são single-thread):

| Caso | mine | mine (`Workers=1`) | bbrks | buckket | vs bbrks | vs buckket |
|---|---:|---:|---:|---:|---:|---:|
| Encode 1080p, 4x3 | 1,80 ms | 7,77 ms | 30,4 ms | 87,2 ms | 16,9× | 48× |
| Encode 1080p, 9x9 | 3,17 ms | 13,8 ms | 205 ms | 404 ms | 65× | 127× |
| Encode 4K, 4x3 | 6,38 ms | 31,1 ms | 121 ms | 340 ms | 19× | 53× |
| Decode 1080p | 3,64 ms | 11,7 ms | 36,6 ms | 539 ms | 10,1× | 148× |
| Decode 1080p (reuso) | 2,80 ms | — | — | — | — | — |

## Estrutura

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
| `kernels_test.go` / `bench_kernels_test.go` | equivalência vetorial×escalar e benchmarks dos kernels |
| `compat_test.go` | testes de compatibilidade com bbrks e buckket |
| `blurhash_test.go` | erros, punch, sub-imagens, concorrência, determinismo, fuzz |
| `bench_test.go` | benchmarks comparativos |
| `Dockerfile` | build multi-stage (`golang:1.26-alpine` → `alpine:3.22`) para rodar os testes |
| `scripts/test-alpine.sh` | suíte em Alpine + validação AVX2 sob QEMU + benchmarks opcionais |
| `.github/workflows/ci.yml` | CI: testes (amd64 SIMD+race, amd64 scalar, arm64 Linux, macOS arm64) e benchmarks com artefatos |
| `benchmarks/` | saída bruta de `go test -bench` dos runners da última run e `SUMMARY.md` consolidado |
| `examples/web/` | POC web em Go + htmx: gera o hash, simula o fade do placeholder para a imagem enviada e decodifica hashes |

## Limitações / notas

- O BlurHash não carrega alpha; a imagem decodificada é sempre opaca (alpha 255).
- Tabelas de cosseno e buffers são proporcionais à largura (e altura para Y); uma imagem 4K usa poucos MB no `Encoder`/`Decoder` reutilizável.
- `Decode` retorna `*image.RGBA` (opaca). Se precisar de `image.Image` é só atribuir.
- Dependências de teste (`bbrks/go-blurhash` e `buckket/go-blurhash`) só são usadas em `_test.go`.
- O arquivo `kernels_amd64_simd.go` depende de `GOEXPERIMENT=simd`, que é experimental e não tem promessa de compatibilidade do Go; sem o experimento a lib continua compilando e usando o fallback escalar. Em arm64 não há caminho vetorial (o `archsimd` ainda não suporta arm64).
- `Decoder` reutilizável mantém buffers de linha (`3·w·4` bytes por worker, ~0,5 MB para 4K com 10 workers) além das tabelas de cosseno; `Decode`/`Encode` de pacote usam `sync.Pool` e podem reter esses buffers para o maior tamanho já processado.
