package main

import (
	"strings"
	"sync"
)

// AnelDeLog guarda as últimas linhas do log em memória, pro dashboard web
// mostrar os "eventos" como o painel do terminal. É um io.Writer pra entrar
// no log.SetOutput junto com a tela e o arquivo.
type AnelDeLog struct {
	mu     sync.Mutex
	linhas []string
	max    int
}

// NovoAnelDeLog guarda até max linhas (mínimo 1).
func NovoAnelDeLog(max int) *AnelDeLog {
	if max < 1 {
		max = 1
	}
	return &AnelDeLog{max: max}
}

func (a *AnelDeLog) Write(p []byte) (int, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	for _, l := range strings.Split(string(p), "\n") {
		if l = strings.TrimRight(l, "\r"); l != "" {
			a.linhas = append(a.linhas, l)
		}
	}
	if excesso := len(a.linhas) - a.max; excesso > 0 {
		a.linhas = append([]string(nil), a.linhas[excesso:]...)
	}
	return len(p), nil
}

// Linhas devolve uma cópia, da mais antiga pra mais nova.
func (a *AnelDeLog) Linhas() []string {
	a.mu.Lock()
	defer a.mu.Unlock()
	return append([]string(nil), a.linhas...)
}
