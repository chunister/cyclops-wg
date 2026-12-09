// Página de administração: dashboard, tokens de operador e usuários SSH. O ADMIN_TOKEN,
// os tokens e as chaves privadas recém-criadas vivem só em variáveis desta
// aba: nada é gravado no navegador, e tudo o que vem do servidor entra na
// página por textContent, nunca como HTML.
"use strict";

let adminToken = ""; // só em memória
let tokenCriado = ""; // idem; apagado ao fechar o aviso
let usuarioToken = ""; // token do usuário recém-criado
let usuarioChave = ""; // chave privada recém-gerada: o servidor não a guarda
let usuarioNome = ""; // conta recém-criada, pra montar o roteiro
let tokenOperador = ""; // nome do operador do token recém-criado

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

function selecionaAba(nome) {
  for (const aba of ["dashboard", "tokens", "usuarios"]) {
    const ativa = aba === nome;
    $("aba-" + aba).hidden = !ativa;
    $("tab-" + aba).className = ativa ? "aba ativa" : "aba";
    $("tab-" + aba).setAttribute("aria-pressed", String(ativa));
  }
  document.body.classList.toggle("tela-larga", nome === "dashboard");
  mensagem("");
  if (nome === "dashboard") iniciaDashboard();
  else paraDashboard();
  if (nome === "usuarios") carregaUsuarios();
}

function sair() {
  adminToken = "";
  fechaCriado();
  fechaUsuarioCriado();
  $("lista").replaceChildren();
  $("lista-usuarios").replaceChildren();
  limpaDashboard();
  $("admin-token").value = "";
  mensagem("");
  selecionaAba("tokens");
  mostraPainel(false);
}

function celula(texto) {
  const td = document.createElement("td");
  td.textContent = texto;
  return td;
}

// Ações que não se desfazem pedem um segundo clique: o primeiro só arma o
// botão por 4 segundos (rótulo curto, pra não mexer no layout) e explica na
// linha de mensagem o que vai acontecer. executa() devolve true se deu certo.
function botaoComConfirmacao(rotulo, aviso, executa) {
  const botao = document.createElement("button");
  botao.type = "button";
  botao.className = "perigo";
  botao.textContent = rotulo;
  let armado = null;
  botao.addEventListener("click", async () => {
    if (armado === null) {
      botao.textContent = "Confirmar?";
      botao.className = "confirmar";
      mensagem(aviso);
      armado = setTimeout(() => {
        armado = null;
        botao.textContent = rotulo;
        botao.className = "perigo";
        mensagem("");
      }, 4000);
      return;
    }
    clearTimeout(armado);
    armado = null;
    botao.disabled = true;
    const ok = await executa();
    if (!ok) {
      botao.disabled = false;
      botao.textContent = rotulo;
      botao.className = "perigo";
    }
  });
  return botao;
}

function botaoRevogar(item) {
  return botaoComConfirmacao("Revogar", "Revogar o token de " + item.operador + " derruba o pool dele. Clique em Confirmar? em até 4 segundos.", async () => {
    const resp = await api("DELETE", "/admin/tokens/" + encodeURIComponent(item.id));
    if (resp.status === 204) {
      mensagem("Token de " + item.operador + " revogado" + (item.pool ? " e pool liberado." : "."));
      await carrega();
      return true;
    }
    mensagem(await textoDoErro(resp), true);
    return false;
  });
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
  tokenOperador = "";
  $("criado-token").textContent = "";
  $("criado-passos").textContent = "";
  $("criado-operador").textContent = "";
  $("criado").hidden = true;
}

// Endereços como o operador os enxerga depois de abrir o túnel (-L 9090 e -L 1080).
const API_DO_OPERADOR = "http://127.0.0.1:9090";
const PROXY_DO_OPERADOR = "127.0.0.1:1080";

// Roteiro do operador para um token: criar o pool, conferir o IP de saída,
// olhar os gateways e liberar o pool quando acabar.
function montaPassosDoToken(token) {
  const auth = "-H 'Authorization: Bearer " + token + "'";
  return [
    "# 1. Com o túnel SSH aberto (ou direto na VM), cria o pool (2 gateways ativos):",
    "curl -s -X POST " + API_DO_OPERADOR + "/pools " + auth + " -d '{\"tamanho\": 2}'",
    "",
    "# 2. Confere o IP de saída pelo proxy (repita: os IPs se alternam entre os gateways):",
    "curl --socks5-hostname " + token + ":x@" + PROXY_DO_OPERADOR + " https://ifconfig.me",
    "",
    "# 3. Vê os gateways do pool e, quando terminar, libera:",
    "curl -s " + API_DO_OPERADOR + "/pools/me " + auth,
    "curl -s -X DELETE " + API_DO_OPERADOR + "/pools/me " + auth,
  ].join("\n");
}

function mostraCriado(operador, token) {
  tokenCriado = token;
  tokenOperador = operador;
  $("criado-operador").textContent = operador;
  $("criado-token").textContent = token;
  $("criado-passos").textContent = montaPassosDoToken(token);
  $("criado").hidden = false;
}

// ---- Usuários SSH ----

const ROTULO_DA_FAIXA = { ok: "ok", atencao: "atenção", rotacionar: "rotacionar" };
// Classes fixas: nada que vem do servidor vira nome de classe.
const CLASSE_DA_FAIXA = { ok: "faixa faixa-ok", atencao: "faixa faixa-atencao", rotacionar: "faixa faixa-rotacionar" };

function textoDaIdade(dias) {
  if (dias === 0) return "hoje";
  return "há " + dias + (dias === 1 ? " dia" : " dias");
}

// A faixa vem do servidor (ok, atencao, rotacionar). A cor é reforçada por
// texto, pra quem não distingue cores.
function celulaDaChave(item) {
  const td = document.createElement("td");
  const faixa = ROTULO_DA_FAIXA[item.faixa] ? item.faixa : "rotacionar";
  const selo = document.createElement("span");
  selo.className = CLASSE_DA_FAIXA[faixa];
  selo.textContent = textoDaIdade(item.idade_dias) + " · " + ROTULO_DA_FAIXA[faixa];
  selo.setAttribute("title", item.fingerprint);
  td.append(selo);
  return td;
}

function celulaDoUsuario(item) {
  const td = document.createElement("td");
  td.textContent = item.usuario;
  if (!item.operador) {
    const aviso = document.createElement("div");
    aviso.className = "legenda";
    aviso.textContent = "token revogado";
    td.append(aviso);
  }
  return td;
}

function botaoNovaChave(item) {
  return botaoComConfirmacao("Nova chave", "A chave atual de " + item.usuario + " deixa de valer na hora. Clique em Confirmar? em até 4 segundos.", async () => {
    const resp = await api("POST", "/admin/usuarios/" + encodeURIComponent(item.usuario) + "/chave");
    if (resp.status !== 200) {
      mensagem(await textoDoErro(resp), true);
      return false;
    }
    const nova = await resp.json();
    mensagem("Chave nova gerada para " + nova.usuario + ". A anterior não vale mais.");
    mostraUsuarioCriado(nova.usuario, nova.chave_privada, "");
    await carregaUsuarios();
    return true;
  });
}

function botaoRemoverUsuario(item) {
  return botaoComConfirmacao("Remover", "Remover " + item.usuario + " apaga a conta, o token e o pool. Clique em Confirmar? em até 4 segundos.", async () => {
    const resp = await api("DELETE", "/admin/usuarios/" + encodeURIComponent(item.usuario));
    if (resp.status !== 204) {
      mensagem(await textoDoErro(resp), true);
      return false;
    }
    mensagem("Usuário " + item.usuario + " removido, com o token e o pool.");
    await carregaUsuarios();
    return true;
  });
}

async function carregaUsuarios() {
  const resp = await api("GET", "/admin/usuarios");
  if (!resp.ok) {
    mensagem(await textoDoErro(resp), true);
    return false;
  }
  const itens = await resp.json();
  const corpo = $("lista-usuarios");
  corpo.replaceChildren();
  for (const item of itens) {
    const tr = document.createElement("tr");
    tr.append(celulaDoUsuario(item), celula(item.descricao), celulaDaChave(item), celula(item.pool ? "sim" : "não"));
    const acao = document.createElement("td");
    acao.append(botaoNovaChave(item), botaoRemoverUsuario(item));
    tr.append(acao);
    corpo.append(tr);
  }
  $("vazio-usuarios").hidden = itens.length > 0;
  $("tabela-usuarios").hidden = itens.length === 0;
  return true;
}

function fechaUsuarioCriado() {
  usuarioToken = "";
  usuarioChave = "";
  usuarioNome = "";
  $("usuario-chave").textContent = "";
  $("usuario-token").textContent = "";
  $("usuario-passos").textContent = "";
  $("usuario-criado-nome").textContent = "";
  $("usuario-criado").hidden = true;
}

// Roteiro do operador para o acesso SSH: salvar a chave, abrir o túnel e, se
// houver token (usuário recém-criado), criar o pool, conferir o IP e liberar.
// vm vem do campo digitado pelo admin; vazio vira o marcador IP_DA_VM.
function montaPassosDoUsuario(usuario, token, vm) {
  const arquivo = "~/" + usuario + ".key";
  const destino = vm.trim() === "" ? "IP_DA_VM" : vm.trim();
  const passos = [
    "# 1. Salva a chave privada: rode o comando, cole o texto inteiro da chave e aperte Ctrl+D:",
    "cat > " + arquivo,
    "chmod 600 " + arquivo,
    "",
    "# 2. Abre o túnel e deixa este terminal aberto:",
    "ssh -i " + arquivo + " -N -L 1080:127.0.0.1:1080 -L 9090:127.0.0.1:9090 " + usuario + "@" + destino,
  ];
  if (token !== "") {
    passos.push("", "# 3. Em outro terminal:", montaPassosDoToken(token));
  }
  return passos.join("\n");
}

function rendePassosDoUsuario() {
  $("usuario-passos").textContent = montaPassosDoUsuario(usuarioNome, usuarioToken, $("usuario-vm").value);
  marcaEnderecoEscolhido();
}

// token vazio = só trocou a chave: o bloco do token some.
function mostraUsuarioCriado(usuario, chave, token) {
  usuarioNome = usuario;
  usuarioChave = chave;
  usuarioToken = token;
  $("usuario-criado-nome").textContent = usuario;
  $("usuario-chave").textContent = chave;
  $("usuario-token").textContent = token;
  $("usuario-token-bloco").hidden = token === "";
  rendePassosDoUsuario();
  carregaEnderecosDaVm();
  $("baixar-script-usuario").textContent = token === "" ? "Baixar script (túnel)" : "Baixar script completo";
  $("usuario-criado").hidden = false;
}

// ---- Script pronto para o operador ----

// O endereço digitado entra num script de shell: só passa IP ou nome de máquina.
function enderecoSeguro(vm) {
  const v = vm.trim();
  return /^[A-Za-z0-9._:-]{1,253}$/.test(v) ? v : "IP_DA_VM";
}

function nomeSeguro(nome) {
  return nome.replace(/[^A-Za-z0-9_.-]/g, "-");
}

const Q = "'"; // aspa simples do shell

// Função de shell que chama a API do controlador e diz o resultado: sem ela,
// um túnel fechado ou um 204 (sem corpo) deixam o terminal mudo.
function linhasDoAuxiliar() {
  return [
    "chama() {",
    "  corpo=$(mktemp)",
    '  codigo=$(curl -sS -o "$corpo" -w ' + Q + '%{http_code}' + Q + ' -X "$1" "$API$2" -H "Authorization: Bearer $TOKEN" ${3:+-d "$3"}) || {',
    '    echo "Não consegui falar com $API. O túnel está aberto? (bash $0 tunel, em outro terminal)" >&2; rm -f "$corpo"; exit 1; }',
    '  cat "$corpo"; [ -s "$corpo" ] && echo',
    '  rm -f "$corpo"',
    '  case "$codigo" in',
    '    2*) echo "ok (HTTP $codigo)" >&2 ;;',
    '    *) echo "erro: HTTP $codigo" >&2; exit 1 ;;',
    "  esac",
    "}",
  ];
}

// Linhas com as ações do operador sobre o pool dele: usam $TOKEN, $API e $PROXY.
function linhasDasAcoesDoPool() {
  return [
    "  criar)",
    "    chama POST /pools " + Q + '{"tamanho": 2}' + Q + " ;;",
    "  ip)",
    '    for i in 1 2 3 4; do curl -sS --socks5-hostname "$TOKEN:x@$PROXY" https://ifconfig.me || { echo "Proxy inacessível em $PROXY. O túnel está aberto?" >&2; exit 1; }; echo; done ;;',
    "  ver)",
    "    chama GET /pools/me ;;",
    "  liberar)",
    "    chama DELETE /pools/me ;;",
  ];
}

// Script só do token (sem SSH): para quem já tem o túnel ou roda na própria VM.
function montaScriptDoToken(operador, token) {
  const nome = nomeSeguro(operador);
  return [
    "#!/usr/bin/env bash",
    "# Cyclops: acesso do operador " + nome + ". Contém o token: não compartilhe este arquivo.",
    "# Uso: bash cyclops-" + nome + ".sh criar | ip | ver | liberar   (com o túnel SSH aberto)",
    "set -eu",
    'PORTA_API="${PORTA_API:-9090}"',
    'PORTA_PROXY="${PORTA_PROXY:-1080}"',
    'API="http://127.0.0.1:$PORTA_API"',
    'PROXY="127.0.0.1:$PORTA_PROXY"',
    "TOKEN='" + token + "'",
    ...linhasDoAuxiliar(),
    'case "${1:-ajuda}" in',
    ...linhasDasAcoesDoPool(),
    "  *)",
    '    echo "uso: bash $0 criar | ip | ver | liberar"; exit 1 ;;',
    "esac",
    "",
  ].join("\n");
}

// Script completo do usuário SSH: grava a chave, abre o túnel e, se houver
// token, também cria o pool, confere o IP, lista e libera.
function montaScriptDoUsuario(usuario, chave, token, vm) {
  const destino = enderecoSeguro(vm);
  const nome = nomeSeguro(usuario);
  const linhas = [
    "#!/usr/bin/env bash",
    "# Cyclops: acesso do operador " + nome + ". Contém a chave privada" + (token === "" ? "" : " e o token") + ": não compartilhe este arquivo.",
    "# Uso: bash cyclops-" + nome + ".sh [tunel [IP_DA_VM]]" + (token === "" ? "" : " | criar | ip | ver | liberar"),
    "#   tunel   abre o túnel SSH (fica aberto: deixe este terminal assim)",
    "#   Portas locais ocupadas? Troque: PORTA_API=19090 PORTA_PROXY=11080 bash cyclops-" + nome + ".sh (use as mesmas nos outros comandos)",
    "set -eu",
    "umask 077",
    'PORTA_API="${PORTA_API:-9090}"',
    'PORTA_PROXY="${PORTA_PROXY:-1080}"',
    'API="http://127.0.0.1:$PORTA_API"',
    'PROXY="127.0.0.1:$PORTA_PROXY"',
    "USUARIO='" + nome + "'",
    "VM_PADRAO='" + destino + "'",
  ];
  if (token !== "") linhas.push("TOKEN='" + token + "'");
  linhas.push(
    'CHAVE="$HOME/.ssh/cyclops-$USUARIO.key"',
    'mkdir -p "$HOME/.ssh"',
    'if [ ! -f "$CHAVE" ]; then',
    "  cat > \"$CHAVE\" <<'CYCLOPS_CHAVE'",
    chave.trimEnd(),
    "CYCLOPS_CHAVE",
    "fi",
    'chmod 600 "$CHAVE"',
    ...linhasDoAuxiliar(),
    'case "${1:-tunel}" in',
    "  tunel)",
    '    echo "Túnel aberto enquanto este terminal ficar assim. Em outro terminal: bash $0 criar | ip | ver | liberar"',
    '    exec ssh -i "$CHAVE" -o IdentitiesOnly=yes -N -L "$PORTA_PROXY:127.0.0.1:1080" -L "$PORTA_API:127.0.0.1:9090" "$USUARIO@${2:-$VM_PADRAO}" ;;',
  );
  if (token !== "") linhas.push(...linhasDasAcoesDoPool());
  linhas.push("  *)", '    echo "uso: bash $0 [tunel [IP_DA_VM]]' + (token === "" ? "" : " | criar | ip | ver | liberar") + '"; exit 1 ;;', "esac", "");
  return linhas.join("\n");
}

// Baixa um texto como arquivo, sem passar por servidor: o conteúdo (chave e
// token) nunca sai desta aba.
function baixaArquivo(nome, texto) {
  const url = URL.createObjectURL(new Blob([texto], { type: "text/x-shellscript" }));
  const link = document.createElement("a");
  link.href = url;
  link.download = nome;
  document.body.append(link);
  link.click();
  link.remove();
  setTimeout(() => URL.revokeObjectURL(url), 1000);
}

// IPs do host, para o admin só escolher o endereço da VM. Falhou? O campo continua manual.
async function carregaEnderecosDaVm() {
  const lista = $("usuario-vm-opcoes");
  lista.replaceChildren();
  try {
    const resp = await api("GET", "/admin/interfaces");
    if (!resp.ok) return;
    const itens = await resp.json();
    for (const item of itens) {
      const botao = document.createElement("button");
      botao.type = "button";
      botao.dataset.ip = item.ip;
      botao.setAttribute("aria-pressed", "false");
      botao.title = "Usar " + item.ip + " (" + item.interface + ")";
      botao.textContent = item.ip + "  " + item.interface;
      botao.addEventListener("click", () => {
        $("usuario-vm").value = item.ip;
        rendePassosDoUsuario();
      });
      lista.append(botao);
    }
    if (itens.length > 0 && $("usuario-vm").value.trim() === "") {
      $("usuario-vm").value = itens[0].ip;
      rendePassosDoUsuario();
    }
    marcaEnderecoEscolhido();
  } catch (e) {
    // sem lista: o admin digita
  }
}

// Destaca o botão cujo IP é o que está no campo (digitado ou clicado).
function marcaEnderecoEscolhido() {
  const atual = $("usuario-vm").value.trim();
  for (const botao of $("usuario-vm-opcoes").children) {
    botao.setAttribute("aria-pressed", String(botao.dataset.ip === atual));
  }
}

async function copia(texto, aviso) {
  try {
    await navigator.clipboard.writeText(texto);
    mensagem(aviso);
  } catch (e) {
    mensagem("Não consegui copiar sozinho: selecione o texto e copie com Ctrl+C.", true);
  }
}

// ---- Ligações ----

$("form-entrada").addEventListener("submit", async (evento) => {
  evento.preventDefault();
  adminToken = $("admin-token").value.trim();
  $("admin-token").value = "";
  if (await carrega()) {
    mensagem("");
    mostraPainel(true);
    selecionaAba("dashboard");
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

$("form-usuario").addEventListener("submit", async (evento) => {
  evento.preventDefault();
  const nome = $("usuario-nome").value.trim();
  const descricao = $("usuario-descricao").value.trim();
  const resp = await api("POST", "/admin/usuarios", { nome, descricao });
  if (resp.status !== 201) {
    mensagem(await textoDoErro(resp), true);
    return;
  }
  const criado = await resp.json();
  $("usuario-nome").value = "";
  $("usuario-descricao").value = "";
  mensagem("Usuário " + criado.usuario + " criado.");
  mostraUsuarioCriado(criado.usuario, criado.chave_privada, criado.token);
  await carregaUsuarios();
});

$("copiar").addEventListener("click", () => copia(tokenCriado, "Token copiado."));
$("copiar-chave").addEventListener("click", () => copia(usuarioChave, "Chave privada copiada."));
$("copiar-usuario-token").addEventListener("click", () => copia(usuarioToken, "Token copiado."));
$("copiar-passos").addEventListener("click", () => copia($("criado-passos").textContent, "Roteiro copiado."));
$("copiar-roteiro").addEventListener("click", () => copia($("usuario-passos").textContent, "Roteiro copiado."));
$("usuario-vm").addEventListener("input", rendePassosDoUsuario);
$("baixar-script-token").addEventListener("click", () => baixaArquivo("cyclops-" + nomeSeguro(tokenOperador) + ".sh", montaScriptDoToken(tokenOperador, tokenCriado)));
$("baixar-script-usuario").addEventListener("click", () => baixaArquivo("cyclops-" + nomeSeguro(usuarioNome) + ".sh", montaScriptDoUsuario(usuarioNome, usuarioChave, usuarioToken, $("usuario-vm").value)));
$("fechar-criado").addEventListener("click", fechaCriado);
$("fechar-usuario-criado").addEventListener("click", fechaUsuarioCriado);
$("tab-dashboard").addEventListener("click", () => selecionaAba("dashboard"));
$("tab-tokens").addEventListener("click", () => selecionaAba("tokens"));
$("tab-usuarios").addEventListener("click", () => selecionaAba("usuarios"));
$("sair").addEventListener("click", sair);
