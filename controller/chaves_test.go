package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestGeraParDeChavesFormato(t *testing.T) {
	par, err := GeraParDeChaves("cyc-ana")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(par.Privada, "-----BEGIN OPENSSH PRIVATE KEY-----\n") ||
		!strings.HasSuffix(par.Privada, "-----END OPENSSH PRIVATE KEY-----\n") {
		t.Errorf("chave privada fora do formato OpenSSH: %q", par.Privada)
	}
	if !strings.HasPrefix(par.Publica, "ssh-ed25519 ") || !strings.HasSuffix(par.Publica, " cyc-ana") || strings.Contains(par.Publica, "\n") {
		t.Errorf("chave pública fora do formato authorized_keys: %q", par.Publica)
	}
	if !strings.HasPrefix(par.Fingerprint, "SHA256:") {
		t.Errorf("fingerprint sem prefixo SHA256: %q", par.Fingerprint)
	}
	if got, err := FingerprintDe(par.Publica); err != nil || got != par.Fingerprint {
		t.Errorf("FingerprintDe = %q, %v; esperava %q", got, err, par.Fingerprint)
	}
	outro, _ := GeraParDeChaves("cyc-ana")
	if outro.Privada == par.Privada || outro.Fingerprint == par.Fingerprint {
		t.Error("dois pares gerados saíram iguais")
	}
}

// O OpenSSH de verdade tem de aceitar o que geramos: a privada tem de
// reproduzir a pública e o fingerprint tem de bater com o do ssh-keygen.
func TestGeraParDeChavesAceitaPeloSSHKeygen(t *testing.T) {
	if _, err := exec.LookPath("ssh-keygen"); err != nil {
		t.Skip("ssh-keygen não está instalado")
	}
	par, err := GeraParDeChaves("cyc-ana")
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	priv := filepath.Join(dir, "id")
	pub := filepath.Join(dir, "id.pub")
	if err := os.WriteFile(priv, []byte(par.Privada), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(pub, []byte(par.Publica+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	derivada, err := exec.Command("ssh-keygen", "-y", "-f", priv).CombinedOutput()
	if err != nil {
		t.Fatalf("ssh-keygen não leu a chave privada: %v: %s", err, derivada)
	}
	if got := strings.TrimSpace(string(derivada)); got != par.Publica {
		t.Errorf("pública derivada da privada = %q, esperava %q", got, par.Publica)
	}
	saida, err := exec.Command("ssh-keygen", "-l", "-f", pub).CombinedOutput()
	if err != nil {
		t.Fatalf("ssh-keygen não leu a chave pública: %v: %s", err, saida)
	}
	if !strings.Contains(string(saida), par.Fingerprint) {
		t.Errorf("fingerprint do ssh-keygen %q não contém %q", saida, par.Fingerprint)
	}
}

func TestFingerprintDeRecusaLixo(t *testing.T) {
	ruins := []string{
		"",
		"lixo",
		"ssh-rsa AAAA",
		"ssh-ed25519 nao-e-base64!!",
		"ssh-ed25519 AAAA",
		`command="rm -rf /" ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA`,
	}
	for _, r := range ruins {
		if _, err := FingerprintDe(r); err == nil {
			t.Errorf("FingerprintDe(%q) deveria falhar", r)
		}
	}
}

func TestFaixaDaChave(t *testing.T) {
	criada := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	casos := []struct {
		passado time.Duration
		dias    int
		faixa   string
	}{
		{0, 0, "ok"},
		{23 * time.Hour, 0, "ok"},
		{30 * 24 * time.Hour, 30, "ok"},
		{31*24*time.Hour - time.Second, 30, "ok"},
		{31 * 24 * time.Hour, 31, "atencao"},
		{60 * 24 * time.Hour, 60, "atencao"},
		{61*24*time.Hour - time.Second, 60, "atencao"},
		{61 * 24 * time.Hour, 61, "rotacionar"},
		{400 * 24 * time.Hour, 400, "rotacionar"},
		{-5 * time.Hour, 0, "ok"}, // relógio atrasado: nunca idade negativa
	}
	for _, c := range casos {
		dias, faixa := FaixaDaChave(criada, criada.Add(c.passado))
		if dias != c.dias || faixa != c.faixa {
			t.Errorf("passado %v: dias=%d faixa=%q; esperava %d %q", c.passado, dias, faixa, c.dias, c.faixa)
		}
	}
}
