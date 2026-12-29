package blurhash_test

import (
	"bytes"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/png"

	bh "github.com/nicolasmmb/blurhash"
)

// exampleImage builds a small deterministic gradient for the examples.
func exampleImage(w, h int) *image.NRGBA {
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.SetNRGBA(x, y, color.NRGBA{
				R: uint8(x * 255 / max(w-1, 1)),
				G: uint8(y * 255 / max(h-1, 1)),
				B: 128,
				A: 255,
			})
		}
	}
	return img
}

func ExampleEncode() {
	img := exampleImage(64, 48)

	hash, err := bh.Encode(img, 4, 3)
	if err != nil {
		panic(err)
	}
	x, y, _ := bh.Components(hash)
	fmt.Printf("%s (%d caracteres, %dx%d componentes)\n", hash, len(hash), x, y)
	// Output: L$HVCg2Y$5Sgl|azjtf7gcfjfQfj (28 caracteres, 4x3 componentes)
}

func ExampleEncode_components() {
	img := exampleImage(64, 48)

	// 1x1 guarda só a cor média (6 caracteres); 9x9 guarda mais detalhe (166).
	for _, c := range [][2]int{{1, 1}, {4, 3}, {9, 9}} {
		hash, _ := bh.Encode(img, c[0], c[1])
		fmt.Printf("%dx%d -> %d caracteres\n", c[0], c[1], len(hash))
	}
	// Output:
	// 1x1 -> 6 caracteres
	// 4x3 -> 28 caracteres
	// 9x9 -> 166 caracteres
}

func ExampleDecode() {
	img, err := bh.Decode("L6PZfSi_.AyE_3t7t7R**0o#DgR4", 64, 32)
	if err != nil {
		panic(err)
	}
	c := img.RGBAAt(32, 16)
	fmt.Printf("%dx%d, opaco=%v, centro=rgb(%d,%d,%d)\n",
		img.Bounds().Dx(), img.Bounds().Dy(), c.A == 255, c.R, c.G, c.B)
	// Output: 64x32, opaco=true, centro=rgb(214,205,194)
}

func ExampleDecodePunch() {
	const hash = "L6PZfSi_.AyE_3t7t7R**0o#DgR4"

	// punch escala os componentes AC: 0 achata na cor média (só o DC),
	// 1 é o padrão e valores maiores aumentam o contraste.
	flat, _ := bh.DecodePunch(hash, 32, 32, 0)
	contrast, _ := bh.DecodePunch(hash, 32, 32, 2)

	c0 := flat.RGBAAt(0, 0)
	c1 := contrast.RGBAAt(0, 0)
	fmt.Printf("punch 0: rgb(%d,%d,%d)\n", c0.R, c0.G, c0.B)
	fmt.Printf("punch 2: rgb(%d,%d,%d)\n", c1.R, c1.G, c1.B)
	// Output:
	// punch 0: rgb(221,217,213)
	// punch 2: rgb(236,238,238)
}

func ExampleDecodeInto() {
	canvas := image.NewRGBA(image.Rect(0, 0, 48, 32))

	// Decodifica direto no canvas, sem alocar uma imagem nova.
	if err := bh.DecodeInto(canvas, "L6PZfSi_.AyE_3t7t7R**0o#DgR4", 1); err != nil {
		panic(err)
	}
	fmt.Println("primeiro:", canvas.RGBAAt(0, 0))

	// Reutilizar o mesmo canvas sobrescreve todos os pixels.
	if err := bh.DecodeInto(canvas, "LEHV6nWB2yk8pyo0adR*.7kCMdnj", 1.5); err != nil {
		panic(err)
	}
	fmt.Println("segundo: ", canvas.RGBAAt(0, 0))
	// Output:
	// primeiro: {229 228 226 255}
	// segundo:  {126 170 189 255}
}

func ExampleEncoder() {
	enc := bh.NewEncoder() // zero value pronto para uso
	enc.Workers = 4        // 1 = sequencial; < 1 = GOMAXPROCS

	// O mesmo Encoder reutiliza tabelas de cosseno e buffers entre chamadas.
	h1, err := enc.Encode(exampleImage(64, 48), 4, 3)
	if err != nil {
		panic(err)
	}
	h2, err := enc.Encode(exampleImage(32, 32), 4, 3)
	if err != nil {
		panic(err)
	}
	fmt.Println(h1)
	fmt.Println(h2)
	// Output:
	// L$HVCg2Y$5Sgl|azjtf7gcfjfQfj
	// L$Het82swxX8l}WDjte;gJfjfQfj
}

func ExampleDecoder() {
	dec := bh.NewDecoder() // zero value pronto para uso
	dec.Workers = 4

	canvas := image.NewRGBA(image.Rect(0, 0, 64, 32))
	if err := dec.DecodeInto(canvas, "L6PZfSi_.AyE_3t7t7R**0o#DgR4", 1); err != nil {
		panic(err)
	}
	fmt.Println(canvas.Bounds(), "alpha:", canvas.RGBAAt(0, 0).A)
	// Output: (0,0)-(64,32) alpha: 255
}

func ExampleComponents() {
	const hash = "L6PZfSi_.AyE_3t7t7R**0o#DgR4"

	x, y, err := bh.Components(hash)
	fmt.Println("componentes:", x, y, "erro:", err)
	fmt.Println("válido:", bh.IsValid(hash), bh.IsValid("nope"))

	// Decode rejeita o hash inválido; erros são sentinelas embrulhadas com %w.
	_, err = bh.Decode("nope", 32, 32)
	fmt.Println("é ErrInvalidHash:", errors.Is(err, bh.ErrInvalidHash))
	fmt.Println("erro:", err)
	// Output:
	// componentes: 4 3 erro: <nil>
	// válido: true false
	// é ErrInvalidHash: true
	// erro: blurhash: invalid hash: too short (4 bytes)
}

func ExampleDecode_png() {
	img, err := bh.Decode("L6PZfSi_.AyE_3t7t7R**0o#DgR4", 32, 20)
	if err != nil {
		panic(err)
	}

	// *image.RGBA é um image.Image comum: pode ir direto para png.Encode,
	// jpeg.Encode, draw.Draw, etc.
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		panic(err)
	}
	fmt.Printf("PNG magic % x, %dx%d\n", buf.Bytes()[:4], img.Bounds().Dx(), img.Bounds().Dy())
	// Output: PNG magic 89 50 4e 47, 32x20
}

func ExampleEncode_error() {
	// Componentes fora de 1..9 são rejeitados (use errors.Is com os sentinelas).
	_, err := bh.Encode(exampleImage(32, 32), 10, 3)
	fmt.Println("é ErrInvalidComponents:", errors.Is(err, bh.ErrInvalidComponents))
	fmt.Println(err)

	// Decode também valida dimensões.
	_, err = bh.Decode("L6PZfSi_.AyE_3t7t7R**0o#DgR4", 0, 32)
	fmt.Println("é ErrInvalidDimensions:", errors.Is(err, bh.ErrInvalidDimensions))
	fmt.Println(err)
	// Output:
	// é ErrInvalidComponents: true
	// blurhash: components must be between 1 and 9: got x=10 y=3
	// é ErrInvalidDimensions: true
	// blurhash: dimensions must be positive: got width=0 height=32
}
