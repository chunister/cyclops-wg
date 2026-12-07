package main

import "sync"

// PoolOperador é o pool de gateways de um operador (chave = token).
type PoolOperador struct {
	Pool *Pool
}

// GerenciadorPools guarda o pool de cada operador autenticado (token ->
// pool) conforme o controlador sincroniza (PUT /pools/{token}) ou libera
// (DELETE /pools/{token}) um pool. Não existe mais um pool padrão/anônimo:
// sem token sincronizado, não há pool nenhum. Todo acesso ao proxy passa
// pela porta compartilhada, que exige o token.
type GerenciadorPools struct {
	mu    sync.RWMutex
	pools map[string]*PoolOperador
}

func NovoGerenciadorPools() *GerenciadorPools {
	return &GerenciadorPools{pools: map[string]*PoolOperador{}}
}

// Pool devolve o pool do token, ou nil se não houver (token desconhecido
// ou pool já liberado).
func (g *GerenciadorPools) Pool(token string) *Pool {
	g.mu.RLock()
	defer g.mu.RUnlock()
	if po, ok := g.pools[token]; ok {
		return po.Pool
	}
	return nil
}

// Pools devolve uma cópia da lista de pools atuais, pro health check de
// fundo testar todos sem segurar o mutex durante os testes de rede.
func (g *GerenciadorPools) Pools() []*Pool {
	g.mu.RLock()
	defer g.mu.RUnlock()
	lista := make([]*Pool, 0, len(g.pools))
	for _, po := range g.pools {
		lista = append(lista, po.Pool)
	}
	return lista
}

// Todos devolve, pra GET /status, os gateways de cada pool por token.
func (g *GerenciadorPools) Todos() map[string][]*Gateway {
	g.mu.RLock()
	defer g.mu.RUnlock()
	resultado := make(map[string][]*Gateway, len(g.pools))
	for token, po := range g.pools {
		resultado[token] = po.Pool.Todos()
	}
	return resultado
}

// Sincroniza cria o pool do token se ainda não existir e atualiza sua
// lista de gateways e o IP de saída de cada um (ipsSaida pode ser nil).
// Chamado pelo controlador via PUT /pools/{token}, tanto na criação do pool
// quanto em toda promoção/rotação depois.
func (g *GerenciadorPools) Sincroniza(token string, enderecos []string, ipsSaida map[string]string) {
	g.mu.Lock()
	defer g.mu.Unlock()
	po, existe := g.pools[token]
	if existe {
		po.Pool.DefineGateways(enderecos)
	} else {
		po = &PoolOperador{Pool: NovoPool(enderecos)}
		po.Pool.id = idDoPool(token)
		g.pools[token] = po
	}
	po.Pool.DefineIPsSaida(ipsSaida)
}

// Remove tira o pool do token da rotação, chamado quando o controlador
// libera o pool (DELETE /pools/{token}).
func (g *GerenciadorPools) Remove(token string) {
	g.mu.Lock()
	defer g.mu.Unlock()
	delete(g.pools, token)
}
