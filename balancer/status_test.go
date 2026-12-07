package main

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func novoServidorDeTeste(t *testing.T) (*httptest.Server, *GerenciadorPools) {
	t.Helper()
	historico := NovoHistorico(5)
	metricas := NovoMetricas()
	g := NovoGerenciadorPools(time.Second, historico, metricas)
	srv := httptest.NewServer(novoMux(g, historico, metricas))
	t.Cleanup(srv.Close)
	return srv, g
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
	if err := g.Sincroniza(token, []string{"172.18.0.3:1090"}, ""); err != nil {
		t.Fatal(err)
	}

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
	g.Sincroniza("token-da-ana", []string{"a:1090"}, "")
	g.Sincroniza("token-do-bruno", []string{"b:1090"}, "")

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
