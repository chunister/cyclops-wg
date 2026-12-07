package main

import (
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"
)

func novoServidorDeTeste(t *testing.T) (*httptest.Server, *GerenciadorPools) {
	t.Helper()
	return novoServidorComSegredo(t, "")
}

func novoServidorComSegredo(t *testing.T, segredo string) (*httptest.Server, *GerenciadorPools) {
	t.Helper()
	historico := NovoHistorico(5)
	metricas := NovoMetricas()
	g := NovoGerenciadorPools()
	srv := httptest.NewServer(novoMux(g, historico, metricas, segredo))
	t.Cleanup(srv.Close)
	return srv, g
}

func pede(t *testing.T, metodo, url, segredo, corpo string) int {
	t.Helper()
	req, err := http.NewRequest(metodo, url, strings.NewReader(corpo))
	if err != nil {
		t.Fatal(err)
	}
	if segredo != "" {
		req.Header.Set("X-Internal-Token", segredo)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	return resp.StatusCode
}

func corpoDe(t *testing.T, resp *http.Response) string {
	t.Helper()
	defer resp.Body.Close()
	b, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// O token é a credencial do operador (usuário SOCKS5 e Bearer da API do
// controlador): GET /status não pode devolvê-lo, nem em texto puro.
func TestStatusNaoVazaToken(t *testing.T) {
	srv, g := novoServidorDeTeste(t)
	const token = "token-secreto-do-operador"
	g.Sincroniza(token, []string{"172.18.0.3:1090"}, nil)

	resp, err := http.Get(srv.URL + "/status")
	if err != nil {
		t.Fatal(err)
	}
	corpo := corpoDe(t, resp)

	if strings.Contains(corpo, token) {
		t.Fatalf("GET /status vazou o token: %s", corpo)
	}
	if !strings.Contains(corpo, "172.18.0.3:1090") {
		t.Fatalf("GET /status deveria listar o gateway, veio: %s", corpo)
	}
}

// Dois pools diferentes continuam distinguíveis no /status, mesmo sem o
// token: o campo "pool" é um identificador curto derivado dele.
func TestStatusDistingueOsPoolsSemToken(t *testing.T) {
	srv, g := novoServidorDeTeste(t)
	g.Sincroniza("token-da-ana", []string{"a:1090"}, nil)
	g.Sincroniza("token-do-bruno", []string{"b:1090"}, nil)

	resp, err := http.Get(srv.URL + "/status")
	if err != nil {
		t.Fatal(err)
	}
	corpo := corpoDe(t, resp)

	if idDoPool("token-da-ana") == idDoPool("token-do-bruno") {
		t.Fatal("tokens diferentes geraram o mesmo identificador de pool")
	}
	if !strings.Contains(corpo, idDoPool("token-da-ana")) || !strings.Contains(corpo, idDoPool("token-do-bruno")) {
		t.Fatalf("GET /status deveria trazer o id de cada pool, veio: %s", corpo)
	}
}

func TestIdDoPoolNaoRevelaOToken(t *testing.T) {
	const token = "0f59e4d3443720e7bd6d8bb39d91c44b834fbdd70d9ade6f"
	id := idDoPool(token)
	if len(id) != 8 {
		t.Fatalf("id esperado com 8 caracteres, veio %q", id)
	}
	if strings.Contains(token, id) {
		t.Fatalf("o id %q é um pedaço do próprio token", id)
	}
}

// Com INTERNAL_TOKEN definido, toda rota da API do balanceador (leitura e
// escrita) exige o cabeçalho X-Internal-Token: só o controlador o conhece.
func TestAPIExigeSegredoInterno(t *testing.T) {
	const segredo = "segredo-interno-de-teste"
	srv, _ := novoServidorComSegredo(t, segredo)
	corpo := `{"enderecos":["a:1090"],"porta":""}`

	for _, rota := range []string{"/status", "/conexoes", "/throughput", "/next?token=x"} {
		if c := pede(t, http.MethodGet, srv.URL+rota, "", ""); c != http.StatusUnauthorized {
			t.Errorf("GET %s sem segredo: esperava 401, veio %d", rota, c)
		}
		if c := pede(t, http.MethodGet, srv.URL+rota, "errado", ""); c != http.StatusUnauthorized {
			t.Errorf("GET %s com segredo errado: esperava 401, veio %d", rota, c)
		}
	}
	if c := pede(t, http.MethodPut, srv.URL+"/pools/tok", "", corpo); c != http.StatusUnauthorized {
		t.Errorf("PUT /pools sem segredo: esperava 401, veio %d", c)
	}
	if c := pede(t, http.MethodDelete, srv.URL+"/pools/tok", "", ""); c != http.StatusUnauthorized {
		t.Errorf("DELETE /pools sem segredo: esperava 401, veio %d", c)
	}

	if c := pede(t, http.MethodGet, srv.URL+"/status", segredo, ""); c != http.StatusOK {
		t.Errorf("GET /status com segredo: esperava 200, veio %d", c)
	}
	if c := pede(t, http.MethodPut, srv.URL+"/pools/tok", segredo, corpo); c != http.StatusNoContent {
		t.Errorf("PUT /pools com segredo: esperava 204, veio %d", c)
	}
	if c := pede(t, http.MethodDelete, srv.URL+"/pools/tok", segredo, ""); c != http.StatusNoContent {
		t.Errorf("DELETE /pools com segredo: esperava 204, veio %d", c)
	}
}

// Sem INTERNAL_TOKEN (teste rápido do docker-compose, sem controlador),
// a leitura continua aberta mas a escrita é recusada: ninguém pode
// cadastrar um pool com um token inventado.
func TestSemSegredoRecusaEscritaMasPermiteLeitura(t *testing.T) {
	srv, g := novoServidorDeTeste(t)
	corpo := `{"enderecos":["a:1090"],"porta":""}`

	if c := pede(t, http.MethodGet, srv.URL+"/status", "", ""); c != http.StatusOK {
		t.Errorf("GET /status sem segredo configurado: esperava 200, veio %d", c)
	}
	if c := pede(t, http.MethodPut, srv.URL+"/pools/invasor", "", corpo); c != http.StatusForbidden {
		t.Errorf("PUT /pools sem segredo configurado: esperava 403, veio %d", c)
	}
	if c := pede(t, http.MethodDelete, srv.URL+"/pools/invasor", "", ""); c != http.StatusForbidden {
		t.Errorf("DELETE /pools sem segredo configurado: esperava 403, veio %d", c)
	}
	if g.Pool("invasor") != nil {
		t.Fatal("o PUT recusado não deveria ter criado o pool")
	}
}

// A porta dedicada foi removida: um PUT que ainda mande "porta" (de um
// controlador antigo, por exemplo) é aceito, mas não pode abrir listener
// nenhum. Todo acesso passa pela porta compartilhada, com token.
func TestPutIgnoraPortaEnaoAbreListener(t *testing.T) {
	// escolhe uma porta livre e a devolve ao sistema
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	porta := strconv.Itoa(ln.Addr().(*net.TCPAddr).Port)
	ln.Close()

	srv, _ := novoServidorComSegredo(t, "segredo")
	corpo := `{"enderecos":["a:1090"],"porta":"` + porta + `"}`
	if c := pede(t, http.MethodPut, srv.URL+"/pools/tok", "segredo", corpo); c != http.StatusNoContent {
		t.Fatalf("PUT esperava 204, veio %d", c)
	}

	if conn, err := net.DialTimeout("tcp", "127.0.0.1:"+porta, 500*time.Millisecond); err == nil {
		conn.Close()
		t.Fatalf("a porta %s está escutando: a porta dedicada deveria ter sido removida", porta)
	}
}

// GET /conexoes?token= devolve só as conexões do pool daquele token (o
// controlador usa isso pra cada operador ver só as dele); sem token, tudo.
func TestConexoesFiltraPorToken(t *testing.T) {
	historico := NovoHistorico(5)
	g := NovoGerenciadorPools()
	srv := httptest.NewServer(novoMux(g, historico, NovoMetricas(), "segredo"))
	defer srv.Close()
	historico.Registra(idDoPool("tok-ana"), "o1", "d-da-ana", "g", "1.1.1.1")
	historico.Registra(idDoPool("tok-bruno"), "o2", "d-do-bruno", "g", "2.2.2.2")

	ler := func(url string) string {
		req, _ := http.NewRequest(http.MethodGet, url, nil)
		req.Header.Set("X-Internal-Token", "segredo")
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		return corpoDe(t, resp)
	}

	ana := ler(srv.URL + "/conexoes?token=tok-ana")
	if !strings.Contains(ana, "d-da-ana") || strings.Contains(ana, "d-do-bruno") {
		t.Fatalf("o filtro por token falhou: %s", ana)
	}
	if strings.Contains(ana, "tok-ana") {
		t.Fatalf("a resposta não pode conter o token: %s", ana)
	}
	if !strings.Contains(ana, `"ip_saida":"1.1.1.1"`) {
		t.Fatalf("faltou o ip_saida: %s", ana)
	}
	todas := ler(srv.URL + "/conexoes")
	if !strings.Contains(todas, "d-da-ana") || !strings.Contains(todas, "d-do-bruno") {
		t.Fatalf("sem token deveria listar todas: %s", todas)
	}
}

func TestThroughputPorToken(t *testing.T) {
	g := NovoGerenciadorPools()
	srv := httptest.NewServer(novoMux(g, NovoHistorico(5), NovoMetricas(), "segredo"))
	defer srv.Close()
	g.Sincroniza("tok-ana", []string{"a:1090"}, nil)
	g.Pool("tok-ana").bytesUpload.Add(111)
	g.Pool("tok-ana").bytesDownload.Add(222)

	pega := func(url string) (int, string) {
		req, _ := http.NewRequest(http.MethodGet, url, nil)
		req.Header.Set("X-Internal-Token", "segredo")
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		return resp.StatusCode, corpoDe(t, resp)
	}

	if c, corpo := pega(srv.URL + "/throughput?token=tok-ana"); c != http.StatusOK ||
		!strings.Contains(corpo, `"upload_bytes":111`) || !strings.Contains(corpo, `"download_bytes":222`) {
		t.Fatalf("totais do pool errados: %d %s", c, corpo)
	}
	if c, _ := pega(srv.URL + "/throughput?token=desconhecido"); c != http.StatusNotFound {
		t.Fatalf("token sem pool deveria dar 404, veio %d", c)
	}
}

// O controlador manda, junto com os endereços, o IP de saída de cada
// gateway: o balanceador o grava na conexão no momento em que ela acontece.
func TestPutGuardaIPsDeSaida(t *testing.T) {
	srv, g := novoServidorComSegredo(t, "segredo")
	corpo := `{"enderecos":["a:1090","b:1090"],"ips_saida":{"a:1090":"203.0.113.9","b:1090":"198.51.100.7"}}`
	if c := pede(t, http.MethodPut, srv.URL+"/pools/tok", "segredo", corpo); c != http.StatusNoContent {
		t.Fatalf("PUT esperava 204, veio %d", c)
	}

	p := g.Pool("tok")
	if got := p.IPSaidaDe("a:1090"); got != "203.0.113.9" {
		t.Fatalf("IP de saída de a:1090 = %q", got)
	}
	if got := p.IPSaidaDe("b:1090"); got != "198.51.100.7" {
		t.Fatalf("IP de saída de b:1090 = %q", got)
	}
	if got := p.IPSaidaDe("desconhecido:1090"); got != "" {
		t.Fatalf("gateway desconhecido deveria vir vazio, veio %q", got)
	}
}

// Liberar o pool (DELETE) também apaga o histórico de conexões dele.
func TestDeleteEsqueceOHistoricoDoPool(t *testing.T) {
	historico := NovoHistorico(5)
	g := NovoGerenciadorPools()
	srv := httptest.NewServer(novoMux(g, historico, NovoMetricas(), "segredo"))
	defer srv.Close()
	g.Sincroniza("tok-ana", []string{"a:1090"}, nil)
	historico.Registra(idDoPool("tok-ana"), "o", "d", "g", "")

	req, _ := http.NewRequest(http.MethodDelete, srv.URL+"/pools/tok-ana", nil)
	req.Header.Set("X-Internal-Token", "segredo")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()

	if got := historico.RecentesDoPool(idDoPool("tok-ana")); len(got) != 0 {
		t.Fatalf("o histórico do pool liberado deveria sumir: %+v", got)
	}
}
