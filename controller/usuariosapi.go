package main

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log"
	"net/http"
	"strings"
	"time"
)

// registraRotasDeUsuarios adiciona a gestão de acessos SSH só de túnel, só pro
// admin (ADMIN_TOKEN): listar, criar (já com o token do operador e a chave),
// gerar chave nova sem recriar o usuário, e remover. Listar funciona em
// qualquer sistema; o resto precisa de c.contas (Linux, como root).
func (c *Controlador) registraRotasDeUsuarios(mux *http.ServeMux, ctx context.Context) {
	mux.HandleFunc("/admin/usuarios", c.exigeAdmin(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodGet:
			c.listaUsuarios(w)
		case http.MethodPost:
			c.criaUsuario(w, r)
		default:
			w.WriteHeader(http.StatusMethodNotAllowed)
		}
	}))

	mux.HandleFunc("/admin/usuarios/", c.exigeAdmin(func(w http.ResponseWriter, r *http.Request) {
		partes := strings.Split(strings.TrimPrefix(r.URL.Path, "/admin/usuarios/"), "/")
		switch {
		case len(partes) == 1 && partes[0] != "":
			if r.Method != http.MethodDelete {
				w.WriteHeader(http.StatusMethodNotAllowed)
				return
			}
			c.removeUsuario(ctx, w, partes[0])
		case len(partes) == 2 && partes[0] != "" && partes[1] == "chave":
			if r.Method != http.MethodPost {
				w.WriteHeader(http.StatusMethodNotAllowed)
				return
			}
			c.trocaChaveDoUsuario(w, partes[0])
		default:
			http.NotFound(w, r)
		}
	}))
}

// semSuporteDeContas responde 501 e diz se a rota seguiu; as rotas que mexem
// no sistema operacional chamam isto antes de qualquer outra coisa.
func (c *Controlador) semSuporteDeContas(w http.ResponseWriter) bool {
	if c.contas != nil {
		return false
	}
	http.Error(w, "gestão de usuários SSH indisponível: exige Linux e o controlador rodando como root", http.StatusNotImplemented)
	return true
}

func (c *Controlador) listaUsuarios(w http.ResponseWriter) {
	c.mu.Lock()
	comPool := map[string]bool{}
	for token := range c.pools {
		comPool[idDoToken(token)] = true
	}
	c.mu.Unlock()

	operadores := map[string]string{}
	for _, t := range c.tokens.Lista() {
		operadores[t.ID] = t.Operador
	}

	type item struct {
		Usuario       string    `json:"usuario"`
		Descricao     string    `json:"descricao"`
		Operador      string    `json:"operador"` // rótulo do token; vazio se o token foi revogado
		TokenID       string    `json:"token_id"`
		Fingerprint   string    `json:"fingerprint"`
		ChaveCriadaEm time.Time `json:"chave_criada_em"`
		IdadeDias     int       `json:"idade_dias"`
		Faixa         string    `json:"faixa"` // ok (0-30 dias), atencao (31-60), rotacionar (61+)
		Pool          bool      `json:"pool"`
	}
	agora := time.Now()
	usuarios := c.usuarios.Lista()
	saida := make([]item, 0, len(usuarios))
	for _, u := range usuarios {
		dias, faixa := FaixaDaChave(u.ChaveCriadaEm, agora)
		saida = append(saida, item{
			Usuario: u.Usuario, Descricao: u.Descricao, Operador: operadores[u.TokenID], TokenID: u.TokenID,
			Fingerprint: u.Fingerprint, ChaveCriadaEm: u.ChaveCriadaEm, IdadeDias: dias, Faixa: faixa,
			Pool: comPool[u.TokenID],
		})
	}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(saida)
}

// escreveSegredos responde com a chave privada (e o token, se houver). É a
// única vez que isso existe: nada guarda, e o navegador não deve fazer cache.
func escreveSegredos(w http.ResponseWriter, status int, corpo any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(corpo)
}

func (c *Controlador) criaUsuario(w http.ResponseWriter, r *http.Request) {
	if c.semSuporteDeContas(w) {
		return
	}
	var pedido struct {
		Nome      string `json:"nome"`
		Descricao string `json:"descricao"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<16)).Decode(&pedido); err != nil {
		http.Error(w, "corpo inválido, esperado {\"nome\": \"ana\", \"descricao\": \"...\"}", http.StatusBadRequest)
		return
	}
	descricao := strings.TrimSpace(pedido.Descricao)
	if err := ValidaNomeDeUsuario(pedido.Nome); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	if err := ValidaDescricao(descricao); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	usuario := PrefixoUsuario + pedido.Nome
	if _, existe := c.usuarios.Busca(usuario); existe {
		http.Error(w, errUsuarioJaExiste.Error(), http.StatusConflict)
		return
	}

	par, err := GeraParDeChaves(usuario)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	// O rótulo do operador é o nome do usuário. Se já houver token com esse
	// rótulo, é conflito, e nada foi criado ainda.
	token, err := c.tokens.Cria(pedido.Nome)
	switch {
	case errors.Is(err, errRotuloJaExiste):
		http.Error(w, err.Error(), http.StatusConflict)
		return
	case err != nil:
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	tokenID := idDoToken(token)
	desfazToken := func() { c.tokens.Revoga(tokenID) }

	if err := c.contas.Cria(usuario, par.Publica); err != nil {
		desfazToken()
		log.Print(T("log_user_failed", usuario, err))
		http.Error(w, "não foi possível criar a conta: "+err.Error(), http.StatusInternalServerError)
		return
	}
	criadaEm := time.Now().UTC()
	u := Usuario{Usuario: usuario, Descricao: descricao, ChaveCriadaEm: criadaEm, Fingerprint: par.Fingerprint, TokenID: tokenID}
	if err := c.usuarios.Adiciona(u); err != nil {
		c.contas.Remove(usuario)
		desfazToken()
		log.Print(T("log_user_failed", usuario, err))
		http.Error(w, "não foi possível registrar o usuário: "+err.Error(), http.StatusInternalServerError)
		return
	}
	log.Print(T("log_user_created", usuario, tokenID))

	escreveSegredos(w, http.StatusCreated, struct {
		Usuario       string    `json:"usuario"`
		Descricao     string    `json:"descricao"`
		TokenID       string    `json:"token_id"`
		Token         string    `json:"token"`
		ChavePrivada  string    `json:"chave_privada"`
		Fingerprint   string    `json:"fingerprint"`
		ChaveCriadaEm time.Time `json:"chave_criada_em"`
	}{usuario, descricao, tokenID, token, par.Privada, par.Fingerprint, criadaEm})
}

// trocaChaveDoUsuario gera um par novo e troca só a chave pública da conta,
// sem recriar o usuário nem mexer no token. A chave antiga deixa de valer.
func (c *Controlador) trocaChaveDoUsuario(w http.ResponseWriter, usuario string) {
	if c.semSuporteDeContas(w) {
		return
	}
	if _, ok := c.usuarios.Busca(usuario); !ok {
		http.Error(w, errUsuarioNaoExiste.Error(), http.StatusNotFound)
		return
	}
	par, err := GeraParDeChaves(usuario)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	if err := c.contas.TrocaChave(usuario, par.Publica); err != nil {
		log.Print(T("log_user_failed", usuario, err))
		http.Error(w, "não foi possível trocar a chave: "+err.Error(), http.StatusInternalServerError)
		return
	}
	criadaEm := time.Now().UTC()
	if err := c.usuarios.AtualizaChave(usuario, par.Fingerprint, criadaEm); err != nil {
		log.Print(T("log_user_failed", usuario, err))
		http.Error(w, "a chave foi trocada no sistema, mas o registro não foi atualizado: "+err.Error(), http.StatusInternalServerError)
		return
	}
	log.Print(T("log_user_key_rotated", usuario))

	escreveSegredos(w, http.StatusOK, struct {
		Usuario       string    `json:"usuario"`
		ChavePrivada  string    `json:"chave_privada"`
		Fingerprint   string    `json:"fingerprint"`
		ChaveCriadaEm time.Time `json:"chave_criada_em"`
	}{usuario, par.Privada, par.Fingerprint, criadaEm})
}

// removeUsuario só mexe em usuário que está no registro (o que o controlador
// criou). Tira a conta do sistema primeiro: se isso falhar, nada mais é
// apagado e o admin pode tentar de novo. Depois revoga o token, derruba o pool
// e apaga o registro.
func (c *Controlador) removeUsuario(ctx context.Context, w http.ResponseWriter, usuario string) {
	if c.semSuporteDeContas(w) {
		return
	}
	u, ok := c.usuarios.Busca(usuario)
	if !ok {
		http.Error(w, errUsuarioNaoExiste.Error(), http.StatusNotFound)
		return
	}
	if err := c.contas.Remove(usuario); err != nil {
		log.Print(T("log_user_failed", usuario, err))
		http.Error(w, "não foi possível remover a conta: "+err.Error(), http.StatusInternalServerError)
		return
	}
	if token, _, err := c.tokens.Revoga(u.TokenID); err == nil {
		c.RemovePool(ctx, token)
	}
	if err := c.usuarios.Remove(usuario); err != nil && !errors.Is(err, errUsuarioNaoExiste) {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	log.Print(T("log_user_removed", usuario, u.TokenID))
	w.WriteHeader(http.StatusNoContent)
}
