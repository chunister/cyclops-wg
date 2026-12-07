// Página de administração de tokens. O ADMIN_TOKEN e o token recém-criado
// vivem só em variáveis desta aba: nada é gravado no navegador, e tudo o que
// vem do servidor entra na página por textContent, nunca como HTML.
"use strict";

let adminToken = ""; // só em memória
let tokenCriado = ""; // idem; apagado ao fechar o aviso

const $ = (id) => document.getElementById(id);

function mensagem(texto, erro) {
  const el = $("mensagem");
  el.textContent = texto || "";
  el.className = erro ? "erro" : "";
}

async function api(metodo, caminho, corpo) {
  const opcoes = {
    method: metodo,
    cache: "no-store",
    headers: { Authorization: "Bearer " + adminToken },
  };
  if (corpo !== undefined) {
    opcoes.headers["Content-Type"] = "application/json";
    opcoes.body = JSON.stringify(corpo);
  }
  return fetch(caminho, opcoes);
}

async function textoDoErro(resp) {
  const texto = (await resp.text()).trim();
  if (resp.status === 401) return "ADMIN_TOKEN inválido ou ausente.";
  if (resp.status === 403) return "Endpoints de admin desabilitados: defina ADMIN_TOKEN no controlador.";
  return texto || "Erro " + resp.status + ".";
}

function mostraPainel(logado) {
  $("entrada").hidden = logado;
  $("painel").hidden = !logado;
  $("sair").hidden = !logado;
}

function sair() {
  adminToken = "";
  fechaCriado();
  $("lista").replaceChildren();
  $("admin-token").value = "";
  mensagem("");
  mostraPainel(false);
}

function celula(texto) {
  const td = document.createElement("td");
  td.textContent = texto;
  return td;
}

// Revogar pede um segundo clique: o primeiro só arma o botão por 4 segundos.
function botaoRevogar(item) {
  const botao = document.createElement("button");
  botao.type = "button";
  botao.className = "perigo";
  botao.textContent = "Revogar";
  let armado = null;
  botao.addEventListener("click", async () => {
    if (armado === null) {
      botao.textContent = "Confirmar revogação?";
      botao.className = "confirmar";
      armado = setTimeout(() => {
        armado = null;
        botao.textContent = "Revogar";
        botao.className = "perigo";
      }, 4000);
      return;
    }
    clearTimeout(armado);
    botao.disabled = true;
    const resp = await api("DELETE", "/admin/tokens/" + encodeURIComponent(item.id));
    if (resp.status === 204) {
      mensagem("Token de " + item.operador + " revogado" + (item.pool ? " e pool liberado." : "."));
      await carrega();
    } else {
      mensagem(await textoDoErro(resp), true);
      botao.disabled = false;
    }
  });
  return botao;
}

async function carrega() {
  const resp = await api("GET", "/admin/tokens");
  if (!resp.ok) {
    mensagem(await textoDoErro(resp), true);
    return false;
  }
  const itens = await resp.json();
  const corpo = $("lista");
  corpo.replaceChildren();
  for (const item of itens) {
    const tr = document.createElement("tr");
    tr.append(celula(item.operador), celula(item.id), celula(item.pool ? "sim" : "não"));
    const acao = document.createElement("td");
    acao.append(botaoRevogar(item));
    tr.append(acao);
    corpo.append(tr);
  }
  $("vazio").hidden = itens.length > 0;
  $("tabela").hidden = itens.length === 0;
  return true;
}

function fechaCriado() {
  tokenCriado = "";
  $("criado-token").textContent = "";
  $("criado-passos").textContent = "";
  $("criado-operador").textContent = "";
  $("criado").hidden = true;
}

function mostraCriado(operador, token) {
  tokenCriado = token;
  $("criado-operador").textContent = operador;
  $("criado-token").textContent = token;
  $("criado-passos").textContent = [
    "# 1. Cria o pool (2 gateways ativos):",
    "curl -s -X POST http://" + location.host + "/pools -H 'Authorization: Bearer " + token + "' -d '{\"tamanho\": 2}'",
    "",
    "# 2. Usa o proxy (o token é o usuário SOCKS5, a senha é ignorada):",
    "curl --socks5-hostname " + token + ":x@127.0.0.1:1080 https://ifconfig.me",
  ].join("\n");
  $("criado").hidden = false;
}

$("form-entrada").addEventListener("submit", async (evento) => {
  evento.preventDefault();
  adminToken = $("admin-token").value.trim();
  $("admin-token").value = "";
  if (await carrega()) {
    mensagem("");
    mostraPainel(true);
  } else {
    adminToken = "";
  }
});

$("form-novo").addEventListener("submit", async (evento) => {
  evento.preventDefault();
  const operador = $("operador").value.trim();
  const resp = await api("POST", "/admin/tokens", { operador });
  if (resp.status !== 201) {
    mensagem(await textoDoErro(resp), true);
    return;
  }
  const criado = await resp.json();
  $("operador").value = "";
  mensagem("Token criado para " + criado.operador + ".");
  mostraCriado(criado.operador, criado.token);
  await carrega();
});

$("copiar").addEventListener("click", async () => {
  try {
    await navigator.clipboard.writeText(tokenCriado);
    mensagem("Token copiado.");
  } catch (e) {
    mensagem("Não consegui copiar sozinho: selecione o token e copie com Ctrl+C.", true);
  }
});

$("fechar-criado").addEventListener("click", fechaCriado);
$("sair").addEventListener("click", sair);
