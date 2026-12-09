# 👁️ cyclops-wg

[Português](README.md) · [Español](README.es.md)

A SOCKS5 proxy that spreads connections across several WireGuard gateways and lets you change the exit IP at any time, without taking anything down.

```
client ──SOCKS5──▶ balancer ──▶ gateway 1 ── WireGuard ──▶ VPN server A ──▶ internet
 (token)       (round-robin)  ▶ gateway 2 ── WireGuard ──▶ VPN server B ──▶ internet
                              ▶ spares (tunnel already up, ready to take over)
```

Each operator gets a **token** and their own gateway pool, isolated from the others. If a gateway fails or gets slow, a spare takes over and the faulty one is moved to another server in the background.

## 📋 Requirements

| What | Detail |
|---|---|
| System | Linux (Debian 13, Kali and Ubuntu 26.04, including on WSL2, tested). Windows and macOS cannot be the host. |
| Kernel | WireGuard module (`sudo modprobe wireguard`) |
| Docker | Engine 27+ with socket access (use `sudo` or join the `docker` group) |
| Go | Only to build the controller. `go.mod` asks for 1.26; `go build` downloads the right toolchain by itself |
| Surfshark account | To generate the WireGuard key ([sign up here](https://surfshark.club/friend/adjVkuXB), the link gives a referral bonus) |

## 🚀 Step by step (1 user, complete)

### 1. Get the project

```bash
git clone https://github.com/chunister/cyclops-wg.git
cd cyclops-wg
```

To update later: `git pull`.

### 2. Install the dependencies

On Debian, Kali or Ubuntu, one command installs Docker, Go and the WireGuard module:

```bash
sudo scripts/install-deps.sh
```

On another distro, install what the table above lists by hand. Check:

```bash
docker --version && go version && sudo modprobe wireguard && echo "wireguard ok"
```

### 3. Get the WireGuard key

In the Surfshark panel, generate the manual WireGuard key for your device and note the **private key** and the `Address` from the `.conf` (usually `10.14.0.2/16`).

### 4. Configure `.env`

```bash
cp .env.example .env
```

The minimum to work is three lines. Open `.env` and set:

```bash
WG_PRIVATE_KEY=<your-private-key>       # from step 3
WG_ADDRESS=10.14.0.2/16                 # the Address from your .conf
ADMIN_TOKEN=<long-random-value>         # generate with: openssl rand -hex 24
```

Everything else has a safe default (everything listens on `127.0.0.1` only). `.env` never goes into git. Optional: `DASH_LANG=en` keeps the terminal dashboard in English (the default).

### 5. Run the tests

They need neither Docker nor a WireGuard key (integration tests skip themselves) and take a few seconds:

```bash
(cd balancer && go test ./...)
(cd controller && go test ./...)
```

Both must end with `ok`.

### 6. Start the controller

```bash
cd controller
go build -o controller .
sudo bash -c 'set -a && source ../.env && set +a && exec ./controller'
```

The `.env` is loaded inside the `sudo` on purpose: `sudo -E` does not work on Ubuntu 26.04 (`sudo-rs` does not support `-E`, and the controller would start without the variables).

The first time it builds the gateway and balancer images (a few minutes). Then the terminal becomes a live dashboard. Leave it open and use **another terminal** for the next steps.

### 7. Create the operator token

```bash
scripts/add-token.sh "my-operator"
```

Copy the token printed on screen (it only shows once). The controller rereads the file by itself, no restart needed.

Alternative: on the admin page (step 9), **Tokens** tab, which on creation already shows the ready-made script to hand to the operator (create the pool, check the IP, release it), with a copy button.

### 8. Create the pool and use the proxy

```bash
TOKEN=<token-from-step-7>

# asks for 2 active gateways (+ 2 spares, by default)
curl -s -X POST http://127.0.0.1:9090/pools -H "Authorization: Bearer $TOKEN" -d '{"tamanho": 2}'

# your real IP, to compare
curl -s https://ifconfig.me; echo

# exit IP through the proxy: repeat a few times, the IPs alternate between gateways
curl -sS --socks5-hostname $TOKEN:x@127.0.0.1:1080 https://ifconfig.me; echo
```

The SOCKS5 user is the token and the password is ignored (`x`). In a browser, Burp or `proxychains`, point to SOCKS5 `127.0.0.1:1080` with that user. Always use `socks5h`/`--socks5-hostname` so DNS also goes through the tunnel.

### 8.1. Check it worked

- The proxy IP is **different** from yours and changes between calls.
- In the terminal dashboard the gateways show as `healthy`, with the exit IP filled in.
- `curl -s http://127.0.0.1:9090/pools/me -H "Authorization: Bearer $TOKEN"` lists your pool's gateways.

### 9. See the web dashboard

Open **http://127.0.0.1:9090/admin/** and paste the `ADMIN_TOKEN`. It has three tabs:

- **Dashboard**: the same panel as the terminal, with a live map (read-only).
- **Tokens**: create and revoke operators.
- **SSH users**: create tunnel-only access for operators (needs Linux and the controller running as root). On creation it shows the key and token once, with the operator's script ready (save the key, open the tunnel, create the pool); the VM address comes prefilled with the machine's IP (editable) and the **Download script** button gives the operator a ready `.sh` (saves the key, opens the tunnel, brings the pool commands).

Interactive API docs are at `http://127.0.0.1:9090/docs/`: the operator clicks "Authorize", pastes their token and tries the calls for their own pool.

### 10. Shut down

Keep the terminal dashboard open while the pool service is in use: `q` asks twice, because quitting shuts down every active pool and removes all containers (operators lose the proxy). To release only your pool: `curl -s -X DELETE http://127.0.0.1:9090/pools/me -H "Authorization: Bearer $TOKEN"`.

Dashboard keys: `r` rotates all servers, `p` pauses, `t` changes theme, `l` changes language, `i` shows where the proxy listens.

## 🔒 Remote access

The design assumes **an SSH tunnel or VPN**: nothing is exposed to the internet. From another machine:

```bash
ssh -N -L 9090:127.0.0.1:9090 -L 1080:127.0.0.1:1080 operator@VM_IP
```

With the tunnel open, the step 8 commands work the same. The token travels in plain text, so **do not expose `1080` or `9090` directly**. The tunnel-only SSH account setup and all endpoints are in [`docs/API.md`](docs/API.md) (in Portuguese).

## ⚙️ Configuration beyond the minimum

The most used values (all commented in [`.env.example`](.env.example)):

| Variable | Default | What for |
|---|---|---|
| `SPARE_PER_POOL` | `2` | Spares per pool, ready to take over |
| `MAX_GATEWAYS` | `15` | Container ceiling across all pools |
| `HEALTH_INTERVAL` / `HEALTH_FAILS` | `15` / `3` | How often to test and how many failures drop a gateway |
| `FULL_ROTATE_INTERVAL` | `0` | Automatic rotation of all servers (seconds; 0 disables) |
| `SOCKS_BIND_IP` / `CONTROLLER_BIND_IP` | `127.0.0.1` | Where the proxy and the API listen (use the VPN IP, if you have one) |
| `DASHBOARD` | `1` | `0` runs without the screen, for `nohup` or systemd |

## 🧪 Quick test without the controller (optional)

To validate just the WireGuard key with 1 gateway: set `GATEWAY1_SERVER` in `.env` (name of a `servers/` file without `.conf`) and run:

```bash
docker compose up --build -d
curl -s --socks5-hostname "teste-docker-compose:x@127.0.0.1:1080" http://ip-api.com/json
docker compose down
```

## 🧩 Parts

- **Gateway** (`gateway/`): one container per exit, with WireGuard and microsocks.
- **Balancer** (`balancer/`): SOCKS5 server in Go (`CONNECT` command), one pool per operator.
- **Controller** (`controller/`): runs on the host, talks to Docker, creates pools, promotes spares and serves the API, the admin page and the dashboard.
- **`servers/`**: ready-made WireGuard server catalog. To add others, download the `.conf` files and run `scripts/extract-peer.sh`.

## ⚠️ Known limitation

TCP only (`CONNECT`). Browser WebRTC uses UDP and **leaks your real IP** even with the proxy. Disable WebRTC in the browser (Firefox: `about:config`, `media.peerconnection.enabled = false`). Exit IP and DNS were checked on [ipleak.net](https://ipleak.net) and go through the tunnel.

## 🌱 Origin and license

The idea came from [tatu-rotate](https://github.com/marciosouza20/tatu-rotate) (OpenVPN, Privoxy and Mubeng); this project uses WireGuard, native SOCKS5 and runtime control. License [GPLv3](LICENSE); if code from the original project is reused, keep the copyright notice required by the original's BSD-2-Clause license.
