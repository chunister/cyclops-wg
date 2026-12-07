package main

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log"
	"net/http"
	"strings"
)

// registraRotasDeTokens adiciona a gestão de tokens de operador, só pro
// admin (ADMIN_TOKEN): listar, criar e revogar. É o que o scripts/add-token.sh
// já fazia, agora também por API (e pela página /admin/).
func (c *Controlador) registraRotasDeTokens(mux *http.ServeMux, ctx context.Context) {
	mux.HandleFunc("/admin/tokens", c.exigeAdmin(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodGet:
			c.listaTokens(w)
		case http.MethodPost:
			c.criaToken(w, r)
		default:
			w.WriteHeader(http.StatusMethodNotAllowed)
		}
	}))

	mux.HandleFunc("/admin/tokens/", c.exigeAdmin(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodDelete {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		c.revogaToken(ctx, w, strings.TrimPrefix(r.URL.Path, "/admin/tokens/"))
	}))
}

func (c *Controlador) listaTokens(w http.ResponseWriter) {
	c.mu.Lock()
	comPool := map[string]bool{}
	for token := range c.pools {
		comPool[idDoToken(token)] = true
	}
	c.mu.Unlock()

	tokens := c.tokens.Lista()
	saida := make([]struct {
		TokenInfo
		Pool bool `json:"pool"`
	}, len(tokens))
	for i, info := range tokens {
		saida[i].TokenInfo = info
		saida[i].Pool = comPool[info.ID]
	}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(saida)
}

func (c *Controlador) criaToken(w http.ResponseWriter, r *http.Request) {
	var pedido struct {
		Operador string `json:"operador"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<16)).Decode(&pedido); err != nil {
		http.Error(w, "corpo inválido, esperado {\"operador\": \"rótulo\"}", http.StatusBadRequest)
		return
	}
	token, err := c.tokens.Cria(pedido.Operador)
	switch {
	case errors.Is(err, errRotuloInvalido):
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	case errors.Is(err, errRotuloJaExiste):
		http.Error(w, err.Error(), http.StatusConflict)
		return
	case err != nil:
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	rotulo := strings.TrimSpace(pedido.Operador)
	log.Print(T("log_token_created", rotulo, idDoToken(token)))

	// Esta é a única vez que o valor do token aparece: nada o guarda em log
	// nem em lista, e o navegador não deve guardá-lo em cache.
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusCreated)
	json.NewEncoder(w).Encode(struct {
		ID       string `json:"id"`
		Operador string `json:"operador"`
		Token    string `json:"token"`
	}{idDoToken(token), rotulo, token})
}

// revogaToken apaga o token primeiro (a partir daí ele não autentica mais na
// API nem abre sessão nova no proxy) e então derruba o pool dele, se houver,
// o que também o tira do balanceador e fecha o acesso pelo SOCKS5.
func (c *Controlador) revogaToken(ctx context.Context, w http.ResponseWriter, id string) {
	token, operador, err := c.tokens.Revoga(id)
	if errors.Is(err, errTokenNaoExiste) {
		http.Error(w, err.Error(), http.StatusNotFound)
		return
	}
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	c.RemovePool(ctx, token) // sem pool é só um erro ignorável
	log.Print(T("log_token_revoked", operador, id))
	w.WriteHeader(http.StatusNoContent)
}
