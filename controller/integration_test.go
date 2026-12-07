package main

import (
	"os/exec"
	"testing"
	"time"
)

// Sobe o balanceador real (binário compilado em /tmp) e um gateway de
// mentira (também em /tmp, dos testes do balanceador) e confirma que o
// controlador consegue testar a saúde e atualizar a lista de ativos.
func TestIntegracaoComBalanceadorReal(t *testing.T) {
	gw := exec.Command("/tmp/test-gateway")
	gw.Env = append(gw.Environ(), "PORT=1095")
	if err := gw.Start(); err != nil {
		t.Skipf("gateway de teste indisponível: %v", err)
	}
	defer gw.Process.Kill()

	bal := exec.Command("/tmp/cyclops-balancer")
	bal.Env = append(bal.Environ(),
		"SOCKS_PORT=1096",
		"API_PORT=1097",
		"HEALTH_INTERVAL=30",
		"INTERNAL_TOKEN=segredo-de-teste",
	)
	if err := bal.Start(); err != nil {
		t.Skipf("balanceador indisponível: %v", err)
	}
	defer bal.Process.Kill()

	time.Sleep(500 * time.Millisecond)

	if _, err := testaGateway("127.0.0.1:1095", "1.1.1.1:443", 5*time.Second); err != nil {
		t.Fatalf("testaGateway deveria passar: %v", err)
	}

	if err := SincronizaPoolBalanceador("http://127.0.0.1:1097", "token-de-teste", []string{"127.0.0.1:1095"}, nil, "segredo-de-teste"); err != nil {
		t.Fatalf("SincronizaPoolBalanceador falhou: %v", err)
	}

	if _, err := testaGateway("127.0.0.1:1", "1.1.1.1:443", 300*time.Millisecond); err == nil {
		t.Fatal("testaGateway deveria falhar contra um endereço inexistente")
	}
}
