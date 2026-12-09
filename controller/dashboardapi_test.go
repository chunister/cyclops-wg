package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

type gatewayJSON struct {
	Nome       string   `json:"nome"`
	Operador   string   `json:"operador"`
	Papel      string   `json:"papel"`
	Servidor   string   `json:"servidor"`
	PaisCodigo string   `json:"pais_codigo"`
	Pais       string   `json:"pais"`
	Cidade     string   `json:"cidade"`
	Lat        *float64 `json:"lat"`
	Lon        *float64 `json:"lon"`
	IP         string   `json:"ip"`
	IPSaida    string   `json:"ip_saida"`
	PingMs     int64    `json:"ping_ms"`
	PingFaixa  string   `json:"ping_faixa"`
	Falhas     int      `json:"falhas"`
	TrocaHaS   int64    `json:"troca_ha_s"`
	Estado     string   `json:"estado"`
}

type retratoJSON struct {
	UptimeS int64 `json:"uptime_s"`
	Resumo  struct {
		AtivosOk   int `json:"ativos_ok"`
		Ativos     int `json:"ativos"`
		ReservasOk int `json:"reservas_ok"`
		Reservas   int `json:"reservas"`
	} `json:"resumo"`
	Recursos struct {
		CPUPct  float64 `json:"cpu_pct"`
		UpBps   float64 `json:"up_bps"`
		DownBps float64 `json:"down_bps"`
	} `json:"recursos"`
	Gateways []gatewayJSON `json:"gateways"`
	Conexoes []struct {
		Quando   string `json:"quando"`
		Origem   string `json:"origem"`
		Destino  string `json:"destino"`
		Gateway  string `json:"gateway"`
		IPSaida  string `json:"ip_saida"`
		Operador string `json:"operador"`
	} `json:"conexoes"`
	Eventos []string `json:"eventos"`
}

// servidorDoDashboard sobe o controlador com slots de exemplo e um balanceador
// de mentira que devolve as conexões e os totais de bytes dados.
func servidorDoDashboard(t *testing.T, conexoesJSON string, balancerNoAr bool) (*httptest.Server, *Controlador) {
	t.Helper()
	bal := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/conexoes":
			w.Write([]byte(conexoesJSON))
		case "/throughput":
			w.Write([]byte(`{"upload_bytes":5,"download_bytes":7}`))
		}
	}))
	t.Cleanup(bal.Close)
	endereco := bal.URL
	if !balancerNoAr {
		endereco = "http://127.0.0.1:1"
	}
	arquivo := filepath.Join(t.TempDir(), "tokens.json")
	os.WriteFile(arquivo, []byte(`{"tok-ana": "ana"}`), 0o600)
	agora := time.Now()
	c := &Controlador{
		cfg:     Config{AdminToken: "adm", BalancerAddr: endereco, InternalToken: "seg", SparePerPool: 2, SocksPort: "1080"},
		tokens:  AbreTokens(arquivo),
		eventos: NovoAnelDeLog(10),
		inicio:  agora.Add(-90 * time.Second),
		pools: map[string]*PoolOperador{"tok-ana": {Operador: "ana", Slots: []*Slot{
			{Nome: "gw-10", Papel: papelAtivo, Operador: "ana", Servidor: "usa-new-york", IP: "172.18.0.3", IPSaida: "203.0.113.9", PingMs: 40, UltimaTroca: agora.Add(-120 * time.Second)},
			{Nome: "gw-2", Papel: papelAtivo, Operador: "ana", Servidor: "deu-berlin", IP: "172.18.0.4", IPSaida: "198.51.100.7", PingMs: 400},
			{Nome: "gw-3", Papel: papelAtivo, Operador: "ana", Servidor: "bra-sao-paulo", IP: "172.18.0.5", Falhas: 3},
			{Nome: "gw-4", Papel: "reserva", Operador: "ana", Servidor: "alb-tirana", IP: "172.18.0.6", PingMs: 200, EmReparo: true},
			{Nome: "gw-5", Papel: "reserva", Operador: "ana", Servidor: "sosinho", IP: "172.18.0.7", PingMs: 90},
		}}},
	}
	srv := httptest.NewServer(c.novoMux(context.Background()))
	t.Cleanup(srv.Close)
	return srv, c
}

func leRetrato(t *testing.T, srv *httptest.Server) (retratoJSON, string) {
	t.Helper()
	status, corpo := requisita(t, http.MethodGet, srv.URL+"/admin/dashboard", "adm", "")
	if status != http.StatusOK {
		t.Fatalf("esperava 200, veio %d: %s", status, corpo)
	}
	var r retratoJSON
	if err := json.Unmarshal([]byte(corpo), &r); err != nil {
		t.Fatalf("JSON inválido: %v: %s", err, corpo)
	}
	return r, corpo
}

func TestDashboardExigeAdmin(t *testing.T) {
	srv, _ := servidorDoDashboard(t, `[]`, true)
	semAdmin, _, _ := novoServidorDeTokens(t, "")
	for _, bearer := range []string{"", "errado", "tok-ana"} {
		if got, _ := requisita(t, http.MethodGet, srv.URL+"/admin/dashboard", bearer, ""); got != http.StatusUnauthorized {
			t.Errorf("bearer %q: esperava 401, veio %d", bearer, got)
		}
	}
	if got, _ := requisita(t, http.MethodGet, semAdmin.URL+"/admin/dashboard", "qualquer", ""); got != http.StatusForbidden {
		t.Errorf("sem ADMIN_TOKEN: esperava 403, veio %d", got)
	}
	if got, _ := requisita(t, http.MethodPost, srv.URL+"/admin/dashboard", "adm", ""); got != http.StatusMethodNotAllowed {
		t.Errorf("POST: esperava 405, veio %d", got)
	}
}

func TestDashboardResumoUptimeEGatewaysOrdenados(t *testing.T) {
	srv, _ := servidorDoDashboard(t, `[]`, true)
	r, _ := leRetrato(t, srv)
	if r.UptimeS < 90 || r.UptimeS > 100 {
		t.Errorf("uptime_s = %d, esperava cerca de 90", r.UptimeS)
	}
	// Mesma conta do terminal: ativo "ok" é o sem falhas (mesmo lento); reserva
	// "ok" é a sem falhas e que não está em reparo.
	if r.Resumo.Ativos != 3 || r.Resumo.AtivosOk != 2 || r.Resumo.Reservas != 2 || r.Resumo.ReservasOk != 1 {
		t.Errorf("resumo: %+v", r.Resumo)
	}
	// Ordem pelo número do gateway (gw-2 antes de gw-10), ativos antes das reservas.
	var nomes []string
	for _, g := range r.Gateways {
		nomes = append(nomes, g.Nome)
	}
	if strings.Join(nomes, ",") != "gw-2,gw-3,gw-10,gw-4,gw-5" {
		t.Errorf("ordem dos gateways: %v", nomes)
	}
}

func TestDashboardEstadoPingELocalDeCadaGateway(t *testing.T) {
	srv, _ := servidorDoDashboard(t, `[]`, true)
	r, _ := leRetrato(t, srv)
	por := map[string]gatewayJSON{}
	for _, g := range r.Gateways {
		por[g.Nome] = g
	}
	casos := []struct {
		nome, estado, faixa string
	}{
		{"gw-10", "saudavel", "ok"},        // 40 ms
		{"gw-2", "degradado", "ruim"},      // 400 ms >= 350
		{"gw-3", "falhando", "sem_medida"}, // falhas, sem ping
		{"gw-4", "reparando", "atencao"},   // em reparo vence; 200 ms
		{"gw-5", "saudavel", "ok"},         // 90 ms
	}
	for _, c := range casos {
		g := por[c.nome]
		if g.Estado != c.estado || g.PingFaixa != c.faixa {
			t.Errorf("%s: estado=%q faixa=%q; esperava %q %q", c.nome, g.Estado, g.PingFaixa, c.estado, c.faixa)
		}
	}
	if g := por["gw-10"]; g.PaisCodigo != "USA" || g.Pais != "United States" || g.Cidade != "New York" || g.IPSaida != "203.0.113.9" || g.Operador != "ana" || g.Papel != papelAtivo {
		t.Errorf("gw-10: %+v", g)
	}
	// Posição aproximada do país, pra o mapa; sem país conhecido, sem posição.
	if g := por["gw-10"]; g.Lat == nil || g.Lon == nil || *g.Lat < 24 || *g.Lat > 50 || *g.Lon > -66 || *g.Lon < -125 {
		t.Errorf("gw-10 deveria ter posição dentro dos EUA: %+v", g)
	}
	if g := por["gw-5"]; g.Lat != nil || g.Lon != nil {
		t.Errorf("gw-5 (nome fora do padrão) não deve ter posição: %+v", g)
	}
	if g := por["gw-10"]; g.TrocaHaS < 119 || g.TrocaHaS > 130 {
		t.Errorf("troca_ha_s = %d, esperava cerca de 120", g.TrocaHaS)
	}
	if g := por["gw-2"]; g.TrocaHaS != -1 {
		t.Errorf("nunca trocado deveria ser -1, veio %d", g.TrocaHaS)
	}
	if g := por["gw-5"]; g.Pais != "" || g.Cidade != "" {
		t.Errorf("nome fora do padrão não deve inventar local: %+v", g)
	}
}

func TestDashboardConexoesComOperadorEIPDeSaida(t *testing.T) {
	conexoes := `[
	 {"quando":"2026-12-07T10:00:00Z","pool":"a1b2c3d4","origem":"172.18.0.1:5000","destino":"alvo.test:443","gateway":"172.18.0.3:1090","ip_saida":"203.0.113.9"},
	 {"quando":"2026-12-07T10:00:01Z","pool":"a1b2c3d4","origem":"172.18.0.1:5001","destino":"outro.test:80","gateway":"172.18.0.4:1090","ip_saida":""},
	 {"quando":"2026-12-07T10:00:02Z","pool":"a1b2c3d4","origem":"172.18.0.1:5002","destino":"x.test:80","gateway":"sem-porta","ip_saida":""}]`
	srv, _ := servidorDoDashboard(t, conexoes, true)
	r, _ := leRetrato(t, srv)
	if len(r.Conexoes) != 3 {
		t.Fatalf("conexões: %+v", r.Conexoes)
	}
	if c := r.Conexoes[0]; c.Operador != "ana" || c.IPSaida != "203.0.113.9" || c.Destino != "alvo.test:443" {
		t.Errorf("conexão 0: %+v", c)
	}
	// Sem IP gravado na conexão, cai no IP de saída atual do gateway.
	if c := r.Conexoes[1]; c.IPSaida != "198.51.100.7" || c.Operador != "ana" {
		t.Errorf("conexão 1 (fallback pro slot): %+v", c)
	}
	if c := r.Conexoes[2]; c.Operador != "" || c.IPSaida != "" {
		t.Errorf("gateway que não é host:porta não pode inventar nada: %+v", c)
	}
}

func TestDashboardEventosDoLog(t *testing.T) {
	srv, c := servidorDoDashboard(t, `[]`, true)
	c.eventos.Write([]byte("primeiro\nsegundo\n"))
	r, _ := leRetrato(t, srv)
	if len(r.Eventos) != 2 || r.Eventos[0] != "primeiro" || r.Eventos[1] != "segundo" {
		t.Errorf("eventos: %v", r.Eventos)
	}
	// Sem anel (nil), a lista vem vazia e nunca null, pra o JS poder iterar.
	c.eventos = nil
	_, corpo := leRetrato(t, srv)
	if !strings.Contains(corpo, `"eventos":[]`) {
		t.Errorf("eventos deveria ser [] sem anel: %s", corpo)
	}
}

// Balanceador fora do ar não derruba o dashboard: mostra o que tem.
func TestDashboardContinuaSemBalanceador(t *testing.T) {
	srv, _ := servidorDoDashboard(t, `[]`, false)
	r, corpo := leRetrato(t, srv)
	if len(r.Gateways) != 5 {
		t.Errorf("os gateways vêm do controlador, não do balanceador: %d", len(r.Gateways))
	}
	if !strings.Contains(corpo, `"conexoes":[]`) {
		t.Errorf("conexoes deveria ser []: %s", corpo)
	}
	if r.Recursos.UpBps != 0 || r.Recursos.DownBps != 0 {
		t.Errorf("sem balanceador, taxa de rede é 0: %+v", r.Recursos)
	}
}

func TestDashboardNaoVazaTokenNemCacheavel(t *testing.T) {
	srv, _ := servidorDoDashboard(t, `[]`, true)
	req, _ := http.NewRequest(http.MethodGet, srv.URL+"/admin/dashboard", nil)
	req.Header.Set("Authorization", "Bearer adm")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.Header.Get("Cache-Control") != "no-store" {
		t.Errorf("Cache-Control = %q", resp.Header.Get("Cache-Control"))
	}
	_, corpo := leRetrato(t, srv)
	if strings.Contains(corpo, "tok-ana") || strings.Contains(corpo, "seg") && strings.Contains(corpo, "InternalToken") {
		t.Errorf("o retrato vazou segredo: %s", corpo)
	}
}

func TestEstadoDoSlot(t *testing.T) {
	casos := []struct {
		s    Slot
		quer string
	}{
		{Slot{PingMs: 10}, "saudavel"},
		{Slot{PingMs: 0}, "saudavel"},
		{Slot{PingMs: limiarPingRuimMs - 1}, "saudavel"},
		{Slot{PingMs: limiarPingRuimMs}, "degradado"},
		{Slot{Falhas: 1, PingMs: 999}, "falhando"},
		{Slot{EmReparo: true, Falhas: 2}, "reparando"},
	}
	for _, c := range casos {
		if got := estadoDoSlot(&c.s); got != c.quer {
			t.Errorf("%+v: estado %q, esperava %q", c.s, got, c.quer)
		}
	}
	for ms, quer := range map[int64]string{0: "sem_medida", 1: "ok", limiarPingBomMs - 1: "ok", limiarPingBomMs: "atencao", limiarPingRuimMs - 1: "atencao", limiarPingRuimMs: "ruim"} {
		if got := faixaDePing(ms); got != quer {
			t.Errorf("ping %d: faixa %q, esperava %q", ms, got, quer)
		}
	}
}

// Todo país do catálogo precisa de posição no mapa, senão o gateway some dele.
func TestTodoPaisDoCatalogoTemPosicao(t *testing.T) {
	for cod := range nomesDePaises {
		pos, ok := posicaoDoPais(cod)
		if !ok {
			t.Errorf("país %q sem posição", cod)
			continue
		}
		if pos[0] < -90 || pos[0] > 90 || pos[1] < -180 || pos[1] > 180 {
			t.Errorf("país %q com posição fora do mundo: %v", cod, pos)
		}
	}
	if _, ok := posicaoDoPais("xxx"); ok {
		t.Error("país desconhecido não deveria ter posição")
	}
}
