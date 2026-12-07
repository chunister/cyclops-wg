package main

import (
	"embed"
	"io/fs"
	"net/http"
)

// admin/ é a página de administração de tokens (HTML, CSS e JS próprios, sem
// CDN nem biblioteca externa).
//
//go:embed admin
var arquivosDeAdmin embed.FS

// registraPaginaDeAdmin serve a página em /admin/. A página em si é estática
// e não pede credencial (só traz o formulário); todo dado e toda ação passam
// pelas rotas /admin/tokens, que exigem o ADMIN_TOKEN. Como ela manipula o
// ADMIN_TOKEN, sai com uma CSP fechada (só recursos do próprio servidor, nada
// inline, sem poder ser embutida em outro site) e sem cache.
func registraPaginaDeAdmin(mux *http.ServeMux) {
	raiz, err := fs.Sub(arquivosDeAdmin, "admin")
	if err != nil {
		panic(err) // só falha se o embed estiver quebrado, erro de build
	}
	arquivos := http.StripPrefix("/admin/", http.FileServer(http.FS(raiz)))
	mux.Handle("/admin/", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		cab := w.Header()
		cab.Set("Content-Security-Policy", "default-src 'none'; script-src 'self'; style-src 'self'; connect-src 'self'; img-src 'self'; base-uri 'none'; form-action 'none'; frame-ancestors 'none'")
		cab.Set("Cache-Control", "no-store")
		cab.Set("X-Content-Type-Options", "nosniff")
		cab.Set("Referrer-Policy", "no-referrer")
		arquivos.ServeHTTP(w, r)
	}))
	mux.HandleFunc("/admin", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/admin/", http.StatusMovedPermanently)
	})
}
