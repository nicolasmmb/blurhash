# BlurHash POC — Go + htmx

POC mínima para ver o hash sendo gerado, o placeholder virando a sua imagem com fade e o hash sendo decodificado no browser:

- **Imagem → hash + fade ao carregar (simulado)**: escolha um PNG/JPEG/GIF e os componentes X/Y. O resultado mostra o hash gerado, o tempo do `Encode` e a simulação de carregamento com **a própria imagem enviada**: o placeholder (o hash decodificado por `/img`) aparece na hora e a sua imagem (servida por `/real` depois de um atraso simulado no servidor) entra por cima com `opacity: 0 → 1` numa transição CSS de 0,8 s. Dá para trocar o atraso (0,6 s / 1,5 s / 3 s) e reiniciar o fade quantas vezes quiser.
- **Hash → imagem**: o hash de exemplo já é decodificado ao abrir a página; cole qualquer blurhash, ajuste largura, altura e punch e veja o placeholder decodificado.
- Botões “copiar” e “decodificar este hash →” para levar o hash gerado direto ao decodificador.

Tudo é renderizado no servidor com a biblioteca (`Encode` / `DecodePunch`); o htmx (CDN) só dispara `hx-post` / `hx-get` e troca fragmentos HTML. Não há build de frontend nem imagens de exemplo: o fade usa a imagem que você enviou.

## Rodar

```sh
# na raiz do módulo
go run ./examples/web            # http://127.0.0.1:8787
go run ./examples/web -addr :9000
```

O binário não tem dependências além da stdlib (CGO desligado funciona: `CGO_ENABLED=0 go build ./examples/web`).

## Como o fade funciona

1. `POST /encode` recebe a imagem, gera o hash e guarda a imagem enviada em memória (redimensionada para no máximo 1280 px de largura, JPEG q=85) sob um id aleatório. O servidor mantém os **últimos 16 envios**; os mais antigos são descartados.
2. O fragmento devolvido tem o placeholder (`<img class="ph" src="/img?hash=…&w=…&h=…">`) e a imagem real (`<img class="real" src="/real?id=…&delay=1500&v=…">`) empilhados; a real começa com `opacity: 0` e ganha `.loaded` no `onload` (transição CSS de 0,8 s).
3. `GET /real` espera o `delay` (0..10000 ms, cancelável se o cliente desconectar) antes de responder a imagem — é o “carregamento lento” simulado.
4. Trocar o atraso ou clicar em “reiniciar fade” faz `GET /fade?id=…&delay=…`, que devolve o fragmento com um **nonce novo** e `Cache-Control: no-store` no `/real`, forçando o browser a recarregar a imagem e repetir o fade.

## Rotas

| Rota | Entrada | Saída |
|---|---|---|
| `GET /` | — | página HTML com os dois formulários |
| `POST /encode` | multipart: `image` (arquivo), `x`, `y` | fragmento HTML com hash, área de fade (placeholder + imagem real + controles) e tempos |
| `GET /fade` | query: `id`, `delay` em ms (0..10000, padrão 1500) | fragmento HTML da área de fade (seletor de atraso, botão reiniciar, tile); erro amigável se o `id` expirou |
| `GET /real` | query: `id`, `delay` em ms, `v` (nonce) | JPEG da imagem enviada, após o atraso (404 para id desconhecido; `Cache-Control: no-store`) |
| `POST /decode` | form: `hash`, `w`, `h`, `punch` | fragmento HTML com a imagem `<img src="/img?...">` |
| `GET /img` | query: `hash`, `w`, `h`, `punch` | PNG decodificado (400 para hash inválido) |

Limites: upload até 24 MB; `w`/`h` do decode limitados a 8..1024; `punch` a 0..5 (inválido → 1); componentes X/Y a 1..9; atraso máximo 10 s.

## Testes

```sh
go test ./examples/web
```

Cobrem a página inicial (sem botão de exemplo), encode por upload (hash igual ao `blurhash.Encode` direto, placeholder `/img` decodificando de verdade, `aspect-ratio`/tamanhos do preview, área de fade presente), clamp de componentes, erros amigáveis, `/fade` (tile com placeholder + real, nonce novo a cada render, clamp/formatação do atraso, opção selecionada, id expirado), `/real` (JPEG 1280×800 para upload 1600×1000, tamanho original para upload pequeno, atraso realmente aplicado, 404, `no-store`), o store em memória (eviction dos 16), decode com clamp de dimensões/punch, `/img` pixel-a-pixel contra `blurhash.Decode`, respostas 400 e o redimensionamento (`resizeToWidth`).
