package main

import (
	"os/exec"
	"testing"
)

// A matemática de zoom do mapa é JavaScript puro: roda com o node, se houver.
func TestMapaVistaJS(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node não instalado; teste do zoom do mapa pulado")
	}
	saida, err := exec.Command(node, "testejs/mapa_vista.test.js").CombinedOutput()
	if err != nil {
		t.Fatalf("testejs/mapa_vista.test.js falhou: %v\n%s", err, saida)
	}
}
