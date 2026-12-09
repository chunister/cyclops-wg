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

// A aba Dashboard espelha o terminal: lê /admin/dashboard de tempos em tempos,
// desenha o mapa num <canvas> (sem biblioteca nem recurso externo) e respeita
// quem prefere menos movimento.
func TestPaginaDeAdminTemAbaDashboardComMapaAoVivo(t *testing.T) {
	leia := func(arq string) string {
		b, err := os.ReadFile(arq)
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	html, js, mapa, css := leia("admin/index.html"), leia("admin/dashboard.js"), leia("admin/mapa.js"), leia("admin/admin.css")
	for _, id := range []string{"tab-dashboard", "aba-dashboard", "dash-resumo", "dash-mapa", "dash-recursos", "dash-operadores", "dash-pools", "dash-conexoes", "dash-eventos", "dash-status"} {
		if !strings.Contains(html, `id="`+id+`"`) {
			t.Errorf("index.html sem o elemento #%s", id)
		}
	}
	for _, quero := range []string{"dashboard.js", "mapa.js"} {
		if !strings.Contains(html, quero) {
			t.Errorf("index.html deveria carregar %s", quero)
		}
	}
	for _, quero := range []string{"/admin/dashboard", "setTimeout", "document.hidden", "textContent", "no-store"} {
		if !strings.Contains(js+leia("admin/admin.js"), quero) {
			t.Errorf("o JS do dashboard deveria conter %q", quero)
		}
	}
	for _, quero := range []string{"canvas", "prefers-reduced-motion", "requestAnimationFrame", "ResizeObserver"} {
		if !strings.Contains(mapa, quero) {
			t.Errorf("mapa.js deveria conter %q", quero)
		}
	}
	for _, classe := range []string{".painel-tui", ".op-0", ".estado-saudavel", ".estado-degradado", ".estado-falhando", ".estado-reparando"} {
		if !strings.Contains(css, classe) {
			t.Errorf("admin.css deveria definir %s", classe)
		}
	}
	for _, arq := range []string{"dashboard.js", "mapa.js"} {
		src := leia("admin/" + arq)
		for _, proibido := range []string{"innerHTML", "outerHTML", "insertAdjacentHTML", "eval(", "new Function", "localStorage", "sessionStorage", "document.cookie", "console.", "http://", "https://", "WebSocket", "EventSource"} {
			if strings.Contains(src, proibido) {
				t.Errorf("%s não pode usar %q", arq, proibido)
			}
		}
	}
}

// Depois de criar token ou usuário, a página entrega o roteiro completo do
// operador, pronto pra colar: com o endereço da VM digitado pelo admin, os
// passos de salvar a chave, conferir o IP e liberar o pool, e o link pra /docs/.
func TestPaginaDeAdminEntregaRoteiroCompletoDoOperador(t *testing.T) {
	leia := func(arq string) string {
		b, err := os.ReadFile(arq)
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	html, js := leia("admin/index.html"), leia("admin/admin.js")
	for _, id := range []string{"usuario-vm", "copiar-passos", "copiar-roteiro", "criado-passos", "usuario-passos"} {
		if !strings.Contains(html, `id="`+id+`"`) {
			t.Errorf("index.html sem o elemento #%s", id)
		}
	}
	if strings.Count(html, `href="/docs/"`) < 2 {
		t.Error("os dois avisos de criação deveriam linkar /docs/")
	}
	for _, quero := range []string{"cat > ", "chmod 600", "ssh -i", "IP_DA_VM", "/pools/me", "-X DELETE", "ifconfig.me", "montaPassosDoUsuario", "montaPassosDoToken"} {
		if !strings.Contains(js, quero) {
			t.Errorf("admin.js deveria conter %q", quero)
		}
	}
}

// O admin baixa um script pronto pro operador (chave + túnel + próximos passos),
// com o endereço da VM vindo das interfaces do host. Tudo sem HTML inline: a
// CSP fechada continua valendo, e o download sai de um Blob.
func TestPaginaDeAdminBaixaScriptDoOperador(t *testing.T) {
	leia := func(arq string) string {
		b, err := os.ReadFile(arq)
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	html, js := leia("admin/index.html"), leia("admin/admin.js")
	for _, id := range []string{"baixar-script-usuario", "baixar-script-token", "usuario-vm-opcoes"} {
		if !strings.Contains(html, `id="`+id+`"`) {
			t.Errorf("index.html sem o elemento #%s", id)
		}
	}
	for _, quero := range []string{
		"montaScriptDoUsuario", "montaScriptDoToken", "baixaArquivo", "new Blob", "/admin/interfaces",
		"#!/usr/bin/env bash", "umask 077", "<<'CYCLOPS_CHAVE'", "enderecoSeguro",
		// portas locais configuráveis: quem testa na mesma máquina do servidor (WSL) já tem 1080/9090 ocupadas
		"PORTA_API", "PORTA_PROXY",
		// os comandos do pool dizem se deu certo e por que não (túnel fechado, token errado)
		"chama()", "%{http_code}", "O túnel está aberto?",
	} {
		if !strings.Contains(js, quero) {
			t.Errorf("admin.js deveria conter %q", quero)
		}
	}
	// os IPs do host são botões clicáveis (um clique escolhe o endereço), não uma lista escondida no campo
	if strings.Contains(html, "<datalist") {
		t.Error("os IPs da VM devem ser botões clicáveis, não datalist")
	}
	for _, quero := range []string{"aria-pressed", "marcaEnderecoEscolhido"} {
		if !strings.Contains(js, quero) {
			t.Errorf("admin.js deveria conter %q", quero)
		}
	}
	if strings.Contains(html, "<script>") || strings.Contains(html, "onclick=") {
		t.Error("a CSP não permite script inline")
	}
}
