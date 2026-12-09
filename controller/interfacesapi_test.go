package main

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
)

func TestFiltraEnderecosDoHost(t *testing.T) {
	entradas := []entradaDeInterface{
		{Nome: "lo", IP: "127.0.0.1"},
		{Nome: "eth0", IP: "192.168.68.58"},
		{Nome: "eth0", IP: "fe80::1"},          // IPv6 fica de fora
		{Nome: "eth0", IP: "169.254.10.4"},     // link-local fica de fora
		{Nome: "docker0", IP: "172.17.0.1"},    // ponte do Docker fica de fora
		{Nome: "br-1a2b3c", IP: "172.18.0.1"},  // rede criada pelo Docker/compose
		{Nome: "veth9f", IP: "172.18.0.9"},     // par virtual de container
		{Nome: "tailscale0", IP: "100.88.1.2"}, // VPN conta, mas depois das redes privadas
		{Nome: "wg0", IP: "10.8.0.1"},          // WireGuard do host conta
		{Nome: "ens5", IP: "203.0.113.7"},      // IP público conta
		{Nome: "eth1", IP: "10.0.0.5"},
	}
	got := filtraEnderecos(entradas)
	var ips []string
	for _, e := range got {
		ips = append(ips, e.Interface+"="+e.IP)
	}
	// Redes privadas (RFC 1918) primeiro, na ordem em que aparecem; depois o resto (VPN em 100.64/10, IP público).
	quero := "eth0=192.168.68.58,wg0=10.8.0.1,eth1=10.0.0.5,tailscale0=100.88.1.2,ens5=203.0.113.7"
	if strings.Join(ips, ",") != quero {
		t.Errorf("endereços:\n got %v\nwant %s", ips, quero)
	}
	if vazio := filtraEnderecos(nil); vazio == nil || len(vazio) != 0 {
		t.Errorf("sem entradas deve dar lista vazia (não nula): %#v", vazio)
	}
}

func TestInterfacesExigeAdminEDevolveLista(t *testing.T) {
	srv, _, _ := novoServidorDeTokens(t, "adm")
	for _, bearer := range []string{"", "errado"} {
		if got, _ := requisita(t, http.MethodGet, srv.URL+"/admin/interfaces", bearer, ""); got != http.StatusUnauthorized {
			t.Errorf("bearer %q: esperava 401, veio %d", bearer, got)
		}
	}
	if got, _ := requisita(t, http.MethodPost, srv.URL+"/admin/interfaces", "adm", ""); got != http.StatusMethodNotAllowed {
		t.Errorf("POST: esperava 405, veio %d", got)
	}
	status, corpo := requisita(t, http.MethodGet, srv.URL+"/admin/interfaces", "adm", "")
	if status != http.StatusOK {
		t.Fatalf("esperava 200, veio %d: %s", status, corpo)
	}
	var lista []struct {
		Interface string `json:"interface"`
		IP        string `json:"ip"`
	}
	if err := json.Unmarshal([]byte(corpo), &lista); err != nil || lista == nil {
		t.Fatalf("esperava uma lista JSON (nunca null): %v: %s", err, corpo)
	}
	for _, e := range lista {
		if strings.HasPrefix(e.IP, "127.") || strings.Contains(e.IP, ":") || e.Interface == "lo" {
			t.Errorf("endereço que não serve pro operador: %+v", e)
		}
	}
}
