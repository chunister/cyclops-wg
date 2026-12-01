#!/bin/bash
# Cria (ou recria) o token de um operador no arquivo de tokens (TOKENS_FILE
# no .env, "./controller/tokens.json" por padrão): o token é o "usuário" na
# autenticação SOCKS5 da porta compartilhada e o valor do cabeçalho
# "Authorization: Bearer <token>" na API de pools. A senha do SOCKS5 não é
# validada, pode ser qualquer coisa.
#
# Gerido pelo admin, não por autocadastro: só quem roda este script (ou edita
# o JSON à mão) consegue emitir um token novo.
#
# Uso: scripts/add-token.sh <rótulo_do_operador> [arquivo_de_tokens]

set -u

OPERADOR="${1:-}"
ARQUIVO="${2:-controller/tokens.json}"

if [[ -z ${OPERADOR} ]]; then
    echo "Uso: $0 {rótulo_do_operador} [arquivo_de_tokens]"
    echo "Exemplo: $0 burp-operador-1"
    exit 1
fi

if ! command -v python3 >/dev/null 2>&1; then
    echo "python3 não encontrado: é usado aqui só pra editar o JSON com segurança."
    echo "Gere um token com, por exemplo: openssl rand -hex 24"
    echo "E adicione a chave \"<token>\": \"${OPERADOR}\" ao objeto JSON em ${ARQUIVO} à mão."
    exit 1
fi

TOKEN="$(openssl rand -hex 24 2>/dev/null || python3 -c 'import secrets; print(secrets.token_hex(24))')"

python3 - "$ARQUIVO" "$TOKEN" "$OPERADOR" <<'EOF'
import json
import sys

caminho, token, operador = sys.argv[1], sys.argv[2], sys.argv[3]

try:
    with open(caminho) as f:
        tokens = json.load(f)
except FileNotFoundError:
    tokens = {}

tokens[token] = operador

with open(caminho, "w") as f:
    json.dump(tokens, f, indent=2, ensure_ascii=False)
    f.write("\n")
EOF

if [[ $? -ne 0 ]]; then
    echo "Falha ao gravar ${ARQUIVO}."
    exit 1
fi

echo "Token criado para \"${OPERADOR}\" em ${ARQUIVO}:"
echo "${TOKEN}"
echo
echo "O controlador relê este arquivo a cada pedido, não precisa reiniciar."
