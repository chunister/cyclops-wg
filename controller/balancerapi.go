package main

import (
	"bytes"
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
	Origem  string    `json:"origem"`
	Destino string    `json:"destino"`
	Gateway string    `json:"gateway"`
}

// ConexoesRecentes busca as últimas conexões vistas pelo balanceador.
func ConexoesRecentes(enderecoAPI string) ([]Conexao, error) {
	cliente := &http.Client{Timeout: 5 * time.Second}
	resp, err := cliente.Get(enderecoAPI + "/conexoes")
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
func Throughput(enderecoAPI string) (upload, download int64, err error) {
	cliente := &http.Client{Timeout: 5 * time.Second}
	resp, err := cliente.Get(enderecoAPI + "/throughput")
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
func ProximoEnderecoGateway(enderecoAPI, token string) (string, error) {
	cliente := &http.Client{Timeout: 5 * time.Second}
	resp, err := cliente.Get(enderecoAPI + "/next?token=" + url.QueryEscape(token))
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
// gateways ativos do pool de token, e a porta dedicada dele (ou "" se não
// tiver uma), via PUT /pools/{token}. Cria o pool no balanceador se ainda
// não existir, ou atualiza o já existente, sem precisar reiniciá-lo.
func SincronizaPoolBalanceador(enderecoAPI, token string, enderecos []string, porta string) error {
	corpo, err := json.Marshal(struct {
		Enderecos []string `json:"enderecos"`
		Porta     string   `json:"porta"`
	}{Enderecos: enderecos, Porta: porta})
	if err != nil {
		return err
	}

	req, err := http.NewRequest(http.MethodPut, enderecoAPI+"/pools/"+url.PathEscape(token), bytes.NewReader(corpo))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")

	cliente := &http.Client{Timeout: 5 * time.Second}
	resp, err := cliente.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusNoContent {
		return fmt.Errorf("balanceador respondeu %d", resp.StatusCode)
	}
	return nil
}

// RemovePoolBalanceador libera o pool de token no balanceador (fecha a
// porta dedicada, se houver, e tira o pool da rotação), via DELETE
// /pools/{token}.
func RemovePoolBalanceador(enderecoAPI, token string) error {
	req, err := http.NewRequest(http.MethodDelete, enderecoAPI+"/pools/"+url.PathEscape(token), nil)
	if err != nil {
		return err
	}

	cliente := &http.Client{Timeout: 5 * time.Second}
	resp, err := cliente.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusNoContent {
		return fmt.Errorf("balanceador respondeu %d", resp.StatusCode)
	}
	return nil
}
