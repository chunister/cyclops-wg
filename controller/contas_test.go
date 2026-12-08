package main

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// executorFalso anota cada comando em vez de rodá-lo, e falha os que
// falhaNo reconhecer.
type executorFalso struct {
	chamadas []string
	falhaNo  func(linha string) error
}

func (e *executorFalso) executa(nome string, args ...string) ([]byte, error) {
	linha := strings.Join(append([]string{nome}, args...), " ")
	e.chamadas = append(e.chamadas, linha)
	if e.falhaNo != nil {
		if err := e.falhaNo(linha); err != nil {
			return []byte("saída do " + nome), err
		}
	}
	return nil, nil
}

func (e *executorFalso) indice(prefixo string) int {
	for i, c := range e.chamadas {
		if strings.HasPrefix(c, prefixo) {
			return i
		}
	}
	return -1
}

func novasContas(t *testing.T) (*ContasLinux, *executorFalso, string, string) {
	t.Helper()
	ex := &executorFalso{}
	sshd, homes := t.TempDir(), t.TempDir()
	c := &ContasLinux{
		Executa:  ex.executa,
		DirSSHD:  sshd,
		DirHomes: homes,
		Destinos: []string{"127.0.0.1:1080", "127.0.0.1:9090"},
	}
	return c, ex, sshd, homes
}

func chaveDeTeste(t *testing.T) ParDeChaves {
	t.Helper()
	par, err := GeraParDeChaves("cyc-ana")
	if err != nil {
		t.Fatal(err)
	}
	return par
}

func TestContasCriaContaSoDeTunel(t *testing.T) {
	c, ex, sshd, homes := novasContas(t)
	par := chaveDeTeste(t)
	if err := c.Cria("cyc-ana", par.Publica); err != nil {
		t.Fatal(err)
	}

	conf, err := os.ReadFile(filepath.Join(sshd, "40-cyclops-cyc-ana.conf"))
	if err != nil {
		t.Fatal(err)
	}
	for _, esperado := range []string{
		"Match User cyc-ana",
		"PermitTTY no",
		"ForceCommand /usr/sbin/nologin",
		"AllowTcpForwarding local",
		"PermitOpen 127.0.0.1:1080 127.0.0.1:9090",
		"AuthenticationMethods publickey",
		"PasswordAuthentication no",
		"X11Forwarding no",
		"AllowAgentForwarding no",
	} {
		if !strings.Contains(string(conf), esperado) {
			t.Errorf("config do sshd sem %q:\n%s", esperado, conf)
		}
	}

	chaves, err := os.ReadFile(filepath.Join(homes, "cyc-ana", ".ssh", "authorized_keys"))
	if err != nil {
		t.Fatal(err)
	}
	linha := strings.TrimSpace(string(chaves))
	if strings.Contains(linha, "\n") || !strings.HasPrefix(linha, "restrict,port-forwarding,") ||
		!strings.Contains(linha, `permitopen="127.0.0.1:1080"`) || !strings.Contains(linha, `permitopen="127.0.0.1:9090"`) ||
		!strings.Contains(linha, strings.Fields(par.Publica)[1]) {
		t.Errorf("authorized_keys fora do esperado: %q", linha)
	}
	if runtime.GOOS != "windows" {
		if info, _ := os.Stat(filepath.Join(homes, "cyc-ana", ".ssh", "authorized_keys")); info.Mode().Perm() != 0o600 {
			t.Errorf("authorized_keys com permissão %v, esperava 0600", info.Mode().Perm())
		}
	}

	// Ordem: valida a config do sshd, cria a conta, recarrega o sshd, e só
	// então a chave passa a valer (chown do .ssh por último).
	teste, add, recarga, dono := ex.indice("sshd -t"), ex.indice("useradd"), ex.indice("systemctl reload"), ex.indice("chown")
	if teste < 0 || add < 0 || recarga < 0 || dono < 0 || !(teste < add && add < recarga && recarga < dono) {
		t.Errorf("ordem dos comandos errada: %v", ex.chamadas)
	}
	if !strings.Contains(ex.chamadas[add], "--shell /usr/sbin/nologin") || !strings.Contains(ex.chamadas[add], "cyc-ana") {
		t.Errorf("useradd sem shell nologin: %q", ex.chamadas[add])
	}
}

func TestContasRecusaNomeEChaveRuins(t *testing.T) {
	c, ex, _, _ := novasContas(t)
	par := chaveDeTeste(t)
	for _, nome := range []string{"", "ana", "root", "cyc-", "cyc-Ana", "cyc-a;b", "cyc-../x", "cyc-a b", "cyc-" + strings.Repeat("a", 25)} {
		if err := c.Cria(nome, par.Publica); err == nil {
			t.Errorf("Cria(%q) deveria recusar", nome)
		}
		if err := c.Remove(nome); err == nil {
			t.Errorf("Remove(%q) deveria recusar", nome)
		}
		if err := c.TrocaChave(nome, par.Publica); err == nil {
			t.Errorf("TrocaChave(%q) deveria recusar", nome)
		}
	}
	for _, chave := range []string{"", "lixo", `command="x" ` + par.Publica, "ssh-ed25519 AAAA"} {
		if err := c.Cria("cyc-ana", chave); err == nil {
			t.Errorf("Cria com chave %q deveria recusar", chave)
		}
	}
	if len(ex.chamadas) != 0 {
		t.Errorf("entradas inválidas não podem executar comandos, mas rodou: %v", ex.chamadas)
	}
}

func TestContasDesfazSeSshdRecusaAConfig(t *testing.T) {
	c, ex, sshd, _ := novasContas(t)
	ex.falhaNo = func(l string) error {
		if strings.HasPrefix(l, "sshd -t") {
			return errors.New("config inválida")
		}
		return nil
	}
	err := c.Cria("cyc-ana", chaveDeTeste(t).Publica)
	if err == nil || !strings.Contains(err.Error(), "saída do sshd") {
		t.Fatalf("esperava erro com a saída do sshd, veio %v", err)
	}
	if _, e := os.Stat(filepath.Join(sshd, "40-cyclops-cyc-ana.conf")); !os.IsNotExist(e) {
		t.Error("a config recusada pelo sshd tem de ser apagada")
	}
	if ex.indice("useradd") >= 0 {
		t.Error("não pode criar a conta se o sshd recusou a config")
	}
}

func TestContasDesfazSeUseraddFalha(t *testing.T) {
	c, ex, sshd, homes := novasContas(t)
	ex.falhaNo = func(l string) error {
		if strings.HasPrefix(l, "useradd") {
			return errors.New("já existe")
		}
		return nil
	}
	if err := c.Cria("cyc-ana", chaveDeTeste(t).Publica); err == nil {
		t.Fatal("deveria falhar")
	}
	if _, e := os.Stat(filepath.Join(sshd, "40-cyclops-cyc-ana.conf")); !os.IsNotExist(e) {
		t.Error("config tem de ser apagada quando useradd falha")
	}
	if _, e := os.Stat(filepath.Join(homes, "cyc-ana")); !os.IsNotExist(e) {
		t.Error("não pode sobrar home")
	}
}

func TestContasRecarregaTentandoSshdSeSshNaoExiste(t *testing.T) {
	c, ex, _, _ := novasContas(t)
	ex.falhaNo = func(l string) error {
		if l == "systemctl reload ssh" {
			return errors.New("Unit ssh.service not found")
		}
		return nil
	}
	if err := c.Cria("cyc-ana", chaveDeTeste(t).Publica); err != nil {
		t.Fatalf("deveria cair no 'sshd': %v", err)
	}
	if ex.indice("systemctl reload sshd") < 0 {
		t.Errorf("não tentou systemctl reload sshd: %v", ex.chamadas)
	}
}

func TestContasTrocaChave(t *testing.T) {
	c, ex, _, homes := novasContas(t)
	if err := c.Cria("cyc-ana", chaveDeTeste(t).Publica); err != nil {
		t.Fatal(err)
	}
	nova := chaveDeTeste(t)
	if err := c.TrocaChave("cyc-ana", nova.Publica); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(filepath.Join(homes, "cyc-ana", ".ssh", "authorized_keys"))
	if !strings.Contains(string(b), strings.Fields(nova.Publica)[1]) || strings.Count(string(b), "ssh-ed25519") != 1 {
		t.Errorf("a chave antiga deveria ter sido substituída: %q", b)
	}
	if ex.chamadas[len(ex.chamadas)-1] != "chown -R cyc-ana:cyc-ana "+filepath.Join(homes, "cyc-ana", ".ssh") {
		t.Errorf("sem chown depois de trocar a chave: %v", ex.chamadas)
	}
	// Só troca chave de conta que o Cyclops criou (tem a config dele).
	if err := c.TrocaChave("cyc-outra", nova.Publica); err == nil {
		t.Error("não pode mexer em conta que não é do Cyclops")
	}
}

func TestContasRemove(t *testing.T) {
	c, ex, sshd, _ := novasContas(t)
	if err := c.Cria("cyc-ana", chaveDeTeste(t).Publica); err != nil {
		t.Fatal(err)
	}
	ex.chamadas = nil
	if err := c.Remove("cyc-ana"); err != nil {
		t.Fatal(err)
	}
	if _, e := os.Stat(filepath.Join(sshd, "40-cyclops-cyc-ana.conf")); !os.IsNotExist(e) {
		t.Error("config do sshd deveria ter sido apagada")
	}
	if ex.indice("pkill -KILL -u cyc-ana") < 0 {
		t.Errorf("deveria derrubar as sessões do usuário: %v", ex.chamadas)
	}
	if ex.indice("userdel --remove cyc-ana") < 0 {
		t.Errorf("deveria apagar a conta e o home: %v", ex.chamadas)
	}
	// Idempotente: repetir não dá erro de arquivo faltando, pra poder
	// retomar uma remoção que parou no meio.
	if err := c.Remove("cyc-ana"); err != nil {
		t.Errorf("remover de novo deveria passar: %v", err)
	}
}
