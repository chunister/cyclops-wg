package main

import (
	"encoding/json"
	"os"
	"sync"
)

// TokenStore associa cada token (usado tanto no cabeçalho "Authorization:
// Bearer <token>" da API de pools quanto como usuário na autenticação
// SOCKS5 da porta compartilhada) ao rótulo do operador dono dele. É gerido
// pelo admin via scripts/add-token.sh, não por autocadastro: o arquivo
// (TOKENS_FILE, "./tokens.json" por padrão) é só um objeto JSON simples
// {"token": "rótulo", ...}.
type TokenStore struct {
	caminho string
	mu      sync.RWMutex
	tokens  map[string]string
}

// AbreTokens não falha se o arquivo ainda não existir: o token store
// começa vazio, até o admin rodar scripts/add-token.sh pela primeira vez.
func AbreTokens(caminho string) *TokenStore {
	t := &TokenStore{caminho: caminho, tokens: map[string]string{}}
	t.recarrega()
	return t
}

func (t *TokenStore) recarrega() {
	dados, err := os.ReadFile(t.caminho)
	if err != nil {
		return
	}
	var tokens map[string]string
	if err := json.Unmarshal(dados, &tokens); err != nil {
		return
	}
	t.mu.Lock()
	t.tokens = tokens
	t.mu.Unlock()
}

// Operador relê o arquivo a cada chamada (ele é pequeno, e os pedidos de
// pool são raros, então isso evita precisar reiniciar o controlador depois
// de um scripts/add-token.sh novo) e devolve o rótulo do operador dono de
// token, se existir.
func (t *TokenStore) Operador(token string) (string, bool) {
	t.recarrega()
	t.mu.RLock()
	defer t.mu.RUnlock()
	rotulo, ok := t.tokens[token]
	return rotulo, ok
}
