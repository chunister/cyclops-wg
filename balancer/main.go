// cyclops-wg balancer: um ponto de entrada SOCKS5 que distribui as conexões
// entre os gateways WireGuard de cada pool, pulando os que estiverem fora
// do ar. Não existe mais um pool único no boot: cada pool nasce quando o
// controlador sincroniza um token (PUT /pools/{token}), sob demanda.
package main

import (
	"log"
	"net"
	"os"
	"strconv"
	"strings"
	"time"
)

func main() {
	intervalo := time.Duration(envInt("HEALTH_INTERVAL", 15)) * time.Second
	limiteFalhas := envInt("HEALTH_FAILS", 3)
	alvoVerificacao := env("HEALTH_TARGET", "1.1.1.1:443")
	timeoutConexao := time.Duration(envInt("DIAL_TIMEOUT", 10)) * time.Second

	historico := NovoHistorico(envInt("CONN_HISTORY", 20))
	metricas := NovoMetricas()
	gerenciador := NovoGerenciadorPools(timeoutConexao, historico, metricas)

	// BOOTSTRAP_TOKEN + GATEWAYS existem só para o docker-compose.yml de
	// teste rápido (sem controlador nenhum no ar pra chamar PUT
	// /pools/{token}): cria um único pool já na subida, pro token dado.
	// Continua exigindo usuário/senha SOCKS5 igual qualquer outro pool —
	// não é um pool anônimo, só um jeito de pré-cadastrar um token fixo
	// sem precisar de uma chamada HTTP separada.
	if bootstrapToken := env("BOOTSTRAP_TOKEN", ""); bootstrapToken != "" {
		if enderecos := dividePorVirgula(env("GATEWAYS", "")); len(enderecos) > 0 {
			if err := gerenciador.Sincroniza(bootstrapToken, enderecos, ""); err != nil {
				log.Printf("BOOTSTRAP_TOKEN: %v", err)
			}
		}
	}

	go rodaVerificacoes(gerenciador, intervalo, limiteFalhas, alvoVerificacao, timeoutConexao)

	if porta := env("API_PORT", ""); porta != "" {
		segredo := env("INTERNAL_TOKEN", "")
		if segredo == "" {
			log.Print("INTERNAL_TOKEN não definido: a API do balanceador fica só de leitura (PUT/DELETE /pools recusados)")
		}
		serveStatus(gerenciador, historico, metricas, ":"+porta, segredo)
	}

	escuta := ":" + env("SOCKS_PORT", "1080")
	ln, err := net.Listen("tcp", escuta)
	if err != nil {
		log.Fatalf("não consegui escutar em %s: %v", escuta, err)
	}
	log.Printf("balanceador SOCKS5 em %s, esperando pools via PUT /pools/{token}", escuta)

	for {
		conn, err := ln.Accept()
		if err != nil {
			log.Printf("erro ao aceitar conexão: %v", err)
			continue
		}
		go atendeCliente(conn, gerenciador, timeoutConexao, historico, metricas)
	}
}

func env(chave, padrao string) string {
	if v := os.Getenv(chave); v != "" {
		return v
	}
	return padrao
}

func envInt(chave string, padrao int) int {
	v := os.Getenv(chave)
	if v == "" {
		return padrao
	}
	n, err := strconv.Atoi(v)
	if err != nil {
		log.Printf("valor inválido em %s=%q, usando %d", chave, v, padrao)
		return padrao
	}
	return n
}

func dividePorVirgula(s string) []string {
	if s == "" {
		return nil
	}
	partes := strings.Split(s, ",")
	var resultado []string
	for _, p := range partes {
		p = strings.TrimSpace(p)
		if p != "" {
			resultado = append(resultado, p)
		}
	}
	return resultado
}
