package main

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"unicode"
	"unicode/utf8"
)

// TokenStore associa cada token (usado tanto no cabeçalho "Authorization:
// Bearer <token>" da API de pools quanto como usuário na autenticação
// SOCKS5 da porta compartilhada) ao rótulo do operador dono dele. É gerido
// pelo admin (scripts/add-token.sh ou a API /admin/tokens), não por
// autocadastro: o arquivo (TOKENS_FILE, "./tokens.json" por padrão) é só um
// objeto JSON simples {"token": "rótulo", ...}.
type TokenStore struct {
	caminho string
	mu      sync.RWMutex
	tokens  map[string]string

	escrita sync.Mutex // serializa ler-alterar-gravar do arquivo
}

var (
	errTokenNaoExiste = errors.New("token não encontrado")
	errRotuloInvalido = errors.New("rótulo inválido: use de 1 a 64 caracteres, sem quebra de linha nem caracteres de controle")
	errRotuloJaExiste = errors.New("já existe um token com esse rótulo")
)

// TokenInfo é o que se pode mostrar de um token sem revelá-lo: o rótulo do
// operador e um identificador derivado (idDoToken), nunca o valor do token.
type TokenInfo struct {
	ID       string `json:"id"`
	Operador string `json:"operador"`
}

// idDoToken é um identificador público do token: os 16 primeiros caracteres
// hex do SHA-256 dele. Os 8 primeiros são o mesmo identificador de pool que o
// balanceador usa. Não permite recuperar o token.
func idDoToken(token string) string {
	soma := sha256.Sum256([]byte(token))
	return hex.EncodeToString(soma[:])[:16]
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

// Cria gera um token novo (24 bytes aleatórios, 48 caracteres hex) para o
// operador de rótulo dado e o grava no arquivo. O valor do token só existe
// neste retorno: quem chama é quem o entrega ao operador. Recusa rótulo vazio,
// grande demais, com caractere de controle ou já em uso.
func (t *TokenStore) Cria(rotulo string) (string, error) {
	rotulo = strings.TrimSpace(rotulo)
	if rotulo == "" || utf8.RuneCountInString(rotulo) > 64 || strings.IndexFunc(rotulo, unicode.IsControl) >= 0 {
		return "", errRotuloInvalido
	}
	var bruto [24]byte
	if _, err := rand.Read(bruto[:]); err != nil {
		return "", fmt.Errorf("gerando token: %w", err)
	}
	token := hex.EncodeToString(bruto[:])
	err := t.modifica(func(tokens map[string]string) error {
		for _, existente := range tokens {
			if existente == rotulo {
				return errRotuloJaExiste
			}
		}
		tokens[token] = rotulo
		return nil
	})
	if err != nil {
		return "", err
	}
	return token, nil
}

// Lista devolve os tokens existentes sem os seus valores, por rótulo.
func (t *TokenStore) Lista() []TokenInfo {
	t.recarrega()
	t.mu.RLock()
	defer t.mu.RUnlock()
	lista := make([]TokenInfo, 0, len(t.tokens))
	for token, rotulo := range t.tokens {
		lista = append(lista, TokenInfo{ID: idDoToken(token), Operador: rotulo})
	}
	sort.Slice(lista, func(i, j int) bool {
		if lista[i].Operador != lista[j].Operador {
			return lista[i].Operador < lista[j].Operador
		}
		return lista[i].ID < lista[j].ID
	})
	return lista
}

// Revoga apaga do arquivo o token cujo idDoToken é id e devolve o valor dele
// e o rótulo, pra quem chama também poder derrubar o pool desse token.
func (t *TokenStore) Revoga(id string) (token, operador string, err error) {
	err = t.modifica(func(tokens map[string]string) error {
		for tok, rotulo := range tokens {
			if idDoToken(tok) == id {
				token, operador = tok, rotulo
				delete(tokens, tok)
				return nil
			}
		}
		return errTokenNaoExiste
	})
	return token, operador, err
}

// modifica lê o arquivo, aplica a alteração e o regrava por inteiro de forma
// atômica. Relê o arquivo a cada vez, então o que o add-token.sh gravou por
// fora não se perde. Se o arquivo existir mas não for um JSON válido, recusa:
// regravar só o que a página sabe apagaria todos os outros tokens.
func (t *TokenStore) modifica(alteracao func(map[string]string) error) error {
	t.escrita.Lock()
	defer t.escrita.Unlock()

	tokens := map[string]string{}
	dados, err := os.ReadFile(t.caminho)
	switch {
	case err == nil:
		if err := json.Unmarshal(dados, &tokens); err != nil {
			return fmt.Errorf("%s não é um JSON válido, não vou sobrescrevê-lo: %w", t.caminho, err)
		}
	case !errors.Is(err, os.ErrNotExist):
		return err
	}
	if err := alteracao(tokens); err != nil {
		return err
	}

	saida, err := json.MarshalIndent(tokens, "", "  ")
	if err != nil {
		return err
	}
	if err := gravaAtomico(t.caminho, append(saida, '\n')); err != nil {
		return err
	}
	t.mu.Lock()
	t.tokens = tokens
	t.mu.Unlock()
	return nil
}

// gravaAtomico escreve num arquivo temporário (0600) na mesma pasta e o
// renomeia sobre o destino, então quem lê nunca vê um arquivo pela metade.
func gravaAtomico(caminho string, dados []byte) error {
	tmp, err := os.CreateTemp(filepath.Dir(caminho), ".tokens-*")
	if err != nil {
		return err
	}
	nome := tmp.Name()
	limpa := func(e error) error {
		tmp.Close()
		os.Remove(nome)
		return e
	}
	if err := tmp.Chmod(0o600); err != nil {
		return limpa(err)
	}
	if _, err := tmp.Write(dados); err != nil {
		return limpa(err)
	}
	if err := tmp.Sync(); err != nil {
		return limpa(err)
	}
	if err := tmp.Close(); err != nil {
		os.Remove(nome)
		return err
	}
	if err := os.Rename(nome, caminho); err != nil {
		os.Remove(nome)
		return err
	}
	return nil
}
