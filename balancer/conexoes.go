package main

import (
	"sync"
	"time"
)

// Conexao registra uma conexão recente: de onde veio o cliente, para onde
// ele queria ir, por qual gateway saiu e com qual IP de saída. Pool é o
// identificador curto do pool dono dela (idDoPool), nunca o token.
type Conexao struct {
	Quando  time.Time `json:"quando"`
	Pool    string    `json:"pool"`
	Origem  string    `json:"origem"`
	Destino string    `json:"destino"`
	Gateway string    `json:"gateway"`
	IPSaida string    `json:"ip_saida,omitempty"`
}

// HistoricoConexoes guarda só as últimas N conexões, em memória, sem
// persistir nada em disco: N no total (visão do admin e do dashboard) e,
// separadamente, N por pool, pra um operador muito ativo não empurrar pra
// fora o histórico de outro.
type HistoricoConexoes struct {
	mu       sync.Mutex
	limite   int
	recentes []Conexao
	porPool  map[string][]Conexao
}

func NovoHistorico(limite int) *HistoricoConexoes {
	if limite <= 0 {
		limite = 20
	}
	return &HistoricoConexoes{limite: limite, porPool: map[string][]Conexao{}}
}

func (h *HistoricoConexoes) Registra(pool, origem, destino, gateway, ipSaida string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	c := Conexao{
		Quando:  time.Now(),
		Pool:    pool,
		Origem:  origem,
		Destino: destino,
		Gateway: gateway,
		IPSaida: ipSaida,
	}
	h.recentes = corta(append(h.recentes, c), h.limite)
	h.porPool[pool] = corta(append(h.porPool[pool], c), h.limite)
}

func corta(lista []Conexao, limite int) []Conexao {
	if excesso := len(lista) - limite; excesso > 0 {
		return lista[excesso:]
	}
	return lista
}

// Recentes devolve as conexões de todos os pools, da mais nova para a mais velha.
func (h *HistoricoConexoes) Recentes() []Conexao {
	h.mu.Lock()
	defer h.mu.Unlock()
	return invertida(h.recentes)
}

// RecentesDoPool devolve só as conexões do pool dado, da mais nova para a
// mais velha. Vazio se o pool não tem nenhuma (ou não existe).
func (h *HistoricoConexoes) RecentesDoPool(pool string) []Conexao {
	h.mu.Lock()
	defer h.mu.Unlock()
	return invertida(h.porPool[pool])
}

// Esquece apaga o histórico do pool, quando o controlador o libera.
func (h *HistoricoConexoes) Esquece(pool string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	delete(h.porPool, pool)
}

func invertida(lista []Conexao) []Conexao {
	copia := make([]Conexao, len(lista))
	copy(copia, lista)
	for i, j := 0, len(copia)-1; i < j; i, j = i+1, j-1 {
		copia[i], copia[j] = copia[j], copia[i]
	}
	return copia
}
