# 👁️ cyclops-wg

[Português](README.md) · [English](README.en.md)

Gateways WireGuard con entrada SOCKS5 y rotación de salida en tiempo de ejecución.

Un único punto de entrada SOCKS5 reparte las conexiones entre varios contenedores. Cada contenedor mantiene un túnel WireGuard hacia un servidor distinto. Puedes cambiar los servidores sin reconstruir la imagen y sin detener el stack.

## 🌱 Origen

La idea surgió del proyecto [tatu-rotate](https://github.com/marciosouza20/tatu-rotate), que usa OpenVPN de Surfshark con Privoxy y Mubeng. Este proyecto cambia la arquitectura: usa WireGuard, SOCKS5 nativo y control en tiempo de ejecución.

## 📋 Requisitos del host

En Debian 13, Kali GNU/Linux actual o Ubuntu, `sudo scripts/install-deps.sh` instala todo esto de una vez (Docker, Compose v2, Go y el módulo WireGuard). En otra distro, o si prefieres instalar a mano, aquí está la lista:

- Kernel Linux con el módulo WireGuard cargado (`sudo modprobe wireguard`). El propio `wireguard-tools` (`wg`) solo se usa dentro del contenedor del gateway, instalado por su propio `Dockerfile`. No hace falta instalarlo en el host, pero la [página de instalación](https://www.wireguard.com/install/) está ahí si quieres probarlo fuera del proyecto. Probado en Kali GNU/Linux 2025.4, kernel `6.16.8+kali-amd64`.
- [Docker Engine](https://docs.docker.com/engine/install/) 27 o más reciente, con Compose v2 (para la prueba rápida) y acceso al socket de Docker (para el controlador). Probado con Docker `27.5.1+dfsg4` y Docker Compose `v2.32.4-3`.
- [Go](https://go.dev/doc/install), solo para compilar el controlador. El `go.mod` pide Go 1.26 (traído por el SDK de Docker); con `GOTOOLCHAIN=auto` (el valor por defecto desde Go 1.21), el propio `go build` descarga el toolchain correcto si el instalado es más viejo. Probado con `go1.26.3`.
- Cuenta en [Surfshark](https://surfshark.club/friend/adjVkuXB), para generar la clave WireGuard usada en el `.env` (ver "Configuración" más abajo). Ese enlace ("You got a gift from a friend") da un bono de referido al crear la cuenta.

## ✅ Estado

Probado de punta a punta en un Kali y en un Debian 13: túnel WireGuard real, el balanceador SOCKS5 funcionando con curl y con Burp, cambio de servidor sin detener el contenedor, y el controlador levantando el conjunto completo (10 gateways activos más 3 de reserva) contra un Docker real. La promoción automática también se probó matando un gateway activo a propósito:

```bash
docker kill cyclops-gw-1
```

Una reserva ocupó su lugar, y el gateway caído se reinició y se apuntó a otro servidor en segundo plano.

## 🧩 Piezas

- **Gateway** (`gateway/`): un contenedor por salida, con WireGuard, microsocks y una comprobación de la IP de salida mediante `healthcheck.sh`. El `switch-server.sh`, ejecutado con `docker exec`, cambia el servidor del túnel sin reiniciar el contenedor.
- **Balanceador** (`balancer/`): servidor SOCKS5 propio en Go (solo el comando CONNECT), con un pool de gateways separado por operador. El puerto compartido exige usuario/contraseña SOCKS5 (usuario = el token del operador, ver "Pools y operadores" abajo). Elige un gateway sano del pool por conexión, en round-robin. Prueba cada gateway cada `HEALTH_INTERVAL` segundos y saca de la rotación al que falle `HEALTH_FAILS` veces seguidas. Expone `GET /status` con el estado de cada gateway de cada pool. Esa API escucha solo en `127.0.0.1` y exige un secreto que el controlador genera en cada arranque.
- **Controlador** (`controller/`): corre directo en el host, no en un contenedor, y habla con Docker por su API oficial. No levanta ningún gateway al arrancar: cada operador pide su propio pool a demanda (`POST /pools`, autenticado por token), hasta un límite global `MAX_GATEWAYS` de containers entre todos los pools. Cada pool tiene `SPARE_PER_POOL` reservas propias, ya con el túnel abierto. Cuando un activo de un pool falla varias veces seguidas (o queda "degradado" -ping alto, sin fallo real- por más de `DEGRADED_PROMOTE_AFTER` segundos), el controlador promueve una reserva sana de ese mismo pool, actualiza el balanceador, y cambia el servidor del que falló en segundo plano, respetando un tiempo de espera (`SERVER_COOLDOWN`) antes de reutilizar ese servidor. Con `LATENCY_TOP_SERVERS` activado, esa elección de servidor (al crear un pool, en una promoción o en una rotación) queda limitada a los N con menor ping promedio: el controlador pinguea el `Endpoint` de cada servidor del catálogo (sin necesidad de montar el túnel), guarda un promedio móvil en `LATENCY_FILE` y lo actualiza sin parar cada `LATENCY_CHECK_INTERVAL` segundos.

## 🔑 Pools y operadores

No existe acceso anónimo al proxy: cada operador necesita un token, generado por el admin con `scripts/add-token.sh "etiqueta"`. Con el token, un operador pide su propio pool de gateways a demanda (`POST /pools`), aislado de los demás operadores -útil para usar el proxy en varias operaciones a la vez (Burp, un script que necesita cambiar de IP en cada ronda, navegación manual, una herramienta de enumeración vía `socks5h`...) sin que una pise la IP de salida de otra. Detalles y ejemplos de `curl` en [`docs/API.md`](docs/API.md).

## 🔒 Acceso: SSH o VPN

El diseño asume que los operadores llegan por un **túnel SSH o una VPN**, sin terminal en la VM y sin puertos abiertos a internet. Por defecto, el proxy (`SOCKS_BIND_IP`) y la API del controlador (`CONTROLLER_BIND_IP`) escuchan solo en `127.0.0.1`:

```bash
ssh -N -L 9090:127.0.0.1:9090 -L 1080:127.0.0.1:1080 operador@IP_DE_LA_VM
curl -s -X POST http://127.0.0.1:9090/pools -H "Authorization: Bearer TU_TOKEN" -d '{"tamanho": 2}'
curl -sS --socks5-hostname TU_TOKEN:x@127.0.0.1:1080 https://ifconfig.me
```

Con VPN, pon la IP de su interfaz en `SOCKS_BIND_IP` y `CONTROLLER_BIND_IP`. El token viaja en texto plano (usuario/contraseña SOCKS5 y `Bearer` en HTTP), así que el túnel es lo que lo cifra: no expongas `1080` ni `9090` directo a internet. Cada operador solo ve y modifica su propio pool (`/pools/me*`); el admin usa `ADMIN_TOKEN` para `GET /status` y `POST /rotate`. El paso a paso completo, con el `sshd_config` para cuentas solo de túnel, está en [`docs/API.md`](docs/API.md) (en portugués).

## 🛠️ Stack

- Lenguaje: Go, tanto en el balanceador como en el controlador.
- Gateway: Debian 13 slim con `wireguard-tools` y `microsocks`.
- Orquestación: la API de Docker en Go (`github.com/docker/docker/client`), no `docker compose`, porque el controlador necesita crear e inspeccionar contenedores de forma dinámica.

## ⚙️ Configuración

1. Copia `.env.example` a `.env`.
2. Genera la clave WireGuard en el panel de Surfshark y completa `WG_PRIVATE_KEY` en el `.env`. `WG_ADDRESS` ya trae el valor que Surfshark suele asignar (`10.14.0.2/16`); comprueba si coincide con el `Address` de tu `.conf` descargado y cámbialo solo si es diferente.
3. Los servidores en `servers/` ya vienen listos en el repositorio. Descarga `.conf` nuevos y corre `scripts/extract-peer.sh` solo si quieres agregar servidores además de los que ya están ahí.

### ⚡ Prueba rápida con 1 gateway

Completa también `GATEWAY1_SERVER` en el `.env`, con el nombre de un archivo de `servers/` sin la extensión. Luego:

```bash
docker compose up --build -d
curl -s --socks5-hostname "teste-docker-compose:x@127.0.0.1:1080" http://ip-api.com/json
```

(`teste-docker-compose` es el `BOOTSTRAP_TOKEN` por defecto de esta prueba rápida, solo para ese único gateway; el resto del tráfico SOCKS5 siempre exige un token de verdad, ver "Pools y operadores" arriba.)

### 🚀 Ejecución completa, con pools a demanda

Carga el módulo WireGuard en el host (`sudo modprobe wireguard`), exporta las variables del `.env` y corre el controlador:

```bash
cd controller
go build -o controller .
set -a && source ../.env && set +a
sudo -E ./controller
```

El controlador necesita privilegio para hablar con Docker (o que tu usuario esté en el grupo `docker`), y gestiona los contenedores directamente, sin `docker-compose.yml`.

Por defecto, la terminal donde corre el controlador se convierte en un dashboard en vivo: un resumen arriba (cuántos activos y reservas están sanos, cuánto tiempo lleva corriendo), un panel de uso de CPU y RAM del host, más la subida y bajada actuales del proxy (medidas en el propio balanceador, vía `GET /throughput`), dos tablas lado a lado con los gateways activos y los de reserva de todos los pools (gateway, el operador dueño de ese pool, servidor, IP interno, IP de salida del WireGuard, ping del último health check con color por rango (verde, amarillo, rojo), hace cuánto cambió el servidor por última vez, fallos seguidos, estado, que también pasa a "degraded" cuando la conexión está bien pero lenta), una tabla con las últimas conexiones vistas por el balanceador (hora, origen del cliente, destino, qué gateway la atendió, su IP de salida, y el operador dueño de ese pool, hasta `CONN_HISTORY` filas), y un panel de eventos abajo con el mismo log que antes iba directo a la terminal. Atajos: `q` o `Ctrl-C` abre una confirmación con tres opciones: solo salir (los contenedores siguen corriendo y el proxy sigue activo), salir y eliminar todos los contenedores, o cancelar; `r` pide confirmación (por defecto "no") antes de disparar una rotación completa (cambia el servidor de todos los gateways a la vez, incluso los que no fallaron); la misma rotación también puede correr sola cada `FULL_ROTATE_INTERVAL` segundos (0 la desactiva, es el valor por defecto); `p` pausa y reanuda la actualización de la pantalla (los contenedores siguen funcionando igual); `c` limpia el panel de eventos; `i` muestra en qué dirección(es) el proxy SOCKS5 está accesible en el host (local, red interna, todas las interfaces, según `SOCKS_BIND_IP` en el `.env`; por defecto es solo local); `l`/`L` cambia el idioma de la pantalla hacia adelante/atrás (inglés, portugués, español), lo mismo que define `DASH_LANG` al arrancar (`en` por defecto); `t`/`T` cambia la paleta de colores del dashboard hacia adelante/atrás, entre 10 temas (el original, Dracula, Nord, Solarized Dark, Gruvbox Dark, alto contraste, Monokai, One Dark, Tokyo Night y Catppuccin Mocha). El idioma y el tema actuales aparecen en la esquina derecha de la primera línea del resumen, y quedan guardados en `PREFS_FILE` (`./dashboard-prefs.json` por defecto) para abrir en el mismo estado la próxima vez; después del primer cambio por teclado, ese archivo pesa más que `DASH_LANG`. Además de la pantalla, el mismo log también se guarda en `LOG_FILE` (`./controller.log` por defecto, `""` lo desactiva), útil para revisar después de una prueba de carga, cuando el panel de eventos (solo guarda las últimas 500 líneas) o la terminal se vuelven difíciles de seguir en vivo. Para correr sin esta pantalla (por ejemplo detrás de `nohup` o un servicio systemd, sin terminal interactiva), define `DASHBOARD=0` en el `.env` y sigue con `curl -s http://127.0.0.1:9090/status -H "Authorization: Bearer $ADMIN_TOKEN"` en su lugar (define `ADMIN_TOKEN` en el `.env`; sin él ese endpoint queda deshabilitado). Ese y los demás endpoints (IPs de salida actuales, predicción del próximo IP, disparar una rotación completa desde un script) están documentados en [`docs/API.md`](docs/API.md).

## ⚠️ Limitaciones conocidas

El balanceador solo implementa el comando `CONNECT` de SOCKS5, que es TCP. El WebRTC del navegador usa STUN sobre UDP para descubrir la IP pública, y ese tráfico no pasa por el túnel: sale directo a internet, revelando la IP real del usuario aunque el proxy esté configurado.

Probado en [ipleak.net](https://ipleak.net): la IP de salida HTTP y el DNS mostraron el servidor WireGuard correcto, sin fuga. La prueba de WebRTC mostró la IP real del proveedor de internet.

Mitigación disponible hoy: desactiva el WebRTC en el navegador que uses con cyclops-wg. Chromium no tiene un botón nativo para esto; funciona con una extensión que bloquea WebRTC, o cambiando a un navegador que permita desactivarlo por configuración, como Firefox (`about:config`, `media.peerconnection.enabled = false`).

Para una próxima ronda: el balanceador podría ganar soporte para `UDP ASSOCIATE`, o el host podría bloquear el UDP de salida fuera del túnel con una regla de firewall, para tumbar el WebRTC en lugar de dejarlo filtrar.

## 📄 Licencia

[GPLv3](LICENSE). Si se reutiliza código del proyecto original, hay que mantener el aviso de copyright que exige su licencia BSD-2-Clause.
