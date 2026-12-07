package main

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

// balanceadorDeTeste imita a API do balanceador (8081) e anota o que recebe.
type balanceadorDeTeste struct {
	mu         sync.Mutex
	corpoPut   string
	tokenVisto string
	segredo    string
}

func novoBalanceadorDeTeste(t *testing.T) (*httptest.Server, *balanceadorDeTeste) {
	t.Helper()
	b := &balanceadorDeTeste{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b.mu.Lock()
		defer b.mu.Unlock()
		b.segredo = r.Header.Get("X-Internal-Token")
		b.tokenVisto = r.URL.Query().Get("token")
		switch {
		case r.Method == http.MethodPut:
			corpo, _ := io.ReadAll(r.Body)
			b.corpoPut = string(corpo)
			w.WriteHeader(http.StatusNoContent)
		case r.URL.Path == "/conexoes":
			w.Write([]byte(`[{"quando":"2026-12-07T10:00:00Z","pool":"a1b2c3d4","origem":"10.0.0.5:51000","destino":"alvo.test:443","gateway":"172.18.0.3:1090","ip_saida":"203.0.113.9"}]`))
		case r.URL.Path == "/throughput":
			w.Write([]byte(`{"upload_bytes":5,"download_bytes":7}`))
		}
	}))
	t.Cleanup(srv.Close)
	return srv, b
}

// A publicação do pool leva o IP de saída de cada gateway ativo, pro
// balanceador gravá-lo na conexão no momento em que ela acontece.
func TestPublicaPoolEnviaIPsDeSaida(t *testing.T) {
	srv, bal := novoBalanceadorDeTeste(t)
	c := &Controlador{cfg: Config{BalancerAddr: srv.URL, InternalToken: "seg"}}
	pool := &PoolOperador{Slots: []*Slot{
		{Nome: "cyclops-gw-1", Papel: papelAtivo, IP: "172.18.0.3", IPSaida: "203.0.113.9"},
		{Nome: "cyclops-gw-2", Papel: papelAtivo, IP: "172.18.0.4", IPSaida: "198.51.100.7"},
		{Nome: "cyclops-gw-3", Papel: "reserva", IP: "172.18.0.5", IPSaida: "192.0.2.1"},
	}}

	if err := c.publicaPool("tok-ana", pool); err != nil {
		t.Fatal(err)
	}

	var enviado struct {
		Enderecos []string          `json:"enderecos"`
		IPsSaida  map[string]string `json:"ips_saida"`
	}
	if err := json.Unmarshal([]byte(bal.corpoPut), &enviado); err != nil {
		t.Fatalf("corpo do PUT inválido: %v: %s", err, bal.corpoPut)
	}
	if len(enviado.Enderecos) != 2 {
		t.Fatalf("só os ativos deveriam ir: %v", enviado.Enderecos)
	}
	if enviado.IPsSaida["172.18.0.3:1090"] != "203.0.113.9" || enviado.IPsSaida["172.18.0.4:1090"] != "198.51.100.7" {
		t.Fatalf("ips_saida errado: %v", enviado.IPsSaida)
	}
	if _, achou := enviado.IPsSaida["172.18.0.5:1090"]; achou {
		t.Fatalf("a reserva não deveria ir: %v", enviado.IPsSaida)
	}
}

func novoControladorComPool(t *testing.T, balancer string) *httptest.Server {
	t.Helper()
	arquivo := filepath.Join(t.TempDir(), "tokens.json")
	if err := os.WriteFile(arquivo, []byte(`{"tok-ana": "ana", "tok-sem-pool": "outro"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	c := &Controlador{
		cfg:    Config{AdminToken: "adm", BalancerAddr: balancer, InternalToken: "seg", SparePerPool: 2, SocksPort: "1080"},
		tokens: AbreTokens(arquivo),
		pools:  map[string]*PoolOperador{"tok-ana": {Operador: "ana"}},
	}
	srv := httptest.NewServer(c.novoMux(context.Background()))
	t.Cleanup(srv.Close)
	return srv
}

func lerComoOperador(t *testing.T, url, bearer string) (int, string) {
	t.Helper()
	req, _ := http.NewRequest(http.MethodGet, url, nil)
	if bearer != "" {
		req.Header.Set("Authorization", "Bearer "+bearer)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, string(b)
}

// O operador vê as conexões do próprio pool, com o IP de saída, e nada que
// identifique outros pools, o gateway interno ou o token.
func TestPoolsMeConexoes(t *testing.T) {
	bal, visto := novoBalanceadorDeTeste(t)
	srv := novoControladorComPool(t, bal.URL)

	status, corpo := lerComoOperador(t, srv.URL+"/pools/me/conexoes", "tok-ana")
	if status != http.StatusOK {
		t.Fatalf("esperava 200, veio %d: %s", status, corpo)
	}
	if visto.tokenVisto != "tok-ana" || visto.segredo != "seg" {
		t.Fatalf("o balanceador deveria receber o token do operador e o segredo interno: token=%q segredo=%q", visto.tokenVisto, visto.segredo)
	}
	var lista []map[string]any
	if err := json.Unmarshal([]byte(corpo), &lista); err != nil || len(lista) != 1 {
		t.Fatalf("resposta inesperada: %v %s", err, corpo)
	}
	if lista[0]["ip_saida"] != "203.0.113.9" || lista[0]["destino"] != "alvo.test:443" || lista[0]["origem"] != "10.0.0.5:51000" {
		t.Fatalf("campos errados: %v", lista[0])
	}
	for _, proibido := range []string{"gateway", "pool"} {
		if _, achou := lista[0][proibido]; achou {
			t.Errorf("o operador não deveria ver o campo %q: %s", proibido, corpo)
		}
	}
	if strings.Contains(corpo, "tok-ana") || strings.Contains(corpo, "172.18.0.3") {
		t.Fatalf("a resposta vazou token ou endereço interno: %s", corpo)
	}
}

func TestPoolsMeThroughput(t *testing.T) {
	bal, visto := novoBalanceadorDeTeste(t)
	srv := novoControladorComPool(t, bal.URL)

	status, corpo := lerComoOperador(t, srv.URL+"/pools/me/throughput", "tok-ana")
	if status != http.StatusOK {
		t.Fatalf("esperava 200, veio %d: %s", status, corpo)
	}
	if visto.tokenVisto != "tok-ana" {
		t.Fatalf("o balanceador deveria receber o token do operador, recebeu %q", visto.tokenVisto)
	}
	if !strings.Contains(corpo, `"upload_bytes":5`) || !strings.Contains(corpo, `"download_bytes":7`) {
		t.Fatalf("totais errados: %s", corpo)
	}
}

func TestRotasDoOperadorExigemTokenDeOperadorEPool(t *testing.T) {
	bal, _ := novoBalanceadorDeTeste(t)
	srv := novoControladorComPool(t, bal.URL)

	for _, rota := range []string{"/pools/me/conexoes", "/pools/me/throughput"} {
		for _, bearer := range []string{"", "errado", "adm"} { // o admin não é operador
			if got, _ := lerComoOperador(t, srv.URL+rota, bearer); got != http.StatusUnauthorized {
				t.Errorf("GET %s com bearer %q: esperava 401, veio %d", rota, bearer, got)
			}
		}
		// token válido, mas sem pool criado
		if got, _ := lerComoOperador(t, srv.URL+rota, "tok-sem-pool"); got != http.StatusNotFound {
			t.Errorf("GET %s sem pool: esperava 404, veio %d", rota, got)
		}
	}
}
