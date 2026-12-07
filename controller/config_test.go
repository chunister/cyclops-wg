package main

import (
	"reflect"
	"testing"
)

// Seguro por padrão: sem configuração nenhuma, o proxy e a API do
// controlador escutam só em 127.0.0.1. Quem acessa por VPN ou túnel SSH
// não precisa de mais que isso, e abrir pra rede é uma escolha explícita.
func TestConfigPadraoEscutaSoEmLocalhost(t *testing.T) {
	t.Setenv("SOCKS_BIND_IP", "")
	t.Setenv("CONTROLLER_BIND_IP", "")
	cfg := carregaConfig()

	if cfg.SocksBindIP != "127.0.0.1" {
		t.Errorf("SocksBindIP padrão = %q, esperava 127.0.0.1", cfg.SocksBindIP)
	}
	if cfg.ControllerBindIP != "127.0.0.1" {
		t.Errorf("ControllerBindIP padrão = %q, esperava 127.0.0.1", cfg.ControllerBindIP)
	}
}

func TestConfigAceitaAbrirPraTodasAsInterfaces(t *testing.T) {
	t.Setenv("SOCKS_BIND_IP", "0.0.0.0")
	t.Setenv("CONTROLLER_BIND_IP", "0.0.0.0")
	cfg := carregaConfig()

	if cfg.SocksBindIP != "0.0.0.0" || cfg.ControllerBindIP != "0.0.0.0" {
		t.Fatalf("abrir explicitamente deveria valer: socks=%q controlador=%q", cfg.SocksBindIP, cfg.ControllerBindIP)
	}
}

// Um IP que não existe neste host (erro de digitação no .env) não pode
// abrir o serviço pra rede: cai pro loopback, e não pra 0.0.0.0.
func TestBindIPInvalidoCaiParaLocalhost(t *testing.T) {
	if got := validaBindIP("SOCKS_BIND_IP", "10.99.99.99"); got != "127.0.0.1" {
		t.Fatalf("IP inexistente deveria cair pra 127.0.0.1, veio %q", got)
	}
}

func TestEnderecosDeEscuta(t *testing.T) {
	casos := []struct {
		ip, porta string
		esperado  []string
	}{
		{"127.0.0.1", "9090", []string{"127.0.0.1:9090"}},
		{"0.0.0.0", "9090", []string{"0.0.0.0:9090"}},
		// IP de interface específica (ex. a da VPN): ela e o loopback, pra
		// o admin ainda alcançar de dentro da máquina.
		{"10.8.0.1", "9090", []string{"127.0.0.1:9090", "10.8.0.1:9090"}},
	}
	for _, c := range casos {
		if got := enderecosDeEscuta(c.ip, c.porta); !reflect.DeepEqual(got, c.esperado) {
			t.Errorf("enderecosDeEscuta(%q, %q) = %v, esperava %v", c.ip, c.porta, got, c.esperado)
		}
	}
}
