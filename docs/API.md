# API do cyclops-wg

Duas APIs HTTP separadas, uma por processo, e três credenciais diferentes:

| Credencial | Quem usa | Vale em |
|---|---|---|
| **Token de operador** | Cada operador, com o próprio token | `/pools*` e `/next` do controlador, e como usuário SOCKS5 |
| **`ADMIN_TOKEN`** | O admin | `GET /status`, `GET /status/ips`, `POST /rotate` e `/admin/*` (tokens, usuários SSH, dashboard) do controlador |
| **Segredo interno** (`X-Internal-Token`) | O controlador, ao falar com o balanceador | Toda a API do balanceador (porta `8081`) |

**Swagger:** o controlador serve a documentação interativa da sua API em `/docs/` (por exemplo `http://127.0.0.1:9090/docs/`, pelo mesmo túnel). Ela é embutida no binário, não usa CDN e abre sem credencial. O texto de abertura orienta o operador: clicar em "Authorize", colar o token dele e usar a seção **Pool do operador** (as rotas de **Admin** respondem `401` com o token de operador, e o uso do proxy SOCKS5 não é uma chamada HTTP, por isso não aparece lá); para o "Try it out" funcionar, clique em "Authorize" e cole o token de operador ou o `ADMIN_TOKEN` (o token digitado não é gravado no navegador). A especificação está em `controller/swagger/openapi.json`, e um teste falha se ela ficar fora de sincronia com as rotas do controlador. A API do balanceador (`8081`) é interna e não aparece lá.

Por padrão tudo escuta só em `127.0.0.1`: o acesso previsto é por túnel SSH ou VPN (veja "Como o operador chega até a VM" e "Segurança" no fim).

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

Cada token só vê os gateways do próprio pool: não tem acesso ao pool de outro operador, nem a um pool "padrão" (não existe um). Um token vale um pool só: um segundo `POST /pools` com o mesmo token responde `409`. Para mudar o tamanho, libere (`DELETE /pools/me`) e crie de novo.

### `POST /pools`

Cria o pool do token autenticado. Corpo: `{"tamanho": N}` — `tamanho` é o número de gateways **ativos** (1 a 5); o controlador soma `SPARE_PER_POOL` reservas por conta própria (2 por padrão), e tudo conta no teto global `MAX_GATEWAYS`.

```bash
curl -s -X POST http://127.0.0.1:9090/pools \
  -H "Authorization: Bearer SEU_TOKEN" \
  -d '{"tamanho": 2}'
```

```json
{"proxy": "127.0.0.1:1080", "ativos": 2, "reservas": 2}
```

`proxy` é a porta SOCKS5 compartilhada, que exige o token como usuário. O host na resposta é o mesmo usado para chegar nesta chamada — se você acessa o controlador por outro IP, é esse IP que volta aqui.

A porta dedicada por pool (`porta_dedicada`) foi removida: ela não pedia credencial, e o isolamento entre operadores fica todo no token. Quem ainda mandar `"porta_dedicada": true` recebe `400`.

Essa chamada demora: ela só responde depois que os túneis WireGuard do pool já subiram e passaram pela primeira verificação, então espere alguns segundos.

Respostas de erro:

- `400`: corpo inválido, `tamanho` fora de 1 a 5, ou `porta_dedicada` pedida (removida).
- `401`: token ausente ou desconhecido.
- `409`: esse token já tem um pool (libere com `DELETE /pools/me` antes de criar outro), ou criar esse pool passaria do teto `MAX_GATEWAYS`.
- `503`: sem servidor livre no catálogo pra montar o pool agora.

### `GET /pools/me`

Estado atual do pool do token autenticado (mesmo formato de `GET /status`, só os slots desse pool).

```bash
curl -s http://127.0.0.1:9090/pools/me -H "Authorization: Bearer SEU_TOKEN"
```

`404` se esse token não tiver pool no momento.

### `GET /pools/me/conexoes`

Conexões recentes do pool do token (até `CONN_HISTORY`, da mais nova para a mais velha), cada uma com o **IP de saída** pelo qual ela saiu. Serve para uma aplicação registrar em log por onde cada conexão foi: correlacione por horário (`quando`) e `destino`. A `origem` **não identifica o seu socket**: com o NAT do Docker e o túnel SSH no caminho, ela costuma aparecer como o gateway da rede Docker (por exemplo `172.18.0.1`) com uma porta que não é a do seu cliente. O IP de saída é gravado no momento da conexão, então continua certo mesmo se o gateway for rotacionado depois.

```bash
curl -s http://127.0.0.1:9090/pools/me/conexoes -H "Authorization: Bearer SEU_TOKEN"
```

```json
[{"quando": "2026-12-07T10:00:00Z", "origem": "172.18.0.1:40814", "destino": "alvo.test:443", "ip_saida": "203.0.113.9"}]
```

O operador só vê o que é dele: nada de outros pools, do gateway interno nem do token. `401` sem token de operador (o `ADMIN_TOKEN` não vale aqui), `404` se o token não tiver pool.

### `GET /pools/me/throughput`

Bytes enviados e recebidos só pelo pool do token desde que ele foi criado. Para virar taxa, compare duas leituras com um intervalo conhecido.

```bash
curl -s http://127.0.0.1:9090/pools/me/throughput -H "Authorization: Bearer SEU_TOKEN"
```

```json
{"upload_bytes": 1048576, "download_bytes": 5242880}
```

### `POST /pools/me/rotate`

Rotação completa, mas só do pool do token: troca o servidor de todos os gateways desse pool, ativos e reserva, sem afetar os outros operadores. Assíncrono, como o `/rotate` global abaixo.

```bash
curl -s -X POST http://127.0.0.1:9090/pools/me/rotate -H "Authorization: Bearer SEU_TOKEN"
```

### `DELETE /pools/me`

Libera o pool do token: derruba os containers, apaga o histórico de conexões dele e devolve a vaga no teto `MAX_GATEWAYS` pra outro operador.

```bash
curl -s -X DELETE http://127.0.0.1:9090/pools/me -H "Authorization: Bearer SEU_TOKEN"
```

## Como o operador chega até a VM

As portas do proxy (`SOCKS_PORT`, padrão `1080`) e da API do controlador (`CONTROLLER_PORT`, padrão `9090`) escutam só em `127.0.0.1` por padrão, então o operador precisa de um túnel até a VM. Duas formas, e o operador não precisa de terminal (shell) na VM em nenhuma delas.

### Por túnel SSH

Na máquina do operador, deixe o túnel aberto e use tudo em `127.0.0.1`:

```bash
# Terminal 1: abre o túnel (fica aberto)
ssh -N -L 9090:127.0.0.1:9090 -L 1080:127.0.0.1:1080 operador@IP_DA_VM

# Terminal 2: cria o pool (3 gateways ativos) e usa o proxy
curl -s -X POST http://127.0.0.1:9090/pools -H "Authorization: Bearer SEU_TOKEN" -d '{"tamanho": 3}'
curl -sS --socks5-hostname SEU_TOKEN:x@127.0.0.1:1080 https://ifconfig.me
```

Para a conta SSH servir só de túnel, sem terminal, o admin configura no `sshd_config` da VM:

```
Match User operador
    PermitTTY no
    ForceCommand /usr/sbin/nologin
    AllowTcpForwarding local
    PermitOpen 127.0.0.1:1080 127.0.0.1:9090
```

### Por VPN (WireGuard)

A VM tem um IP na VPN (por exemplo `10.8.0.1`). No `.env` da VM, `SOCKS_BIND_IP=10.8.0.1` e `CONTROLLER_BIND_IP=10.8.0.1` fazem o proxy e a API escutarem nessa interface (e também em `127.0.0.1`). O operador então usa `10.8.0.1:9090` e `10.8.0.1:1080` direto, sem `-L`.

## Controlador (`CONTROLLER_PORT`, padrão `9090`)

Só sobe quando `DASHBOARD=0` ou em paralelo ao dashboard, não precisa desligar a tela pra usar. Escuta em `CONTROLLER_BIND_IP` (padrão `127.0.0.1`).

`GET /status`, `GET /status/ips` e `POST /rotate` são visão e ação de **admin** sobre todos os pools de uma vez: exigem `Authorization: Bearer <ADMIN_TOKEN>`. O token de um operador **não** vale neles (`401`), e sem `ADMIN_TOKEN` configurado eles ficam desabilitados (`403`). O dashboard lê os dados dentro do mesmo processo e não depende disso. O `/next` abaixo é do operador.

### `GET /status`

Lista completa dos gateways de **todos** os pools, ativos e reserva. O mesmo dado que preenche as tabelas do dashboard, agora com o rótulo do operador dono de cada slot.

```bash
curl -s http://127.0.0.1:9090/status -H "Authorization: Bearer SEU_ADMIN_TOKEN"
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
curl -s http://127.0.0.1:9090/status/ips -H "Authorization: Bearer SEU_ADMIN_TOKEN"
```

```json
["74.80.182.83", "79.127.185.5", "217.9.250.102"]
```

### `GET /admin/tokens`, `POST /admin/tokens` e `DELETE /admin/tokens/{id}`

Gestão dos tokens de operador pelo admin (`ADMIN_TOKEN`), o mesmo que o `scripts/add-token.sh` faz, agora por API. O token de operador não vale aqui, e sem `ADMIN_TOKEN` configurado as três rotas respondem `403`.

```bash
# Cria o token do operador "ana": o valor só aparece nesta resposta
curl -s -X POST http://127.0.0.1:9090/admin/tokens -H "Authorization: Bearer SEU_ADMIN_TOKEN" -d '{"operador": "ana"}'
# {"id":"9ef16f76074836ee","operador":"ana","token":"f936a0fa..."}

# Lista (sem os valores dos tokens) e mostra quem tem pool agora
curl -s http://127.0.0.1:9090/admin/tokens -H "Authorization: Bearer SEU_ADMIN_TOKEN"

# Revoga pelo id: o token deixa de valer e o pool do operador é derrubado
curl -s -X DELETE http://127.0.0.1:9090/admin/tokens/9ef16f76074836ee -H "Authorization: Bearer SEU_ADMIN_TOKEN"
```

- O `id` é derivado do token por SHA-256 e não permite recuperá-lo; os 8 primeiros caracteres são o identificador de pool que o balanceador mostra.
- O rótulo é único (1 a 64 caracteres, sem quebra de linha): repetido dá `409`.
- A revogação age na hora e sem confirmação: apaga o token e libera o pool do operador, o que fecha também o acesso pelo proxy.
- **Página de administração:** `http://127.0.0.1:9090/admin/` (pelo túnel). Mostra a lista de tokens e permite criar e revogar. Cole o `ADMIN_TOKEN` para entrar: ele fica só na memória da aba (nada é gravado no navegador) e some ao recarregar ou clicar em "Sair". O token criado aparece uma única vez, junto com o **roteiro do operador** pronto para colar (criar o pool, conferir o IP de saída pelo proxy, ver os gateways e liberar o pool), com botão de copiar e o link para `/docs/`. A revogação pede um segundo clique de confirmação. A página sai com CSP fechada (sem script inline, sem recurso externo, sem poder ser embutida em outro site) e sem cache, e todo dado entra por `textContent`, nunca como HTML.
- A gravação é atômica e relê o arquivo a cada vez, então tokens criados pelo `add-token.sh` não se perdem. Se o `tokens.json` estiver corrompido, a API recusa gravar (`500`) em vez de sobrescrevê-lo.

### `/admin/usuarios`: usuários SSH só de túnel

O admin cria, pela API ou pela página, o acesso SSH do operador já com o token dele. Só o `ADMIN_TOKEN` vale (sem ele: `403`). Criar, trocar chave e remover exigem Linux e o controlador rodando como root; fora disso essas três rotas respondem `501` e só a listagem funciona.

```bash
# Cria o usuário cyc-ana + o token "ana" + o par de chaves. Chave privada e token só aparecem aqui
curl -s -X POST http://127.0.0.1:9090/admin/usuarios -H "Authorization: Bearer SEU_ADMIN_TOKEN"   -d '{"nome": "ana", "descricao": "scraping de preços"}'

# Lista: descrição, idade da chave e faixa (ok 0-30 dias, atencao 31-60, rotacionar 61+); nunca segredos
curl -s http://127.0.0.1:9090/admin/usuarios -H "Authorization: Bearer SEU_ADMIN_TOKEN"

# Gera chave nova sem recriar o usuário (a antiga deixa de valer na hora)
curl -s -X POST http://127.0.0.1:9090/admin/usuarios/cyc-ana/chave -H "Authorization: Bearer SEU_ADMIN_TOKEN"

# Remove: apaga a conta, revoga o token e derruba o pool
curl -s -X DELETE http://127.0.0.1:9090/admin/usuarios/cyc-ana -H "Authorization: Bearer SEU_ADMIN_TOKEN"
```

- **Roteiro do operador:** ao criar o usuário (ou trocar a chave), a página monta os passos para o operador: salvar a chave (`cat > ~/cyc-ana.key` e `chmod 600`), abrir o túnel (`ssh -i ... -N -L 1080:... -L 9090:...`) e, se houve token, criar o pool, conferir o IP e liberar. O campo "Endereço da VM" é só da página (não é enviado nem gravado): o que o admin digita entra no comando `ssh`; vazio, fica o marcador `IP_DA_VM`.
- **A chave privada é gerada no servidor, entregue uma única vez e não é guardada** (só a pública vai para o `authorized_keys`, e só a data e o fingerprint para o `users.json`). Perdeu? Gere outra.
- O nome vira a conta `cyc-<nome>` e o rótulo do token (`a-z`, `0-9` e hífen, até 24 caracteres). O controlador só remove ou troca a chave de contas que ele mesmo criou.
- A conta não tem shell nem senha, e só abre túnel para o proxy e a API: `Match User` no sshd (um arquivo por usuário em `/etc/ssh/sshd_config.d/`, validado com `sshd -t` antes de recarregar) e, por dentro, `restrict,port-forwarding,permitopen=...` no `authorized_keys`. A chave só é instalada depois que as restrições estão ativas.
- Se uma etapa falha, o que já foi criado é desfeito (token, config, conta).
- `users.json` (`USERS_FILE`, 0600, ignorado pelo git) guarda usuário, descrição, data da chave, fingerprint e id do token.

### `GET /admin/interfaces`: IPs desta máquina

Só admin. Lista os IPv4 das interfaces do host (sem loopback, link-local nem interfaces internas do Docker), redes privadas primeiro: `[{"interface":"eth0","ip":"192.168.68.58"}]`. A página de admin usa para preencher o endereço da VM no script do operador.

### `GET /admin/dashboard`: retrato do painel

Só o `ADMIN_TOKEN` vale (sem ele: `403`). Devolve num só JSON o que o dashboard do terminal mostra, para a aba Dashboard da página de admin consultar de tempos em tempos. Somente leitura, com `Cache-Control: no-store`.

```bash
curl -s http://127.0.0.1:9090/admin/dashboard -H "Authorization: Bearer SEU_ADMIN_TOKEN"
```

- `uptime_s`, `resumo` (`ativos_ok`/`ativos`, `reservas_ok`/`reservas`, com a mesma conta do terminal), `recursos` (`cpu_pct`, `ram_*`, `up_bps`, `down_bps`), `gateways`, `conexoes` e `eventos` (últimas linhas do log).
- Cada gateway traz operador, papel, servidor, país e cidade (vazios se o nome do servidor fugir do padrão), `lat` e `lon` aproximadas do país (para o mapa; ausentes se o país não for conhecido), IP interno, IP de saída, `ping_ms` com `ping_faixa` (`sem_medida`, `ok`, `atencao`, `ruim`), `falhas`, `troca_ha_s` (`-1` se nunca trocou) e `estado` (`saudavel`, `degradado`, `falhando`, `reparando`). Ordem: ativos antes das reservas, pelo número do gateway.
- Em cada conexão o IP de saída e o operador vêm do gateway usado. Sem IP gravado na conexão, vale o IP de saída atual do gateway.
- Se o balanceador estiver fora do ar, o retrato continua saindo, com `conexoes` vazia e a taxa de rede em 0. Nada de token aparece na resposta.
- `cpu_pct` e as taxas de rede são calculadas entre duas consultas (a primeira dá 0), com intervalo mínimo de 0,5 s entre leituras.

### `GET /next`

Prevê qual gateway (e IP de saída), **dentro do pool do token autenticado**, vai atender a próxima conexão feita por esse pool, sem consumir essa vez do round-robin (é só uma espiada, não afeta a escolha de ninguém).

```bash
curl -s http://127.0.0.1:9090/next -H "Authorization: Bearer SEU_TOKEN"
```

```json
{
  "gateway": "cyclops-gw-1",
  "ip_saida": "37.120.235.22",
  "servidor": "usa-kansas-city",
  "pais_codigo": "USA",
  "pais": "United States",
  "cidade": "Kansas City"
}
```

`pais`, `pais_codigo` e `cidade` saem do nome do servidor do provedor de VPN (`servidor`, no formato `país-cidade`), sem consultar nenhum serviço externo. É o local que o provedor **declara** para o servidor: normalmente coincide com o que um banco de GeoIP diria do `ip_saida`, mas nem sempre (há IPs de localização virtual). Cidades vêm sem acento (`Sao Paulo`).

**Isso só é confiável com um cliente de cada vez usando aquele pool.** Se outra conexão do mesmo token entrar entre a sua chamada a `/next` e a sua requisição de verdade, é ela que consome essa vez, não a sua. Um script sequencial, sozinho nesse pool, não tem esse problema.

Devolve `401` sem token válido, `503` se nenhum gateway do pool estiver saudável no momento.

### `POST /rotate`

Dispara a mesma rotação completa do atalho `r` do dashboard: troca o servidor de **todos** os gateways de **todos** os pools de uma vez, ativos e reserva, mesmo os que não falharam. Assíncrono — responde antes da rotação terminar (pode levar bem mais que um request HTTP costuma esperar, com catálogos grandes). Exige o `ADMIN_TOKEN`: é uma ação de admin sobre tudo que está rodando. Um operador que queira trocar só os próprios IPs usa `POST /pools/me/rotate`.

```bash
curl -s -X POST http://127.0.0.1:9090/rotate -H "Authorization: Bearer SEU_ADMIN_TOKEN"
```

- `202 Accepted`: rotação disparada.
- `409 Conflict`: já tinha uma rotação em andamento, esse pedido foi ignorado.

Não tem confirmação nem "desfazer": ao contrário do atalho `r` do dashboard (que pergunta antes), chamar esse endpoint rotaciona na hora. Cuidado com scripts que chamam isso num loop.

## Balanceador (`API_PORT`, padrão `8081`)

Sempre no ar enquanto o balanceador estiver rodando, com ou sem o controlador, mas publicada só em `127.0.0.1`. Essas rotas são de baixo nível e **só o controlador as usa**: normalmente você quer as do controlador acima, que já fazem a tradução pra IP de saída e cuidam da autenticação.

Toda rota exige o cabeçalho `X-Internal-Token` com o segredo interno. O controlador gera esse segredo a cada subida (32 bytes aleatórios) e o passa ao container do balanceador como `INTERNAL_TOKEN`, então não há nada a configurar. Sem `INTERNAL_TOKEN` (o teste rápido do `docker-compose.yml`, sem controlador), a leitura continua aberta e `PUT`/`DELETE` respondem `403`: ninguém consegue cadastrar um pool com um token inventado.

### `GET /status`

Estado de cada gateway de cada pool, do ponto de vista do balanceador: identificador curto do pool (`pool`, 8 caracteres derivados do token por SHA-256, nunca o token em si), endereço interno, e se está saudável (não sabe IP de saída nem o rótulo do operador, isso só o controlador sabe).

```bash
curl -s http://127.0.0.1:8081/status -H "X-Internal-Token: $INTERNAL_TOKEN"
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

Últimas conexões vistas (até `CONN_HISTORY` linhas), a mesma lista da tabela "conexões recentes" do dashboard. Cada uma traz o `pool`, a `origem`, o `destino`, o `gateway` interno e o `ip_saida`. Com `?token=SEU_TOKEN`, só as conexões do pool daquele token: é assim que o controlador mostra a cada operador apenas as dele. O histórico é guardado por pool, cada um com o limite `CONN_HISTORY`.

### `GET /throughput`

Totais acumulados de upload/download em bytes. Pra virar uma taxa, compare duas leituras com um intervalo de tempo conhecido (é assim que o dashboard calcula up/down por segundo). Com `?token=SEU_TOKEN`, os totais só do pool daquele token (`404` se ele não existir).

### `PUT /pools/{token}` e `DELETE /pools/{token}`

Só o controlador chama isso, pra criar/atualizar ou liberar o pool de um token sem reiniciar o balanceador. `PUT`, corpo: `{"enderecos": ["172.19.0.2:1090", ...], "ips_saida": {"172.19.0.2:1090": "203.0.113.9", ...}}`. O `ips_saida` (endereço do gateway para IP de saída) é opcional: o balanceador o grava em cada conexão no momento em que ela acontece. Um campo `porta` enviado por um controlador antigo é ignorado. `DELETE` tira o pool da rotação e apaga o histórico de conexões dele.

## Segurança

O desenho assume que os operadores chegam por **túnel SSH ou VPN** (veja "Como o operador chega até a VM"), e por isso nada escuta na rede por padrão:

- `SOCKS_BIND_IP` (porta `1080`) e `CONTROLLER_BIND_IP` (porta `9090`) têm padrão `127.0.0.1`. Um valor que não bate com nenhuma interface do host cai para `127.0.0.1`, nunca para `0.0.0.0`. Para a VPN, use o IP da interface dela; `0.0.0.0` abre para todas as interfaces e só deve ser usado atrás de firewall.
- A `8081` do balanceador é publicada só em `127.0.0.1`, qualquer que seja o `SOCKS_BIND_IP`, e exige o segredo interno.
- O isolamento entre operadores é o token: sem ele não há acesso ao pool de ninguém. Cada operador só consulta e mexe no próprio pool (`/pools/me*`), e os endpoints globais são do admin.

**O token trafega em texto puro.** A autenticação SOCKS5 (RFC 1929) e o cabeçalho `Bearer` da API em HTTP não são cifrados, então quem estiver no caminho da rede os lê. Por isso o túnel SSH ou a VPN não são opcionais se o host for alcançável por uma rede em que você não confia: eles são o que cifra o token. Não exponha `1080` nem `9090` direto à internet.

Se um operador tiver **terminal (shell) na VM**, ele alcança qualquer porta local. As rotas do operador seguem protegidas pelo token, e a API do balanceador pelo segredo interno, mas prefira contas só de túnel (`PermitTTY no` e `PermitOpen`, como no exemplo acima).
