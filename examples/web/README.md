# BlurHash POC — Go + htmx

POC mínima para ver o hash sendo gerado e decodificado no browser:

- **Imagem → hash**: escolha um PNG/JPEG/GIF (ou clique em “usar imagem de exemplo”), escolha os componentes X/Y e veja o hash gerado, o tempo do `Encode` e o hash já decodificado ao lado da imagem original.
- **Hash → imagem**: cole qualquer blurhash, ajuste largura, altura e punch e veja o placeholder decodificado. O hash de exemplo já é decodificado ao abrir a página.
- Botões “copiar” e “decodificar este hash →” para levar o hash gerado direto ao decodificador.

Tudo é renderizado no servidor com a biblioteca (`Encode` / `DecodePunch`); o htmx (CDN) só dispara `hx-post` / `hx-get` e troca fragmentos HTML. Não há build de frontend.

## Rodar

```sh
# na raiz do módulo
go run ./examples/web            # http://127.0.0.1:8787
go run ./examples/web -addr :9000
```

O binário não tem dependências além da stdlib (CGO desligado funciona: `CGO_ENABLED=0 go build ./examples/web`).

## Rotas

| Rota | Entrada | Saída |
|---|---|---|
| `GET /` | — | página HTML com os dois formulários |
| `POST /encode` | multipart: `image` (arquivo), `x`, `y`; ou `?sample=1` para usar a imagem procedural | fragmento HTML com hash, miniaturas e tempo |
| `POST /decode` | form: `hash`, `w`, `h`, `punch` | fragmento HTML com a imagem `<img src="/img?...">` |
| `GET /img` | query: `hash`, `w`, `h`, `punch` | PNG decodificado (400 para hash inválido) |

Limites: upload até 24 MB; `w`/`h` limitados a 8..1024; `punch` a 0..5 (inválido → 1); componentes X/Y a 1..9.

## Testes

```sh
go test ./examples/web
```

Cobrem a página inicial, encode por upload e por exemplo (comparando com `blurhash.Encode` direto), limites de componentes, erros amigáveis, decode com clamp de dimensões/punch, `/img` pixel-a-pixel contra `blurhash.Decode`, respostas 400 e o redimensionamento da miniatura.
