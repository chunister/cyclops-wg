package main

import (
	"fmt"
	"sync"
	"testing"
)

func TestAnelDeLogGuardaAsUltimasLinhas(t *testing.T) {
	a := NovoAnelDeLog(3)
	for i := 1; i <= 5; i++ {
		fmt.Fprintf(a, "linha %d\n", i)
	}
	got := a.Linhas()
	if len(got) != 3 || got[0] != "linha 3" || got[1] != "linha 4" || got[2] != "linha 5" {
		t.Errorf("esperava as 3 últimas, na ordem: %v", got)
	}
}

func TestAnelDeLogSeparaLinhasEIgnoraVazias(t *testing.T) {
	a := NovoAnelDeLog(10)
	a.Write([]byte("a\nb\n\nc"))
	a.Write([]byte("\n"))
	got := a.Linhas()
	if len(got) != 3 || got[0] != "a" || got[1] != "b" || got[2] != "c" {
		t.Errorf("linhas: %q", got)
	}
}

func TestAnelDeLogDevolveCopiaEEhSeguroEmParalelo(t *testing.T) {
	a := NovoAnelDeLog(50)
	var wg sync.WaitGroup
	for g := 0; g < 8; g++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := 0; i < 100; i++ {
				fmt.Fprintf(a, "evento %d\n", i)
				_ = a.Linhas()
			}
		}()
	}
	wg.Wait()
	l := a.Linhas()
	if len(l) != 50 {
		t.Fatalf("esperava 50 linhas, vieram %d", len(l))
	}
	l[0] = "alterada"
	if a.Linhas()[0] == "alterada" {
		t.Error("Linhas() tem de devolver uma cópia")
	}
}

func TestAnelDeLogCapacidadeInvalida(t *testing.T) {
	a := NovoAnelDeLog(0)
	a.Write([]byte("x\n"))
	if len(a.Linhas()) != 1 {
		t.Error("capacidade 0 deveria virar um mínimo útil, não perder tudo")
	}
}
