package main

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"sort"
	"time"
)

// estadoDoSlot resume a saúde de um gateway num de quatro valores, na mesma
// ordem de precedência do terminal: reparando > falhando > degradado > saudavel.
func estadoDoSlot(s *Slot) string {
	switch {
	case s.EmReparo:
		return "reparando"
	case s.Falhas > 0:
		return "falhando"
	case s.PingMs >= limiarPingRuimMs:
		return "degradado"
	}
	return "saudavel"
}

// faixaDePing classifica o ping nas mesmas faixas de cor do terminal.
func faixaDePing(ms int64) string {
	switch {
	case ms <= 0:
		return "sem_medida"
	case ms < limiarPingBomMs:
		return "ok"
	case ms < limiarPingRuimMs:
		return "atencao"
	}
	return "ruim"
}

type gatewayDoRetrato struct {
	Nome       string   `json:"nome"`
	Operador   string   `json:"operador"`
	Papel      string   `json:"papel"`
	Servidor   string   `json:"servidor"`
	PaisCodigo string   `json:"pais_codigo"`
	Pais       string   `json:"pais"`
	Cidade     string   `json:"cidade"`
	Lat        *float64 `json:"lat,omitempty"` // posição aproximada do país, pro mapa
	Lon        *float64 `json:"lon,omitempty"`
	IP         string   `json:"ip"`
	IPSaida    string   `json:"ip_saida"`
	PingMs     int64    `json:"ping_ms"`
	PingFaixa  string   `json:"ping_faixa"`
	Falhas     int      `json:"falhas"`
	TrocaHaS   int64    `json:"troca_ha_s"` // -1 se nunca foi trocado
	Estado     string   `json:"estado"`
}

type conexaoDoRetrato struct {
	Quando   string `json:"quando"`
	Origem   string `json:"origem"`
	Destino  string `json:"destino"`
	Gateway  string `json:"gateway"`
	IPSaida  string `json:"ip_saida"`
	Operador string `json:"operador"`
}

type recursosDoRetrato struct {
	Taxas
	RAMPct     float64 `json:"ram_pct"`
	RAMUsadoGB float64 `json:"ram_usado_gb"`
	RAMTotalGB float64 `json:"ram_total_gb"`
}

type retratoDoDashboard struct {
	UptimeS int64 `json:"uptime_s"`
	Resumo  struct {
		AtivosOk   int `json:"ativos_ok"`
		Ativos     int `json:"ativos"`
		ReservasOk int `json:"reservas_ok"`
		Reservas   int `json:"reservas"`
	} `json:"resumo"`
	Recursos recursosDoRetrato  `json:"recursos"`
	Gateways []gatewayDoRetrato `json:"gateways"`
	Conexoes []conexaoDoRetrato `json:"conexoes"`
	Eventos  []string           `json:"eventos"`
}

// retrato monta o mesmo que o dashboard do terminal mostra, num só JSON.
// Tudo é somente leitura e nada do que sai é segredo: tokens ficam de fora.
func (c *Controlador) retrato(agora time.Time) retratoDoDashboard {
	var r retratoDoDashboard
	r.UptimeS = int64(agora.Sub(c.inicio).Seconds())

	c.mu.Lock()
	var slots []Slot
	for _, p := range c.pools {
		for _, s := range p.Slots {
			slots = append(slots, *s)
		}
	}
	c.mu.Unlock()

	// Ativos antes das reservas; dentro de cada grupo, pelo número do gateway.
	sort.SliceStable(slots, func(i, j int) bool {
		ai, aj := slots[i].Papel == papelAtivo, slots[j].Papel == papelAtivo
		if ai != aj {
			return ai
		}
		return numeroDoGateway(slots[i].Nome) < numeroDoGateway(slots[j].Nome)
	})

	r.Gateways = make([]gatewayDoRetrato, 0, len(slots))
	ipSaida := map[string]string{}
	operador := map[string]string{}
	for i := range slots {
		s := &slots[i]
		if s.Papel == papelAtivo {
			r.Resumo.Ativos++
			if s.Falhas == 0 {
				r.Resumo.AtivosOk++
			}
		} else {
			r.Resumo.Reservas++
			if s.Falhas == 0 && !s.EmReparo {
				r.Resumo.ReservasOk++
			}
		}
		troca := int64(-1)
		if !s.UltimaTroca.IsZero() {
			troca = int64(agora.Sub(s.UltimaTroca).Seconds())
		}
		codigo, pais, cidade := localDoServidor(s.Servidor)
		g := gatewayDoRetrato{
			Nome: s.Nome, Operador: s.Operador, Papel: s.Papel, Servidor: s.Servidor,
			PaisCodigo: codigo, Pais: pais, Cidade: cidade, IP: s.IP, IPSaida: s.IPSaida,
			PingMs: s.PingMs, PingFaixa: faixaDePing(s.PingMs), Falhas: s.Falhas,
			TrocaHaS: troca, Estado: estadoDoSlot(s),
		}
		if pos, ok := posicaoDoPais(codigo); ok {
			g.Lat, g.Lon = &pos[0], &pos[1]
		}
		r.Gateways = append(r.Gateways, g)
		ipSaida[s.IP] = s.IPSaida
		operador[s.IP] = s.Operador
	}

	// Balanceador fora do ar não derruba o dashboard: conexões e rede ficam vazias.
	r.Conexoes = []conexaoDoRetrato{}
	conexoes, errCx := ConexoesRecentes(c.cfg.BalancerAddr, c.cfg.InternalToken)
	if errCx == nil {
		for _, cx := range conexoes {
			saida, op := cx.IPSaida, ""
			if host, _, err := net.SplitHostPort(cx.Gateway); err == nil {
				op = operador[host]
				if saida == "" {
					saida = ipSaida[host]
				}
			}
			r.Conexoes = append(r.Conexoes, conexaoDoRetrato{
				Quando: cx.Quando.Format("15:04:05"), Origem: cx.Origem, Destino: cx.Destino,
				Gateway: cx.Gateway, IPSaida: saida, Operador: op,
			})
		}
	}
	up, down, errNet := Throughput(c.cfg.BalancerAddr, c.cfg.InternalToken)
	cpu, errCPU := lerCPUAmostra()
	r.Recursos.Taxas = c.amostrador.Taxas(agora, cpu, errCPU == nil, up, down, errNet == nil)
	if pct, usado, total, err := usoRAM(); err == nil {
		r.Recursos.RAMPct, r.Recursos.RAMUsadoGB, r.Recursos.RAMTotalGB = pct, usado, total
	}

	r.Eventos = []string{}
	if c.eventos != nil {
		r.Eventos = append(r.Eventos, c.eventos.Linhas()...)
	}
	return r
}

// registraRotaDoDashboard expõe GET /admin/dashboard, só pro admin: o retrato
// que a aba Dashboard da página de admin consulta de tempos em tempos.
func (c *Controlador) registraRotaDoDashboard(mux *http.ServeMux, _ context.Context) {
	mux.HandleFunc("/admin/dashboard", c.exigeAdmin(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Cache-Control", "no-store")
		json.NewEncoder(w).Encode(c.retrato(time.Now()))
	}))
}
