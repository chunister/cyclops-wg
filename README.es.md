# 👁️ cyclops-wg

[Português](README.md) · [English](README.en.md)

Un proxy SOCKS5 que reparte las conexiones entre varios gateways WireGuard y permite cambiar la IP de salida en cualquier momento, sin derribar nada.

```
cliente ──SOCKS5──▶ balanceador ──▶ gateway 1 ── WireGuard ──▶ servidor VPN A ──▶ internet
 (token)           (round-robin) ▶ gateway 2 ── WireGuard ──▶ servidor VPN B ──▶ internet
                                 ▶ reservas (túnel ya abierto, listas para asumir)
```

Cada operador tiene un **token** y su propio pool de gateways, aislado de los demás. Si un gateway falla o se vuelve lento, una reserva asume y el defectuoso se cambia de servidor en segundo plano.

## 📋 Requisitos

| Qué | Detalle |
|---|---|
| Sistema | Linux (Debian 13, Kali y Ubuntu 26.04, incluso en WSL2, probados). Windows y macOS no sirven de host. |
| Kernel | Módulo WireGuard (`sudo modprobe wireguard`) |
| Docker | Engine 27+ con acceso al socket (use `sudo` o entre al grupo `docker`) |
| Go | Solo para compilar el controlador. El `go.mod` pide 1.26; `go build` descarga el toolchain correcto solo |
| Cuenta Surfshark | Para generar la clave WireGuard ([cree una aquí](https://surfshark.club/friend/adjVkuXB), el enlace da un bono de referido) |

## 🚀 Paso a paso (1 usuario, completo)

### 1. Descargar el proyecto

```bash
git clone https://github.com/chunister/cyclops-wg.git
cd cyclops-wg
```

Para actualizar después: `git pull`.

### 2. Instalar las dependencias

En Debian, Kali o Ubuntu, un comando instala Docker, Go y el módulo WireGuard:

```bash
sudo scripts/install-deps.sh
```

En otra distro, instale a mano lo que indica la tabla de arriba. Compruebe:

```bash
docker --version && go version && sudo modprobe wireguard && echo "wireguard ok"
```

### 3. Obtener la clave WireGuard

En el panel de Surfshark, genere la clave WireGuard manual de su dispositivo y anote la **clave privada** y el `Address` del `.conf` (suele ser `10.14.0.2/16`).

### 4. Configurar el `.env`

```bash
cp .env.example .env
```

Lo mínimo para funcionar son tres líneas. Abra el `.env` y ajuste:

```bash
WG_PRIVATE_KEY=<su-clave-privada>       # del paso 3
WG_ADDRESS=10.14.0.2/16                 # el Address de su .conf
ADMIN_TOKEN=<valor-largo-y-aleatorio>   # genere con: openssl rand -hex 24
```

Todo lo demás tiene un valor por defecto seguro (todo escucha solo en `127.0.0.1`). El `.env` nunca va a git. Opcional: `DASH_LANG=es` deja el dashboard de la terminal en español.

### 5. Ejecutar las pruebas

No dependen de Docker ni de clave WireGuard (las de integración se omiten solas) y tardan unos segundos:

```bash
(cd balancer && go test ./...)
(cd controller && go test ./...)
```

Ambas deben terminar con `ok`.

### 6. Iniciar el controlador

```bash
cd controller
go build -o controller .
sudo bash -c 'set -a && source ../.env && set +a && exec ./controller'
```

El `.env` se carga dentro del `sudo` a propósito: `sudo -E` no funciona en Ubuntu 26.04 (`sudo-rs` no soporta `-E` y el controlador arrancaría sin las variables).

La primera vez construye las imágenes del gateway y del balanceador (unos minutos). Luego la terminal se convierte en un dashboard en vivo. Déjela abierta y use **otra terminal** para los siguientes pasos.

### 7. Crear el token del operador

```bash
scripts/add-token.sh "mi-operador"
```

Copie el token impreso en pantalla (solo aparece esta vez). El controlador relee el archivo solo, sin reiniciar.

Alternativa: en la página de admin (paso 9), pestaña **Tokens**, que al crear ya muestra el guion listo para entregar al operador (crear el pool, comprobar la IP, liberarlo), con botón de copiar.

### 8. Crear el pool y usar el proxy

```bash
TOKEN=<token-del-paso-7>

# pide 2 gateways activos (+ 2 reservas, por defecto)
curl -s -X POST http://127.0.0.1:9090/pools -H "Authorization: Bearer $TOKEN" -d '{"tamanho": 2}'

# su IP real, para comparar
curl -s https://ifconfig.me; echo

# IP de salida por el proxy: repita varias veces, las IP se alternan entre los gateways
curl -sS --socks5-hostname $TOKEN:x@127.0.0.1:1080 https://ifconfig.me; echo
```

El usuario SOCKS5 es el token y la contraseña se ignora (`x`). En el navegador, Burp o `proxychains`, apunte a SOCKS5 `127.0.0.1:1080` con ese usuario. Use siempre `socks5h`/`--socks5-hostname` para que el DNS también salga por el túnel.

### 8.1. Comprobar que funcionó

- La IP del proxy es **distinta** de la suya y cambia entre llamadas.
- En el dashboard de la terminal los gateways aparecen como `saludable`, con la IP de salida rellenada.
- `curl -s http://127.0.0.1:9090/pools/me -H "Authorization: Bearer $TOKEN"` lista los gateways de su pool.

### 9. Ver el dashboard web

Abra **http://127.0.0.1:9090/admin/** y pegue el `ADMIN_TOKEN`. Tiene tres pestañas:

- **Dashboard**: el mismo panel de la terminal, con mapa en vivo (solo lectura).
- **Tokens**: crear y revocar operadores.
- **Usuarios SSH**: crear accesos solo de túnel para los operadores (exige Linux y el controlador como root). Al crear, muestra la clave y el token una sola vez, con el guion del operador listo (guardar la clave, abrir el túnel, crear el pool); la dirección de la VM viene rellenada con la IP de la máquina (editable) y el botón **Descargar script** entrega al operador un `.sh` listo (guarda la clave, abre el túnel y trae los comandos del pool).

La documentación interactiva de la API está en `http://127.0.0.1:9090/docs/`: el operador hace clic en "Authorize", pega su token y prueba las llamadas de su propio pool.

### 10. Terminar

Mantenga abierto el dashboard de la terminal mientras el servicio de pools esté en uso: `q` pide dos confirmaciones, porque salir apaga todos los pools activos y elimina todos los contenedores (los operadores pierden el proxy). Para liberar solo su pool: `curl -s -X DELETE http://127.0.0.1:9090/pools/me -H "Authorization: Bearer $TOKEN"`.

Atajos del dashboard: `r` rota todos los servidores, `p` pausa, `t` cambia el tema, `l` cambia el idioma, `i` muestra dónde escucha el proxy.

## 🔒 Acceso remoto

El diseño asume **un túnel SSH o VPN**: nada queda expuesto a internet. Desde otra máquina:

```bash
ssh -N -L 9090:127.0.0.1:9090 -L 1080:127.0.0.1:1080 operador@IP_DE_LA_VM
```

Con el túnel abierto, los comandos del paso 8 funcionan igual. El token viaja en texto plano, por eso **no exponga `1080` ni `9090` directamente**. La configuración de las cuentas SSH solo de túnel y todos los endpoints están en [`docs/API.md`](docs/API.md) (en portugués).

## ⚙️ Configuración más allá del mínimo

Los valores más usados (todos comentados en [`.env.example`](.env.example)):

| Variable | Por defecto | Para qué |
|---|---|---|
| `SPARE_PER_POOL` | `2` | Reservas por pool, listas para asumir |
| `MAX_GATEWAYS` | `15` | Tope de contenedores sumando todos los pools |
| `HEALTH_INTERVAL` / `HEALTH_FAILS` | `15` / `3` | Cada cuántos segundos prueba y cuántos fallos sacan un gateway |
| `FULL_ROTATE_INTERVAL` | `0` | Rotación automática de todos los servidores (segundos; 0 desactiva) |
| `SOCKS_BIND_IP` / `CONTROLLER_BIND_IP` | `127.0.0.1` | Dónde escuchan el proxy y la API (use la IP de la VPN, si tiene) |
| `DASHBOARD` | `1` | `0` corre sin la pantalla, para `nohup` o systemd |

## 🧪 Prueba rápida sin el controlador (opcional)

Para validar solo la clave WireGuard con 1 gateway: complete `GATEWAY1_SERVER` en el `.env` (nombre de un archivo de `servers/` sin `.conf`) y ejecute:

```bash
docker compose up --build -d
curl -s --socks5-hostname "teste-docker-compose:x@127.0.0.1:1080" http://ip-api.com/json
docker compose down
```

## 🧩 Piezas

- **Gateway** (`gateway/`): un contenedor por salida, con WireGuard y microsocks.
- **Balanceador** (`balancer/`): servidor SOCKS5 en Go (comando `CONNECT`), un pool por operador.
- **Controlador** (`controller/`): corre en el host, habla con Docker, crea los pools, promueve reservas y sirve la API, la página de admin y el dashboard.
- **`servers/`**: catálogo de servidores WireGuard ya listo. Para añadir otros, descargue los `.conf` y ejecute `scripts/extract-peer.sh`.

## ⚠️ Limitación conocida

Solo TCP (`CONNECT`). El WebRTC del navegador usa UDP y **filtra su IP real** aunque use el proxy. Desactive WebRTC en el navegador (Firefox: `about:config`, `media.peerconnection.enabled = false`). La IP de salida y el DNS se comprobaron en [ipleak.net](https://ipleak.net) y salen por el túnel.

## 🌱 Origen y licencia

La idea vino de [tatu-rotate](https://github.com/marciosouza20/tatu-rotate) (OpenVPN, Privoxy y Mubeng); este proyecto usa WireGuard, SOCKS5 nativo y control en tiempo de ejecución. Licencia [GPLv3](LICENSE); si se reutiliza código del proyecto original, mantenga el aviso de copyright exigido por la licencia BSD-2-Clause del original.
