package main

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"sort"
	"strings"
)

// entradaDeInterface é um endereço de uma interface de rede do host, antes do filtro.
type entradaDeInterface struct {
	Nome string
	IP   string
}

// enderecoDoHost é um jeito de o operador chegar até esta máquina.
type enderecoDoHost struct {
	Interface string `json:"interface"`
	IP        string `json:"ip"`
}

// prefixosDeInterfaceInterna são as interfaces que o Docker cria: o operador não
// chega por elas.
var prefixosDeInterfaceInterna = []string{"docker", "br-", "veth", "cni", "flannel", "virbr"}

// filtraEnderecos deixa só os IPv4 pelos quais um operador de fora poderia
// chegar (sem loopback, link-local nem interfaces internas do Docker), com as
// redes privadas primeiro, na ordem em que apareceram. Nunca devolve nil.
func filtraEnderecos(entradas []entradaDeInterface) []enderecoDoHost {
	var privados, outros []enderecoDoHost
	for _, e := range entradas {
		ip := net.ParseIP(e.IP)
		if ip == nil || ip.To4() == nil || ip.IsLoopback() || ip.IsLinkLocalUnicast() || ip.IsUnspecified() {
			continue
		}
		interna := false
		for _, p := range prefixosDeInterfaceInterna {
			if strings.HasPrefix(e.Nome, p) {
				interna = true
				break
			}
		}
		if interna {
			continue
		}
		item := enderecoDoHost{Interface: e.Nome, IP: ip.String()}
		if ip.IsPrivate() {
			privados = append(privados, item)
		} else {
			outros = append(outros, item)
		}
	}
	saida := append(privados, outros...)
	if saida == nil {
		saida = []enderecoDoHost{}
	}
	return saida
}

// entradasDoSistema lê os endereços das interfaces desta máquina.
func entradasDoSistema() []entradaDeInterface {
	var entradas []entradaDeInterface
	ifaces, err := net.Interfaces()
	if err != nil {
		return nil
	}
	sort.Slice(ifaces, func(i, j int) bool { return ifaces[i].Index < ifaces[j].Index })
	for _, ifc := range ifaces {
		if ifc.Flags&net.FlagUp == 0 {
			continue
		}
		enderecos, err := ifc.Addrs()
		if err != nil {
			continue
		}
		for _, a := range enderecos {
			if rede, ok := a.(*net.IPNet); ok {
				entradas = append(entradas, entradaDeInterface{Nome: ifc.Name, IP: rede.IP.String()})
			}
		}
	}
	return entradas
}

// registraRotaDeInterfaces expõe GET /admin/interfaces, só pro admin: os IPs
// desta máquina, pra página de admin preencher o endereço do SSH do operador.
func (c *Controlador) registraRotaDeInterfaces(mux *http.ServeMux, _ context.Context) {
	mux.HandleFunc("/admin/interfaces", c.exigeAdmin(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Cache-Control", "no-store")
		json.NewEncoder(w).Encode(filtraEnderecos(entradasDoSistema()))
	}))
}
