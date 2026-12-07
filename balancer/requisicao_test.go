package main

import (
	"net"
	"testing"
)

// Destino IPv6 precisa sair com colchetes ("[::1]:443"), senão
// net.SplitHostPort em conectaViaSocks5 recusa com "too many colons".
func TestLeRequisicaoConnectIPv6(t *testing.T) {
	cliente, servidor := net.Pipe()
	defer cliente.Close()
	defer servidor.Close()

	ip := net.ParseIP("2600:1901:0:b2bd::").To16()
	pedido := append([]byte{socks5Versao, comandoConnect, 0x00, tipoIPv6}, ip...)
	pedido = append(pedido, 0x01, 0xbb) // porta 443
	go cliente.Write(pedido)

	destino, err := leRequisicaoConnect(servidor)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := net.SplitHostPort(destino); err != nil {
		t.Fatalf("destino %q não é host:porta válido: %v", destino, err)
	}
	if destino != "[2600:1901:0:b2bd::]:443" {
		t.Fatalf("destino inesperado: %q", destino)
	}
}
