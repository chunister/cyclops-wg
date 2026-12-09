package main

import (
	"encoding/binary"
	"errors"
	"io"
	"log"
	"net"
	"strconv"
	"sync/atomic"
	"time"
)

// Servidor SOCKS5 (RFC 1928) com uma única porta de entrada, a compartilhada
// (SOCKS_PORT), que exige autenticação por usuário/senha (RFC 1929): o
// usuário é um token emitido pelo admin (scripts/add-token.sh), que
// identifica o pool de gateways daquele operador. A senha não é validada,
// pode ser qualquer valor: o token já é a credencial. Só o comando CONNECT
// é suportado.

const (
	socks5Versao       = 0x05
	semAutenticar      = 0x00
	usuarioSenha       = 0x02
	semMetodoAceitavel = 0xFF
	comandoConnect     = 0x01
	tipoIPv4           = 0x01
	tipoDominio        = 0x03
	tipoIPv6           = 0x04
)

// atendeCliente trata uma conexão na porta compartilhada: exige
// autenticação por token antes de escolher o gateway do pool dele.
func atendeCliente(conexao net.Conn, gerenciador *GerenciadorPools, timeoutConexao time.Duration, historico *HistoricoConexoes, metricas *Metricas) {
	defer conexao.Close()
	conexao.SetDeadline(time.Now().Add(30 * time.Second))

	token, err := saudacaoComToken(conexao, gerenciador)
	if err != nil {
		log.Printf("autenticação SOCKS5 falhou: %v", err)
		return
	}
	pool := gerenciador.Pool(token)
	if pool == nil {
		log.Printf("pool do token %s não está mais ativo", idDoPool(token))
		return
	}
	atendeComPool(conexao, pool, timeoutConexao, historico, metricas)
}

// atendeComPool é o miolo do atendimento: escolhe um gateway do pool, abre a conexão upstream e repassa o tráfego.
func atendeComPool(conexao net.Conn, pool *Pool, timeoutConexao time.Duration, historico *HistoricoConexoes, metricas *Metricas) {
	destino, err := leRequisicaoConnect(conexao)
	if err != nil {
		log.Printf("requisição SOCKS5 inválida: %v", err)
		return
	}

	gw := pool.Escolhe()
	if gw == nil {
		responde(conexao, 0x01) // falha geral: nenhum gateway de pé
		log.Printf("sem gateway saudável para %s", destino)
		return
	}

	upstream, err := conectaViaSocks5(gw.Addr, destino, timeoutConexao)
	if err != nil {
		gw.marcaFalha(999) // uma falha de conexão real já tira o gateway da vez seguinte
		responde(conexao, 0x01)
		log.Printf("gateway %s falhou ao conectar em %s: %v", gw.Addr, destino, err)
		return
	}
	defer upstream.Close()

	if err := responde(conexao, 0x00); err != nil {
		return
	}

	if historico != nil {
		historico.Registra(pool.id, conexao.RemoteAddr().String(), destino, gw.Addr, pool.IPSaidaDe(gw.Addr))
	}

	conexao.SetDeadline(time.Time{})
	repassa(conexao, upstream, metricas, pool)
}

// saudacaoComToken faz a negociação de método do SOCKS5 exigindo
// usuário/senha (RFC 1929): recusa com 0xFF se o cliente não oferecer o
// método 0x02, e com status de falha na subnegociação se o usuário
// (token) não corresponder a nenhum pool ativo. A senha é lida mas não
// validada. Devolve o token em caso de sucesso.
func saudacaoComToken(c net.Conn, gerenciador *GerenciadorPools) (string, error) {
	cabecalho := make([]byte, 2)
	if _, err := io.ReadFull(c, cabecalho); err != nil {
		return "", err
	}
	if cabecalho[0] != socks5Versao {
		return "", errors.New("versão não suportada")
	}
	metodos := make([]byte, cabecalho[1])
	if _, err := io.ReadFull(c, metodos); err != nil {
		return "", err
	}
	oferece := false
	for _, m := range metodos {
		if m == usuarioSenha {
			oferece = true
			break
		}
	}
	if !oferece {
		c.Write([]byte{socks5Versao, semMetodoAceitavel})
		return "", errors.New("cliente não ofereceu autenticação por usuário/senha")
	}
	if _, err := c.Write([]byte{socks5Versao, usuarioSenha}); err != nil {
		return "", err
	}

	subCabecalho := make([]byte, 2)
	if _, err := io.ReadFull(c, subCabecalho); err != nil {
		return "", err
	}
	if subCabecalho[0] != 0x01 {
		return "", errors.New("versão de subnegociação usuário/senha não suportada")
	}
	usuario := make([]byte, subCabecalho[1])
	if _, err := io.ReadFull(c, usuario); err != nil {
		return "", err
	}
	tamSenha := make([]byte, 1)
	if _, err := io.ReadFull(c, tamSenha); err != nil {
		return "", err
	}
	senha := make([]byte, tamSenha[0])
	if _, err := io.ReadFull(c, senha); err != nil {
		return "", err
	}
	_ = senha // não validada: o token (usuário) já é a credencial

	token := string(usuario)
	if gerenciador.Pool(token) == nil {
		c.Write([]byte{0x01, 0x01}) // falha na subnegociação
		return "", errors.New("token desconhecido")
	}
	if _, err := c.Write([]byte{0x01, 0x00}); err != nil {
		return "", err
	}
	return token, nil
}

func leRequisicaoConnect(c net.Conn) (string, error) {
	cabecalho := make([]byte, 4)
	if _, err := io.ReadFull(c, cabecalho); err != nil {
		return "", err
	}
	if cabecalho[0] != socks5Versao || cabecalho[1] != comandoConnect {
		return "", errors.New("só o comando CONNECT é suportado")
	}

	var host string
	switch cabecalho[3] {
	case tipoIPv4:
		ip := make([]byte, 4)
		if _, err := io.ReadFull(c, ip); err != nil {
			return "", err
		}
		host = net.IP(ip).String()
	case tipoIPv6:
		ip := make([]byte, 16)
		if _, err := io.ReadFull(c, ip); err != nil {
			return "", err
		}
		host = net.IP(ip).String()
	case tipoDominio:
		tam := make([]byte, 1)
		if _, err := io.ReadFull(c, tam); err != nil {
			return "", err
		}
		nome := make([]byte, tam[0])
		if _, err := io.ReadFull(c, nome); err != nil {
			return "", err
		}
		host = string(nome)
	default:
		return "", errors.New("tipo de endereço desconhecido")
	}

	portaBytes := make([]byte, 2)
	if _, err := io.ReadFull(c, portaBytes); err != nil {
		return "", err
	}
	porta := binary.BigEndian.Uint16(portaBytes)

	// JoinHostPort põe colchetes em IPv6 ("[::1]:443"); um Sprintf simples
	// geraria "::1:443", que net.SplitHostPort depois recusa.
	return net.JoinHostPort(host, strconv.Itoa(int(porta))), nil
}

func responde(c net.Conn, codigo byte) error {
	// BND.ADDR e BND.PORT fixos em 0: o cliente não usa esses campos no modo CONNECT comum.
	msg := []byte{socks5Versao, codigo, 0x00, tipoIPv4, 0, 0, 0, 0, 0, 0}
	_, err := c.Write(msg)
	return err
}

// escritorContador soma no contador cada byte que passa por Write, pra dar
// pra medir a taxa de transferência em tempo real (não só o total quando a
// conexão fecha, já que algumas ficam abertas por minutos).
type escritorContador struct {
	dst        io.Writer
	contadores []*atomic.Int64
}

func (w *escritorContador) Write(p []byte) (int, error) {
	n, err := w.dst.Write(p)
	if n > 0 {
		for _, c := range w.contadores {
			c.Add(int64(n))
		}
	}
	return n, err
}

// repassa copia os bytes nos dois sentidos, somando cada um no total global
// (metricas) e no do pool dono da conexão.
func repassa(cliente, upstream net.Conn, metricas *Metricas, pool *Pool) {
	feito := make(chan struct{}, 2)
	copia := func(dst io.Writer, src io.Reader, contadores ...*atomic.Int64) {
		io.Copy(&escritorContador{dst: dst, contadores: contadores}, src)
		feito <- struct{}{}
	}
	go copia(cliente, upstream, &metricas.bytesDownload, &pool.bytesDownload) // destino -> gateway -> cliente
	go copia(upstream, cliente, &metricas.bytesUpload, &pool.bytesUpload)     // cliente -> gateway -> destino
	<-feito
}
