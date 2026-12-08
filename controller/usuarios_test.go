package main

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"
)

func novoUsuario(nome string) Usuario {
	return Usuario{
		Usuario:       "cyc-" + nome,
		Descricao:     "scraping de preços",
		ChaveCriadaEm: time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC),
		Fingerprint:   "SHA256:abc",
		TokenID:       "0123456789abcdef",
	}
}

func TestUsuariosAdicionaListaBusca(t *testing.T) {
	arq := filepath.Join(t.TempDir(), "users.json")
	s := AbreUsuarios(arq)
	if len(s.Lista()) != 0 {
		t.Fatal("store novo deveria estar vazio")
	}
	if err := s.Adiciona(novoUsuario("bia")); err != nil {
		t.Fatal(err)
	}
	if err := s.Adiciona(novoUsuario("ana")); err != nil {
		t.Fatal(err)
	}
	lista := s.Lista()
	if len(lista) != 2 || lista[0].Usuario != "cyc-ana" || lista[1].Usuario != "cyc-bia" {
		t.Errorf("lista deveria vir ordenada por usuário: %+v", lista)
	}
	if u, ok := s.Busca("cyc-ana"); !ok || u.Descricao != "scraping de preços" || u.TokenID != "0123456789abcdef" {
		t.Errorf("Busca = %+v, %v", u, ok)
	}
	if _, ok := s.Busca("cyc-nao-existe"); ok {
		t.Error("Busca de usuário inexistente deveria falhar")
	}
	// Persistiu: outro store lendo o mesmo arquivo enxerga os dois.
	if got := AbreUsuarios(arq).Lista(); len(got) != 2 {
		t.Errorf("após reabrir: %+v", got)
	}
}

func TestUsuariosRecusaDuplicado(t *testing.T) {
	s := AbreUsuarios(filepath.Join(t.TempDir(), "users.json"))
	if err := s.Adiciona(novoUsuario("ana")); err != nil {
		t.Fatal(err)
	}
	if err := s.Adiciona(novoUsuario("ana")); err != errUsuarioJaExiste {
		t.Errorf("esperava errUsuarioJaExiste, veio %v", err)
	}
}

func TestUsuariosAtualizaChaveERemove(t *testing.T) {
	s := AbreUsuarios(filepath.Join(t.TempDir(), "users.json"))
	s.Adiciona(novoUsuario("ana"))
	nova := time.Date(2026, 12, 8, 9, 0, 0, 0, time.UTC)
	if err := s.AtualizaChave("cyc-ana", "SHA256:nova", nova); err != nil {
		t.Fatal(err)
	}
	u, _ := s.Busca("cyc-ana")
	if u.Fingerprint != "SHA256:nova" || !u.ChaveCriadaEm.Equal(nova) {
		t.Errorf("chave não foi atualizada: %+v", u)
	}
	if u.Descricao != "scraping de preços" || u.TokenID != "0123456789abcdef" {
		t.Errorf("trocar a chave não pode mexer no resto: %+v", u)
	}
	if err := s.AtualizaChave("cyc-x", "f", nova); err != errUsuarioNaoExiste {
		t.Errorf("atualizar inexistente: %v", err)
	}
	if err := s.Remove("cyc-ana"); err != nil {
		t.Fatal(err)
	}
	if err := s.Remove("cyc-ana"); err != errUsuarioNaoExiste {
		t.Errorf("remover duas vezes: %v", err)
	}
	if len(s.Lista()) != 0 {
		t.Error("deveria estar vazio")
	}
}

func TestUsuariosArquivoPrivadoSemRestosEConcorrente(t *testing.T) {
	dir := t.TempDir()
	arq := filepath.Join(dir, "users.json")
	s := AbreUsuarios(arq)
	var wg sync.WaitGroup
	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			u := novoUsuario("u" + string(rune('a'+i)))
			if err := s.Adiciona(u); err != nil {
				t.Error(err)
			}
		}(i)
	}
	wg.Wait()
	if n := len(AbreUsuarios(arq).Lista()); n != 20 {
		t.Errorf("perdeu gravação concorrente: %d de 20", n)
	}
	if runtime.GOOS != "windows" {
		if info, _ := os.Stat(arq); info.Mode().Perm() != 0o600 {
			t.Errorf("permissão %v, esperava 0600", info.Mode().Perm())
		}
	}
	entradas, _ := os.ReadDir(dir)
	if len(entradas) != 1 {
		t.Errorf("sobraram arquivos temporários: %v", entradas)
	}
}

func TestUsuariosNaoSobrescreveArquivoCorrompido(t *testing.T) {
	arq := filepath.Join(t.TempDir(), "users.json")
	os.WriteFile(arq, []byte("{isso não é json"), 0o600)
	s := AbreUsuarios(arq)
	if err := s.Adiciona(novoUsuario("ana")); err == nil {
		t.Error("deveria recusar gravar sobre JSON corrompido")
	}
	if b, _ := os.ReadFile(arq); string(b) != "{isso não é json" {
		t.Errorf("o arquivo corrompido foi alterado: %q", b)
	}
}

func TestValidaNomeEDescricaoDeUsuario(t *testing.T) {
	bons := []string{"ana", "a", "ana-2", "equipe-scraping-01"}
	ruins := []string{"", "Ana", "2ana", "-ana", "ana_b", "ana b", "ana.b", "../etc", "ana;rm", strings.Repeat("a", 25), "ana\n", "ánã"}
	for _, n := range bons {
		if err := ValidaNomeDeUsuario(n); err != nil {
			t.Errorf("%q deveria ser válido: %v", n, err)
		}
	}
	for _, n := range ruins {
		if err := ValidaNomeDeUsuario(n); err == nil {
			t.Errorf("%q deveria ser recusado", n)
		}
	}
	if err := ValidaDescricao(""); err != nil {
		t.Errorf("descrição vazia é permitida: %v", err)
	}
	if err := ValidaDescricao("Operação de preços — João"); err != nil {
		t.Errorf("acentos são válidos: %v", err)
	}
	for _, d := range []string{strings.Repeat("x", 201), "linha1\nlinha2", "tab\taqui", "nul\x00"} {
		if err := ValidaDescricao(d); err == nil {
			t.Errorf("descrição %q deveria ser recusada", d)
		}
	}
}
