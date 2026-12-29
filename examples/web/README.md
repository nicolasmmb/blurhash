# BlurHash POC — Go + htmx

POC mínima para ver o hash sendo gerado e decodificado no browser:

- **Imagem → hash**: escolha um PNG/JPEG/GIF (ou clique em “usar imagem de exemplo”), escolha os componentes X/Y e veja o hash gerado, o tempo do `Encode` e o hash já decodificado ao lado da imagem original.
- **Hash → imagem**: cole qualquer blurhash, ajuste largura, altura e punch e veja o placeholder decodificado. O hash de exemplo já é decodificado ao abrir a página.
- Botões “copiar” e “decodificar este hash →” para levar o hash gerado direto ao decodificador.
- **Fade ao carregar (simulado)**: 3 imagens procedurais (pôr do sol, oceano, cidade à noite) em que o placeholder do blurhash aparece primeiro e a imagem “real” (640×400) chega depois de um atraso simulado no servidor (0,6 s / 1,5 s / 3 s) e entra com `opacity: 0 → 1` numa transição CSS de 0,8 s — o padrão clássico de blurhash placeholder. Dá para reiniciar a simulação e trocar o atraso pelo seletor (htmx refaz o fragmento com um nonce novo para furar o cache).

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
| `GET /fade` | query: `delay` em ms (0..10000, padrão 1500) | fragmento HTML com os 3 tiles da simulação de fade (placeholder + imagem real + status) |
| `GET /real` | query: `name` (`sunset`, `ocean`, `city`), `w`, `h`, `delay` | PNG “real” servido após `delay` ms (atraso artificial, `Cache-Control: no-store`; 404 para nome desconhecido) |

Limites: upload até 24 MB; `w`/`h` limitados a 8..1024; `punch` a 0..5 (inválido → 1); componentes X/Y a 1..9.

## Testes

```sh
go test ./examples/web
```

Cobrem a página inicial, encode por upload e por exemplo (comparando com `blurhash.Encode` direto), limites de componentes, erros amigáveis, decode com clamp de dimensões/punch, `/img` pixel-a-pixel contra `blurhash.Decode`, respostas 400, o redimensionamento da miniatura, o fragmento de fade (3 tiles, hashes válidos com `/img` 64×40 carregando, nonce novo a cada render, clamp/formatação do atraso) e `/real` (PNG 640×400, resize, clamp de dimensões, atraso aplicado de fato, 404 para nome inválido).
