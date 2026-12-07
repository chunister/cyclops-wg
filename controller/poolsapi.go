package main

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"io"
	"log"
	"net"
	"net/http"
	"strings"
)

// autentica lê "Authorization: Bearer <token>" e valida o token contra o
// TokenStore. Usada por toda rota de /pools*, que não existe sem token.
func (c *Controlador) autentica(r *http.Request) (token, operador string, ok bool) {
	cabecalho := r.Header.Get("Authorization")
	const prefixo = "Bearer "
	if !strings.HasPrefix(cabecalho, prefixo) {
		return "", "", false
	}
	token = strings.TrimPrefix(cabecalho, prefixo)
	operador, ok = c.tokens.Operador(token)
	return token, operador, ok
}

// exigeAdmin protege os endpoints que enxergam ou mexem em todos os pools
// (GET /status, GET /status/ips, POST /rotate). Eles são do admin, que usa
// ADMIN_TOKEN: o token de um operador não vale aqui, senão um operador veria
// o servidor e o IP de saída dos outros, ou rotacionaria o pool alheio.
// Sem ADMIN_TOKEN configurado os endpoints ficam desligados (403), e não
// abertos. A comparação é em tempo constante.
func (c *Controlador) exigeAdmin(proximo http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if c.cfg.AdminToken == "" {
			http.Error(w, "endpoint de admin desabilitado: defina ADMIN_TOKEN", http.StatusForbidden)
			return
		}
		cabecalho := r.Header.Get("Authorization")
		const prefixo = "Bearer "
		if !strings.HasPrefix(cabecalho, prefixo) ||
			subtle.ConstantTimeCompare([]byte(strings.TrimPrefix(cabecalho, prefixo)), []byte(c.cfg.AdminToken)) != 1 {
			http.Error(w, "token de admin inválido ou ausente", http.StatusUnauthorized)
			return
		}
		proximo(w, r)
	}
}

// hostDaRequisicao devolve só o host (sem porta) usado pelo cliente para
// chegar nesta API, pra montar o endereço do proxy na resposta de POST
// /pools sem ter que adivinhar qual interface o operador está usando.
func hostDaRequisicao(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.Host)
	if err != nil {
		return r.Host
	}
	return host
}

// registraRotasPools adiciona as rotas de pool por operador ao mux de
// serveStatus: criar (POST /pools), consultar/liberar o próprio
// (GET/DELETE /pools/me) e rotacionar só o próprio (POST /pools/me/rotate).
func (c *Controlador) registraRotasPools(mux *http.ServeMux, ctx context.Context) {
	mux.HandleFunc("/pools", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		token, operador, ok := c.autentica(r)
		if !ok {
			http.Error(w, "token inválido ou ausente", http.StatusUnauthorized)
			return
		}
		var pedido struct {
			Tamanho int `json:"tamanho"`
			// PortaDedicada só existe pra recusar com uma mensagem clara quem
			// ainda a pede: a porta dedicada foi removida.
			PortaDedicada bool `json:"porta_dedicada"`
		}
		if err := json.NewDecoder(io.LimitReader(r.Body, 1<<16)).Decode(&pedido); err != nil {
			http.Error(w, "corpo inválido, esperado {\"tamanho\": N}", http.StatusBadRequest)
			return
		}
		if pedido.PortaDedicada {
			http.Error(w, "porta_dedicada foi removida: use a porta compartilhada (campo proxy) com o token como usuário SOCKS5", http.StatusBadRequest)
			return
		}
		if pedido.Tamanho < 1 || pedido.Tamanho > 5 {
			http.Error(w, "tamanho deve ser entre 1 e 5", http.StatusBadRequest)
			return
		}

		_, err := c.CriaPool(ctx, token, operador, pedido.Tamanho)
		if err != nil {
			status := http.StatusServiceUnavailable
			if errors.Is(err, errPoolJaExiste) || errors.Is(err, errPoolCeiling) {
				status = http.StatusConflict
			}
			http.Error(w, err.Error(), status)
			return
		}

		hostAPI := hostDaRequisicao(r)
		resp := struct {
			Proxy    string `json:"proxy"`
			Ativos   int    `json:"ativos"`
			Reservas int    `json:"reservas"`
		}{
			Proxy:    net.JoinHostPort(hostAPI, c.cfg.SocksPort),
			Ativos:   pedido.Tamanho,
			Reservas: c.cfg.SparePerPool,
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusCreated)
		json.NewEncoder(w).Encode(resp)
	})

	mux.HandleFunc("/pools/me", func(w http.ResponseWriter, r *http.Request) {
		token, _, ok := c.autentica(r)
		if !ok {
			http.Error(w, "token inválido ou ausente", http.StatusUnauthorized)
			return
		}
		switch r.Method {
		case http.MethodGet:
			c.mu.Lock()
			pool, existe := c.pools[token]
			var slots []*Slot
			if existe {
				for _, s := range pool.Slots {
					cp := *s
					slots = append(slots, &cp)
				}
			}
			c.mu.Unlock()
			if !existe {
				http.Error(w, "nenhum pool para este token", http.StatusNotFound)
				return
			}
			w.Header().Set("Content-Type", "application/json")
			json.NewEncoder(w).Encode(slots)
		case http.MethodDelete:
			if err := c.RemovePool(ctx, token); err != nil {
				http.Error(w, err.Error(), http.StatusNotFound)
				return
			}
			w.WriteHeader(http.StatusNoContent)
		default:
			w.WriteHeader(http.StatusMethodNotAllowed)
		}
	})

	mux.HandleFunc("/pools/me/rotate", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		token, _, ok := c.autentica(r)
		if !ok {
			http.Error(w, "token inválido ou ausente", http.StatusUnauthorized)
			return
		}
		go func() {
			if err := c.RotacionaPool(ctx, token); err != nil {
				log.Print(T("log_balancer_update_failed", err))
			}
		}()
		w.WriteHeader(http.StatusAccepted)
	})
}
