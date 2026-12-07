package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
)

// servidorQueAnotaCabecalhos responde o suficiente de cada rota do
// balanceador pra as funções do cliente não falharem, e guarda o valor do
// cabeçalho X-Internal-Token de cada pedido recebido.
func servidorQueAnotaCabecalhos(t *testing.T) (*httptest.Server, func() map[string]string) {
	t.Helper()
	var mu sync.Mutex
	vistos := map[string]string{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		vistos[r.Method+" "+strings.Split(r.URL.Path, "/")[1]] = r.Header.Get("X-Internal-Token")
		mu.Unlock()
		switch {
		case r.URL.Path == "/conexoes":
			w.Write([]byte(`[]`))
		case r.URL.Path == "/throughput":
			w.Write([]byte(`{"upload_bytes":1,"download_bytes":2}`))
		case r.URL.Path == "/next":
			w.Write([]byte(`{"addr":"172.18.0.3:1090"}`))
		default: // PUT e DELETE /pools/{token}
			w.WriteHeader(http.StatusNoContent)
		}
	}))
	t.Cleanup(srv.Close)
	return srv, func() map[string]string {
		mu.Lock()
		defer mu.Unlock()
		copia := map[string]string{}
		for k, v := range vistos {
			copia[k] = v
		}
		return copia
	}
}

// Toda chamada do controlador à API do balanceador tem de levar o segredo
// interno, senão o balanceador (que o exige em todas as rotas) a recusa.
func TestChamadasAoBalanceadorEnviamOSegredo(t *testing.T) {
	srv, vistos := servidorQueAnotaCabecalhos(t)
	const segredo = "segredo-de-teste"

	if _, err := ConexoesRecentes(srv.URL, segredo); err != nil {
		t.Fatalf("ConexoesRecentes: %v", err)
	}
	if _, _, err := Throughput(srv.URL, segredo); err != nil {
		t.Fatalf("Throughput: %v", err)
	}
	if _, err := ProximoEnderecoGateway(srv.URL, "tok", segredo); err != nil {
		t.Fatalf("ProximoEnderecoGateway: %v", err)
	}
	if err := SincronizaPoolBalanceador(srv.URL, "tok", []string{"a:1090"}, nil, segredo); err != nil {
		t.Fatalf("SincronizaPoolBalanceador: %v", err)
	}
	if err := RemovePoolBalanceador(srv.URL, "tok", segredo); err != nil {
		t.Fatalf("RemovePoolBalanceador: %v", err)
	}

	esperados := []string{"GET conexoes", "GET throughput", "GET next", "PUT pools", "DELETE pools"}
	v := vistos()
	for _, chave := range esperados {
		got, ok := v[chave]
		if !ok {
			t.Errorf("o balanceador não recebeu %q", chave)
			continue
		}
		if got != segredo {
			t.Errorf("%s: cabeçalho X-Internal-Token = %q, esperava %q", chave, got, segredo)
		}
	}
}

// Um balanceador que recusa o segredo (401) tem de virar erro, não
// passar batido como se a sincronização tivesse dado certo.
func TestSegredoRecusadoViraErro(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
	}))
	defer srv.Close()

	if err := SincronizaPoolBalanceador(srv.URL, "tok", []string{"a:1090"}, nil, "errado"); err == nil {
		t.Fatal("SincronizaPoolBalanceador deveria falhar com 401")
	}
	if err := RemovePoolBalanceador(srv.URL, "tok", "errado"); err == nil {
		t.Fatal("RemovePoolBalanceador deveria falhar com 401")
	}
}

func TestGeraSegredoInterno(t *testing.T) {
	a, err := geraSegredoInterno()
	if err != nil {
		t.Fatal(err)
	}
	b, err := geraSegredoInterno()
	if err != nil {
		t.Fatal(err)
	}
	if len(a) != 64 {
		t.Fatalf("esperava 64 caracteres hexadecimais (32 bytes), veio %d: %q", len(a), a)
	}
	if a == b {
		t.Fatal("duas chamadas geraram o mesmo segredo")
	}
}

// O segredo gerado pelo controlador precisa chegar ao container do
// balanceador, como INTERNAL_TOKEN.
func TestEnvDoBalanceadorLevaOSegredo(t *testing.T) {
	env := envDoBalanceador(Config{InternalToken: "segredo-x", HealthInterval: 15})
	achou := false
	for _, e := range env {
		if e == "INTERNAL_TOKEN=segredo-x" {
			achou = true
		}
	}
	if !achou {
		t.Fatalf("INTERNAL_TOKEN não está no ambiente do balanceador: %v", env)
	}
}

func TestConfigLeInternalTokenDoAmbiente(t *testing.T) {
	t.Setenv("INTERNAL_TOKEN", "vindo-do-ambiente")
	if got := carregaConfig().InternalToken; got != "vindo-do-ambiente" {
		t.Fatalf("InternalToken = %q", got)
	}
}
