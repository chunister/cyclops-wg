package main

import (
	"math"
	"testing"
	"time"
)

func perto(a, b float64) bool { return math.Abs(a-b) < 0.01 }

func TestAmostradorPrimeiraLeituraNaoInventaTaxa(t *testing.T) {
	a := &Amostrador{}
	r := a.Taxas(time.Unix(100, 0), cpuAmostra{ocioso: 50, total: 100}, true, 1000, 2000, true)
	if r.CPUPct != 0 || r.UpBps != 0 || r.DownBps != 0 {
		t.Errorf("sem leitura anterior tudo deveria ser 0: %+v", r)
	}
}

func TestAmostradorCalculaCPUeRedePelaDiferenca(t *testing.T) {
	a := &Amostrador{}
	t0 := time.Unix(100, 0)
	a.Taxas(t0, cpuAmostra{ocioso: 50, total: 100}, true, 1000, 2000, true)
	// 2 s depois: +100 de total, +25 de ocioso => 75% de uso. +4000 up, +10000 down => 2000 e 5000 B/s.
	r := a.Taxas(t0.Add(2*time.Second), cpuAmostra{ocioso: 75, total: 200}, true, 5000, 12000, true)
	if !perto(r.CPUPct, 75) || !perto(r.UpBps, 2000) || !perto(r.DownBps, 5000) {
		t.Errorf("taxas: %+v", r)
	}
}

// Vários navegadores consultando ao mesmo tempo não podem encurtar a janela
// de medição a ponto de a taxa virar ruído: dentro de 500 ms devolve a última.
func TestAmostradorDentroDoIntervaloMinimoReusaALeitura(t *testing.T) {
	a := &Amostrador{}
	t0 := time.Unix(100, 0)
	a.Taxas(t0, cpuAmostra{ocioso: 50, total: 100}, true, 0, 0, true)
	r1 := a.Taxas(t0.Add(2*time.Second), cpuAmostra{ocioso: 75, total: 200}, true, 4000, 0, true)
	r2 := a.Taxas(t0.Add(2*time.Second+100*time.Millisecond), cpuAmostra{ocioso: 76, total: 201}, true, 4100, 0, true)
	if r1 != r2 {
		t.Errorf("dentro do intervalo mínimo deveria repetir %+v, veio %+v", r1, r2)
	}
	// E a janela seguinte conta a partir da última leitura aceita, não da repetida.
	r3 := a.Taxas(t0.Add(4*time.Second), cpuAmostra{ocioso: 100, total: 300}, true, 8000, 0, true)
	if !perto(r3.UpBps, 2000) || !perto(r3.CPUPct, 75) {
		t.Errorf("janela seguinte: %+v", r3)
	}
}

// O balanceador pode reiniciar e zerar os contadores: taxa nunca negativa.
func TestAmostradorContadorQueVoltaAZeroNaoGeraTaxaNegativa(t *testing.T) {
	a := &Amostrador{}
	t0 := time.Unix(100, 0)
	a.Taxas(t0, cpuAmostra{}, false, 9000, 9000, true)
	r := a.Taxas(t0.Add(2*time.Second), cpuAmostra{}, false, 100, 50, true)
	if r.UpBps != 0 || r.DownBps != 0 {
		t.Errorf("taxa negativa vazou: %+v", r)
	}
	r = a.Taxas(t0.Add(4*time.Second), cpuAmostra{}, false, 2100, 1050, true)
	if !perto(r.UpBps, 1000) || !perto(r.DownBps, 500) {
		t.Errorf("depois do reinício a medição deveria voltar: %+v", r)
	}
}

func TestAmostradorSemLeituraDeCPUOuRedeFicaZero(t *testing.T) {
	a := &Amostrador{}
	t0 := time.Unix(100, 0)
	a.Taxas(t0, cpuAmostra{ocioso: 1, total: 10}, true, 0, 0, true)
	r := a.Taxas(t0.Add(2*time.Second), cpuAmostra{}, false, 0, 0, false)
	if r.CPUPct != 0 || r.UpBps != 0 || r.DownBps != 0 {
		t.Errorf("sem leitura, esperava zeros: %+v", r)
	}
}
