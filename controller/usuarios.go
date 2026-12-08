package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"
)

// PrefixoUsuario vai antes de todo usuário SSH criado pelo controlador. Serve
// pra reconhecer de relance, no sistema, o que é do Cyclops, e pra nunca
// colidir com contas do sistema.
const PrefixoUsuario = "cyc-"

// Usuario é um acesso SSH só de túnel criado pela página de admin. Guarda o
// que se pode mostrar: nunca a chave privada, nem o valor do token.
type Usuario struct {
	Usuario       string    `json:"usuario"`         // conta no sistema, com PrefixoUsuario
	Descricao     string    `json:"descricao"`       // texto livre do admin, ex.: pra qual operação é
	ChaveCriadaEm time.Time `json:"chave_criada_em"` // criação ou última troca da chave
	Fingerprint   string    `json:"fingerprint"`     // da chave pública atual
	TokenID       string    `json:"token_id"`        // idDoToken do token associado
}

var (
	errUsuarioJaExiste  = errors.New("já existe um usuário com esse nome")
	errUsuarioNaoExiste = errors.New("usuário não encontrado")

	reNomeDeUsuario = regexp.MustCompile(`^[a-z][a-z0-9-]{0,23}$`)
)

// ValidaNomeDeUsuario confere o nome sem o prefixo (o que o admin digita):
// minúsculas, dígitos e hífen, começando por letra, até 24 caracteres. Isso
// vai parar em comando do sistema e em arquivo do sshd, então é bem estrito.
func ValidaNomeDeUsuario(nome string) error {
	if !reNomeDeUsuario.MatchString(nome) {
		return errors.New("nome inválido: use de 1 a 24 caracteres, só a-z, 0-9 e hífen, começando por letra")
	}
	return nil
}

// ValidaDescricao aceita até 200 caracteres, em uma linha, sem caractere de
// controle. Pode ser vazia.
func ValidaDescricao(d string) error {
	if utf8.RuneCountInString(d) > 200 || strings.IndexFunc(d, unicode.IsControl) >= 0 {
		return errors.New("descrição inválida: use até 200 caracteres, em uma linha, sem caracteres de controle")
	}
	return nil
}

// UserStore guarda os usuários SSH num JSON (USERS_FILE), no mesmo estilo do
// TokenStore: gravação atômica, 0600, e recusa sobrescrever arquivo corrompido.
type UserStore struct {
	caminho string
	mu      sync.Mutex
}

func AbreUsuarios(caminho string) *UserStore { return &UserStore{caminho: caminho} }

func (s *UserStore) le() (map[string]Usuario, error) {
	usuarios := map[string]Usuario{}
	dados, err := os.ReadFile(s.caminho)
	switch {
	case err == nil:
		if err := json.Unmarshal(dados, &usuarios); err != nil {
			return nil, fmt.Errorf("%s não é um JSON válido, não vou sobrescrevê-lo: %w", s.caminho, err)
		}
	case !errors.Is(err, os.ErrNotExist):
		return nil, err
	}
	return usuarios, nil
}

// modifica lê, altera e regrava tudo, serializado.
func (s *UserStore) modifica(alteracao func(map[string]Usuario) error) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	usuarios, err := s.le()
	if err != nil {
		return err
	}
	if err := alteracao(usuarios); err != nil {
		return err
	}
	saida, err := json.MarshalIndent(usuarios, "", "  ")
	if err != nil {
		return err
	}
	return gravaAtomico(s.caminho, append(saida, '\n'))
}

func (s *UserStore) Adiciona(u Usuario) error {
	return s.modifica(func(m map[string]Usuario) error {
		if _, ok := m[u.Usuario]; ok {
			return errUsuarioJaExiste
		}
		m[u.Usuario] = u
		return nil
	})
}

func (s *UserStore) AtualizaChave(usuario, fingerprint string, criadaEm time.Time) error {
	return s.modifica(func(m map[string]Usuario) error {
		u, ok := m[usuario]
		if !ok {
			return errUsuarioNaoExiste
		}
		u.Fingerprint, u.ChaveCriadaEm = fingerprint, criadaEm
		m[usuario] = u
		return nil
	})
}

func (s *UserStore) Remove(usuario string) error {
	return s.modifica(func(m map[string]Usuario) error {
		if _, ok := m[usuario]; !ok {
			return errUsuarioNaoExiste
		}
		delete(m, usuario)
		return nil
	})
}

func (s *UserStore) Busca(usuario string) (Usuario, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	m, err := s.le()
	if err != nil {
		return Usuario{}, false
	}
	u, ok := m[usuario]
	return u, ok
}

// Lista devolve os usuários ordenados pelo nome da conta. Arquivo ilegível
// vira lista vazia (a gravação é que recusa, pra não perder dados).
func (s *UserStore) Lista() []Usuario {
	s.mu.Lock()
	defer s.mu.Unlock()
	m, err := s.le()
	if err != nil {
		return nil
	}
	lista := make([]Usuario, 0, len(m))
	for _, u := range m {
		lista = append(lista, u)
	}
	sort.Slice(lista, func(i, j int) bool { return lista[i].Usuario < lista[j].Usuario })
	return lista
}
