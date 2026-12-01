package main

import (
	"fmt"
	"net"
	"sync"
	"time"
)

// PoolOperador é o pool de gateways de um operador (chave = token) e,
// opcionalmente, o listener da porta dedicada daquele pool.
type PoolOperador struct {
	Pool     *Pool
	Porta    string
	listener net.Listener
}

// GerenciadorPools guarda o pool de cada operador autenticado (token ->
// pool) e abre/fecha o listener da porta dedicada de cada um conforme o
// controlador sincroniza (PUT /pools/{token}) ou libera (DELETE
// /pools/{token}) um pool. Não existe mais um pool padrão/anônimo: sem
// token sincronizado, não há pool nenhum.
type GerenciadorPools struct {
	mu    sync.RWMutex
	pools map[string]*PoolOperador

	timeoutConexao time.Duration
	historico      *HistoricoConexoes
	metricas       *Metricas
}

func NovoGerenciadorPools(timeoutConexao time.Duration, historico *HistoricoConexoes, metricas *Metricas) *GerenciadorPools {
	return &GerenciadorPools{
		pools:          map[string]*PoolOperador{},
		timeoutConexao: timeoutConexao,
		historico:      historico,
		metricas:       metricas,
	}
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

// Sincroniza cria o pool do token se ainda não existir, atualiza sua lista
// de gateways, e garante que a porta dedicada (se pedida) esteja
// escutando. Chamado pelo controlador via PUT /pools/{token}, tanto na
// criação do pool quanto em toda promoção/rotação depois.
func (g *GerenciadorPools) Sincroniza(token string, enderecos []string, porta string) error {
	g.mu.Lock()
	po, existe := g.pools[token]
	if !existe {
		po = &PoolOperador{Pool: NovoPool(enderecos)}
		g.pools[token] = po
	} else {
		po.Pool.DefineGateways(enderecos)
	}
	precisaAbrir := porta != "" && po.listener == nil
	po.Porta = porta
	g.mu.Unlock()

	if precisaAbrir {
		return g.abrePortaDedicada(po, porta)
	}
	return nil
}

func (g *GerenciadorPools) abrePortaDedicada(po *PoolOperador, porta string) error {
	ln, err := net.Listen("tcp", ":"+porta)
	if err != nil {
		return fmt.Errorf("escutar porta dedicada %s: %w", porta, err)
	}
	g.mu.Lock()
	po.listener = ln
	g.mu.Unlock()

	go func() {
		for {
			conexao, err := ln.Accept()
			if err != nil {
				return // listener fechado em Remove, sai sem logar erro
			}
			go atendeClienteSemAuth(conexao, po.Pool, g.timeoutConexao, g.historico, g.metricas)
		}
	}()
	return nil
}

// Remove fecha a porta dedicada (se houver) e tira o pool do token da
// rotação, chamado quando o controlador libera o pool (DELETE
// /pools/{token}).
func (g *GerenciadorPools) Remove(token string) {
	g.mu.Lock()
	po, existe := g.pools[token]
	if existe {
		delete(g.pools, token)
	}
	g.mu.Unlock()
	if existe && po.listener != nil {
		po.listener.Close()
	}
}
