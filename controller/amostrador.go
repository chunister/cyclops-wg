package main

import (
	"sync"
	"time"
)

// intervaloMinimoDeAmostra evita que vários navegadores consultando o
// dashboard ao mesmo tempo encurtem a janela de medição: dentro desse prazo,
// a leitura anterior é repetida.
const intervaloMinimoDeAmostra = 500 * time.Millisecond

// Taxas são as medidas que dependem de duas leituras no tempo.
type Taxas struct {
	CPUPct  float64 `json:"cpu_pct"`
	UpBps   float64 `json:"up_bps"`   // bytes por segundo, do cliente para a internet
	DownBps float64 `json:"down_bps"` // bytes por segundo, da internet para o cliente
}

// Amostrador transforma contadores acumulados (/proc/stat, bytes do
// balanceador) em taxas, como o dashboard do terminal faz, mas seguro pra
// vários leitores.
type Amostrador struct {
	mu sync.Mutex

	temLeitura bool
	quando     time.Time
	ultima     Taxas

	cpuAnterior cpuAmostra
	temCPU      bool

	upAnterior, downAnterior int64
	quandoRede               time.Time
	temRede                  bool
}

// Taxas recebe as leituras de agora (cpuOk/redeOk dizem se a leitura
// funcionou) e devolve as taxas desde a leitura anterior. A primeira leitura,
// ou a falta dela, dá 0; contador que diminui (balanceador reiniciado) dá 0
// naquela janela e a medição volta na seguinte.
func (a *Amostrador) Taxas(agora time.Time, cpu cpuAmostra, cpuOk bool, up, down int64, redeOk bool) Taxas {
	a.mu.Lock()
	defer a.mu.Unlock()

	if a.temLeitura && agora.Sub(a.quando) < intervaloMinimoDeAmostra {
		return a.ultima
	}

	var r Taxas
	if cpuOk {
		if a.temCPU {
			r.CPUPct = percentualCPU(a.cpuAnterior, cpu)
		}
		a.cpuAnterior, a.temCPU = cpu, true
	}
	if redeOk {
		if a.temRede {
			if dt := agora.Sub(a.quandoRede).Seconds(); dt > 0 {
				if d := up - a.upAnterior; d > 0 {
					r.UpBps = float64(d) / dt
				}
				if d := down - a.downAnterior; d > 0 {
					r.DownBps = float64(d) / dt
				}
			}
		}
		a.upAnterior, a.downAnterior, a.quandoRede, a.temRede = up, down, agora, true
	}

	a.temLeitura, a.quando, a.ultima = true, agora, r
	return r
}
