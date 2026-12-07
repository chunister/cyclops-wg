package main

import (
	"sync"
	"sync/atomic"
)

// Gateway é um upstream SOCKS5: um gateway WireGuard do cyclops-wg.
type Gateway struct {
	Addr string // host:porta do SOCKS5 do gateway

	mu      sync.Mutex
	healthy bool
	fails   int
}

func (g *Gateway) isHealthy() bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.healthy
}

// marcaFalha registra uma falha. Depois de atingir o limite, o gateway sai da rotação.
func (g *Gateway) marcaFalha(limite int) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.fails++
	if g.fails >= limite {
		g.healthy = false
	}
}

// marcaOk zera as falhas e devolve o gateway à rotação.
func (g *Gateway) marcaOk() {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.fails = 0
	g.healthy = true
}

// Pool escolhe um gateway saudável por conexão, em round-robin.
type Pool struct {
	mu       sync.Mutex
	gateways []*Gateway
	proximo  int

	id       string            // idDoPool(token), pra registrar de qual pool é cada conexão
	ipsSaida map[string]string // endereço do gateway -> IP de saída, informado pelo controlador

	// Totais de bytes só deste pool, pro operador ver o tráfego dele.
	bytesUpload   atomic.Int64
	bytesDownload atomic.Int64
}

// DefineIPsSaida troca o mapa endereço do gateway -> IP de saída. O
// controlador manda isso junto com a lista de gateways; o balanceador só o
// grava em cada conexão no momento em que ela acontece.
func (p *Pool) DefineIPsSaida(ips map[string]string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	copia := make(map[string]string, len(ips))
	for addr, ip := range ips {
		copia[addr] = ip
	}
	p.ipsSaida = copia
}

// IPSaidaDe devolve o IP de saída do gateway de endereço addr, ou "" se o
// controlador não informou.
func (p *Pool) IPSaidaDe(addr string) string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.ipsSaida[addr]
}

// Totais devolve os bytes enviados (upload) e recebidos (download) por este
// pool desde que ele foi criado.
func (p *Pool) Totais() (upload, download int64) {
	return p.bytesUpload.Load(), p.bytesDownload.Load()
}

func NovoPool(enderecos []string) *Pool {
	p := &Pool{}
	for _, end := range enderecos {
		p.gateways = append(p.gateways, &Gateway{Addr: end, healthy: true})
	}
	return p
}

// Escolhe o próximo gateway saudável. Devolve nil se nenhum estiver de pé.
func (p *Pool) Escolhe() *Gateway {
	p.mu.Lock()
	defer p.mu.Unlock()

	n := len(p.gateways)
	if n == 0 {
		return nil
	}
	for i := 0; i < n; i++ {
		g := p.gateways[p.proximo%n]
		p.proximo++
		if g.isHealthy() {
			return g
		}
	}
	return nil
}

// Espia devolve o gateway que a próxima chamada de Escolhe escolheria, sem
// de fato avançar o round-robin (não mexe em p.proximo). Serve pra quem
// quer saber com antecedência qual IP de saída vai atender a próxima
// conexão, sem gastar uma vez do rodízio só de consulta. Só é uma previsão
// confiável se nenhuma outra conexão entrar entre a consulta e o uso real:
// com mais de um cliente batendo no proxy ao mesmo tempo, outra conexão
// pode consumir essa vez do rodízio antes da sua.
func (p *Pool) Espia() *Gateway {
	p.mu.Lock()
	defer p.mu.Unlock()

	n := len(p.gateways)
	if n == 0 {
		return nil
	}
	cursor := p.proximo
	for i := 0; i < n; i++ {
		g := p.gateways[cursor%n]
		cursor++
		if g.isHealthy() {
			return g
		}
	}
	return nil
}

func (p *Pool) Todos() []*Gateway {
	p.mu.Lock()
	defer p.mu.Unlock()
	copia := make([]*Gateway, len(p.gateways))
	copy(copia, p.gateways)
	return copia
}

// DefineGateways troca a lista de gateways ativos. Um endereço que já
// existia mantém seu estado de saúde; um endereço novo entra como saudável.
// Usado pelo controlador para promover uma reserva sem reiniciar o balanceador.
func (p *Pool) DefineGateways(enderecos []string) {
	p.mu.Lock()
	defer p.mu.Unlock()

	existentes := make(map[string]*Gateway, len(p.gateways))
	for _, g := range p.gateways {
		existentes[g.Addr] = g
	}

	var novaLista []*Gateway
	for _, end := range enderecos {
		if g, ok := existentes[end]; ok {
			novaLista = append(novaLista, g)
		} else {
			novaLista = append(novaLista, &Gateway{Addr: end, healthy: true})
		}
	}
	p.gateways = novaLista
	p.proximo = 0
}
