package main

import (
	"context"
	"encoding/json"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"testing"
)

// novoServidorDeTokens sobe o controlador com um balanceador de mentira que
// anota o que recebe (pra conferir que revogar também derruba o pool).
func novoServidorDeTokens(t *testing.T, adminToken string) (*httptest.Server, *Controlador, *[]string) {
	t.Helper()
	var mu sync.Mutex
	chamadas := &[]string{}
	bal := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		*chamadas = append(*chamadas, r.Method+" "+r.URL.Path)
		mu.Unlock()
		w.WriteHeader(http.StatusNoContent)
	}))
	t.Cleanup(bal.Close)
	arquivo := filepath.Join(t.TempDir(), "tokens.json")
	if err := os.WriteFile(arquivo, []byte(`{"tok-ana": "ana"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	c := &Controlador{
		cfg:    Config{AdminToken: adminToken, BalancerAddr: bal.URL, InternalToken: "seg", SparePerPool: 2, SocksPort: "1080"},
		tokens: AbreTokens(arquivo),
		pools:  map[string]*PoolOperador{},
	}
	srv := httptest.NewServer(c.novoMux(context.Background()))
	t.Cleanup(srv.Close)
	return srv, c, chamadas
}

func requisita(t *testing.T, metodo, url, bearer, corpo string) (int, string) {
	t.Helper()
	req, _ := http.NewRequest(metodo, url, strings.NewReader(corpo))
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

// Gerenciar tokens é do admin: o token de um operador não vale (senão um
// operador emitiria tokens pra si ou revogaria o dos outros), e sem
// ADMIN_TOKEN configurado a rota fica desabilitada.
func TestRotasDeTokensExigemAdmin(t *testing.T) {
	srv, _, _ := novoServidorDeTokens(t, "adm")
	semAdmin, _, _ := novoServidorDeTokens(t, "")
	id := idDoToken("tok-ana")
	rotas := []struct{ metodo, caminho, corpo string }{
		{http.MethodGet, "/admin/tokens", ""},
		{http.MethodPost, "/admin/tokens", `{"operador":"x"}`},
		{http.MethodDelete, "/admin/tokens/" + id, ""},
	}
	for _, r := range rotas {
		for _, bearer := range []string{"", "errado", "tok-ana"} {
			if got, _ := requisita(t, r.metodo, srv.URL+r.caminho, bearer, r.corpo); got != http.StatusUnauthorized {
				t.Errorf("%s %s com bearer %q: esperava 401, veio %d", r.metodo, r.caminho, bearer, got)
			}
		}
		if got, _ := requisita(t, r.metodo, semAdmin.URL+r.caminho, "qualquer", r.corpo); got != http.StatusForbidden {
			t.Errorf("%s %s sem ADMIN_TOKEN: esperava 403, veio %d", r.metodo, r.caminho, got)
		}
	}
}

func TestPostTokenCriaUmTokenQueValeNaHora(t *testing.T) {
	srv, c, _ := novoServidorDeTokens(t, "adm")

	status, corpo := requisita(t, http.MethodPost, srv.URL+"/admin/tokens", "adm", `{"operador":"bruno"}`)
	if status != http.StatusCreated {
		t.Fatalf("esperava 201, veio %d: %s", status, corpo)
	}
	var r struct{ ID, Operador, Token string }
	if err := json.Unmarshal([]byte(strings.ToLower(corpo)), &r); err != nil {
		t.Fatal(err)
	}
	if !regexp.MustCompile(`^[0-9a-f]{48}$`).MatchString(r.Token) || r.Operador != "bruno" || r.ID != idDoToken(r.Token) {
		t.Fatalf("resposta errada: %s", corpo)
	}
	if op, ok := c.tokens.Operador(r.Token); !ok || op != "bruno" {
		t.Fatal("o token criado não vale")
	}
	// Com o token novo o operador autentica na API de pools.
	if got, _ := requisita(t, http.MethodGet, srv.URL+"/pools/me", r.Token, ""); got != http.StatusNotFound {
		t.Fatalf("operador novo deveria autenticar e ainda não ter pool (404), veio %d", got)
	}
}

func TestPostTokenValidaOCorpo(t *testing.T) {
	srv, _, _ := novoServidorDeTokens(t, "adm")
	casos := []struct {
		corpo string
		quer  int
	}{
		{`não é json`, http.StatusBadRequest},
		{`{}`, http.StatusBadRequest},
		{`{"operador":"   "}`, http.StatusBadRequest},
		{`{"operador":"` + strings.Repeat("a", 65) + `"}`, http.StatusBadRequest},
		{`{"operador":"ana"}`, http.StatusConflict}, // já existe um token da ana
	}
	for _, c := range casos {
		if got, corpo := requisita(t, http.MethodPost, srv.URL+"/admin/tokens", "adm", c.corpo); got != c.quer {
			t.Errorf("corpo %q: esperava %d, veio %d (%s)", c.corpo, c.quer, got, corpo)
		}
	}
}

func TestGetTokensListaSemOsValoresEMostraSeTemPool(t *testing.T) {
	srv, c, _ := novoServidorDeTokens(t, "adm")
	c.pools["tok-ana"] = &PoolOperador{Operador: "ana"}

	status, corpo := requisita(t, http.MethodGet, srv.URL+"/admin/tokens", "adm", "")
	if status != http.StatusOK {
		t.Fatalf("esperava 200, veio %d", status)
	}
	if strings.Contains(corpo, "tok-ana") {
		t.Fatalf("a lista vazou o token: %s", corpo)
	}
	var lista []struct {
		ID       string `json:"id"`
		Operador string `json:"operador"`
		Pool     bool   `json:"pool"`
	}
	if err := json.Unmarshal([]byte(corpo), &lista); err != nil || len(lista) != 1 {
		t.Fatalf("resposta inesperada: %v %s", err, corpo)
	}
	if lista[0].ID != idDoToken("tok-ana") || lista[0].Operador != "ana" || !lista[0].Pool {
		t.Fatalf("item errado: %+v", lista[0])
	}
}

// Revogar corta o acesso por inteiro: o token deixa de autenticar na API e o
// pool dele, se existir, é derrubado (e tirado do balanceador, que é o que
// fecha o acesso pelo proxy SOCKS5).
func TestDeleteTokenRevogaEDerrubaOPool(t *testing.T) {
	srv, c, chamadas := novoServidorDeTokens(t, "adm")
	c.pools["tok-ana"] = &PoolOperador{Operador: "ana"}

	if got, _ := requisita(t, http.MethodDelete, srv.URL+"/admin/tokens/"+idDoToken("tok-ana"), "adm", ""); got != http.StatusNoContent {
		t.Fatalf("esperava 204, veio %d", got)
	}
	if got, _ := requisita(t, http.MethodGet, srv.URL+"/pools/me", "tok-ana", ""); got != http.StatusUnauthorized {
		t.Fatalf("o token revogado deveria dar 401, veio %d", got)
	}
	if _, existe := c.pools["tok-ana"]; existe {
		t.Fatal("o pool do token revogado continua de pé")
	}
	if len(*chamadas) != 1 || (*chamadas)[0] != "DELETE /pools/tok-ana" {
		t.Fatalf("o balanceador deveria ter sido avisado para tirar o pool: %v", *chamadas)
	}
}

func TestDeleteTokenDesconhecido(t *testing.T) {
	srv, _, chamadas := novoServidorDeTokens(t, "adm")
	for _, id := range []string{"0000000000000000", "x", ""} {
		if got, _ := requisita(t, http.MethodDelete, srv.URL+"/admin/tokens/"+id, "adm", ""); got != http.StatusNotFound {
			t.Errorf("id %q: esperava 404, veio %d", id, got)
		}
	}
	if len(*chamadas) != 0 {
		t.Fatalf("não deveria ter mexido no balanceador: %v", *chamadas)
	}
}

// O token novo aparece uma única vez, na resposta do POST. Nada o grava em
// log, e o arquivo de tokens continua 0600.
func TestTokenCriadoNaoVaiParaOLog(t *testing.T) {
	var log strings.Builder
	saida := capturaLog(&log)
	defer saida()
	srv, _, _ := novoServidorDeTokens(t, "adm")
	_, corpo := requisita(t, http.MethodPost, srv.URL+"/admin/tokens", "adm", `{"operador":"carla"}`)
	var r struct{ Token string }
	json.Unmarshal([]byte(corpo), &r)
	if r.Token == "" {
		t.Fatalf("sem token na resposta: %s", corpo)
	}
	if strings.Contains(log.String(), r.Token) {
		t.Fatalf("o token foi parar no log: %s", log.String())
	}
	if !strings.Contains(log.String(), "carla") {
		t.Fatalf("a criação deveria ficar registrada no log com o rótulo: %q", log.String())
	}
}

// capturaLog desvia o log padrão para w e devolve a função que o restaura.
func capturaLog(w io.Writer) func() {
	antes := log.Writer()
	log.SetOutput(w)
	return func() { log.SetOutput(antes) }
}
