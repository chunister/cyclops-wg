package main

import (
	"net/http"
	"os"
	"regexp"
	"strings"
	"testing"
)

func TestPaginaDeAdminSemCredencialComCabecalhosDeSeguranca(t *testing.T) {
	srv, _, _ := novoServidorDeTokens(t, "adm")

	if status, _, cab := pegaSemCredencial(t, http.MethodGet, srv.URL+"/admin"); status != http.StatusMovedPermanently || cab.Get("Location") != "/admin/" {
		t.Fatalf("/admin deveria redirecionar para /admin/, veio %d %q", status, cab.Get("Location"))
	}
	status, corpo, cab := pegaSemCredencial(t, http.MethodGet, srv.URL+"/admin/")
	if status != http.StatusOK || !strings.Contains(cab.Get("Content-Type"), "text/html") {
		t.Fatalf("/admin/ não serviu a página: %d %q", status, cab.Get("Content-Type"))
	}
	if !strings.Contains(corpo, "admin.js") || !strings.Contains(corpo, "ADMIN_TOKEN") {
		t.Fatalf("a página não parece a de administração: %s", corpo)
	}
	// CSP fechada: só scripts e estilos do próprio servidor, nada inline, e a
	// página não pode ser embutida em outro site (clickjacking).
	csp := cab.Get("Content-Security-Policy")
	for _, quero := range []string{"default-src 'none'", "script-src 'self'", "style-src 'self'", "connect-src 'self'", "frame-ancestors 'none'"} {
		if !strings.Contains(csp, quero) {
			t.Errorf("a CSP deveria conter %q: %q", quero, csp)
		}
	}
	if strings.Contains(csp, "unsafe-inline") || strings.Contains(csp, "unsafe-eval") {
		t.Errorf("a CSP não pode liberar inline nem eval: %q", csp)
	}
	if cab.Get("Cache-Control") != "no-store" || cab.Get("X-Content-Type-Options") != "nosniff" || cab.Get("Referrer-Policy") != "no-referrer" {
		t.Errorf("faltam cabeçalhos de segurança: %v", cab)
	}
	for _, arq := range []string{"admin.js", "admin.css"} {
		if s, c, _ := pegaSemCredencial(t, http.MethodGet, srv.URL+"/admin/"+arq); s != http.StatusOK || len(c) < 100 {
			t.Errorf("/admin/%s: %d, %d bytes", arq, s, len(c))
		}
	}
}

// A página não pode depender de nada externo nem ter código inline, senão a
// CSP quebra a página, ou pior, alguém a afrouxa.
func TestHTMLDaPaginaDeAdminEhAutocontido(t *testing.T) {
	b, err := os.ReadFile("admin/index.html")
	if err != nil {
		t.Fatal(err)
	}
	html := string(b)
	for _, proibido := range []string{"http://", "https://", " onclick=", " onload=", " style=", "javascript:"} {
		if strings.Contains(html, proibido) {
			t.Errorf("index.html não pode conter %q", proibido)
		}
	}
	if m := regexp.MustCompile(`<script(?:\s[^>]*)?>`).FindAllString(html, -1); len(m) == 0 {
		t.Error("index.html sem nenhum <script>")
	} else {
		for _, tag := range m {
			if !strings.Contains(tag, "src=") {
				t.Errorf("script inline não é permitido: %s", tag)
			}
		}
	}
}

// Regras de segurança do JavaScript: o ADMIN_TOKEN e os tokens criados vivem
// só na memória da aba, e nada do que vem do servidor vira HTML.
func TestJSDaPaginaDeAdminNaoGravaNemInterpretaHTML(t *testing.T) {
	b, err := os.ReadFile("admin/admin.js")
	if err != nil {
		t.Fatal(err)
	}
	js := string(b)
	for _, proibido := range []string{
		"innerHTML", "outerHTML", "insertAdjacentHTML", "document.write", "eval(", "new Function",
		"localStorage", "sessionStorage", "document.cookie", "indexedDB", "location.search", "location.hash",
	} {
		if strings.Contains(js, proibido) {
			t.Errorf("admin.js não pode usar %q", proibido)
		}
	}
	if !strings.Contains(js, "textContent") {
		t.Error("admin.js deveria montar a página com textContent")
	}
	if !strings.Contains(js, "no-store") {
		t.Error("as chamadas à API deveriam pedir cache: 'no-store'")
	}
}

// A aba de usuários SSH existe, fala com /admin/usuarios, e a idade da chave
// aparece em faixas de cor (verde, amarelo, vermelho) que também têm texto,
// pra quem não distingue cores.
func TestPaginaDeAdminTemAbaDeUsuariosComFaixasDeIdade(t *testing.T) {
	leia := func(arq string) string {
		b, err := os.ReadFile(arq)
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	html, js, css := leia("admin/index.html"), leia("admin/admin.js"), leia("admin/admin.css")
	for _, id := range []string{"aba-tokens", "aba-usuarios", "form-usuario", "usuario-nome", "usuario-descricao", "lista-usuarios", "usuario-criado", "usuario-chave", "usuario-token"} {
		if !strings.Contains(html, `id="`+id+`"`) {
			t.Errorf("index.html sem o elemento #%s", id)
		}
	}
	for _, quero := range []string{"/admin/usuarios", "/chave", "chave_privada", "idade_dias", "fechaUsuarioCriado", "faixa-ok", "faixa-atencao", "faixa-rotacionar"} {
		if !strings.Contains(js, quero) {
			t.Errorf("admin.js deveria conter %q", quero)
		}
	}
	for _, classe := range []string{".faixa-ok", ".faixa-atencao", ".faixa-rotacionar"} {
		if !strings.Contains(css, classe) {
			t.Errorf("admin.css deveria definir %s", classe)
		}
	}
	// Nada de log no console: a chave privada e os tokens passam por aqui.
	if strings.Contains(js, "console.") {
		t.Error("admin.js não pode escrever no console")
	}
}
