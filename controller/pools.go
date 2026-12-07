package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"time"
)

// portaDedicadaBase e portaDedicadaQtde definem o range de portas SOCKS5
// dedicadas (uma por pool, só se pedida em POST /pools) que o balanceador
// pode abrir sob demanda. Têm que bater com o range publicado em
// CriaBalanceador (docker.go): uma porta aberta no balanceador que não
// esteja publicada no host não chega a lugar nenhum.
const (
	portaDedicadaBase = 11080
	portaDedicadaQtde = 50 // 11080-11129
)

var (
	errPoolJaExiste = errors.New("pool já existe para este token; libere com DELETE /pools/me antes de criar outro")
	errPoolCeiling  = errors.New("capacidade máxima de containers atingida; tente de novo mais tarde ou peça um pool menor")
)

// PoolOperador é o conjunto de gateways (ativos + reservas) de um único
// operador, identificado pelo token usado em POST /pools. Substitui o pool
// único e fixo de antes: cada operador tem o seu, criado sob demanda e
// liberado quando quiser (DELETE /pools/me).
type PoolOperador struct {
	Operador      string
	Slots         []*Slot
	PortaDedicada string // "" se este pool não tem porta dedicada própria
	CriadoEm      time.Time
	Rotacionando  bool
}

// usadosGlobais lista os servidores em uso por QUALQUER pool agora, pra
// Escolhe não repetir um servidor que já está servindo outro operador.
func (c *Controlador) usadosGlobais() map[string]bool {
	usados := map[string]bool{}
	for _, pool := range c.pools {
		for _, s := range pool.Slots {
			usados[s.Servidor] = true
		}
	}
	return usados
}

// totalContainers soma o número de slots (ativos + reservas) de todos os
// pools, pra comparar com MaxGateways antes de criar um pool novo.
func (c *Controlador) totalContainers() int {
	total := 0
	for _, pool := range c.pools {
		total += len(pool.Slots)
	}
	return total
}

// proximoNomeGateway devolve o próximo nome de container de gateway, nunca
// reaproveitado mesmo depois que um pool é liberado: evita qualquer
// confusão em log/debug entre um gateway antigo removido e um novo que por
// acaso herdasse o mesmo número.
func (c *Controlador) proximoNomeGateway() string {
	c.proximoNumero++
	return fmt.Sprintf("cyclops-gw-%d", c.proximoNumero)
}

// proximaPortaDedicada devolve a próxima porta livre do range reservado
// pra portas dedicadas, ou "" se o range inteiro já estiver em uso.
func (c *Controlador) proximaPortaDedicada() string {
	emUso := map[string]bool{}
	for _, pool := range c.pools {
		if pool.PortaDedicada != "" {
			emUso[pool.PortaDedicada] = true
		}
	}
	for i := 0; i < portaDedicadaQtde; i++ {
		porta := fmt.Sprintf("%d", portaDedicadaBase+i)
		if !emUso[porta] {
			return porta
		}
	}
	return ""
}

// removeContainers derruba os containers dos slots dados, usado tanto pra
// liberar um pool de verdade quanto pra desfazer uma criação que falhou no
// meio do caminho.
func (c *Controlador) removeContainers(ctx context.Context, slots []*Slot) {
	for _, s := range slots {
		c.docker.RemoveSeExistir(ctx, s.Nome)
	}
}

// CriaPool sobe um pool novo pro token: tamanho gateways ativos mais
// cfg.SparePerPool reservas, cada um com seu próprio túnel WireGuard,
// criados agora (não pré-aquecidos como o antigo GATEWAY_COUNT do boot). Só
// devolve depois que o balanceador já está sincronizado com a lista de
// ativos — por isso pode levar alguns segundos. Em caso de erro no meio do
// caminho, remove os containers já criados pra não deixar nada pra trás.
func (c *Controlador) CriaPool(ctx context.Context, token, operador string, tamanho int, comPortaDedicada bool) (*PoolOperador, error) {
	c.mu.Lock()
	if _, existe := c.pools[token]; existe {
		c.mu.Unlock()
		return nil, errPoolJaExiste
	}
	precisa := tamanho + c.cfg.SparePerPool
	if c.totalContainers()+precisa > c.cfg.MaxGateways {
		c.mu.Unlock()
		log.Print(T("log_pool_ceiling_reached", operador, precisa, c.cfg.MaxGateways))
		return nil, errPoolCeiling
	}
	var porta string
	if comPortaDedicada {
		porta = c.proximaPortaDedicada()
		if porta == "" {
			c.mu.Unlock()
			return nil, fmt.Errorf("nenhuma porta dedicada livre no momento")
		}
	}
	usados := c.usadosGlobais()
	var nomes []string
	for i := 0; i < precisa; i++ {
		nomes = append(nomes, c.proximoNomeGateway())
	}
	c.mu.Unlock()

	pool := &PoolOperador{Operador: operador, PortaDedicada: porta, CriadoEm: time.Now()}
	for i, nome := range nomes {
		servidor, err := Escolhe(c.catalogo, usados, c.cooldown, time.Duration(c.cfg.ServerCooldown)*time.Second, c.latencia, c.cfg.LatencyTopServers)
		if err != nil {
			c.removeContainers(ctx, pool.Slots)
			return nil, fmt.Errorf("sem servidor livre pra montar o pool: %w", err)
		}
		usados[servidor] = true

		log.Print(T("log_bringing_up_gateway", nome, servidor))
		if err := c.docker.CriaGateway(ctx, nome, servidor); err != nil {
			c.removeContainers(ctx, pool.Slots)
			return nil, fmt.Errorf("criar %s: %w", nome, err)
		}
		papel := papelAtivo
		if i >= tamanho {
			papel = papelReserva
		}
		pool.Slots = append(pool.Slots, &Slot{Nome: nome, Servidor: servidor, Papel: papel, Operador: operador, UltimaTroca: time.Now()})
	}

	log.Print(T("log_waiting_tunnels"))
	time.Sleep(10 * time.Second)
	for _, s := range pool.Slots {
		ip, err := c.docker.IPNaRede(ctx, s.Nome)
		if err != nil {
			log.Print(T("log_no_ip_yet", s.Nome, err))
			continue
		}
		s.IP = ip
		if saida, err := buscaIPSaida(ip+":1090", 8*time.Second); err == nil {
			s.IPSaida = saida
		} else {
			log.Print(T("log_exit_ip_lookup_failed", s.Nome, err))
		}
	}

	if err := c.publicaPool(token, pool); err != nil {
		c.removeContainers(ctx, pool.Slots)
		return nil, fmt.Errorf("sincronizar balanceador: %w", err)
	}

	c.mu.Lock()
	c.pools[token] = pool
	c.mu.Unlock()
	log.Print(T("log_pool_created", operador, tamanho, c.cfg.SparePerPool))
	return pool, nil
}

// publicaPool manda ao balanceador a lista atual de IP:1090 dos ativos
// deste pool, e a porta dedicada (se houver).
func (c *Controlador) publicaPool(token string, pool *PoolOperador) error {
	var enderecos []string
	for _, s := range pool.Slots {
		if s.Papel == papelAtivo && s.IP != "" {
			enderecos = append(enderecos, s.IP+":1090")
		}
	}
	return SincronizaPoolBalanceador(c.cfg.BalancerAddr, token, enderecos, pool.PortaDedicada, c.cfg.InternalToken)
}

// RemovePool libera o pool do token: remove os containers, e tira o pool
// (e a porta dedicada, se houver) do balanceador.
func (c *Controlador) RemovePool(ctx context.Context, token string) error {
	c.mu.Lock()
	pool, ok := c.pools[token]
	if !ok {
		c.mu.Unlock()
		return fmt.Errorf("nenhum pool para este token")
	}
	delete(c.pools, token)
	c.mu.Unlock()

	c.removeContainers(ctx, pool.Slots)
	if err := RemovePoolBalanceador(c.cfg.BalancerAddr, token, c.cfg.InternalToken); err != nil {
		log.Print(T("log_balancer_update_failed", err))
	}
	log.Print(T("log_pool_removed", pool.Operador))
	return nil
}

// RotacionaPool troca o servidor de todos os slots de um único pool, igual
// rotacionaTodos faz pra todos os pools de uma vez. Usada por POST
// /pools/me/rotate.
func (c *Controlador) RotacionaPool(ctx context.Context, token string) error {
	c.mu.Lock()
	pool, ok := c.pools[token]
	if !ok {
		c.mu.Unlock()
		return fmt.Errorf("nenhum pool para este token")
	}
	if pool.Rotacionando {
		c.mu.Unlock()
		return fmt.Errorf("rotação deste pool já em andamento")
	}
	pool.Rotacionando = true
	slots := append([]*Slot{}, pool.Slots...)
	for _, s := range slots {
		s.EmReparo = true
	}
	c.mu.Unlock()

	for _, s := range slots {
		c.reequilibraServidor(ctx, s)
	}

	c.mu.Lock()
	for _, s := range slots {
		s.EmReparo = false
	}
	pool.Rotacionando = false
	c.mu.Unlock()
	return nil
}

// cicloDeReconciliacao testa todos os slots de todos os pools e promove uma
// reserva saudável no lugar de qualquer ativo doente, pool por pool.
func (c *Controlador) cicloDeReconciliacao(ctx context.Context) {
	c.mu.Lock()
	pools := make(map[string]*PoolOperador, len(c.pools))
	for token, p := range c.pools {
		pools[token] = p
	}
	c.mu.Unlock()

	for token, pool := range pools {
		c.reconciliaPool(ctx, token, pool)
	}
}

func (c *Controlador) reconciliaPool(ctx context.Context, token string, pool *PoolOperador) {
	c.mu.Lock()
	slots := append([]*Slot{}, pool.Slots...)
	c.mu.Unlock()

	for _, s := range slots {
		if s.IP == "" {
			ip, err := c.docker.IPNaRede(ctx, s.Nome)
			if err != nil {
				continue
			}
			s.IP = ip
		}
		duracao, err := testaGateway(s.IP+":1090", c.cfg.HealthTarget, time.Duration(c.cfg.DialTimeout)*time.Second)
		c.mu.Lock()
		if err != nil {
			s.Falhas++
			s.DegradadoDesde = time.Time{}
			log.Print(T("log_health_check_failed", s.Nome, s.Papel, s.Falhas, err))
		} else {
			s.Falhas = 0
			s.PingMs = duracao.Milliseconds()
			if s.PingMs >= limiarPingRuimMs {
				if s.DegradadoDesde.IsZero() {
					s.DegradadoDesde = time.Now()
				}
			} else {
				s.DegradadoDesde = time.Time{}
			}
		}
		c.mu.Unlock()
	}

	c.promoveSeNecessarioPool(ctx, token, pool)
	c.curaReservasDoentesPool(ctx, pool)
}

// curaReservasDoentesPool é a versão por-pool de curaReservasDoentes: pega
// qualquer reserva deste pool que acumulou HEALTH_FAILS falhas e manda
// reiniciar e trocar de servidor em segundo plano.
func (c *Controlador) curaReservasDoentesPool(ctx context.Context, pool *PoolOperador) {
	c.mu.Lock()
	var doentes []*Slot
	for _, s := range pool.Slots {
		if s.Papel == papelReserva && s.Falhas >= c.cfg.HealthFails && !s.EmReparo {
			s.EmReparo = true
			s.Falhas = 0
			doentes = append(doentes, s)
		}
	}
	c.mu.Unlock()

	for _, s := range doentes {
		go func(s *Slot) {
			c.reequilibraServidor(ctx, s)
			c.mu.Lock()
			s.EmReparo = false
			c.mu.Unlock()
		}(s)
	}
}

// promoveSeNecessarioPool é a versão por-pool de promoveSeNecessario:
// promove uma reserva saudável deste pool no lugar de um ativo que falhou
// HealthFails vezes seguidas, ou que está degradado (ping alto) há mais de
// DegradedPromoteAfter segundos mesmo sem falha de verdade.
func (c *Controlador) promoveSeNecessarioPool(ctx context.Context, token string, pool *PoolOperador) {
	c.mu.Lock()
	var doente *Slot
	var reservaBoa *Slot
	degradadoDemais := false
	for _, s := range pool.Slots {
		if s.Papel == papelAtivo && doente == nil {
			falhou := s.Falhas >= c.cfg.HealthFails
			degradado := c.cfg.DegradedPromoteAfter > 0 && !s.DegradadoDesde.IsZero() &&
				time.Since(s.DegradadoDesde) >= time.Duration(c.cfg.DegradedPromoteAfter)*time.Second
			if falhou || degradado {
				doente = s
				degradadoDemais = !falhou && degradado
			}
		}
		if s.Papel == papelReserva && s.Falhas == 0 && !s.EmReparo && reservaBoa == nil {
			reservaBoa = s
		}
	}
	if doente == nil {
		c.mu.Unlock()
		return
	}
	if degradadoDemais {
		log.Print(T("log_degraded_too_long", doente.Nome, c.cfg.DegradedPromoteAfter))
	}
	if reservaBoa == nil {
		c.mu.Unlock()
		log.Print(T("log_sick_no_spare", doente.Nome))
		if err := c.docker.ReiniciaGateway(ctx, doente.Nome); err != nil {
			log.Print(T("log_restart_failed", doente.Nome, err))
		}
		return
	}

	doente.DegradadoDesde = time.Time{}
	log.Print(T("log_promoting", reservaBoa.Nome, doente.Nome))
	doente.Papel = papelReserva
	reservaBoa.Papel = papelAtivo
	doente.Falhas = 0
	doente.EmReparo = true
	c.mu.Unlock()

	if err := c.publicaPool(token, pool); err != nil {
		log.Print(T("log_balancer_update_failed", err))
	}

	go func() {
		c.reequilibraServidor(ctx, doente)
		c.mu.Lock()
		doente.EmReparo = false
		c.mu.Unlock()
	}()
}

// rotacionaTodos troca o servidor de todos os slots de todos os pools de
// uma vez, não só dos que falharam, pra variar o conjunto de IPs de saída
// mesmo sem queda. Marca todos como EmReparo durante a troca pra
// promoveSeNecessarioPool não tentar promover ninguém no meio da operação,
// e ignora um novo pedido se uma rotação global já estiver em andamento.
func (c *Controlador) rotacionaTodos(ctx context.Context) {
	c.mu.Lock()
	if c.rotacionando {
		c.mu.Unlock()
		log.Print(T("log_rotation_already_running"))
		return
	}
	c.rotacionando = true
	var slots []*Slot
	for _, pool := range c.pools {
		slots = append(slots, pool.Slots...)
	}
	for _, s := range slots {
		s.EmReparo = true
	}
	c.mu.Unlock()

	log.Print(T("log_rotation_start", len(slots)))
	for _, s := range slots {
		c.reequilibraServidor(ctx, s)
	}
	log.Print(T("log_rotation_done"))

	c.mu.Lock()
	for _, s := range slots {
		s.EmReparo = false
	}
	c.rotacionando = false
	c.mu.Unlock()
}

// reequilibraServidor troca o servidor do slot que acabou de virar reserva
// (ou de qualquer slot numa rotação completa), em segundo plano, excluindo
// os servidores em uso por qualquer slot de qualquer pool (não só o do
// próprio slot) da escolha do próximo.
func (c *Controlador) reequilibraServidor(ctx context.Context, s *Slot) {
	c.mu.Lock()
	usados := map[string]bool{}
	for _, pool := range c.pools {
		for _, outro := range pool.Slots {
			if outro != s {
				usados[outro.Servidor] = true
			}
		}
	}
	c.mu.Unlock()

	novoServidor, err := Escolhe(c.catalogo, usados, c.cooldown, time.Duration(c.cfg.ServerCooldown)*time.Second, c.latencia, c.cfg.LatencyTopServers)
	if err != nil {
		log.Print(T("log_no_free_server", s.Nome, err))
		return
	}

	rodando, err := c.docker.EstaRodando(ctx, s.Nome)
	if err != nil {
		log.Print(T("log_running_check_failed", s.Nome, err))
		return
	}
	if !rodando {
		log.Print(T("log_not_running_restarting", s.Nome))
		if err := c.docker.ReiniciaGateway(ctx, s.Nome); err != nil {
			log.Print(T("log_restart_failed", s.Nome, err))
			return
		}
		if !esperaContainerRodando(ctx, c.docker, s.Nome, 30*time.Second) {
			log.Print(T("log_not_running_in_time", s.Nome))
			return
		}
	}

	var trocaErr error
	for tentativa := 1; tentativa <= 5; tentativa++ {
		trocaErr = c.docker.TrocaServidor(ctx, s.Nome, novoServidor, 30*time.Second)
		if trocaErr == nil {
			break
		}
		time.Sleep(3 * time.Second)
	}
	if trocaErr != nil {
		log.Print(T("log_switch_server_failed", s.Nome, trocaErr))
		return
	}

	c.mu.Lock()
	s.Servidor = novoServidor
	s.UltimaTroca = time.Now()
	c.mu.Unlock()
	log.Print(T("log_now_points_to", s.Nome, novoServidor))

	if saida, err := buscaIPSaida(s.IP+":1090", 8*time.Second); err == nil {
		c.mu.Lock()
		s.IPSaida = saida
		c.mu.Unlock()
	} else {
		log.Print(T("log_new_exit_ip_lookup_failed", s.Nome, err))
	}
}
