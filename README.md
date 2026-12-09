# 👁️ cyclops-wg

[English](README.en.md) · [Español](README.es.md)

Proxy SOCKS5 que distribui as conexões entre vários gateways WireGuard e deixa trocar o IP de saída a qualquer momento, sem derrubar nada.

```
cliente ──SOCKS5──▶ balanceador ──▶ gateway 1 ── WireGuard ──▶ servidor VPN A ──▶ internet
 (token)            (round-robin)  ▶ gateway 2 ── WireGuard ──▶ servidor VPN B ──▶ internet
                                   ▶ reservas (já com túnel aberto, prontas pra assumir)
```

Cada operador tem um **token** e o próprio pool de gateways, isolado dos outros. Se um gateway falha ou fica lento, uma reserva assume e o defeituoso é trocado de servidor em segundo plano.

## 📋 Requisitos

| O quê | Detalhe |
|---|---|
| Sistema | Linux (Debian 13, Kali e Ubuntu 26.04, inclusive em WSL2, testados). Windows e macOS não servem de host. |
| Kernel | Módulo WireGuard (`sudo modprobe wireguard`) |
| Docker | Engine 27+ com acesso ao socket (use `sudo` ou entre no grupo `docker`) |
| Go | Só para compilar o controlador. O `go.mod` pede 1.26; o `go build` baixa o toolchain certo sozinho |
| Conta Surfshark | Para gerar a chave WireGuard ([crie aqui](https://surfshark.club/friend/adjVkuXB), o link dá bônus de indicação) |

## 🚀 Passo a passo (1 usuário, completo)

### 1. Baixar o projeto

```bash
git clone https://github.com/chunister/cyclops-wg.git
cd cyclops-wg
```

Para atualizar depois: `git pull`.

### 2. Instalar as dependências

Em Debian, Kali ou Ubuntu, um comando instala Docker, Go e o módulo WireGuard:

```bash
sudo scripts/install-deps.sh
```

Em outra distro, instale à mão o que está na tabela acima. Confira:

```bash
docker --version && go version && sudo modprobe wireguard && echo "wireguard ok"
```

### 3. Pegar a chave WireGuard

No painel da Surfshark, gere a chave WireGuard manual do seu dispositivo e anote a **chave privada** e o `Address` do `.conf` (costuma ser `10.14.0.2/16`).

### 4. Configurar o `.env`

```bash
cp .env.example .env
```

O mínimo para funcionar são três linhas. Abra o `.env` e ajuste:

```bash
WG_PRIVATE_KEY=<sua-chave-privada>      # do passo 3
WG_ADDRESS=10.14.0.2/16                 # o Address do seu .conf
ADMIN_TOKEN=<valor-longo-e-aleatorio>   # gere com: openssl rand -hex 24
```

Todo o resto tem padrão seguro (tudo escuta só em `127.0.0.1`). O `.env` nunca vai para o git. Opcional: `DASH_LANG=pt-br` deixa o dashboard do terminal em português.

### 5. Rodar os testes

Não dependem de Docker nem de chave WireGuard (os de integração se pulam sozinhos) e levam alguns segundos:

```bash
(cd balancer && go test ./...)
(cd controller && go test ./...)
```

Os dois devem terminar com `ok`.

### 6. Subir o controlador

```bash
cd controller
go build -o controller .
sudo bash -c 'set -a && source ../.env && set +a && exec ./controller'
```

O `.env` é carregado dentro do `sudo` de propósito: o `sudo -E` não funciona no Ubuntu 26.04 (o `sudo-rs` não suporta `-E` e o controlador subiria sem as variáveis).

Na primeira vez ele constrói as imagens do gateway e do balanceador (leva alguns minutos). Depois o terminal vira um dashboard ao vivo. Deixe-o aberto e use **outro terminal** para os próximos passos.

### 7. Criar o token do operador

```bash
scripts/add-token.sh "meu-operador"
```

Copia o token impresso na tela (ele só aparece essa vez). O controlador relê o arquivo sozinho, sem reiniciar.

Alternativa: na página de admin (passo 9), aba **Tokens**, que ao criar já mostra o roteiro pronto para entregar ao operador (criar o pool, conferir o IP, liberar), com botão de copiar.

### 8. Criar o pool e usar o proxy

```bash
TOKEN=<token-do-passo-7>

# pede 2 gateways ativos (+ 2 reservas, por padrão)
curl -s -X POST http://127.0.0.1:9090/pools -H "Authorization: Bearer $TOKEN" -d '{"tamanho": 2}'

# seu IP de verdade, para comparar
curl -s https://ifconfig.me; echo

# IP de saída pelo proxy: repita algumas vezes, os IPs se alternam entre os gateways
curl -sS --socks5-hostname $TOKEN:x@127.0.0.1:1080 https://ifconfig.me; echo
```

O usuário SOCKS5 é o token e a senha é ignorada (`x`). No navegador, Burp ou `proxychains`, aponte para SOCKS5 `127.0.0.1:1080` com esse usuário. Use sempre `socks5h`/`--socks5-hostname` para o DNS também sair pelo túnel.

### 8.1. Conferir que deu certo

- O IP do proxy é **diferente** do seu e muda entre as chamadas.
- No dashboard do terminal os gateways aparecem como `saudável`, com IP de saída preenchido.
- `curl -s http://127.0.0.1:9090/pools/me -H "Authorization: Bearer $TOKEN"` lista os gateways do seu pool.

### 9. Ver o dashboard web

Abra **http://127.0.0.1:9090/admin/** e cole o `ADMIN_TOKEN`. Tem três abas:

- **Dashboard**: o mesmo painel do terminal, com mapa ao vivo (somente leitura).
- **Tokens**: criar e revogar operadores.
- **Usuários SSH**: criar acessos só de túnel para os operadores (exige Linux e controlador como root). Ao criar, mostra a chave e o token uma única vez, com o roteiro do operador pronto (salvar a chave, abrir o túnel, criar o pool); o endereço da VM já vem preenchido com o IP da máquina (editável) e o botão **Baixar script** entrega um `.sh` pronto para o operador (grava a chave, abre o túnel e traz os comandos do pool).

A documentação interativa da API fica em `http://127.0.0.1:9090/docs/`: o operador clica em "Authorize", cola o token dele e testa as chamadas do próprio pool.

### 10. Encerrar

O dashboard do terminal deve ficar aberto enquanto o serviço de pools estiver em uso: `q` pede duas confirmações, porque sair desliga todos os pools ativos e remove todos os containers (os operadores perdem o proxy). Para liberar só o seu pool: `curl -s -X DELETE http://127.0.0.1:9090/pools/me -H "Authorization: Bearer $TOKEN"`.

Atalhos do dashboard: `r` rotaciona todos os servidores, `p` pausa, `t` troca o tema, `l` troca o idioma, `i` mostra onde o proxy escuta.

## 🔒 Acesso remoto

O desenho assume **túnel SSH ou VPN**: nada fica exposto à internet. De outra máquina:

```bash
ssh -N -L 9090:127.0.0.1:9090 -L 1080:127.0.0.1:1080 operador@IP_DA_VM
```

Com o túnel aberto, os comandos do passo 8 funcionam iguais. O token trafega em texto puro, então **não exponha `1080` nem `9090` direto**. O passo a passo das contas SSH só de túnel, e todos os endpoints, estão em [`docs/API.md`](docs/API.md).

## ⚙️ Configuração além do mínimo

Os valores mais usados (todos comentados no [`.env.example`](.env.example)):

| Variável | Padrão | Para quê |
|---|---|---|
| `SPARE_PER_POOL` | `2` | Reservas por pool, prontas para assumir |
| `MAX_GATEWAYS` | `15` | Teto de containers somando todos os pools |
| `HEALTH_INTERVAL` / `HEALTH_FAILS` | `15` / `3` | Cada quantos segundos testa e quantas falhas tiram um gateway |
| `FULL_ROTATE_INTERVAL` | `0` | Rotação automática de todos os servidores (segundos; 0 desliga) |
| `SOCKS_BIND_IP` / `CONTROLLER_BIND_IP` | `127.0.0.1` | Onde escutam o proxy e a API (use o IP da VPN, se tiver) |
| `DASHBOARD` | `1` | `0` roda sem a tela, para `nohup` ou systemd |

## 🧪 Teste rápido sem o controlador (opcional)

Para validar só a chave WireGuard com 1 gateway: preencha `GATEWAY1_SERVER` no `.env` (nome de um arquivo de `servers/` sem `.conf`) e rode:

```bash
docker compose up --build -d
curl -s --socks5-hostname "teste-docker-compose:x@127.0.0.1:1080" http://ip-api.com/json
docker compose down
```

## 🧩 Peças

- **Gateway** (`gateway/`): um container por saída, com WireGuard e microsocks.
- **Balanceador** (`balancer/`): servidor SOCKS5 em Go (comando `CONNECT`), um pool por operador.
- **Controlador** (`controller/`): roda no host, fala com o Docker, cria os pools, promove reservas e serve a API, a página de admin e o dashboard.
- **`servers/`**: catálogo de servidores WireGuard já pronto. Para adicionar outros, baixe os `.conf` e rode `scripts/extract-peer.sh`.

## ⚠️ Limitação conhecida

Só TCP (`CONNECT`). O WebRTC do navegador usa UDP e **vaza o IP real** mesmo com o proxy. Desative o WebRTC no navegador (Firefox: `about:config`, `media.peerconnection.enabled = false`). IP de saída e DNS foram conferidos em [ipleak.net](https://ipleak.net) e saem pelo túnel.

## 🌱 Origem e licença

A ideia veio do [tatu-rotate](https://github.com/marciosouza20/tatu-rotate) (OpenVPN, Privoxy e Mubeng); este projeto usa WireGuard, SOCKS5 nativo e controle em tempo de execução. Licença [GPLv3](LICENSE); se código do projeto original for reaproveitado, mantenha o aviso de copyright exigido pela licença BSD-2-Clause do original.
