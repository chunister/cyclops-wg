package main

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"time"
)

// Conexao espelha o que o balanceador devolve em GET /conexoes: só para
// mostrar no dashboard, de onde veio o cliente e por qual gateway ele saiu.
type Conexao struct {
	Quando  time.Time `json:"quando"`
	Pool    string    `json:"pool"`
	Origem  string    `json:"origem"`
	Destino string    `json:"destino"`
	Gateway string    `json:"gateway"`
	IPSaida string    `json:"ip_saida"`
}

// cabecalhoSegredo é o cabeçalho com que o controlador prova ao balanceador
// que é ele quem está chamando a API (porta 8081): o balanceador o exige em
// todas as rotas quando tem INTERNAL_TOKEN.
const cabecalhoSegredo = "X-Internal-Token"

// geraSegredoInterno cria o segredo compartilhado entre controlador e
// balanceador: 32 bytes aleatórios em hexadecimal. É gerado de novo a cada
// subida do controlador, que também recria o balanceador, então os dois
// nunca ficam dessincronizados e ninguém precisa configurar nada.
func geraSegredoInterno() (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}

// chamaBalanceador faz um pedido à API do balanceador já com o segredo
// interno no cabeçalho, pra nenhuma função esquecer de mandá-lo.
func chamaBalanceador(metodo, endereco, segredo string, corpo []byte) (*http.Response, error) {
	var leitor *bytes.Reader
	if corpo != nil {
		leitor = bytes.NewReader(corpo)
	}
	var req *http.Request
	var err error
	if leitor != nil {
		req, err = http.NewRequest(metodo, endereco, leitor)
	} else {
		req, err = http.NewRequest(metodo, endereco, nil)
	}
	if err != nil {
		return nil, err
	}
	if corpo != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if segredo != "" {
		req.Header.Set(cabecalhoSegredo, segredo)
	}
	cliente := &http.Client{Timeout: 5 * time.Second}
	return cliente.Do(req)
}

// ConexoesRecentes busca as últimas conexões vistas pelo balanceador, de
// todos os pools (visão do admin e do dashboard).
func ConexoesRecentes(enderecoAPI, segredo string) ([]Conexao, error) {
	return buscaConexoes(enderecoAPI+"/conexoes", segredo)
}

// ConexoesDoPool busca só as conexões do pool do token, pra cada operador
// ver apenas as dele.
func ConexoesDoPool(enderecoAPI, token, segredo string) ([]Conexao, error) {
	return buscaConexoes(enderecoAPI+"/conexoes?token="+url.QueryEscape(token), segredo)
}

func buscaConexoes(endereco, segredo string) ([]Conexao, error) {
	resp, err := chamaBalanceador(http.MethodGet, endereco, segredo, nil)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("balanceador respondeu %d", resp.StatusCode)
	}

	var conexoes []Conexao
	if err := json.NewDecoder(resp.Body).Decode(&conexoes); err != nil {
		return nil, err
	}
	return conexoes, nil
}

// Throughput busca os totais acumulados de upload/download do balanceador.
// Quem chama calcula a taxa comparando duas leituras no tempo, como o
// dashboard já faz com a amostra de CPU do host.
func Throughput(enderecoAPI, segredo string) (upload, download int64, err error) {
	return buscaThroughput(enderecoAPI+"/throughput", segredo)
}

// ThroughputDoPool busca os totais só do pool do token.
func ThroughputDoPool(enderecoAPI, token, segredo string) (upload, download int64, err error) {
	return buscaThroughput(enderecoAPI+"/throughput?token="+url.QueryEscape(token), segredo)
}

func buscaThroughput(endereco, segredo string) (upload, download int64, err error) {
	resp, err := chamaBalanceador(http.MethodGet, endereco, segredo, nil)
	if err != nil {
		return 0, 0, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return 0, 0, fmt.Errorf("balanceador respondeu %d", resp.StatusCode)
	}

	var r struct {
		UploadBytes   int64 `json:"upload_bytes"`
		DownloadBytes int64 `json:"download_bytes"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&r); err != nil {
		return 0, 0, err
	}
	return r.UploadBytes, r.DownloadBytes, nil
}

// ProximoEnderecoGateway pergunta ao balanceador qual gateway (endereço
// interno, host:porta) do pool de token atenderia a próxima conexão, sem
// consumir essa vez do round-robin. Usado por GET /next do controlador pra
// resolver o IP de saída correspondente antes de devolver a resposta.
func ProximoEnderecoGateway(enderecoAPI, token, segredo string) (string, error) {
	resp, err := chamaBalanceador(http.MethodGet, enderecoAPI+"/next?token="+url.QueryEscape(token), segredo, nil)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("balanceador respondeu %d", resp.StatusCode)
	}

	var r struct {
		Addr string `json:"addr"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&r); err != nil {
		return "", err
	}
	return r.Addr, nil
}

// SincronizaPoolBalanceador manda ao balanceador a lista atual de
// gateways ativos do pool de token e o IP de saída de cada um (endereço do
// gateway -> IP de saída), via PUT /pools/{token}. Cria o pool no
// balanceador se ainda não existir, ou atualiza o já existente, sem
// precisar reiniciá-lo. O balanceador grava o IP de saída em cada conexão no
// momento em que ela acontece.
func SincronizaPoolBalanceador(enderecoAPI, token string, enderecos []string, ipsSaida map[string]string, segredo string) error {
	corpo, err := json.Marshal(struct {
		Enderecos []string          `json:"enderecos"`
		IPsSaida  map[string]string `json:"ips_saida"`
	}{Enderecos: enderecos, IPsSaida: ipsSaida})
	if err != nil {
		return err
	}

	resp, err := chamaBalanceador(http.MethodPut, enderecoAPI+"/pools/"+url.PathEscape(token), segredo, corpo)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusNoContent {
		return fmt.Errorf("balanceador respondeu %d", resp.StatusCode)
	}
	return nil
}

// RemovePoolBalanceador libera o pool de token no balanceador (tira o pool
// da rotação), via DELETE /pools/{token}.
func RemovePoolBalanceador(enderecoAPI, token, segredo string) error {
	resp, err := chamaBalanceador(http.MethodDelete, enderecoAPI+"/pools/"+url.PathEscape(token), segredo, nil)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusNoContent {
		return fmt.Errorf("balanceador respondeu %d", resp.StatusCode)
	}
	return nil
}
