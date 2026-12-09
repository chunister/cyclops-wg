# Product

<!-- impeccable:product-schema 1 -->

## Platform

web

## Users

Hoje, uma pessoa: o administrador, que opera o servidor (uma VM Linux) pelo túnel SSH, no notebook, com tela larga. Usa a página de administração para criar e revogar tokens e usuários SSH de operadores, e vai usar o dashboard como uma aba aberta enquanto trabalha com o proxy, olhando de relance. Os operadores (quem consome o proxy) não usam telas web hoje: falam com a API e com o SOCKS5.

## Product Purpose

cyclops-wg é um balanceador SOCKS5 sobre uma frota de gateways WireGuard + microsocks em containers Docker, com um controlador que mantém os gateways saudáveis, troca os servidores (rotação) e expõe uma API HTTP. Cada operador tem um token e seu próprio pool de gateways, cada um com seu IP de saída. As telas web existem para o admin ver e administrar isso sem decorar comandos. Sucesso: o admin enxerga em segundos se a frota está saudável e consegue criar ou revogar um acesso sem errar.

## Positioning

Pools por operador sobre gateways WireGuard descartáveis, com o IP de saída de cada conexão registrado no momento em que ela acontece. O acesso do operador ao servidor é só por túnel SSH ou VPN, nunca exposto na internet.

## Operating Context

O controlador roda na VM e escuta só em 127.0.0.1; o admin abre a página por um túnel SSH (`-L 9090:127.0.0.1:9090`). Já existe um dashboard de terminal (tview) com os painéis: resumo, recursos do host (CPU, RAM, rede), gateways ativos e reservas, conexões recentes, eventos do log, atalhos, tema e idioma. A tela web do dashboard vai mostrar os mesmos dados, consultando `GET /admin/dashboard` a cada poucos segundos, só leitura.

## Capabilities and Constraints

- Telas web atuais: `/admin/` (Tokens, Usuários SSH, e a nova aba Dashboard) e `/docs/` (Swagger UI de terceiros, fora do escopo visual).
- Sem framework nem build: HTML, CSS e JS estáticos embutidos no binário Go (`go:embed`).
- CSP fechada e inegociável: `default-src 'none'`, scripts e estilos só do próprio servidor, sem inline, sem recurso externo (nada de fonte ou ícone de CDN), `connect-src 'self'`, sem iframe.
- Todo dado do servidor entra na página por `textContent`, nunca como HTML. O ADMIN_TOKEN, tokens e chaves vivem só na memória da aba; nada em localStorage.
- Idioma da interface web: português do Brasil. Terminal tem pt, en e es; a web ainda não.
- Termos do domínio: gateway, pool, operador, token, ativo/reserva, IP de saída, rotação, servidor (ex.: `usa-new-york`).
- Estados de gateway já definidos: saudável, reparando, falhando, degradado (ping ≥ 350 ms); faixas de ping: < 150 ms bom, < 350 ms atenção, acima ruim.
- Idade da chave SSH: 0–30 dias ok, 31–60 atenção, 61+ rotacionar; cor sempre acompanhada de texto.

## Evidence on Hand

Dados reais só existem na VM (7 gateways rodando, conexões e throughput ao vivo). Não há logo, marca, depoimentos ou clientes, e nada disso deve ser inventado. Dados de demonstração para telas devem ser rotulados como sintéticos.

## Product Principles

1. Estado antes de decoração: o que está errado precisa saltar aos olhos, o que está bem precisa ficar quieto.
2. Nenhuma ação destrutiva sem um segundo gesto claro, e dizer o que vai acontecer antes.
3. Segredos (chave privada, token) aparecem uma vez, deixam isso explícito e não ficam no navegador.
4. Cor nunca é o único sinal: todo estado tem texto.
5. O dashboard web e o do terminal contam a mesma verdade, com os mesmos nomes e a mesma lógica de estado.

## Accessibility & Inclusion

Contraste legível em tema claro e escuro (a página segue `prefers-color-scheme`), estados que não dependam só de cor, navegação por teclado e foco visível. Sem requisito formal além disso.
