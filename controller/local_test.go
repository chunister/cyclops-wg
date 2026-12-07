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
)

func TestLocalDoServidor(t *testing.T) {
	casos := []struct{ nome, codigo, pais, cidade string }{
		{"usa-kansas-city", "USA", "United States", "Kansas City"},
		{"usa-new-york", "USA", "United States", "New York"},
		{"deu-berlin", "DEU", "Germany", "Berlin"},
		{"and-andorra-la-vella", "AND", "Andorra", "Andorra La Vella"},
		{"xyz-lugar-nenhum", "XYZ", "XYZ", "Lugar Nenhum"}, // país desconhecido: devolve o código no lugar do nome
		{"sosinho", "", "", ""},                            // nome fora do padrão: não inventa nada
	}
	for _, c := range casos {
		codigo, pais, cidade := localDoServidor(c.nome)
		if codigo != c.codigo || pais != c.pais || cidade != c.cidade {
			t.Errorf("localDoServidor(%q) = %q, %q, %q; queria %q, %q, %q", c.nome, codigo, pais, cidade, c.codigo, c.pais, c.cidade)
		}
	}
}

// Trava: todo servidor do catálogo precisa ter o país reconhecido, senão o
// /next mostraria o código cru. Roda de novo se alguém adicionar servidores.
func TestTodoServidorDoCatalogoTemPaisConhecido(t *testing.T) {
	arquivos, err := filepath.Glob("../servers/*.conf")
	if err != nil || len(arquivos) == 0 {
		t.Fatalf("catálogo não encontrado: %v (%d arquivos)", err, len(arquivos))
	}
	for _, a := range arquivos {
		nome := strings.TrimSuffix(filepath.Base(a), ".conf")
		codigo, pais, cidade := localDoServidor(nome)
		if codigo == "" || pais == codigo || cidade == "" {
			t.Errorf("servidor %q sem país/cidade reconhecidos: %q %q %q", nome, codigo, pais, cidade)
		}
	}
}

func TestNextTrazPaisECidade(t *testing.T) {
	bal := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"addr":"172.18.0.3:1090"}`))
	}))
	defer bal.Close()
	arquivo := filepath.Join(t.TempDir(), "tokens.json")
	if err := os.WriteFile(arquivo, []byte(`{"tok-ana": "ana"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	c := &Controlador{
		cfg:    Config{BalancerAddr: bal.URL, InternalToken: "seg"},
		tokens: AbreTokens(arquivo),
		pools: map[string]*PoolOperador{"tok-ana": {Operador: "ana", Slots: []*Slot{
			{Nome: "cyclops-gw-1", Servidor: "usa-kansas-city", IP: "172.18.0.3", IPSaida: "37.120.235.22", Papel: papelAtivo},
		}}},
	}
	srv := httptest.NewServer(c.novoMux(context.Background()))
	defer srv.Close()

	status, corpo := lerComoOperador(t, srv.URL+"/next", "tok-ana")
	if status != http.StatusOK {
		t.Fatalf("esperava 200, veio %d: %s", status, corpo)
	}
	var r map[string]string
	if err := json.Unmarshal([]byte(corpo), &r); err != nil {
		t.Fatal(err)
	}
	esperado := map[string]string{
		"gateway": "cyclops-gw-1", "ip_saida": "37.120.235.22",
		"servidor": "usa-kansas-city", "pais_codigo": "USA", "pais": "United States", "cidade": "Kansas City",
	}
	for k, v := range esperado {
		if r[k] != v {
			t.Errorf("campo %q = %q; queria %q (resposta: %s)", k, r[k], v, corpo)
		}
	}
}
