package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/docker/go-connections/nat"
)

func novoControladorDeTeste(t *testing.T, tokens string) *httptest.Server {
	t.Helper()
	arquivo := filepath.Join(t.TempDir(), "tokens.json")
	if err := os.WriteFile(arquivo, []byte(tokens), 0o600); err != nil {
		t.Fatal(err)
	}
	c := &Controlador{
		cfg:    Config{SparePerPool: 2, SocksPort: "1080"},
		tokens: AbreTokens(arquivo),
		pools:  map[string]*PoolOperador{},
	}
	mux := http.NewServeMux()
	c.registraRotasPools(mux, context.Background())
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv
}

func postPools(t *testing.T, srv *httptest.Server, token, corpo string) (int, string) {
	t.Helper()
	req, err := http.NewRequest(http.MethodPost, srv.URL+"/pools", strings.NewReader(corpo))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer "+token)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("pedido falhou: %v", err)
	}
	defer resp.Body.Close()
	var sb strings.Builder
	buf := make([]byte, 512)
	for {
		n, err := resp.Body.Read(buf)
		sb.Write(buf[:n])
		if err != nil {
			break
		}
	}
	return resp.StatusCode, sb.String()
}

// A porta dedicada foi removida: quem ainda pedir porta_dedicada recebe um
// erro claro em vez de um pool sem a porta que esperava.
func TestPostPoolsRecusaPortaDedicada(t *testing.T) {
	srv := novoControladorDeTeste(t, `{"tok-ana": "ana"}`)

	status, corpo := postPools(t, srv, "tok-ana", `{"tamanho": 2, "porta_dedicada": true}`)
	if status != http.StatusBadRequest {
		t.Fatalf("esperava 400, veio %d: %s", status, corpo)
	}
	if !strings.Contains(corpo, "porta_dedicada") || !strings.Contains(corpo, "token") {
		t.Fatalf("a mensagem deveria explicar a remoção e apontar o token: %q", corpo)
	}
}

// O balanceador publica só a porta compartilhada e a da API, não mais um
// range de 50 portas sem autenticação.
func TestBalanceadorPublicaSoAsDuasPortas(t *testing.T) {
	exposed, bindings := portasDoBalanceador(Config{SocksPort: "1080", ApiPort: "8081", SocksBindIP: "0.0.0.0"})

	if len(exposed) != 2 || len(bindings) != 2 {
		t.Fatalf("esperava 2 portas publicadas, vieram expostas=%d bindings=%d", len(exposed), len(bindings))
	}
	for _, chave := range []nat.Port{"1080/tcp", "8081/tcp"} {
		if _, ok := bindings[chave]; !ok {
			t.Errorf("faltou publicar %s", chave)
		}
	}
}

// A API do balanceador (8081) é só do controlador: nunca é publicada além
// do loopback, mesmo com o proxy aberto pra rede (SOCKS_BIND_IP=0.0.0.0).
func TestAPIDoBalanceadorSoEmLoopback(t *testing.T) {
	_, bindings := portasDoBalanceador(Config{SocksPort: "1080", ApiPort: "8081", SocksBindIP: "0.0.0.0"})

	api := bindings["8081/tcp"]
	if len(api) != 1 || api[0].HostIP != "127.0.0.1" {
		t.Fatalf("a 8081 deveria ser publicada só em 127.0.0.1, veio %+v", api)
	}
	socks := bindings["1080/tcp"]
	if len(socks) != 1 || socks[0].HostIP != "0.0.0.0" {
		t.Fatalf("a 1080 deveria seguir SOCKS_BIND_IP=0.0.0.0, veio %+v", socks)
	}
}
