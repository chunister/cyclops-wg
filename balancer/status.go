package main

import (
	"crypto/sha256"
	"crypto/subtle"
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
func serveStatus(gerenciador *GerenciadorPools, historico *HistoricoConexoes, metricas *Metricas, endereco, segredo string) {
	go http.ListenAndServe(endereco, novoMux(gerenciador, historico, metricas, segredo))
}

// cabecalhoSegredo é o cabeçalho com que o controlador prova ser quem
// está falando com a API do balanceador.
const cabecalhoSegredo = "X-Internal-Token"

// exigeSegredo protege a API do balanceador (porta 8081).
//
// Com segredo configurado (INTERNAL_TOKEN, gerado pelo controlador a cada
// subida), toda rota exige o cabeçalho X-Internal-Token com esse valor,
// comparado em tempo constante.
//
// Sem segredo (teste rápido do docker-compose, sem controlador), a leitura
// continua aberta, mas qualquer método que não seja GET/HEAD é recusado
// com 403: sem isso, qualquer um que alcançasse a porta poderia cadastrar
// um pool com um token inventado (PUT /pools/{token}).
func exigeSegredo(segredo string, proximo http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if segredo == "" {
			if r.Method != http.MethodGet && r.Method != http.MethodHead {
				http.Error(w, "escrita desabilitada: defina INTERNAL_TOKEN", http.StatusForbidden)
				return
			}
			proximo.ServeHTTP(w, r)
			return
		}
		recebido := r.Header.Get(cabecalhoSegredo)
		if subtle.ConstantTimeCompare([]byte(recebido), []byte(segredo)) != 1 {
			http.Error(w, "segredo interno inválido ou ausente", http.StatusUnauthorized)
			return
		}
		proximo.ServeHTTP(w, r)
	})
}

// novoMux monta as rotas da API do balanceador. Separado de serveStatus pra
// poder ser testado com httptest, sem abrir uma porta de verdade.
func novoMux(gerenciador *GerenciadorPools, historico *HistoricoConexoes, metricas *Metricas, segredo string) http.Handler {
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
	// Sem ?token=, as conexões de todos os pools (admin/dashboard). Com
	// ?token=, só as do pool daquele token: é como o controlador mostra a
	// cada operador apenas o que é dele.
	mux.HandleFunc("/conexoes", func(w http.ResponseWriter, r *http.Request) {
		conexoes := historico.Recentes()
		if token := r.URL.Query().Get("token"); token != "" {
			conexoes = historico.RecentesDoPool(idDoPool(token))
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(conexoes)
	})
	// Totais acumulados de bytes trafegados pelo proxy. Quem lê compara duas
	// chamadas no tempo pra chegar numa taxa (bytes/s), como o dashboard faz.
	// Com ?token=, os totais só do pool daquele token (404 se não existir).
	mux.HandleFunc("/throughput", func(w http.ResponseWriter, r *http.Request) {
		upload, download := metricas.Totais()
		if token := r.URL.Query().Get("token"); token != "" {
			pool := gerenciador.Pool(token)
			if pool == nil {
				http.Error(w, "pool não encontrado para este token", http.StatusNotFound)
				return
			}
			upload, download = pool.Totais()
		}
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
			// Um campo "porta" enviado por um controlador antigo é ignorado: a
			// porta dedicada foi removida.
			var pedido struct {
				Enderecos []string          `json:"enderecos"`
				IPsSaida  map[string]string `json:"ips_saida"` // endereço do gateway -> IP de saída (opcional)
			}
			if err := json.Unmarshal(corpo, &pedido); err != nil {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			gerenciador.Sincroniza(token, pedido.Enderecos, pedido.IPsSaida)
			w.WriteHeader(http.StatusNoContent)
		case http.MethodDelete:
			gerenciador.Remove(token)
			historico.Esquece(idDoPool(token))
			w.WriteHeader(http.StatusNoContent)
		default:
			w.WriteHeader(http.StatusMethodNotAllowed)
		}
	})
	return exigeSegredo(segredo, mux)
}
