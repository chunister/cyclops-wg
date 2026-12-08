package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
)

// ContasSistema é o que a página de admin precisa do sistema operacional pra
// gerir acessos SSH só de túnel. Existe como interface pra API ser testada sem
// criar contas de verdade.
type ContasSistema interface {
	Cria(usuario, chavePublica string) error
	TrocaChave(usuario, chavePublica string) error
	Remove(usuario string) error
}

// ContasLinux implementa ContasSistema com useradd/userdel e um arquivo de
// config do sshd por usuário. Exige root (o controlador roda como root).
type ContasLinux struct {
	// Executa roda um comando e devolve a saída combinada; injetável pra teste.
	Executa  func(nome string, args ...string) ([]byte, error)
	DirSSHD  string   // onde ficam as configs do sshd (/etc/ssh/sshd_config.d)
	DirHomes string   // onde ficam os homes (/home)
	Destinos []string // os únicos host:porta que o túnel pode abrir
}

// NovasContasLinux usa os caminhos padrão do Debian/Kali e roda comandos de verdade.
func NovasContasLinux(destinos []string) *ContasLinux {
	return &ContasLinux{
		Executa: func(nome string, args ...string) ([]byte, error) {
			return exec.Command(nome, args...).CombinedOutput()
		},
		DirSSHD:  "/etc/ssh/sshd_config.d",
		DirHomes: "/home",
		Destinos: destinos,
	}
}

var reContaCyclops = regexp.MustCompile(`^` + PrefixoUsuario + `[a-z][a-z0-9-]{0,23}$`)

func validaConta(usuario string) error {
	if !reContaCyclops.MatchString(usuario) {
		return fmt.Errorf("conta %q inválida: tem de ser %s + nome (a-z, 0-9, hífen)", usuario, PrefixoUsuario)
	}
	return nil
}

func (c *ContasLinux) confDe(usuario string) string {
	return filepath.Join(c.DirSSHD, "40-cyclops-"+usuario+".conf")
}
func (c *ContasLinux) homeDe(usuario string) string { return filepath.Join(c.DirHomes, usuario) }

// roda executa um comando e embute a saída dele no erro, que é o que explica
// o motivo (ex.: o que o "sshd -t" não gostou).
func (c *ContasLinux) roda(nome string, args ...string) error {
	saida, err := c.Executa(nome, args...)
	if err != nil {
		return fmt.Errorf("%s %s: %w: %s", nome, strings.Join(args, " "), err, strings.TrimSpace(string(saida)))
	}
	return nil
}

// linhaAuthorizedKeys prende a chave também por dentro: sem shell, sem nada
// além de abrir túnel pros destinos permitidos. É uma segunda trava além do
// Match User do sshd.
func (c *ContasLinux) linhaAuthorizedKeys(chavePublica string) (string, error) {
	if _, err := FingerprintDe(chavePublica); err != nil {
		return "", err
	}
	blob := strings.Fields(chavePublica)[1]
	opcoes := []string{"restrict", "port-forwarding"}
	for _, d := range c.Destinos {
		opcoes = append(opcoes, fmt.Sprintf("permitopen=%q", d))
	}
	return strings.Join(opcoes, ",") + " ssh-ed25519 " + blob + "\n", nil
}

func (c *ContasLinux) configSSHD(usuario string) string {
	return fmt.Sprintf(`# Gerado pelo controlador do Cyclops. Não edite: some quando o usuário é removido.
Match User %s
    PermitTTY no
    X11Forwarding no
    AllowAgentForwarding no
    ForceCommand /usr/sbin/nologin
    AllowTcpForwarding local
    PermitOpen %s
    PasswordAuthentication no
    AuthenticationMethods publickey
`, usuario, strings.Join(c.Destinos, " "))
}

// recarrega pede ao sshd pra reler a config. A unidade se chama "ssh" no
// Debian/Kali e "sshd" no resto.
func (c *ContasLinux) recarrega() error {
	err := c.roda("systemctl", "reload", "ssh")
	if err != nil {
		if err2 := c.roda("systemctl", "reload", "sshd"); err2 != nil {
			return err
		}
	}
	return nil
}

func (c *ContasLinux) gravaChave(usuario, linha string) error {
	dir := filepath.Join(c.homeDe(usuario), ".ssh")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	if err := gravaAtomico(filepath.Join(dir, "authorized_keys"), []byte(linha)); err != nil {
		return err
	}
	return c.roda("chown", "-R", usuario+":"+usuario, dir)
}

// Cria monta a conta nesta ordem: valida a config do sshd, cria a conta sem
// shell nem senha, recarrega o sshd, e só no fim instala a chave. Assim a
// chave nunca vale antes das restrições. Qualquer falha desfaz o que já foi feito.
func (c *ContasLinux) Cria(usuario, chavePublica string) error {
	if err := validaConta(usuario); err != nil {
		return err
	}
	linha, err := c.linhaAuthorizedKeys(chavePublica)
	if err != nil {
		return err
	}
	conf := c.confDe(usuario)
	if err := os.WriteFile(conf, []byte(c.configSSHD(usuario)), 0o644); err != nil {
		return err
	}
	if err := c.roda("sshd", "-t"); err != nil {
		os.Remove(conf)
		return err
	}
	if err := c.roda("useradd", "--create-home", "--home-dir", c.homeDe(usuario), "--shell", "/usr/sbin/nologin", usuario); err != nil {
		os.Remove(conf)
		return err
	}
	if err := c.recarrega(); err != nil {
		c.Remove(usuario)
		return err
	}
	if err := c.gravaChave(usuario, linha); err != nil {
		c.Remove(usuario)
		return err
	}
	return nil
}

// TrocaChave substitui a chave pública sem recriar a conta. Só mexe em conta
// que o Cyclops criou (a que tem a config dele).
func (c *ContasLinux) TrocaChave(usuario, chavePublica string) error {
	if err := validaConta(usuario); err != nil {
		return err
	}
	linha, err := c.linhaAuthorizedKeys(chavePublica)
	if err != nil {
		return err
	}
	if _, err := os.Stat(c.confDe(usuario)); err != nil {
		return fmt.Errorf("%s não é um usuário do Cyclops", usuario)
	}
	return c.gravaChave(usuario, linha)
}

// Remove derruba as sessões, apaga a conta com o home (e a chave) e por fim a
// config do sshd. É idempotente, pra poder retomar uma remoção que parou no meio.
func (c *ContasLinux) Remove(usuario string) error {
	if err := validaConta(usuario); err != nil {
		return err
	}
	c.Executa("pkill", "-KILL", "-u", usuario) // sem processos, pkill sai com erro: tudo bem
	saida, err := c.Executa("userdel", "--remove", usuario)
	if err != nil && !strings.Contains(string(saida), "does not exist") {
		return fmt.Errorf("userdel %s: %w: %s", usuario, err, strings.TrimSpace(string(saida)))
	}
	if err := os.Remove(c.confDe(usuario)); err != nil && !os.IsNotExist(err) {
		return err
	}
	return c.recarrega()
}
