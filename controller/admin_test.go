package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

func novoServidorComAdmin(t *testing.T, adminToken string) (*httptest.Server, *Controlador) {
	t.Helper()
	arquivo := filepath.Join(t.TempDir(), "tokens.json")
	if err := os.WriteFile(arquivo, []byte(`{"tok-ana": "ana"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	c := &Controlador{
		// BalancerAddr aponta pra uma porta fechada: /next não deve alcançá-la
		// com credencial errada, e com a certa só chega a dar 503.
		cfg:    Config{AdminToken: adminToken, BalancerAddr: "http://127.0.0.1:1", SparePerPool: 2, SocksPort: "1080"},
		tokens: AbreTokens(arquivo),
		pools:  map[string]*PoolOperador{},
	}
	srv := httptest.NewServer(c.novoMux(context.Background()))
	t.Cleanup(srv.Close)
	return srv, c
}

func chama(t *testing.T, metodo, url, bearer string) int {
	t.Helper()
	req, err := http.NewRequest(metodo, url, nil)
	if err != nil {
		t.Fatal(err)
	}
	if bearer != "" {
		req.Header.Set("Authorization", "Bearer "+bearer)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	return resp.StatusCode
}

// Os endpoints que enxergam ou mexem em TODOS os pools são do admin. O
// token de um operador não vale neles: senão um operador veria o servidor e
// o IP de saída dos outros, ou rotacionaria o pool alheio.
func TestEndpointsGlobaisExigemAdmin(t *testing.T) {
	srv, c := novoServidorComAdmin(t, "token-do-admin")
	// Rotação "em andamento": o /rotate autorizado responde 409 sem disparar
	// nenhuma rotação de verdade (não há Docker neste teste).
	c.rotacionando = true

	rotas := []struct{ metodo, caminho string }{
		{http.MethodGet, "/status"},
		{http.MethodGet, "/status/ips"},
		{http.MethodPost, "/rotate"},
	}
	for _, r := range rotas {
		url := srv.URL + r.caminho
		if got := chama(t, r.metodo, url, ""); got != http.StatusUnauthorized {
			t.Errorf("%s %s sem token: esperava 401, veio %d", r.metodo, r.caminho, got)
		}
		if got := chama(t, r.metodo, url, "errado"); got != http.StatusUnauthorized {
			t.Errorf("%s %s com token errado: esperava 401, veio %d", r.metodo, r.caminho, got)
		}
		if got := chama(t, r.metodo, url, "tok-ana"); got != http.StatusUnauthorized {
			t.Errorf("%s %s com token de OPERADOR: esperava 401, veio %d", r.metodo, r.caminho, got)
		}
	}

	if got := chama(t, http.MethodGet, srv.URL+"/status", "token-do-admin"); got != http.StatusOK {
		t.Errorf("GET /status como admin: esperava 200, veio %d", got)
	}
	if got := chama(t, http.MethodGet, srv.URL+"/status/ips", "token-do-admin"); got != http.StatusOK {
		t.Errorf("GET /status/ips como admin: esperava 200, veio %d", got)
	}
	if got := chama(t, http.MethodPost, srv.URL+"/rotate", "token-do-admin"); got != http.StatusConflict {
		t.Errorf("POST /rotate como admin: esperava 409 (já rotacionando), veio %d", got)
	}
}

// Sem ADMIN_TOKEN configurado, os endpoints globais ficam desligados (403)
// em vez de abertos: falha fechada.
func TestEndpointsGlobaisDesligadosSemAdminToken(t *testing.T) {
	srv, _ := novoServidorComAdmin(t, "")

	for _, caminho := range []string{"/status", "/status/ips"} {
		for _, bearer := range []string{"", "qualquer", "tok-ana"} {
			if got := chama(t, http.MethodGet, srv.URL+caminho, bearer); got != http.StatusForbidden {
				t.Errorf("GET %s (bearer %q) sem ADMIN_TOKEN: esperava 403, veio %d", caminho, bearer, got)
			}
		}
	}
	if got := chama(t, http.MethodPost, srv.URL+"/rotate", ""); got != http.StatusForbidden {
		t.Errorf("POST /rotate sem ADMIN_TOKEN: esperava 403, veio %d", got)
	}
}

// O /next é do operador: continua valendo o token dele, e o do admin não
// serve ali (o admin não tem pool).
func TestNextContinuaSendoDoOperador(t *testing.T) {
	srv, _ := novoServidorComAdmin(t, "token-do-admin")

	if got := chama(t, http.MethodGet, srv.URL+"/next", ""); got != http.StatusUnauthorized {
		t.Errorf("GET /next sem token: esperava 401, veio %d", got)
	}
	if got := chama(t, http.MethodGet, srv.URL+"/next", "token-do-admin"); got != http.StatusUnauthorized {
		t.Errorf("GET /next com token de admin: esperava 401, veio %d", got)
	}
	// Com o token do operador a autenticação passa; o balanceador de teste
	// está fora do ar, então a resposta é 503, não 401.
	if got := chama(t, http.MethodGet, srv.URL+"/next", "tok-ana"); got != http.StatusServiceUnavailable {
		t.Errorf("GET /next com token de operador: esperava 503, veio %d", got)
	}
}
