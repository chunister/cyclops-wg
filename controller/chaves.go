package main

import (
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/pem"
	"errors"
	"fmt"
	"strings"
	"time"
)

// ParDeChaves é um par ed25519 recém-gerado. A privada só existe neste valor:
// quem chama a entrega uma vez e a descarta, nada a grava.
type ParDeChaves struct {
	Privada     string // PEM "OPENSSH PRIVATE KEY", pronta pra salvar como id_ed25519
	Publica     string // uma linha de authorized_keys: "ssh-ed25519 <base64> <comentário>"
	Fingerprint string // "SHA256:<base64>", o mesmo que o ssh-keygen -l mostra
}

// GeraParDeChaves cria um par ed25519 sem senha, no formato do OpenSSH, sem
// depender de golang.org/x/crypto. O comentário vai na pública e na privada.
func GeraParDeChaves(comentario string) (ParDeChaves, error) {
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return ParDeChaves{}, fmt.Errorf("gerando chave: %w", err)
	}
	blob := blobPublicoEd25519(pub)

	var aleatorio [4]byte
	if _, err := rand.Read(aleatorio[:]); err != nil {
		return ParDeChaves{}, err
	}
	check := binary.BigEndian.Uint32(aleatorio[:])

	// Parte privada (sem criptografia): dois "check" iguais, tipo, pública,
	// privada (semente+pública, 64 bytes), comentário e padding 1,2,3...
	var interno []byte
	interno = binary.BigEndian.AppendUint32(interno, check)
	interno = binary.BigEndian.AppendUint32(interno, check)
	interno = appendString(interno, []byte("ssh-ed25519"))
	interno = appendString(interno, pub)
	interno = appendString(interno, priv)
	interno = appendString(interno, []byte(comentario))
	for i := byte(1); len(interno)%8 != 0; i++ {
		interno = append(interno, i)
	}

	corpo := []byte("openssh-key-v1\x00")
	corpo = appendString(corpo, []byte("none")) // cifra
	corpo = appendString(corpo, []byte("none")) // kdf
	corpo = appendString(corpo, nil)            // opções do kdf
	corpo = binary.BigEndian.AppendUint32(corpo, 1)
	corpo = appendString(corpo, blob)
	corpo = appendString(corpo, interno)

	privada := string(pem.EncodeToMemory(&pem.Block{Type: "OPENSSH PRIVATE KEY", Bytes: corpo}))
	publica := "ssh-ed25519 " + base64.StdEncoding.EncodeToString(blob)
	if comentario != "" {
		publica += " " + comentario
	}
	return ParDeChaves{Privada: privada, Publica: publica, Fingerprint: fingerprintDoBlob(blob)}, nil
}

// FingerprintDe valida que linha é exatamente uma chave pública ed25519 em
// uma linha (sem opções como command=, que mudariam o que a chave permite) e
// devolve o fingerprint SHA256 dela.
func FingerprintDe(linha string) (string, error) {
	campos := strings.Fields(linha)
	if len(campos) < 2 || campos[0] != "ssh-ed25519" {
		return "", errors.New("esperado uma chave pública no formato \"ssh-ed25519 <base64> [comentário]\"")
	}
	blob, err := base64.StdEncoding.DecodeString(campos[1])
	if err != nil {
		return "", fmt.Errorf("chave pública não é base64 válido: %w", err)
	}
	// blob = string "ssh-ed25519" + string chave(32 bytes)
	if len(blob) != 4+11+4+ed25519.PublicKeySize || string(blob[4:15]) != "ssh-ed25519" {
		return "", errors.New("chave pública ed25519 com tamanho ou tipo inválido")
	}
	return fingerprintDoBlob(blob), nil
}

func blobPublicoEd25519(pub ed25519.PublicKey) []byte {
	blob := appendString(nil, []byte("ssh-ed25519"))
	return appendString(blob, pub)
}

func fingerprintDoBlob(blob []byte) string {
	soma := sha256.Sum256(blob)
	return "SHA256:" + base64.RawStdEncoding.EncodeToString(soma[:])
}

func appendString(dst, s []byte) []byte {
	dst = binary.BigEndian.AppendUint32(dst, uint32(len(s)))
	return append(dst, s...)
}

// FaixaDaChave diz a idade da chave em dias completos de 24 horas e a faixa de
// alerta: "ok" de 0 a 30 dias, "atencao" de 31 a 60, "rotacionar" de 61 em
// diante. Relógio atrasado (criada no futuro) conta como 0 dias, nunca negativo.
func FaixaDaChave(criada, agora time.Time) (dias int, faixa string) {
	if d := agora.Sub(criada); d > 0 {
		dias = int(d / (24 * time.Hour))
	}
	switch {
	case dias <= 30:
		return dias, "ok"
	case dias <= 60:
		return dias, "atencao"
	default:
		return dias, "rotacionar"
	}
}
