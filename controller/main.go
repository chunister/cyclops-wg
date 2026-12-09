// cyclops-wg controller: sobe o balanceador e cria pools de gateways sob
// demanda, um por operador (token), mantendo o balanceador atualizado e
// promovendo uma reserva de cada pool quando um ativo dele cai.
package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"runtime"
	"sync"
	"time"
)

const papelAtivo = "ativo"
const papelReserva = "reserva"

type Slot struct {
	Nome           string
	Servidor       string
	IP             string
	IPSaida        string
	Papel          string
	Operador       string // rótulo do operador dono do pool deste slot, só pra exibição
	Falhas         int
	PingMs         int64 // último round-trip do health check bem-sucedido; 0 = nunca medido
	UltimaTroca    time.Time
	DegradadoDesde time.Time // zero = não está degradado agora; ver limiarPingRuimMs
	EmReparo       bool      `json:"-"`
}

type Controlador struct {
	cfg        Config
	docker     *Docker
	cooldown   *Cooldown
	latencia   *LatenciaCatalogo // nil se LATENCY_TOP_SERVERS=0 (filtro desligado)
	catalogo   []string
	tokens     *TokenStore
	usuarios   *UserStore    // acessos SSH criados pela página de admin (users.json)
	contas     ContasSistema // nil fora de Linux/root: criar, trocar chave e remover viram 501
	eventos    *AnelDeLog    // últimas linhas do log, pro dashboard web; nil nos testes
	amostrador Amostrador    // taxas de CPU e rede do dashboard web
	inicio     time.Time     // quando o controlador subiu, pro uptime do dashboard

	mu            sync.Mutex
	pools         map[string]*PoolOperador // token -> pool do operador
	proximoNumero int                      // numeração global dos containers de gateway, nunca reaproveitada
	rotacionando  bool
}

func main() {
	cfg := carregaConfig()
	DefineIdioma(idiomaDeString(cfg.Lang))
	if cfg.WGPrivateKey == "" {
		log.Fatal(T("err_wg_key_required"))
	}

	if cfg.AdminToken == "" {
		log.Print(T("log_admin_disabled"))
	}
	if cfg.InternalToken == "" {
		segredo, err := geraSegredoInterno()
		if err != nil {
			log.Fatal(T("err_internal_secret", err))
		}
		cfg.InternalToken = segredo
	}

	docker, err := NovoDocker(cfg)
	if err != nil {
		log.Fatal(T("err_docker", err))
	}

	ctx := context.Background()
	if err := docker.GaranteRede(ctx); err != nil {
		log.Fatal(T("err_network", err))
	}

	if err := ConstroiImagens(cfg, cfg.RepoRoot); err != nil {
		log.Fatal(T("err_build", err))
	}

	catalogo, err := Catalogo(cfg.ServersDir)
	if err != nil {
		log.Fatal(T("err_catalog", err))
	}

	var latencia *LatenciaCatalogo
	if cfg.LatencyTopServers > 0 {
		latencia = AbreLatencia(cfg.LatencyFile)
		log.Print(T("log_latency_initial_scan", len(catalogo)))
		latencia.RepingaCatalogo(cfg.ServersDir, catalogo)
	}

	ctrl := &Controlador{
		cfg:      cfg,
		docker:   docker,
		cooldown: AbreCooldown(cfg.StateFile),
		latencia: latencia,
		catalogo: catalogo,
		tokens:   AbreTokens(cfg.TokensFile),
		usuarios: AbreUsuarios(cfg.UsersFile),
		eventos:  NovoAnelDeLog(500),
		inicio:   time.Now(),
		pools:    map[string]*PoolOperador{},
	}
	// Criar contas do sistema exige Linux e root; fora disso a página só lista.
	if runtime.GOOS == "linux" && os.Geteuid() == 0 {
		ctrl.contas = NovasContasLinux([]string{"127.0.0.1:" + cfg.SocksPort, "127.0.0.1:" + cfg.ControllerPort})
	} else {
		log.Print(T("log_users_unavailable"))
	}

	if cfg.LatencyTopServers > 0 {
		go func() {
			ticker := time.NewTicker(time.Duration(cfg.LatencyCheckInterval) * time.Second)
			defer ticker.Stop()
			for range ticker.C {
				ctrl.latencia.RepingaCatalogo(cfg.ServersDir, ctrl.catalogo)
			}
		}()
	}

	// Sem pool pré-aquecido no boot: o balanceador sobe vazio, esperando
	// POST /pools de cada operador pra criar o pool dele sob demanda.
	docker.RemoveSeExistir(ctx, "cyclops-balancer")
	if err := docker.CriaBalanceador(ctx); err != nil {
		log.Fatal(T("err_initial_boot", err))
	}

	ctrl.serveStatus(ctx)

	if cfg.FullRotateInterval > 0 {
		go func() {
			ticker := time.NewTicker(time.Duration(cfg.FullRotateInterval) * time.Second)
			defer ticker.Stop()
			for range ticker.C {
				ctrl.rotacionaTodos(ctx)
			}
		}()
	}

	if !cfg.Dashboard {
		destinos := []io.Writer{os.Stderr, ctrl.eventos}
		if arquivo, ok := abreArquivoDeLog(cfg.LogFile); ok {
			defer arquivo.Close()
			destinos = append(destinos, arquivo)
		}
		log.SetOutput(io.MultiWriter(destinos...))

		ticker := time.NewTicker(time.Duration(cfg.HealthInterval) * time.Second)
		defer ticker.Stop()
		for range ticker.C {
			ctrl.cicloDeReconciliacao(ctx)
		}
		return
	}

	inicio := time.Now()
	dash := NovoDashboard(cfg.PrefsFile)
	dash.DefinirEnderecoEscuta(cfg.SocksBindIP, cfg.SocksPort)
	destinos := []io.Writer{dash, ctrl.eventos}
	if arquivo, ok := abreArquivoDeLog(cfg.LogFile); ok {
		defer arquivo.Close()
		destinos = append(destinos, arquivo)
	}
	log.SetOutput(io.MultiWriter(destinos...))
	dash.DefinirAoRenovar(func() { go ctrl.rotacionaTodos(ctx) })
	dash.DefinirResumoDaSaida(func() (int, int) {
		ctrl.mu.Lock()
		defer ctrl.mu.Unlock()
		return resumoDaSaida(ctrl.pools)
	})
	dash.DefinirAoSair(func() {
		// Roda síncrono, de propósito: o processo sai logo depois que esta
		// função voltar (d.app.Stop() é chamado em seguida, dentro do
		// próprio Dashboard), então a remoção precisa terminar antes disso.
		// Escreve direto no stderr em vez de usar log.Print: esta função
		// roda na goroutine do tview (callback do modal de confirmação), e
		// log.Print iria parar no Write do Dashboard, que chama
		// QueueUpdateDraw — travaria esperando a própria goroutine que o
		// chamou ficar livre pra consumir o canal.
		fmt.Fprintln(os.Stderr, T("log_removing_containers"))
		ctrl.docker.RemoveSeExistir(ctx, "cyclops-balancer")
		for _, s := range ctrl.CopiaSlots() {
			ctrl.docker.RemoveSeExistir(ctx, s.Nome)
		}
	})

	go func() {
		ticker := time.NewTicker(time.Duration(cfg.HealthInterval) * time.Second)
		defer ticker.Stop()
		for range ticker.C {
			ctrl.cicloDeReconciliacao(ctx)
		}
	}()

	go func() {
		redesenha := time.NewTicker(time.Second)
		defer redesenha.Stop()
		for range redesenha.C {
			dash.Atualiza(inicio, ctrl.CopiaSlots())
			dash.AtualizaRecursos()
		}
	}()

	go func() {
		redesenha := time.NewTicker(2 * time.Second)
		defer redesenha.Stop()
		for range redesenha.C {
			if conexoes, err := ConexoesRecentes(cfg.BalancerAddr, cfg.InternalToken); err == nil {
				ipSaida := map[string]string{}
				operadorPorIP := map[string]string{}
				for _, s := range ctrl.CopiaSlots() {
					ipSaida[s.IP] = s.IPSaida
					operadorPorIP[s.IP] = s.Operador
				}
				dash.AtualizaConexoes(conexoes, ipSaida, operadorPorIP)
			}
			if upload, download, err := Throughput(cfg.BalancerAddr, cfg.InternalToken); err == nil {
				dash.AtualizaThroughput(upload, download)
			}
		}
	}()

	if err := dash.Executa(); err != nil {
		fmt.Printf("dashboard: %v\n", err)
		os.Exit(1)
	}
}

// abreArquivoDeLog abre (ou cria) o arquivo de log em modo de acréscimo, pra
// dar pra revisar o que aconteceu mesmo depois que o painel de eventos (que
// só guarda as últimas 500 linhas) ou o terminal ficarem difíceis de ler,
// como num teste de carga. caminho vazio desliga o recurso.
func abreArquivoDeLog(caminho string) (*os.File, bool) {
	if caminho == "" {
		return nil, false
	}
	arquivo, err := os.OpenFile(caminho, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0644)
	if err != nil {
		log.Print(T("log_file_open_failed", caminho, err))
		return nil, false
	}
	return arquivo, true
}

// CopiaSlots devolve uma cópia dos slots de todos os pools, segura para o
// dashboard desenhar sem segurar o mutex do controlador durante o redesenho.
func (c *Controlador) CopiaSlots() []*Slot {
	c.mu.Lock()
	defer c.mu.Unlock()
	var copia []*Slot
	for _, pool := range c.pools {
		for _, s := range pool.Slots {
			cp := *s
			copia = append(copia, &cp)
		}
	}
	return copia
}

// estaRotacionando diz se uma rotação completa já está em andamento, pra
// POST /rotate poder responder 409 em vez de aceitar um pedido que não vai
// fazer nada (rotacionaTodos já ignora sozinho, isso aqui é só pra dar uma
// resposta HTTP que reflita o estado real).
func (c *Controlador) estaRotacionando() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.rotacionando
}

// enderecosSaidaAtivos lista o IP de saída de cada gateway ativo de
// qualquer pool (ignora reserva, que não recebe tráfego do balanceador)
// pra GET /status/ips.
func (c *Controlador) enderecosSaidaAtivos() []string {
	c.mu.Lock()
	defer c.mu.Unlock()
	var ips []string
	for _, pool := range c.pools {
		for _, s := range pool.Slots {
			if s.Papel == papelAtivo && s.IPSaida != "" {
				ips = append(ips, s.IPSaida)
			}
		}
	}
	return ips
}

// gatewayPeloIPInterno acha o slot (em qualquer pool) cujo IP interno bate
// com host, pra traduzir o endereço que o balanceador devolve (interno,
// sem IP de saída) pro gateway e IP de saída correspondentes.
func (c *Controlador) gatewayPeloIPInterno(host string) (slot Slot, ok bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, pool := range c.pools {
		for _, s := range pool.Slots {
			if s.IP == host {
				return *s, true
			}
		}
	}
	return Slot{}, false
}

func (c *Controlador) serveStatus(ctx context.Context) {
	mux := c.novoMux(ctx)
	for _, endereco := range enderecosDeEscuta(c.cfg.ControllerBindIP, c.cfg.ControllerPort) {
		go func(endereco string) {
			if err := http.ListenAndServe(endereco, mux); err != nil {
				log.Print(T("log_status_server_error", err))
			}
		}(endereco)
		log.Print(T("log_status_server_listening", endereco))
	}
}

// novoMux monta as rotas da API do controlador. Separado de serveStatus pra
// poder ser testado com httptest, sem abrir uma porta de verdade.
//
// Dois tipos de credencial: o token de OPERADOR (Bearer, de tokens.json) vale
// nas rotas do próprio pool (/pools*, /next); o token de ADMIN (ADMIN_TOKEN)
// vale nas rotas que enxergam ou mexem em todos os pools.
func (c *Controlador) novoMux(ctx context.Context) *http.ServeMux {
	mux := http.NewServeMux()
	mux.HandleFunc("/status", c.exigeAdmin(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(c.CopiaSlots())
	}))

	// Só os IPs de saída dos gateways ativos agora, de todos os pools, pra
	// quem quer essa lista sem filtrar o JSON completo de /status na mão.
	mux.HandleFunc("/status/ips", c.exigeAdmin(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(c.enderecosSaidaAtivos())
	}))

	// Qual gateway (e IP de saída) do PRÓPRIO pool do token atenderia a
	// próxima conexão, sem consumir essa vez do round-robin. Precisa de
	// token porque cada pool tem seu próprio rodízio agora; só é confiável
	// com um cliente de cada vez nesse pool.
	mux.HandleFunc("/next", func(w http.ResponseWriter, r *http.Request) {
		token, _, ok := c.autentica(r)
		if !ok {
			http.Error(w, "token inválido ou ausente", http.StatusUnauthorized)
			return
		}
		addr, err := ProximoEnderecoGateway(c.cfg.BalancerAddr, token, c.cfg.InternalToken)
		if err != nil {
			http.Error(w, err.Error(), http.StatusServiceUnavailable)
			return
		}
		host, _, err := net.SplitHostPort(addr)
		if err != nil {
			host = addr
		}
		slot, ok := c.gatewayPeloIPInterno(host)
		if !ok {
			http.Error(w, "gateway não encontrado nos slots atuais", http.StatusServiceUnavailable)
			return
		}
		codigo, pais, cidade := localDoServidor(slot.Servidor)
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(struct {
			Gateway    string `json:"gateway"`
			IPSaida    string `json:"ip_saida"`
			Servidor   string `json:"servidor"`
			PaisCodigo string `json:"pais_codigo"`
			Pais       string `json:"pais"`
			Cidade     string `json:"cidade"`
		}{slot.Nome, slot.IPSaida, slot.Servidor, codigo, pais, cidade})
	})

	// Dispara a mesma rotação completa do atalho "r" do dashboard (troca o
	// servidor de todos os gateways de todos os pools de uma vez),
	// assíncrona: responde antes da rotação terminar, já que ela pode
	// levar bem mais que um request HTTP costuma esperar.
	mux.HandleFunc("/rotate", c.exigeAdmin(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		if c.estaRotacionando() {
			w.WriteHeader(http.StatusConflict)
			return
		}
		go c.rotacionaTodos(ctx)
		w.WriteHeader(http.StatusAccepted)
	}))

	c.registraRotasPools(mux, ctx)
	c.registraRotasDeTokens(mux, ctx)
	c.registraRotasDeUsuarios(mux, ctx)
	c.registraRotaDoDashboard(mux, ctx)
	c.registraRotaDeInterfaces(mux, ctx)
	registraPaginaDeAdmin(mux)
	registraDocs(mux)
	return mux
}
