package main

import (
	"strings"
	"testing"
)

func TestResumoDaSaidaContaPoolsEGateways(t *testing.T) {
	pools := map[string]*PoolOperador{
		"a": {Operador: "ana", Slots: []*Slot{{Nome: "gw-1"}, {Nome: "gw-2"}, {Nome: "gw-3"}}},
		"b": {Operador: "bruno", Slots: []*Slot{{Nome: "gw-4"}}},
		"c": {Operador: "vazio"}, // pool sem slots não conta
	}
	if p, g := resumoDaSaida(pools); p != 2 || g != 4 {
		t.Errorf("esperava 2 pools e 4 gateways, veio %d e %d", p, g)
	}
	if p, g := resumoDaSaida(nil); p != 0 || g != 0 {
		t.Errorf("sem pools: %d e %d", p, g)
	}
}

// Sair desliga tudo: nenhum idioma pode mais oferecer "só sair", e os textos de
// confirmação têm que trazer os números e avisar que o proxy cai.
func TestTextosDeSaidaNosTresIdiomas(t *testing.T) {
	anterior := IdiomaAtual()
	defer DefineIdioma(anterior)
	for _, idi := range []idioma{idiomaEN, idiomaPT, idiomaES} {
		DefineIdioma(idi)
		primeiro := T("confirm_quit_text", 2, 7)
		if !strings.Contains(primeiro, "2") || !strings.Contains(primeiro, "7") || strings.Contains(primeiro, "%!") {
			t.Errorf("idioma %d: texto da primeira confirmação sem os números: %q", idi, primeiro)
		}
		for _, chave := range []string{"confirm_quit_continue", "confirm_quit_cancel", "confirm_quit2_text", "confirm_quit2_yes", "confirm_quit2_back", "confirm_quit_empty_text", "confirm_quit_empty_yes"} {
			if got := T(chave); got == "" || got == chave {
				t.Errorf("idioma %d: faltou a tradução de %q", idi, chave)
			}
		}
		if only := T("confirm_quit_only"); only != "confirm_quit_only" && only != "" {
			t.Errorf("idioma %d: a opção 'só sair' deveria ter sumido: %q", idi, only)
		}
	}
}
