package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"testing"
)

func novoArquivoDeTokens(t *testing.T, conteudo string) (string, *TokenStore) {
	t.Helper()
	caminho := filepath.Join(t.TempDir(), "tokens.json")
	if conteudo != "" {
		if err := os.WriteFile(caminho, []byte(conteudo), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return caminho, AbreTokens(caminho)
}

func TestCriaGeraTokenForteEGrava(t *testing.T) {
	caminho, ts := novoArquivoDeTokens(t, "")

	token, err := ts.Cria("ana")
	if err != nil {
		t.Fatal(err)
	}
	if !regexp.MustCompile(`^[0-9a-f]{48}$`).MatchString(token) {
		t.Fatalf("token deveria ter 24 bytes em hex (48 caracteres), veio %q", token)
	}
	if op, ok := ts.Operador(token); !ok || op != "ana" {
		t.Fatalf("o token novo deveria valer na hora: %q %v", op, ok)
	}
	info, err := os.Stat(caminho)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("o arquivo de tokens deveria ser 0600, está %v", info.Mode().Perm())
	}
	// Dois tokens do mesmo rótulo nunca saem iguais.
	outro, _ := ts.Cria("bruno")
	if outro == token {
		t.Fatal("tokens repetidos")
	}
}

func TestCriaRecusaRotuloInvalidoOuRepetido(t *testing.T) {
	_, ts := novoArquivoDeTokens(t, "")
	if _, err := ts.Cria("ana"); err != nil {
		t.Fatal(err)
	}
	for _, ruim := range []string{"", "   ", strings.Repeat("a", 65), "ana\nmaldosa", "a\x00b", "ana"} {
		if _, err := ts.Cria(ruim); err == nil {
			t.Errorf("rótulo %q deveria ser recusado", ruim)
		}
	}
}

// O add-token.sh continua valendo: o que ele gravar entre duas chamadas não
// pode ser perdido quando a página grava um token novo.
func TestCriaPreservaTokensGravadosPorFora(t *testing.T) {
	caminho, ts := novoArquivoDeTokens(t, `{"tok-do-script": "script"}`)
	if _, err := ts.Cria("ana"); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(caminho, []byte(`{"tok-do-script": "script", "outro-do-script": "script2"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := ts.Cria("bruno"); err != nil {
		t.Fatal(err)
	}
	var dados map[string]string
	b, _ := os.ReadFile(caminho)
	if err := json.Unmarshal(b, &dados); err != nil {
		t.Fatal(err)
	}
	if dados["tok-do-script"] != "script" || dados["outro-do-script"] != "script2" || len(dados) != 3 {
		t.Fatalf("perdeu tokens gravados por fora: %v", dados)
	}
}

// Arquivo corrompido: gravar só o token novo apagaria todos os outros. Tem
// que falhar e deixar o arquivo exatamente como estava.
func TestCriaNaoSobrescreveArquivoCorrompido(t *testing.T) {
	caminho, ts := novoArquivoDeTokens(t, `{"tok": "ana", `)
	if _, err := ts.Cria("bruno"); err == nil {
		t.Fatal("deveria recusar gravar sobre um arquivo corrompido")
	}
	if b, _ := os.ReadFile(caminho); string(b) != `{"tok": "ana", ` {
		t.Fatalf("o arquivo corrompido foi alterado: %q", b)
	}
}

func TestCriaNaoDeixaArquivoTemporario(t *testing.T) {
	caminho, ts := novoArquivoDeTokens(t, "")
	for i := 0; i < 3; i++ {
		if _, err := ts.Cria("op" + string(rune('a'+i))); err != nil {
			t.Fatal(err)
		}
	}
	itens, _ := os.ReadDir(filepath.Dir(caminho))
	if len(itens) != 1 {
		t.Fatalf("sobrou arquivo temporário: %v", itens)
	}
}

func TestCriaSimultaneaNaoPerdeToken(t *testing.T) {
	_, ts := novoArquivoDeTokens(t, "")
	var wg sync.WaitGroup
	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			if _, err := ts.Cria("operador-" + strings.Repeat("x", i+1)); err != nil {
				t.Error(err)
			}
		}(i)
	}
	wg.Wait()
	if n := len(ts.Lista()); n != 20 {
		t.Fatalf("esperava 20 tokens, vieram %d", n)
	}
}

func TestListaNaoExpoeOTokenEOIDEEstavel(t *testing.T) {
	_, ts := novoArquivoDeTokens(t, `{"segredo-bruno": "bruno", "segredo-ana": "ana"}`)
	lista := ts.Lista()
	if len(lista) != 2 || lista[0].Operador != "ana" || lista[1].Operador != "bruno" {
		t.Fatalf("lista deveria vir ordenada por operador: %+v", lista)
	}
	serializado, _ := json.Marshal(lista)
	if strings.Contains(string(serializado), "segredo-") {
		t.Fatalf("a lista vazou o token: %s", serializado)
	}
	soma := sha256.Sum256([]byte("segredo-ana"))
	esperado := hex.EncodeToString(soma[:])[:16]
	if lista[0].ID != esperado || idDoToken("segredo-ana") != esperado {
		t.Fatalf("o ID deveria ser os 16 primeiros hex do SHA-256 do token: %q vs %q", lista[0].ID, esperado)
	}
	// Os 8 primeiros são o mesmo identificador de pool que o balanceador usa.
	if !strings.HasPrefix(lista[0].ID, hex.EncodeToString(soma[:])[:8]) {
		t.Fatal("o ID deveria começar pelo identificador do pool no balanceador")
	}
}

func TestRevogaRemoveOTokenDoArquivo(t *testing.T) {
	caminho, ts := novoArquivoDeTokens(t, `{"tok-ana": "ana", "tok-bruno": "bruno"}`)

	token, operador, err := ts.Revoga(idDoToken("tok-ana"))
	if err != nil || token != "tok-ana" || operador != "ana" {
		t.Fatalf("Revoga = %q %q %v", token, operador, err)
	}
	if _, ok := ts.Operador("tok-ana"); ok {
		t.Fatal("o token revogado ainda vale")
	}
	if _, ok := ts.Operador("tok-bruno"); !ok {
		t.Fatal("revogar um token não pode afetar os outros")
	}
	if b, _ := os.ReadFile(caminho); strings.Contains(string(b), "tok-ana") {
		t.Fatalf("o token revogado continua no arquivo: %s", b)
	}
	if _, _, err := ts.Revoga(idDoToken("tok-ana")); err == nil {
		t.Fatal("revogar de novo deveria dar erro (não existe mais)")
	}
	if _, _, err := ts.Revoga("0000000000000000"); err == nil {
		t.Fatal("ID desconhecido deveria dar erro")
	}
}
