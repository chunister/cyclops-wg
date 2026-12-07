package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"strings"
)

// idDoPool deriva um identificador curto e estável do token (8 caracteres
// hexadecimais do SHA-256), pra distinguir pools em respostas da API sem
// expor o token, que é a credencial do operador.
func idDoPool(token string) string {
	soma := sha256.Sum256([]byte(token))
	return hex.EncodeToString(soma[:])[:8]
}

type statusGateway struct {
	Pool    string `json:"pool"` // idDoPool(token): nunca o token em si
	Addr    string `json:"addr"`
	Healthy bool   `json:"healthy"`
}

// serveStatus expõe GET /status com o estado de cada gateway de cada pool,
// GET /conexoes com as últimas conexões vistas, e as rotas que só o
// controlador chama: PUT/DELETE /pools/{token} pra sincronizar ou liberar
// o pool de um operador.
func serveStatus(gerenciador *GerenciadorPools, historico *HistoricoConexoes, metricas *Metricas, endereco string) {
	go http.ListenAndServe(endereco, novoMux(gerenciador, historico, metricas))
}

// novoMux monta as rotas da API do balanceador. Separado de serveStatus pra
// poder ser testado com httptest, sem abrir uma porta de verdade.
func novoMux(gerenciador *GerenciadorPools, historico *HistoricoConexoes, metricas *Metricas) *http.ServeMux {
	mux := http.NewServeMux()
	mux.HandleFunc("/status", func(w http.ResponseWriter, r *http.Request) {
		var lista []statusGateway
		for token, gateways := range gerenciador.Todos() {
			for _, g := range gateways {
				lista = append(lista, statusGateway{Pool: idDoPool(token), Addr: g.Addr, Healthy: g.isHealthy()})
			}
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(lista)
	})
	// Qual gateway do pool de ?token= atenderia a próxima conexão, sem de
	// fato consumir essa vez do rodízio. Usado pelo GET /next (autenticado)
	// do controlador, que já devolve o IP de saída (aqui o balanceador só
	// conhece o endereço interno).
	mux.HandleFunc("/next", func(w http.ResponseWriter, r *http.Request) {
		token := r.URL.Query().Get("token")
		pool := gerenciador.Pool(token)
		if pool == nil {
			http.Error(w, "pool não encontrado para este token", http.StatusNotFound)
			return
		}
		gw := pool.Espia()
		if gw == nil {
			http.Error(w, "nenhum gateway saudável", http.StatusServiceUnavailable)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(struct {
			Addr string `json:"addr"`
		}{gw.Addr})
	})
	mux.HandleFunc("/conexoes", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(historico.Recentes())
	})
	// Totais acumulados de bytes trafegados pelo proxy. Quem lê compara duas
	// chamadas no tempo pra chegar numa taxa (bytes/s), como o dashboard faz.
	mux.HandleFunc("/throughput", func(w http.ResponseWriter, r *http.Request) {
		upload, download := metricas.Totais()
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(struct {
			UploadBytes   int64 `json:"upload_bytes"`
			DownloadBytes int64 `json:"download_bytes"`
		}{upload, download})
	})
	// Só o controlador chama isso: cria/atualiza (PUT) ou libera (DELETE) o
	// pool do token identificado pelo resto do caminho.
	mux.HandleFunc("/pools/", func(w http.ResponseWriter, r *http.Request) {
		token := strings.TrimPrefix(r.URL.Path, "/pools/")
		if token == "" {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		switch r.Method {
		case http.MethodPut:
			corpo, err := io.ReadAll(io.LimitReader(r.Body, 1<<16))
			if err != nil {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			var pedido struct {
				Enderecos []string `json:"enderecos"`
				Porta     string   `json:"porta"`
			}
			if err := json.Unmarshal(corpo, &pedido); err != nil {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			if err := gerenciador.Sincroniza(token, pedido.Enderecos, pedido.Porta); err != nil {
				http.Error(w, err.Error(), http.StatusInternalServerError)
				return
			}
			w.WriteHeader(http.StatusNoContent)
		case http.MethodDelete:
			gerenciador.Remove(token)
			w.WriteHeader(http.StatusNoContent)
		default:
			w.WriteHeader(http.StatusMethodNotAllowed)
		}
	})
	return mux
}
