package main

import (
	"bytes"
	"log"
	"net"
	"strings"
	"testing"
	"time"
)

// O log do balanceador nunca pode trazer o token: ele é a credencial do
// operador. Cobre token desconhecido (recusado) e pool já removido.
func TestLogDoBalanceadorNaoVazaToken(t *testing.T) {
	var saida bytes.Buffer
	antigo := log.Writer()
	log.SetOutput(&saida)
	t.Cleanup(func() { log.SetOutput(antigo) })

	const token = "token-secreto-do-operador"
	gerenciador := NovoGerenciadorPools()

	servidor, cliente := net.Pipe()
	defer cliente.Close()
	go func() {
		cliente.SetDeadline(time.Now().Add(3 * time.Second))
		cliente.Write([]byte{5, 1, 2})
		buf := make([]byte, 2)
		cliente.Read(buf)
		auth := append([]byte{1, byte(len(token))}, token...)
		auth = append(auth, 1, 'x')
		cliente.Write(auth)
		cliente.Read(make([]byte, 2))
	}()
	atendeCliente(servidor, gerenciador, time.Second, nil, nil)

	if strings.Contains(saida.String(), token) {
		t.Fatalf("o log vazou o token: %q", saida.String())
	}
	if saida.Len() == 0 {
		t.Fatal("esperava uma linha de log sobre a recusa")
	}
}
