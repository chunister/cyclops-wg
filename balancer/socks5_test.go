package main

import (
	"io"
	"net"
	"testing"
	"time"
)

// gatewayFalso é um SOCKS5 mínimo sem autenticação, como o microsocks de
// um gateway: aceita qualquer CONNECT e devolve em eco o que receber.
func gatewayFalso(t *testing.T) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go func(c net.Conn) {
				defer c.Close()
				cab := make([]byte, 3)
				if _, err := io.ReadFull(c, cab); err != nil { // VER, NMETHODS, METHOD
					return
				}
				c.Write([]byte{5, 0})
				req := make([]byte, 5) // VER CMD RSV ATYP LEN
				if _, err := io.ReadFull(c, req); err != nil {
					return
				}
				io.ReadFull(c, make([]byte, int(req[4])+2)) // host + porta
				c.Write([]byte{5, 0, 0, 1, 0, 0, 0, 0, 0, 0})
				io.Copy(c, c)
			}(c)
		}
	}()
	return ln.Addr().String()
}

// clienteSocks5 conecta no balanceador com usuário=token e pede um CONNECT.
func clienteSocks5(t *testing.T, enderecoBalanceador, token, destino string) net.Conn {
	t.Helper()
	c, err := net.DialTimeout("tcp", enderecoBalanceador, time.Second)
	if err != nil {
		t.Fatal(err)
	}
	c.SetDeadline(time.Now().Add(3 * time.Second))
	c.Write([]byte{5, 1, 2})
	if _, err := io.ReadFull(c, make([]byte, 2)); err != nil {
		t.Fatalf("resposta de método: %v", err)
	}
	auth := append([]byte{1, byte(len(token))}, token...)
	auth = append(auth, 1, 'x')
	c.Write(auth)
	resp := make([]byte, 2)
	if _, err := io.ReadFull(c, resp); err != nil || resp[1] != 0 {
		t.Fatalf("autenticação recusada: %v %v", resp, err)
	}
	host, _, _ := net.SplitHostPort(destino)
	req := append([]byte{5, 1, 0, 3, byte(len(host))}, host...)
	req = append(req, 0, 80)
	c.Write(req)
	if _, err := io.ReadFull(c, make([]byte, 10)); err != nil {
		t.Fatalf("resposta do CONNECT: %v", err)
	}
	return c
}

// Ponta a ponta: uma conexão real pelo balanceador sai registrada com o
// pool dono dela e com o IP de saída do gateway que a atendeu, e os bytes
// entram nos totais daquele pool, sem aparecer nos de outro.
func TestRepasseRegistraPoolIPDeSaidaEBytesPorPool(t *testing.T) {
	gw := gatewayFalso(t)
	historico := NovoHistorico(10)
	metricas := NovoMetricas()
	g := NovoGerenciadorPools()
	g.Sincroniza("token-da-ana", []string{gw}, map[string]string{gw: "203.0.113.9"})
	g.Sincroniza("token-do-bruno", []string{gw}, map[string]string{gw: "198.51.100.7"})

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go atendeCliente(c, g, time.Second, historico, metricas)
		}
	}()

	c := clienteSocks5(t, ln.Addr().String(), "token-da-ana", "alvo.test:80")
	c.Write([]byte("ola mundo"))
	eco := make([]byte, 9)
	if _, err := io.ReadFull(c, eco); err != nil || string(eco) != "ola mundo" {
		t.Fatalf("eco = %q, %v", eco, err)
	}
	c.Close()

	ana := idDoPool("token-da-ana")
	var conexoes []Conexao
	for i := 0; i < 50 && len(conexoes) == 0; i++ {
		conexoes = historico.RecentesDoPool(ana)
		time.Sleep(20 * time.Millisecond)
	}
	if len(conexoes) != 1 {
		t.Fatalf("esperava 1 conexão da ana, vieram %d", len(conexoes))
	}
	if conexoes[0].Pool != ana || conexoes[0].IPSaida != "203.0.113.9" || conexoes[0].Destino != "alvo.test:80" {
		t.Fatalf("conexão da ana registrada errada: %+v", conexoes[0])
	}
	if got := historico.RecentesDoPool(idDoPool("token-do-bruno")); len(got) != 0 {
		t.Fatalf("a conexão da ana apareceu no pool do bruno: %+v", got)
	}

	var up, down int64
	for i := 0; i < 50 && (up < 9 || down < 9); i++ {
		up, down = g.Pool("token-da-ana").Totais()
		time.Sleep(20 * time.Millisecond)
	}
	if up < 9 || down < 9 {
		t.Fatalf("totais da ana: up=%d down=%d, esperava pelo menos 9 de cada", up, down)
	}
	if bu, bd := g.Pool("token-do-bruno").Totais(); bu != 0 || bd != 0 {
		t.Fatalf("o tráfego da ana vazou pro bruno: up=%d down=%d", bu, bd)
	}
	if gu, gd := metricas.Totais(); gu < 9 || gd < 9 {
		t.Fatalf("o total global também deveria contar: up=%d down=%d", gu, gd)
	}
}
