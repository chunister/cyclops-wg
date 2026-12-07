# API do cyclops-wg

Duas APIs HTTP separadas, uma por processo. A API de pools do controlador exige um token de operador (veja "Pools e tokens" abaixo); o resto não pede autenticação nenhuma (veja "Segurança" no fim).

## Pools e tokens

Não existe mais um pool fixo, pré-aquecido no boot (`GATEWAY_COUNT` não existe mais). Cada operador pede o seu próprio pool, do tamanho que precisar, na hora que precisar, e ele some quando for liberado. Isso serve pra várias operações usando o proxy ao mesmo tempo (um Burp, um script que precisa trocar de IP a cada rodada, navegação manual, uma ferramenta de enumeração via `socks5h`...) sem uma pisar no IP de saída da outra.

Um **token** identifica um operador e o pool dele. É só uma string opaca, gerada pelo admin (não há autocadastro):

```bash
scripts/add-token.sh "nome-do-operador"
```

Isso grava o token em `TOKENS_FILE` (`./tokens.json` por padrão, nunca versionado) e imprime o valor na tela — é a única vez que ele aparece, copie dali. O controlador relê esse arquivo a cada pedido, então um token novo vale sem reiniciar nada.

O mesmo token serve pra duas coisas:

- **Cabeçalho `Authorization: Bearer <token>`**, em toda rota `/pools*` do controlador abaixo.
- **Usuário SOCKS5** (RFC 1929) na porta compartilhada (`SOCKS_PORT`, a mesma de sempre): o cliente autentica com usuário = token e qualquer senha. Exemplo com curl:

```bash
curl --socks5-hostname "SEU_TOKEN:x@127.0.0.1:1080" http://ip-api.com/json
# ou, em versões mais novas do curl:
curl -x "socks5h://SEU_TOKEN:x@127.0.0.1:1080" http://ip-api.com/json
```

Cada token só vê os gateways do próprio pool: não tem acesso ao pool de outro operador, nem a um pool "padrão" (não existe um).

### `POST /pools`

Cria o pool do token autenticado. Corpo: `{"tamanho": N, "porta_dedicada": false}` — `tamanho` é o número de gateways **ativos** (1 a 5); o controlador soma `SPARE_PER_POOL` reservas por conta própria (2 por padrão). `porta_dedicada: true` pede, além do acesso via token na porta compartilhada, uma porta SOCKS5 própria pra esse pool, sem precisar de usuário/senha (a própria porta já identifica o pool) — útil pra uma ferramenta que não suporta autenticação SOCKS5.

```bash
curl -s -X POST http://127.0.0.1:9090/pools \
  -H "Authorization: Bearer SEU_TOKEN" \
  -d '{"tamanho": 2, "porta_dedicada": true}'
```

```json
{"proxy": "203.0.113.5:1080", "proxy_dedicado": "203.0.113.5:11080", "ativos": 2, "reservas": 2}
```

`proxy` é a porta compartilhada (ainda precisa do token como usuário SOCKS5); `proxy_dedicado` só aparece se `porta_dedicada` foi pedida, e nessa não precisa de usuário/senha. O host na resposta é o mesmo usado para chegar nesta chamada — se você acessa o controlador por outro IP, é esse IP que volta aqui.

Essa chamada demora: ela só responde depois que os túneis WireGuard do pool já subiram e passaram pela primeira verificação, então espere alguns segundos.

Respostas de erro:

- `400`: corpo inválido, ou `tamanho` fora de 1 a 5.
- `401`: token ausente ou desconhecido.
- `409`: esse token já tem um pool (libere com `DELETE /pools/me` antes de criar outro), ou criar esse pool passaria do teto `MAX_GATEWAYS`.
- `503`: sem servidor livre no catálogo pra montar o pool agora.

### `GET /pools/me`

Estado atual do pool do token autenticado (mesmo formato de `GET /status`, só os slots desse pool).

```bash
curl -s http://127.0.0.1:9090/pools/me -H "Authorization: Bearer SEU_TOKEN"
```

`404` se esse token não tiver pool no momento.

### `POST /pools/me/rotate`

Rotação completa, mas só do pool do token: troca o servidor de todos os gateways desse pool, ativos e reserva, sem afetar os outros operadores. Assíncrono, como o `/rotate` global abaixo.

```bash
curl -s -X POST http://127.0.0.1:9090/pools/me/rotate -H "Authorization: Bearer SEU_TOKEN"
```

### `DELETE /pools/me`

Libera o pool do token: derruba os containers, libera a porta dedicada (se havia uma) e devolve a vaga no teto `MAX_GATEWAYS` pra outro operador.

```bash
curl -s -X DELETE http://127.0.0.1:9090/pools/me -H "Authorization: Bearer SEU_TOKEN"
```

## Controlador (`CONTROLLER_PORT`, padrão `9090`)

Só sobe quando `DASHBOARD=0` ou em paralelo ao dashboard, não precisa desligar a tela pra usar. As rotas abaixo (fora as de `/pools*`, documentadas acima) **não** pedem token: são visão de admin sobre todos os pools de uma vez.

### `GET /status`

Lista completa dos gateways de **todos** os pools, ativos e reserva. O mesmo dado que preenche as tabelas do dashboard, agora com o rótulo do operador dono de cada slot.

```bash
curl -s http://127.0.0.1:9090/status
```

```json
[
  {
    "Nome": "cyclops-gw-1",
    "Servidor": "usa-kansas-city",
    "IP": "172.19.0.2",
    "IPSaida": "74.80.182.83",
    "Papel": "ativo",
    "Operador": "burp-operador-1",
    "Falhas": 0,
    "PingMs": 200,
    "UltimaTroca": "2026-11-28T08:58:40-03:00"
  }
]
```

### `GET /status/ips`

Só os IPs de saída dos gateways **ativos** de todos os pools (reserva não recebe tráfego do balanceador, por isso fica de fora). Pensado pra script que precisa saber rápido quais saídas estão no ar, sem filtrar o JSON completo na mão.

```bash
curl -s http://127.0.0.1:9090/status/ips
```

```json
["74.80.182.83", "79.127.185.5", "217.9.250.102"]
```

### `GET /next`

Prevê qual gateway (e IP de saída), **dentro do pool do token autenticado**, vai atender a próxima conexão feita por esse pool, sem consumir essa vez do round-robin (é só uma espiada, não afeta a escolha de ninguém).

```bash
curl -s http://127.0.0.1:9090/next -H "Authorization: Bearer SEU_TOKEN"
```

```json
{"gateway": "cyclops-gw-4", "ip_saida": "185.153.151.137"}
```

**Isso só é confiável com um cliente de cada vez usando aquele pool.** Se outra conexão do mesmo token entrar entre a sua chamada a `/next` e a sua requisição de verdade, é ela que consome essa vez, não a sua. Um script sequencial, sozinho nesse pool, não tem esse problema.

Devolve `401` sem token válido, `503` se nenhum gateway do pool estiver saudável no momento.

### `POST /rotate`

Dispara a mesma rotação completa do atalho `r` do dashboard: troca o servidor de **todos** os gateways de **todos** os pools de uma vez, ativos e reserva, mesmo os que não falharam. Assíncrono — responde antes da rotação terminar (pode levar bem mais que um request HTTP costuma esperar, com catálogos grandes). Não pede token: é uma ação de admin sobre tudo que está rodando.

```bash
curl -s -X POST http://127.0.0.1:9090/rotate
```

- `202 Accepted`: rotação disparada.
- `409 Conflict`: já tinha uma rotação em andamento, esse pedido foi ignorado.

Não tem confirmação nem "desfazer": ao contrário do atalho `r` do dashboard (que pergunta antes), chamar esse endpoint rotaciona na hora. Cuidado com scripts que chamam isso num loop.

## Balanceador (`API_PORT`, padrão `8081`)

Sempre no ar enquanto o balanceador estiver rodando, com ou sem o controlador. Essas rotas são de baixo nível: normalmente você quer as do controlador acima, que já fazem a tradução pra IP de saída e cuidam da autenticação.

### `GET /status`

Estado de cada gateway de cada pool, do ponto de vista do balanceador: identificador curto do pool (`pool`, 8 caracteres derivados do token por SHA-256, nunca o token em si), endereço interno, e se está saudável (não sabe IP de saída nem o rótulo do operador, isso só o controlador sabe).

```bash
curl -s http://127.0.0.1:8081/status
```

```json
[{"pool": "a1b2c3d4", "addr": "172.19.0.2:1090", "healthy": true}]
```

### `GET /next?token=...`

Equivalente de baixo nível do `/next` do controlador: devolve só o endereço interno (`host:porta`) do gateway do pool de `token` que atenderia a próxima conexão, sem o IP de saída.

```bash
curl -s "http://127.0.0.1:8081/next?token=SEU_TOKEN"
```

```json
{"addr": "172.19.0.4:1090"}
```

### `GET /conexoes`

Últimas conexões vistas (até `CONN_HISTORY` linhas), a mesma lista da tabela "conexões recentes" do dashboard.

### `GET /throughput`

Totais acumulados de upload/download em bytes. Pra virar uma taxa, compare duas leituras com um intervalo de tempo conhecido (é assim que o dashboard calcula up/down por segundo).

### `PUT /pools/{token}` e `DELETE /pools/{token}`

Só o controlador chama isso, pra criar/atualizar ou liberar o pool de um token sem reiniciar o balanceador. `PUT`, corpo: `{"enderecos": ["172.19.0.2:1090", ...], "porta": "11080"}` (`porta` vazia = sem porta dedicada). `DELETE` fecha a porta dedicada (se houver) e tira o pool da rotação.

## Segurança

A API de pools do controlador (`/pools*`) exige o cabeçalho `Authorization: Bearer <token>`; todo o resto (`GET /status`, `GET /status/ips`, `POST /rotate` no controlador, e toda a API do balanceador) não pede autenticação nenhuma. Por padrão o `API_PORT` do balanceador é publicado em todas as interfaces do host (não respeita `SOCKS_BIND_IP`, que só controla o `SOCKS_PORT` e as portas dedicadas de pool); o `CONTROLLER_PORT` também escuta em todas as interfaces, sem opção de restringir hoje. Isso quer dizer que, se o host estiver acessível pela rede (ou pela internet), qualquer um que alcançar essas portas consegue ler a lista de IPs de saída de todo mundo e, pior, disparar `POST /rotate` à vontade — mesmo sem token. Se for expor esse host além do `localhost`, proteja essas portas com firewall (ou um proxy reverso com autenticação na frente) antes de abrir pra rede.
