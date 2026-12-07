# 👁️ cyclops-wg

[English](README.en.md) · [Español](README.es.md)

Gateways WireGuard com entrada SOCKS5 e troca de saída em tempo de execução.

Um ponto de entrada SOCKS5 distribui as conexões entre vários containers. Cada container mantém um túnel WireGuard para um servidor diferente. Os servidores podem ser trocados sem rebuild da imagem e sem derrubar o stack.

## 🌱 Origem

A ideia veio do projeto [tatu-rotate](https://github.com/marciosouza20/tatu-rotate), que usa OpenVPN da Surfshark com Privoxy e Mubeng. Este projeto muda a arquitetura: usa WireGuard, SOCKS5 nativo e controle em tempo de execução.

## 📋 Requisitos no host

Em Debian 13, Kali GNU/Linux atual ou Ubuntu, `sudo scripts/install-deps.sh` instala tudo isto de uma vez (Docker, Compose v2, Go e o módulo WireGuard). Em outra distro, ou se preferir instalar na mão, segue a lista:

- Kernel Linux com o módulo WireGuard carregado (`sudo modprobe wireguard`). O `wireguard-tools` (`wg`) em si só é usado dentro do container do gateway, instalado pelo próprio `Dockerfile`. Não precisa instalar no host, mas a [página de instalação](https://www.wireguard.com/install/) existe se quiser testar fora do projeto. Testado em Kali GNU/Linux 2025.4, kernel `6.16.8+kali-amd64`.
- [Docker Engine](https://docs.docker.com/engine/install/) 27 ou mais recente, com Compose v2 (para o teste rápido) e acesso ao socket do Docker (para o controlador). Testado com Docker `27.5.1+dfsg4` e Docker Compose `v2.32.4-3`.
- [Go](https://go.dev/doc/install), só para compilar o controlador. O `go.mod` pede Go 1.26 (puxado pelo SDK do Docker); com `GOTOOLCHAIN=auto` (padrão do Go 1.21+), o próprio `go build` baixa o toolchain certo se o instalado for mais antigo. Testado com `go1.26.3`.
- Conta na [Surfshark](https://surfshark.club/friend/adjVkuXB), pra gerar a chave WireGuard usada no `.env` (veja "Configuração" abaixo). Esse link ("You got a gift from a friend") dá um bônus de indicação na hora de criar a conta.

## ✅ Status

Testado de ponta a ponta no Kali e em um Debian 13: túnel WireGuard real, balanceador SOCKS5 funcionando com curl e com o Burp, troca de servidor sem derrubar o container, e o controlador subindo o conjunto completo (10 gateways ativos mais 3 reserva) contra um Docker de verdade. A promoção automática também foi testada derrubando um gateway ativo de propósito:

```bash
docker kill cyclops-gw-1
```

Uma reserva assumiu o lugar dele, e o gateway derrubado foi reiniciado e apontado para outro servidor em segundo plano.

## 🧩 Peças

- **Gateway** (`gateway/`): um container por saída, com WireGuard, microsocks e uma verificação do IP de saída via `healthcheck.sh`. O `switch-server.sh`, rodado com `docker exec`, troca o servidor do túnel sem reiniciar o container.
- **Balanceador** (`balancer/`): servidor SOCKS5 próprio em Go (só o comando CONNECT), com um pool de gateways separado por operador. A porta compartilhada exige usuário/senha SOCKS5 (usuário = token do operador, veja "Pools e operadores" abaixo). Escolhe um gateway saudável do pool por conexão, em round-robin. Testa cada gateway a cada `HEALTH_INTERVAL` segundos e tira da rotação o que falhar `HEALTH_FAILS` vezes seguidas. Expõe `GET /status` com o estado de cada gateway de cada pool. Essa API fica só em `127.0.0.1` e exige um segredo que o controlador gera a cada subida.
- **Controlador** (`controller/`): roda direto no host, não em container, e fala com o Docker pela API oficial. Não sobe nenhum gateway no boot: cada operador pede o próprio pool sob demanda (`POST /pools`, autenticado por token), até um teto global de `MAX_GATEWAYS` containers somando todos os pools. Cada pool tem `SPARE_PER_POOL` reservas próprias, já com túnel aberto. Quando um ativo de um pool falha repetidas vezes (ou fica "degradado" — ping alto, sem falha de verdade — por mais de `DEGRADED_PROMOTE_AFTER` segundos), o controlador promove uma reserva saudável daquele mesmo pool, atualiza o balanceador, e troca o servidor do que falhou em segundo plano, respeitando um tempo de espera (`SERVER_COOLDOWN`) antes de reaproveitar aquele servidor. Com `LATENCY_TOP_SERVERS` ligado, essa escolha de servidor (na criação de um pool, numa promoção ou numa rotação) fica restrita aos N com menor ping médio: o controlador pinga o `Endpoint` de cada servidor do catálogo (sem precisar montar o túnel), guarda uma média móvel em `LATENCY_FILE` e atualiza ela sem parar a cada `LATENCY_CHECK_INTERVAL` segundos.

## 🔑 Pools e operadores

Não existe acesso anônimo ao proxy: todo operador precisa de um token, gerado pelo admin com `scripts/add-token.sh "rótulo"`. Com o token, o operador pede o próprio pool de gateways sob demanda (`POST /pools`), isolado dos outros operadores — serve pra usar o proxy em várias operações ao mesmo tempo (Burp, um script que precisa trocar de IP a cada rodada, navegação manual, uma ferramenta de enumeração via `socks5h`...) sem uma pisar no IP de saída da outra. Detalhes e exemplos de `curl` em [`docs/API.md`](docs/API.md).

## 🔒 Acesso: SSH ou VPN

O desenho assume que os operadores chegam por **túnel SSH ou VPN**, sem terminal na VM e sem portas abertas para a internet. Por padrão, o proxy (`SOCKS_BIND_IP`) e a API do controlador (`CONTROLLER_BIND_IP`) escutam só em `127.0.0.1`:

```bash
ssh -N -L 9090:127.0.0.1:9090 -L 1080:127.0.0.1:1080 operador@IP_DA_VM
curl -s -X POST http://127.0.0.1:9090/pools -H "Authorization: Bearer SEU_TOKEN" -d '{"tamanho": 2}'
curl -sS --socks5-hostname SEU_TOKEN:x@127.0.0.1:1080 https://ifconfig.me
```

Com VPN, coloque o IP da interface dela em `SOCKS_BIND_IP` e `CONTROLLER_BIND_IP`. O token trafega em texto puro (usuário/senha SOCKS5 e `Bearer` em HTTP), então o túnel é o que o cifra: não exponha `1080` nem `9090` direto à internet. Cada operador só vê e mexe no próprio pool (`/pools/me*`); o admin usa o `ADMIN_TOKEN` para `GET /status` e `POST /rotate`. O passo a passo completo, com o `sshd_config` para contas só de túnel, está em [`docs/API.md`](docs/API.md).

## 🛠️ Stack

- Linguagem: Go, tanto no balanceador quanto no controlador.
- Gateway: Debian 13 slim com `wireguard-tools` e `microsocks`.
- Orquestração: a API do Docker em Go (`github.com/docker/docker/client`), não `docker compose`, porque o controlador precisa criar e inspecionar containers de forma dinâmica.

## ⚙️ Configuração

1. Copie `.env.example` para `.env`.
2. Gere a chave WireGuard no painel da Surfshark e preencha `WG_PRIVATE_KEY` no `.env`. O `WG_ADDRESS` já vem com o valor que a Surfshark costuma atribuir (`10.14.0.2/16`); confira se bate com o `Address` do seu `.conf` baixado e só troque se for diferente.
3. Os servidores em `servers/` já vêm prontos no repositório. Só baixe `.conf` novos e rode `scripts/extract-peer.sh` se quiser adicionar servidores além dos que já estão lá.

### ⚡ Teste rápido com 1 gateway

Preencha também `GATEWAY1_SERVER` no `.env`, com o nome de um arquivo de `servers/` sem a extensão. Depois:

```bash
docker compose up --build -d
curl -s --socks5-hostname "teste-docker-compose:x@127.0.0.1:1080" http://ip-api.com/json
```

(`teste-docker-compose` é o `BOOTSTRAP_TOKEN` padrão deste teste rápido, só pra esse único gateway; o resto do SOCKS5 sempre exige um token de verdade, veja "Pools e operadores" acima.)

### 🚀 Execução completa, com pools sob demanda

Carregue o módulo WireGuard no host (`sudo modprobe wireguard`), exporte as variáveis do `.env` e rode o controlador:

```bash
cd controller
go build -o controller .
set -a && source ../.env && set +a
sudo -E ./controller
```

O controlador precisa de privilégio para falar com o Docker (ou que seu usuário esteja no grupo `docker`), e vai gerenciar os containers direto, sem `docker-compose.yml`.

Por padrão, o terminal onde o controlador roda vira um dashboard ao vivo: um resumo no topo (quantos ativos e reservas estão saudáveis, há quanto tempo está no ar), um painel de uso de CPU e RAM do host, mais upload e download atuais do proxy (medidos no próprio balanceador, via `GET /throughput`), duas tabelas lado a lado com os gateways ativos e os reserva de todos os pools (gateway, operador dono do pool, servidor, IP interno, IP de saída do WireGuard, ping do último health check com cor por faixa (verde, amarelo, vermelho), há quanto tempo o servidor mudou pela última vez, falhas seguidas, estado, que também vira "degraded" quando a conexão está ok mas lenta), uma tabela com as últimas conexões vistas pelo balanceador (hora, origem do cliente, destino, qual gateway atendeu, o IP de saída dele e o operador dono do pool, até `CONN_HISTORY` linhas), e um painel de eventos embaixo com o mesmo log que antes ia pro terminal cru. Atalhos: `q` ou `Ctrl-C` abre uma confirmação com três opções: só sair (os containers continuam rodando e o proxy continua no ar), sair e remover todos os containers, ou cancelar; `r` pede confirmação (padrão "não") antes de disparar uma rotação completa (troca o servidor de todos os gateways de uma vez, mesmo os que não falharam); a mesma rotação também pode rodar sozinha a cada `FULL_ROTATE_INTERVAL` segundos (0 desliga, é o padrão); `p` pausa e retoma a atualização da tela (os containers continuam normalmente); `c` limpa o painel de eventos; `i` mostra em qual(is) endereço(s) o proxy SOCKS5 está acessível no host (local, rede interna, todas as interfaces, conforme `SOCKS_BIND_IP` no `.env`; o padrão é só local); `l`/`L` troca o idioma da tela pra frente/trás (inglês, português, espanhol), o mesmo que `DASH_LANG` define no arranque (`en` por padrão, pensando em publicar o projeto em inglês); `t`/`T` troca a paleta de cores do dashboard pra frente/trás, entre 10 temas (o original, Dracula, Nord, Solarized Dark, Gruvbox Dark, alto contraste, Monokai, One Dark, Tokyo Night e Catppuccin Mocha). O idioma e o tema atuais aparecem no canto direito da primeira linha do resumo, e ficam salvos em `PREFS_FILE` (`./dashboard-prefs.json` por padrão) pra abrir no mesmo estado na próxima execução; depois da primeira troca pelo teclado, esse arquivo passa a valer mais que `DASH_LANG`. Além da tela, o mesmo log também é gravado em `LOG_FILE` (`./controller.log` por padrão, `""` desliga), útil pra revisar depois de um teste de carga, quando o painel de eventos (só guarda as últimas 500 linhas) ou o terminal ficam difíceis de acompanhar ao vivo. Para rodar sem essa tela (por exemplo, atrás de `nohup` ou um serviço systemd, sem terminal interativo), defina `DASHBOARD=0` no `.env` e acompanhe pelo `curl -s http://127.0.0.1:9090/status -H "Authorization: Bearer $ADMIN_TOKEN"` em vez disso (defina `ADMIN_TOKEN` no `.env`; sem ele esse endpoint fica desabilitado). Esse e os outros endpoints (IPs de saída atuais, previsão do próximo IP, disparo de rotação completa por script) estão documentados em [`docs/API.md`](docs/API.md).

## ⚠️ Limitações conhecidas

O balanceador só implementa o comando `CONNECT` do SOCKS5, que é TCP. O WebRTC do navegador usa STUN sobre UDP para descobrir o IP público, e esse tráfego não passa pelo túnel: ele sai direto pela internet, revelando o IP real do usuário mesmo com o proxy configurado.

Testado em [ipleak.net](https://ipleak.net): o IP de saída HTTP e o DNS mostraram o servidor WireGuard correto, sem vazamento. O teste de WebRTC mostrou o IP real do provedor de internet.

Mitigação disponível hoje: desative o WebRTC no navegador que for usar com o cyclops-wg. No Chromium não existe um botão nativo para isso; funciona com uma extensão que bloqueia WebRTC, ou trocando para um navegador que permita desativar por configuração, como o Firefox (`about:config`, `media.peerconnection.enabled = false`).

Para uma próxima rodada: o balanceador pode ganhar suporte a `UDP ASSOCIATE`, ou o host pode bloquear UDP de saída fora do túnel por regra de firewall, para derrubar o WebRTC em vez de deixá-lo vazar.

## 📄 Licença

[GPLv3](LICENSE). Se código do projeto original for reaproveitado, é preciso manter o aviso de copyright exigido pela licença BSD-2-Clause do original.
