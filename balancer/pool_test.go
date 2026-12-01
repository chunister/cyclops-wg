package main

import "testing"

func TestPoolEspiaNaoAvancaRodizio(t *testing.T) {
	p := NovoPool([]string{"a:1090", "b:1090", "c:1090"})

	espiado := p.Espia()
	if espiado == nil {
		t.Fatal("Espia devolveu nil com todos saudáveis")
	}

	escolhido := p.Escolhe()
	if espiado.Addr != escolhido.Addr {
		t.Fatalf("Espia previu %s, Escolhe devolveu %s", espiado.Addr, escolhido.Addr)
	}

	// Chamar Espia de novo não deve ter avançado o rodízio além do que
	// Escolhe já avançou sozinho.
	proximoEspiado := p.Espia()
	proximoEscolhido := p.Escolhe()
	if proximoEspiado.Addr != proximoEscolhido.Addr {
		t.Fatalf("Espia previu %s, Escolhe devolveu %s", proximoEspiado.Addr, proximoEscolhido.Addr)
	}
}

func TestPoolEspiaPulaNaoSaudavel(t *testing.T) {
	p := NovoPool([]string{"a:1090", "b:1090"})
	p.gateways[0].marcaFalha(1) // "a" fica não saudável

	espiado := p.Espia()
	if espiado == nil || espiado.Addr != "b:1090" {
		t.Fatalf("esperava b:1090, veio %v", espiado)
	}
}

func TestPoolEspiaSemGateway(t *testing.T) {
	p := NovoPool(nil)
	if g := p.Espia(); g != nil {
		t.Fatalf("esperava nil, veio %v", g)
	}
}
