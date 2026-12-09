package main

import (
	"encoding/json"
	"io"
	"net/http"
	"os"
	"regexp"
	"strings"
	"testing"
)

func pegaSemCredencial(t *testing.T, metodo, url string) (int, string, http.Header) {
	t.Helper()
	req, _ := http.NewRequest(metodo, url, nil)
	cliente := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := cliente.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, string(b), resp.Header
}

// A página de documentação abre sem credencial (ela só traz o texto da API,
// nenhum dado) e não depende de nenhum CDN: tudo vem embutido no binário.
func TestDocsServeSwaggerUISemCredencial(t *testing.T) {
	bal, _ := novoBalanceadorDeTeste(t)
	srv := novoControladorComPool(t, bal.URL)

	if status, _, cab := pegaSemCredencial(t, http.MethodGet, srv.URL+"/docs"); status != http.StatusMovedPermanently || cab.Get("Location") != "/docs/" {
		t.Fatalf("/docs deveria redirecionar para /docs/, veio %d %q", status, cab.Get("Location"))
	}
	status, corpo, cab := pegaSemCredencial(t, http.MethodGet, srv.URL+"/docs/")
	if status != http.StatusOK || !strings.Contains(cab.Get("Content-Type"), "text/html") || !strings.Contains(corpo, "swagger-ui") {
		t.Fatalf("/docs/ não serviu a página: %d %q", status, cab.Get("Content-Type"))
	}
	if strings.Contains(corpo, "http://") || strings.Contains(corpo, "https://") || strings.Contains(corpo, "//unpkg") || strings.Contains(corpo, "//cdn") {
		t.Fatalf("a página não pode depender de recurso externo (CDN): %s", corpo)
	}
	for _, arq := range []string{"swagger-ui-bundle.js", "swagger-ui.css", "swagger-initializer.js", "openapi.json"} {
		if status, corpo, _ := pegaSemCredencial(t, http.MethodGet, srv.URL+"/docs/"+arq); status != http.StatusOK || len(corpo) < 100 {
			t.Errorf("/docs/%s: %d, %d bytes", arq, status, len(corpo))
		}
	}
}

type especificacao struct {
	OpenAPI    string `json:"openapi"`
	Components struct {
		SecuritySchemes map[string]json.RawMessage `json:"securitySchemes"`
	} `json:"components"`
	Paths map[string]map[string]struct {
		Security  []map[string][]string      `json:"security"`
		Responses map[string]json.RawMessage `json:"responses"`
	} `json:"paths"`
}

func leEspecificacao(t *testing.T) especificacao {
	t.Helper()
	b, err := os.ReadFile("swagger/openapi.json")
	if err != nil {
		t.Fatal(err)
	}
	var e especificacao
	if err := json.Unmarshal(b, &e); err != nil {
		t.Fatalf("openapi.json inválido: %v", err)
	}
	return e
}

func TestEspecificacaoEhOpenAPI3ComBearer(t *testing.T) {
	e := leEspecificacao(t)
	if !strings.HasPrefix(e.OpenAPI, "3.") {
		t.Fatalf("versão OpenAPI = %q", e.OpenAPI)
	}
	for _, esquema := range []string{"operador", "admin"} {
		if _, ok := e.Components.SecuritySchemes[esquema]; !ok {
			t.Errorf("faltou o esquema de segurança %q (Bearer do operador e do admin são distintos)", esquema)
		}
	}
	for caminho, metodos := range e.Paths {
		for metodo, op := range metodos {
			if len(op.Security) == 0 {
				t.Errorf("%s %s sem security: toda rota da API exige credencial", metodo, caminho)
			}
			if _, ok := op.Responses["401"]; !ok {
				t.Errorf("%s %s não documenta o 401", metodo, caminho)
			}
		}
	}
}

// Trava de desatualização: toda rota registrada no controlador precisa estar
// na especificação, e toda rota da especificação precisa existir de verdade
// com o método documentado.
func TestEspecificacaoBateComAsRotasDoControlador(t *testing.T) {
	e := leEspecificacao(t)

	re := regexp.MustCompile(`mux\.HandleFunc\("([^"]+)"`)
	registradas := map[string]bool{}
	for _, arq := range []string{"main.go", "poolsapi.go", "tokensapi.go", "usuariosapi.go", "dashboardapi.go", "interfacesapi.go"} {
		src, err := os.ReadFile(arq)
		if err != nil {
			t.Fatal(err)
		}
		for _, m := range re.FindAllStringSubmatch(string(src), -1) {
			registradas[m[1]] = true
		}
	}
	for rota := range registradas {
		if !temNaEspecificacao(e, rota) {
			t.Errorf("a rota %s existe no controlador mas não está no openapi.json", rota)
		}
	}
	for rota := range e.Paths {
		if !registradas[prefixoDaRota(rota)] {
			t.Errorf("a rota %s está no openapi.json mas não existe no controlador", rota)
		}
	}

	bal, _ := novoBalanceadorDeTeste(t)
	srv := novoControladorComPool(t, bal.URL)
	for rota, metodos := range e.Paths {
		for metodo := range metodos {
			status, _, _ := pegaSemCredencial(t, strings.ToUpper(metodo), srv.URL+reParametro.ReplaceAllString(rota, "x"))
			if status == http.StatusNotFound || status == http.StatusMethodNotAllowed {
				t.Errorf("%s %s está documentado mas o controlador respondeu %d", strings.ToUpper(metodo), rota, status)
			}
		}
	}
}

// prefixoDaRota converte um caminho com parâmetro da especificação
// ("/admin/tokens/{id}") no padrão registrado no mux ("/admin/tokens/").
// reParametro casa um parâmetro de caminho da especificação, como {id} ou {usuario}.
var reParametro = regexp.MustCompile(`\{[^}]+\}`)

func prefixoDaRota(rota string) string {
	if i := strings.Index(rota, "{"); i >= 0 {
		return rota[:i]
	}
	return rota
}

func temNaEspecificacao(e especificacao, registrada string) bool {
	for rota := range e.Paths {
		if prefixoDaRota(rota) == registrada {
			return true
		}
	}
	return false
}

// O operador que abre /docs/ precisa saber por onde começar: o token dele vale
// na seção do pool, e as rotas de admin respondem 401 com ele.
func TestDescricaoDaEspecificacaoOrientaOOperador(t *testing.T) {
	b, err := os.ReadFile("swagger/openapi.json")
	if err != nil {
		t.Fatal(err)
	}
	var spec struct {
		Info struct {
			Description string `json:"description"`
		} `json:"info"`
	}
	if err := json.Unmarshal(b, &spec); err != nil {
		t.Fatal(err)
	}
	for _, quero := range []string{"Authorize", "Pool do operador", "401"} {
		if !strings.Contains(spec.Info.Description, quero) {
			t.Errorf("a descrição da especificação deveria mencionar %q", quero)
		}
	}
}
