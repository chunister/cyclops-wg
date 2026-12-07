package main

import (
	"context"
	"fmt"
	"os/exec"
	"path/filepath"
	"strconv"
	"time"

	"github.com/docker/docker/api/types/container"
	"github.com/docker/docker/api/types/network"
	"github.com/docker/docker/client"
	"github.com/docker/docker/errdefs"
	"github.com/docker/go-connections/nat"
)

// RemoveSeExistir tira um container antigo do caminho, se houver, para que o
// controlador possa recriar o ambiente do zero numa nova execução.
func (d *Docker) RemoveSeExistir(ctx context.Context, nome string) error {
	err := d.cli.ContainerRemove(ctx, nome, container.RemoveOptions{Force: true})
	if err != nil && !errdefs.IsNotFound(err) {
		return err
	}
	return nil
}

type Docker struct {
	cli *client.Client
	cfg Config
}

// NovoDocker abre o cliente da API do Docker usado por todo o resto deste
// arquivo.
//
// TODO (sem pressa): github.com/docker/docker — o módulo Go importado aqui —
// foi descontinuado a partir do Docker Engine v29 (nov/2025); o cliente
// oficial agora é github.com/moby/moby/client (+ github.com/moby/moby/api
// pros tipos). Hoje isso não quebra nada: WithAPIVersionNegotiation() abaixo
// já negocia a versão com o daemon instalado, então continua falando com
// dockers novos (v29+) numa boa. O risco é só esse pacote específico não
// receber mais correção de bug/segurança daqui pra frente. Migrar não é
// urgente, mas vale fazer antes de depender de algum recurso novo da API.
func NovoDocker(cfg Config) (*Docker, error) {
	cli, err := client.NewClientWithOpts(client.FromEnv, client.WithAPIVersionNegotiation())
	if err != nil {
		return nil, err
	}
	return &Docker{cli: cli, cfg: cfg}, nil
}

// GaranteRede cria a rede do projeto se ela não existir. É nela que o
// controlador resolve o IP de cada gateway, e os gateways resolvem o balanceador.
func (d *Docker) GaranteRede(ctx context.Context) error {
	redes, err := d.cli.NetworkList(ctx, network.ListOptions{})
	if err != nil {
		return err
	}
	for _, r := range redes {
		if r.Name == d.cfg.NetworkName {
			return nil
		}
	}
	_, err = d.cli.NetworkCreate(ctx, d.cfg.NetworkName, network.CreateOptions{Driver: "bridge"})
	return err
}

// ConstroiImagens roda o build das duas imagens via o CLI do docker, mais
// simples do que falar com a API de build diretamente.
func ConstroiImagens(cfg Config, raiz string) error {
	builds := []struct{ dir, tag string }{
		{filepath.Join(raiz, "gateway"), cfg.GatewayImage},
		{filepath.Join(raiz, "balancer"), cfg.BalancerImage},
	}
	for _, b := range builds {
		cmd := exec.Command("docker", "build", "-t", b.tag, b.dir)
		cmd.Stdout = logWriter{}
		cmd.Stderr = logWriter{}
		if err := cmd.Run(); err != nil {
			return fmt.Errorf("build de %s falhou: %w", b.tag, err)
		}
	}
	return nil
}

// CriaGateway sobe um container de gateway apontando para um servidor.
func (d *Docker) CriaGateway(ctx context.Context, nome, servidor string) error {
	cfg := &container.Config{
		Image: d.cfg.GatewayImage,
		Env: []string{
			"WG_PRIVATE_KEY=" + d.cfg.WGPrivateKey,
			"WG_ADDRESS=" + d.cfg.WGAddress,
			"SERVER=" + servidor,
			"SOCKS_PORT=1090",
		},
	}
	hostCfg := &container.HostConfig{
		CapAdd: []string{"NET_ADMIN"},
		Binds:  []string{absPath(d.cfg.ServersDir) + ":/servers:ro"},
		DNS:    []string{"162.252.172.57", "149.154.159.92"},
	}
	netCfg := &network.NetworkingConfig{
		EndpointsConfig: map[string]*network.EndpointSettings{
			d.cfg.NetworkName: {},
		},
	}
	resp, err := d.cli.ContainerCreate(ctx, cfg, hostCfg, netCfg, nil, nome)
	if err != nil {
		return err
	}
	return d.cli.ContainerStart(ctx, resp.ID, container.StartOptions{})
}

// bindingsParaPorta monta as publicações de porta de um proxy SOCKS5 a
// partir de cfg.SocksBindIP: "127.0.0.1" publica só no loopback, "0.0.0.0"
// publica em todas as interfaces, e qualquer outra IP (uma interface de
// rede do host, já validada em validaSocksBindIP) publica nela E no
// loopback, pra não perder o acesso local só porque escolheu uma IP de
// rede específica. Usada tanto pro SOCKS_PORT compartilhado quanto pra
// cada porta dedicada de pool em portasDedicadas, que seguem a mesma
// política de acesso.
func bindingsParaPorta(cfg Config, porta string) []nat.PortBinding {
	switch cfg.SocksBindIP {
	case "127.0.0.1":
		return []nat.PortBinding{{HostIP: "127.0.0.1", HostPort: porta}}
	case "0.0.0.0", "":
		return []nat.PortBinding{{HostIP: "0.0.0.0", HostPort: porta}}
	default:
		return []nat.PortBinding{
			{HostIP: "127.0.0.1", HostPort: porta},
			{HostIP: cfg.SocksBindIP, HostPort: porta},
		}
	}
}

// portasDedicadas lista o range inteiro de portas SOCKS5 dedicadas
// (portaDedicadaBase..+portaDedicadaQtde, em pools.go) que o balanceador
// pode abrir sob demanda pra um pool com porta própria. Publicadas todas
// de uma vez na criação do balanceador: uma porta publicada sem ninguém
// escutando dentro do container só fica de ouvido, sem efeito nenhum, até
// o balanceador abrir o listener correspondente (GerenciadorPools.Sincroniza).
func portasDedicadas() []string {
	portas := make([]string, portaDedicadaQtde)
	for i := range portas {
		portas[i] = strconv.Itoa(portaDedicadaBase + i)
	}
	return portas
}

// envDoBalanceador monta as variáveis de ambiente do container do
// balanceador, incluindo o segredo interno que ele exige na API (8081).
func envDoBalanceador(cfg Config) []string {
	return []string{
		"SOCKS_PORT=1080",
		"API_PORT=8081",
		"INTERNAL_TOKEN=" + cfg.InternalToken,
		fmt.Sprintf("HEALTH_INTERVAL=%d", cfg.HealthInterval),
		fmt.Sprintf("HEALTH_FAILS=%d", cfg.HealthFails),
		fmt.Sprintf("HEALTH_TARGET=%s", cfg.HealthTarget),
		fmt.Sprintf("DIAL_TIMEOUT=%d", cfg.DialTimeout),
		fmt.Sprintf("CONN_HISTORY=%d", cfg.ConnHistory),
	}
}

// CriaBalanceador sobe o balanceador na rede do projeto, publicando
// SOCKS_PORT, API_PORT, e todo o range de portas dedicadas no host.
func (d *Docker) CriaBalanceador(ctx context.Context) error {
	exposedPorts := nat.PortSet{
		"1080/tcp": struct{}{},
		"8081/tcp": struct{}{},
	}
	portBindings := nat.PortMap{
		"1080/tcp": bindingsParaPorta(d.cfg, d.cfg.SocksPort),
		"8081/tcp": {{HostIP: "0.0.0.0", HostPort: d.cfg.ApiPort}},
	}
	for _, porta := range portasDedicadas() {
		chave := nat.Port(porta + "/tcp")
		exposedPorts[chave] = struct{}{}
		portBindings[chave] = bindingsParaPorta(d.cfg, porta)
	}

	cfg := &container.Config{
		Image:        d.cfg.BalancerImage,
		Env:          envDoBalanceador(d.cfg),
		ExposedPorts: exposedPorts,
	}
	hostCfg := &container.HostConfig{
		PortBindings: portBindings,
	}
	netCfg := &network.NetworkingConfig{
		EndpointsConfig: map[string]*network.EndpointSettings{
			d.cfg.NetworkName: {},
		},
	}
	resp, err := d.cli.ContainerCreate(ctx, cfg, hostCfg, netCfg, nil, "cyclops-balancer")
	if err != nil {
		return err
	}
	return d.cli.ContainerStart(ctx, resp.ID, container.StartOptions{})
}

// IPNaRede devolve o IP do container na rede do projeto, para o controlador
// falar com o microsocks dele (porta 1090) sem precisar publicar porta nenhuma.
func (d *Docker) IPNaRede(ctx context.Context, nome string) (string, error) {
	info, err := d.cli.ContainerInspect(ctx, nome)
	if err != nil {
		return "", err
	}
	rede, ok := info.NetworkSettings.Networks[d.cfg.NetworkName]
	if !ok || rede.IPAddress == "" {
		return "", fmt.Errorf("container %s sem IP na rede %s", nome, d.cfg.NetworkName)
	}
	return rede.IPAddress, nil
}

// EstaRodando diz se o container está de pé, para saber se dá para rodar
// switch-server nele ou se é preciso reiniciá-lo primeiro.
func (d *Docker) EstaRodando(ctx context.Context, nome string) (bool, error) {
	info, err := d.cli.ContainerInspect(ctx, nome)
	if err != nil {
		return false, err
	}
	return info.State != nil && info.State.Running, nil
}

// TrocaServidor executa o switch-server dentro do container, sem reiniciá-lo.
func (d *Docker) TrocaServidor(ctx context.Context, nome, servidor string, timeout time.Duration) error {
	execCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	criado, err := d.cli.ContainerExecCreate(execCtx, nome, container.ExecOptions{
		Cmd:          []string{"switch-server", servidor},
		AttachStdout: true,
		AttachStderr: true,
	})
	if err != nil {
		return err
	}
	resp, err := d.cli.ContainerExecAttach(execCtx, criado.ID, container.ExecStartOptions{})
	if err != nil {
		return err
	}
	defer resp.Close()

	// Drena a saída para o exec terminar; não precisamos do conteúdo aqui.
	buf := make([]byte, 4096)
	for {
		if _, err := resp.Reader.Read(buf); err != nil {
			break
		}
	}

	inspecao, err := d.cli.ContainerExecInspect(execCtx, criado.ID)
	if err != nil {
		return err
	}
	if inspecao.ExitCode != 0 {
		return fmt.Errorf("switch-server saiu com código %d", inspecao.ExitCode)
	}
	return nil
}

// ReiniciaGateway é o último recurso quando a troca de servidor não resolve.
func (d *Docker) ReiniciaGateway(ctx context.Context, nome string) error {
	timeout := 10
	return d.cli.ContainerRestart(ctx, nome, container.StopOptions{Timeout: &timeout})
}

type logWriter struct{}

func (logWriter) Write(p []byte) (int, error) {
	logPrintf("%s", p)
	return len(p), nil
}
