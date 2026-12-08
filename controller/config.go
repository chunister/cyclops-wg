package main

import (
	"log"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

type Config struct {
	SparePerPool         int // reservas dedicadas de cada pool, somadas ao "tamanho" pedido em POST /pools
	MaxGateways          int // teto de containers de gateway simultâneos, somando todos os pools
	WGPrivateKey         string
	WGAddress            string
	ServersDir           string
	StateFile            string
	RepoRoot             string
	NetworkName          string
	GatewayImage         string
	BalancerImage        string
	BalancerAddr         string // host:porta do próprio balanceador, visto pelo controlador
	HealthInterval       int    // segundos
	HealthFails          int
	ServerCooldown       int // segundos
	SocksPort            string
	SocksBindIP          string // "127.0.0.1" (só local), "0.0.0.0" (todas as interfaces), ou uma IP de rede específica do host
	ApiPort              string
	ControllerPort       string
	ControllerBindIP     string // onde a API do controlador (CONTROLLER_PORT) escuta; "127.0.0.1" por padrão
	Dashboard            bool
	FullRotateInterval   int // segundos; 0 desliga a rotação periódica completa
	Lang                 string
	HealthTarget         string // alvo usado pelo balanceador pra testar cada gateway
	DialTimeout          int    // segundos; tempo máximo de uma conexão de teste do balanceador
	ConnHistory          int    // quantas conexões recentes o balanceador guarda em memória
	LogFile              string // "" desliga; além da tela, grava o log também num arquivo
	LatencyTopServers    int    // 0 desliga. Sorteia só entre os N servidores com menor ping médio.
	LatencyCheckInterval int    // segundos entre re-pings do catálogo inteiro
	LatencyFile          string
	PrefsFile            string // "" desliga: idioma/tema do dashboard não são salvos entre execuções
	DegradedPromoteAfter int    // segundos; 0 desliga. Promove uma reserva se um ativo ficar degradado (ping alto) por mais tempo que isso, mesmo sem falha de verdade.
	AdminToken           string // token do admin: GET /status, /status/ips e POST /rotate (de todos os pools); vazio desliga esses endpoints
	InternalToken        string // segredo entre controlador e balanceador (X-Internal-Token); gerado a cada subida se não vier de INTERNAL_TOKEN
	TokensFile           string // tokens de operador (usuário/senha SOCKS5 e "Authorization: Bearer") geridos por scripts/add-token.sh
	UsersFile            string // acessos SSH só de túnel criados pela página de admin (descrição, idade da chave); nunca guarda chave privada
}

// diretorioExecutavel devolve a pasta onde o binário compilado do
// controlador está (via /proc/self/exe), não o diretório de onde ele foi
// chamado (esse é o pwd, e é exatamente o que causa o problema: muda
// conforme de onde você roda "./controller"). É a partir daqui, não do pwd,
// que os caminhos relativos abaixo são ancorados, pra funcionar igual não
// importa se você chama de dentro de controller/, por um caminho absoluto
// de outro lugar, ou via systemd com outro WorkingDirectory. Se não der pra
// descobrir (bem raro), cai pra "." e volta a depender do pwd, só como
// último recurso.
func diretorioExecutavel() string {
	caminho, err := os.Executable()
	if err != nil {
		return "."
	}
	if resolvido, err := filepath.EvalSymlinks(caminho); err == nil {
		caminho = resolvido
	}
	return filepath.Dir(caminho)
}

// resolveRelativo ancora um caminho relativo (seja o default ou um valor
// vindo do .env) na pasta do executável. Um caminho já absoluto passa
// direto, sem mudança.
func resolveRelativo(base, caminho string) string {
	if caminho == "" || filepath.IsAbs(caminho) {
		return caminho
	}
	return filepath.Join(base, caminho)
}

func carregaConfig() Config {
	exeDir := diretorioExecutavel()
	raiz := resolveRelativo(exeDir, env("REPO_ROOT", ".."))
	return Config{
		SparePerPool:         envInt("SPARE_PER_POOL", 2),
		MaxGateways:          envInt("MAX_GATEWAYS", 15),
		WGPrivateKey:         env("WG_PRIVATE_KEY", ""),
		WGAddress:            env("WG_ADDRESS", "10.14.0.2/16"),
		ServersDir:           resolveRelativo(exeDir, env("SERVERS_DIR", filepath.Join(raiz, "servers"))),
		StateFile:            resolveRelativo(exeDir, env("STATE_FILE", "./controller-state.json")),
		RepoRoot:             raiz,
		NetworkName:          env("DOCKER_NETWORK", "cyclops-net"),
		GatewayImage:         env("GATEWAY_IMAGE", "cyclops-gateway:dev"),
		BalancerImage:        env("BALANCER_IMAGE", "cyclops-balancer:dev"),
		BalancerAddr:         env("BALANCER_API_ADDR", "http://127.0.0.1:8081"),
		HealthInterval:       envInt("HEALTH_INTERVAL", 15),
		HealthFails:          envInt("HEALTH_FAILS", 3),
		ServerCooldown:       envInt("SERVER_COOLDOWN", 600),
		SocksPort:            env("SOCKS_PORT", "1080"),
		SocksBindIP:          validaBindIP("SOCKS_BIND_IP", env("SOCKS_BIND_IP", "127.0.0.1")),
		ApiPort:              env("API_PORT", "8081"),
		ControllerPort:       env("CONTROLLER_PORT", "9090"),
		ControllerBindIP:     validaBindIP("CONTROLLER_BIND_IP", env("CONTROLLER_BIND_IP", "127.0.0.1")),
		Dashboard:            envBool("DASHBOARD", true),
		FullRotateInterval:   envInt("FULL_ROTATE_INTERVAL", 0),
		Lang:                 env("DASH_LANG", "en"),
		HealthTarget:         env("HEALTH_TARGET", "1.1.1.1:443"),
		DialTimeout:          envInt("DIAL_TIMEOUT", 10),
		ConnHistory:          envInt("CONN_HISTORY", 20),
		LogFile:              resolveRelativo(exeDir, env("LOG_FILE", "./controller.log")),
		LatencyTopServers:    envInt("LATENCY_TOP_SERVERS", 0),
		LatencyCheckInterval: envInt("LATENCY_CHECK_INTERVAL", 600),
		LatencyFile:          resolveRelativo(exeDir, env("LATENCY_FILE", "./latencia.json")),
		PrefsFile:            resolveRelativo(exeDir, env("PREFS_FILE", "./dashboard-prefs.json")),
		DegradedPromoteAfter: envInt("DEGRADED_PROMOTE_AFTER", 300),
		AdminToken:           env("ADMIN_TOKEN", ""),
		InternalToken:        env("INTERNAL_TOKEN", ""),
		TokensFile:           resolveRelativo(exeDir, env("TOKENS_FILE", "./tokens.json")),
		UsersFile:            resolveRelativo(exeDir, env("USERS_FILE", "./users.json")),
	}
}

// validaBindIP aceita "0.0.0.0" e "127.0.0.1" direto, e qualquer outro
// valor só se bater com uma IP de alguma interface de rede real do host
// (a da VPN, por exemplo). Fora isso, avisa no log e cai pro loopback
// ("127.0.0.1"), nunca pra "0.0.0.0": um erro de digitação no .env não pode
// abrir o serviço pra rede sem ninguém ter pedido.
func validaBindIP(chave, v string) string {
	if v == "0.0.0.0" || v == "127.0.0.1" {
		return v
	}
	for _, ip := range enderecosLocaisIPv4() {
		if ip == v {
			return v
		}
	}
	log.Print(T("log_invalid_bind_ip", chave, v))
	return "127.0.0.1"
}

// enderecosDeEscuta devolve os endereços host:porta em que um serviço deve
// escutar dado o IP configurado: só o loopback, todas as interfaces, ou (pra
// o IP de uma interface específica, como a da VPN) essa interface mais o
// loopback, pro admin ainda alcançar o serviço de dentro da própria máquina.
func enderecosDeEscuta(ip, porta string) []string {
	switch ip {
	case "127.0.0.1", "0.0.0.0":
		return []string{net.JoinHostPort(ip, porta)}
	default:
		return []string{net.JoinHostPort("127.0.0.1", porta), net.JoinHostPort(ip, porta)}
	}
}

func env(chave, padrao string) string {
	if v := os.Getenv(chave); v != "" {
		return v
	}
	return padrao
}

func envInt(chave string, padrao int) int {
	v := os.Getenv(chave)
	if v == "" {
		return padrao
	}
	n, err := strconv.Atoi(v)
	if err != nil {
		log.Print(T("log_invalid_env_int", chave, v, padrao))
		return padrao
	}
	return n
}

func envBool(chave string, padrao bool) bool {
	v := os.Getenv(chave)
	if v == "" {
		return padrao
	}
	switch strings.ToLower(v) {
	case "0", "false", "nao", "não":
		return false
	case "1", "true", "sim":
		return true
	default:
		log.Print(T("log_invalid_env_bool", chave, v, padrao))
		return padrao
	}
}
