package main

import (
	"embed"
	"io/fs"
	"net/http"
)

// swagger/ traz o Swagger UI (swagger-ui-dist, Apache-2.0, veja
// swagger/LICENSE-swagger-ui) e o openapi.json da API do controlador.
// Fica embutido no binário: sem CDN, funciona offline e atrás de túnel.
//
//go:embed swagger
var arquivosDeDocs embed.FS

// registraDocs serve a documentação interativa em /docs/. É a única parte da
// API sem autenticação: só entrega texto estático sobre a API, nenhum dado.
// Pra testar uma rota no "Try it out", o operador cola o token em "Authorize".
func registraDocs(mux *http.ServeMux) {
	raiz, err := fs.Sub(arquivosDeDocs, "swagger")
	if err != nil {
		panic(err) // só falha se o embed estiver quebrado, erro de build
	}
	mux.Handle("/docs/", http.StripPrefix("/docs/", http.FileServer(http.FS(raiz))))
	mux.HandleFunc("/docs", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/docs/", http.StatusMovedPermanently)
	})
}
