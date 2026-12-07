package main

import "testing"

func TestHistoricoGuardaPoolEIPDeSaida(t *testing.T) {
	h := NovoHistorico(5)
	h.Registra("aaaa1111", "10.0.0.1:5000", "alvo.test:443", "172.18.0.3:1090", "203.0.113.9")

	todas := h.Recentes()
	if len(todas) != 1 {
		t.Fatalf("esperava 1 conexão, vieram %d", len(todas))
	}
	c := todas[0]
	if c.Pool != "aaaa1111" || c.IPSaida != "203.0.113.9" || c.Destino != "alvo.test:443" {
		t.Fatalf("conexão registrada errada: %+v", c)
	}
}

// Cada operador só enxerga as conexões do próprio pool.
func TestHistoricoRecentesDoPoolFiltra(t *testing.T) {
	h := NovoHistorico(5)
	h.Registra("ana", "o1", "d1", "g1", "1.1.1.1")
	h.Registra("bruno", "o2", "d2", "g2", "2.2.2.2")
	h.Registra("ana", "o3", "d3", "g1", "1.1.1.1")

	ana := h.RecentesDoPool("ana")
	if len(ana) != 2 || ana[0].Destino != "d3" || ana[1].Destino != "d1" {
		t.Fatalf("conexões da ana (mais nova primeiro) erradas: %+v", ana)
	}
	for _, c := range ana {
		if c.Pool != "ana" {
			t.Fatalf("vazou conexão de outro pool: %+v", c)
		}
	}
	if got := h.RecentesDoPool("ninguem"); len(got) != 0 {
		t.Fatalf("pool desconhecido deveria vir vazio, veio %+v", got)
	}
	if len(h.Recentes()) != 3 {
		t.Fatal("a lista global deveria continuar com as 3 conexões")
	}
}

// Um operador muito ativo não pode empurrar pra fora o histórico de outro:
// cada pool tem o próprio limite.
func TestHistoricoLimitePorPool(t *testing.T) {
	h := NovoHistorico(2)
	h.Registra("quieto", "o", "unica", "g", "")
	for i := 0; i < 10; i++ {
		h.Registra("barulhento", "o", "d", "g", "")
	}

	if got := h.RecentesDoPool("quieto"); len(got) != 1 || got[0].Destino != "unica" {
		t.Fatalf("o histórico do pool quieto foi perdido: %+v", got)
	}
	if got := h.RecentesDoPool("barulhento"); len(got) != 2 {
		t.Fatalf("o pool barulhento deveria ficar no limite de 2, veio %d", len(got))
	}
}

func TestHistoricoEsquece(t *testing.T) {
	h := NovoHistorico(5)
	h.Registra("ana", "o", "d", "g", "")
	h.Esquece("ana")
	if got := h.RecentesDoPool("ana"); len(got) != 0 {
		t.Fatalf("depois de Esquece o pool deveria vir vazio: %+v", got)
	}
}
