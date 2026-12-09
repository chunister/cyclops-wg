// Aba Dashboard: o mesmo painel do terminal, somente leitura, consultando
// /admin/dashboard a cada poucos segundos enquanto a aba está à vista. Tudo o
// que vem do servidor entra na página por textContent, nunca como HTML, e nada
// é guardado no navegador. Usa api(), mensagem() e $() de admin.js.
"use strict";

const INTERVALO_DO_DASHBOARD_MS = 3000;
const CORES_DE_OPERADOR = 6; // --op-0 .. --op-5 no CSS

let dashTimer = 0;
let dashAtivo = false;
let dashUltimoRetrato = 0; // quando o último retrato chegou (ms)
let dashVistas = null; // chaves das conexões já vistas; null até o primeiro retrato
let dashMapa = null;
let dashBuscando = false;

function elem(tag, classe, texto) {
  const e = document.createElement(tag);
  if (classe) e.className = classe;
  if (texto !== undefined) e.textContent = texto;
  return e;
}

function duracaoCurta(segundos) {
  if (segundos < 60) return segundos + "s";
  if (segundos < 3600) return Math.floor(segundos / 60) + "m";
  const h = Math.floor(segundos / 3600);
  const m = Math.floor((segundos % 3600) / 60);
  return h + "h" + (m ? String(m).padStart(2, "0") + "m" : "");
}

function formataTaxa(bytesPorSegundo) {
  const n = bytesPorSegundo || 0;
  if (n >= 1 << 20) return (n / (1 << 20)).toFixed(1).replace(".", ",") + " MB/s";
  if (n >= 1 << 10) return (n / (1 << 10)).toFixed(1).replace(".", ",") + " KB/s";
  return Math.round(n) + " B/s";
}

// Barra de blocos, como no terminal: monoespaçada, 20 posições.
function barraDeBlocos(pct) {
  const cheios = Math.max(0, Math.min(20, Math.round((pct || 0) / 5)));
  return "█".repeat(cheios) + "░".repeat(20 - cheios);
}

const ROTULO_DO_ESTADO = { saudavel: "saudável", degradado: "degradado", falhando: "falhando", reparando: "reparando" };
// Classes fixas: nada que vem do servidor vira nome de classe.
const CLASSE_DO_ESTADO = { saudavel: "estado-saudavel", degradado: "estado-degradado", falhando: "estado-falhando", reparando: "estado-reparando" };
const CLASSE_DO_PING = { ok: "ping-ok", atencao: "ping-atencao", ruim: "ping-ruim", sem_medida: "ping-sem-medida" };

function painel(titulo, conteudo, classeExtra) {
  const p = elem("div", "painel-tui" + (classeExtra ? " " + classeExtra : ""));
  p.append(elem("h3", "", titulo), conteudo);
  return p;
}

// Nome curto do gateway: o prefixo do container não ajuda a ler.
function nomeCurto(nome) {
  return nome.replace(/^cyclops-/, "");
}

// A tabela fica dentro de um div que rola na horizontal em telas estreitas.
function tabela(cabecalho, linhas) {
  const rolagem = elem("div", "rolagem");
  const t = elem("table", "tui");
  rolagem.append(t);
  const cab = t.createTHead().insertRow();
  for (const c of cabecalho) cab.append(elem("th", "", c));
  const corpo = t.createTBody();
  for (const linha of linhas) {
    const tr = corpo.insertRow();
    for (const [texto, classe] of linha) tr.append(elem("td", classe || "", texto));
  }
  return rolagem;
}

function linhaDoGateway(g) {
  const estado = ROTULO_DO_ESTADO[g.estado] ? g.estado : "falhando";
  return [
    [nomeCurto(g.nome)],
    [g.papel, "apagado"],
    [g.servidor],
    [g.ip_saida || "...", "ip-de-saida"],
    [g.ping_ms > 0 ? g.ping_ms + "ms" : "-", CLASSE_DO_PING[g.ping_faixa] || "ping-sem-medida"],
    [g.troca_ha_s >= 0 ? "há " + duracaoCurta(g.troca_ha_s) : "-", "apagado"],
    [String(g.falhas)],
    [ROTULO_DO_ESTADO[estado], CLASSE_DO_ESTADO[estado]],
  ];
}

const CABECALHO_DO_POOL = ["Gateway", "Papel", "Servidor", "IP de saída", "Ping", "Troca", "Falhas", "Estado"];

function desenhaDashboard(r) {
  // Operadores em ordem alfabética: a cor de cada um não muda entre consultas.
  const nomes = [...new Set(r.gateways.map((g) => g.operador).filter(Boolean))].sort();
  const classeDe = (nome) => "op-" + (nomes.indexOf(nome) % CORES_DE_OPERADOR);
  const raiz = getComputedStyle(document.documentElement);
  const corDe = (nome) => raiz.getPropertyValue("--" + classeDe(nome)).trim();

  const porIP = {};
  for (const g of r.gateways) porIP[g.ip] = g;
  const gatewayDaConexao = (cx) => {
    const host = cx.gateway.includes(":") ? cx.gateway.slice(0, cx.gateway.lastIndexOf(":")) : cx.gateway;
    return porIP[host];
  };

  // Conexões novas desde a última consulta: cada uma vira um pacote no mapa.
  const chaves = r.conexoes.map((c) => [c.quando, c.origem, c.destino, c.gateway].join("|"));
  const novas = [];
  if (dashVistas !== null) {
    r.conexoes.forEach((c, i) => {
      if (!dashVistas.has(chaves[i])) {
        const g = gatewayDaConexao(c);
        if (g) novas.push(g.nome);
      }
    });
  }
  dashVistas = new Set(chaves);

  // Resumo
  $("dash-resumo").textContent =
    "ativos " + r.resumo.ativos_ok + "/" + r.resumo.ativos +
    " · reservas " + r.resumo.reservas_ok + "/" + r.resumo.reservas +
    " · no ar há " + duracaoCurta(r.uptime_s);

  // Recursos
  const rec = $("dash-recursos");
  rec.replaceChildren();
  const linhaCPU = elem("div", "", "CPU " + String(Math.round(r.recursos.cpu_pct)).padStart(3) + "%  ");
  linhaCPU.append(elem("span", "barra", barraDeBlocos(r.recursos.cpu_pct)));
  const linhaRAM = elem("div", "", "RAM " + String(Math.round(r.recursos.ram_pct)).padStart(3) + "%  ");
  linhaRAM.append(elem("span", "barra", barraDeBlocos(r.recursos.ram_pct)));
  if (r.recursos.ram_total_gb > 0) {
    linhaRAM.append(elem("span", "apagado", "  " + r.recursos.ram_usado_gb.toFixed(1) + "/" + r.recursos.ram_total_gb.toFixed(1) + " GB"));
  }
  rec.append(linhaCPU, linhaRAM, elem("div", "", "NET ↑ " + formataTaxa(r.recursos.up_bps) + "  ↓ " + formataTaxa(r.recursos.down_bps)));

  // Operadores (o mapa repete o mesmo resumo, ao lado do ícone)
  const ops = $("dash-operadores");
  ops.replaceChildren();
  const operadoresDoMapa = [];
  for (const nome of nomes) {
    const meus = r.gateways.filter((g) => g.operador === nome);
    const ativos = meus.filter((g) => g.papel === "ativo").length;
    const conexoes = r.conexoes.filter((c) => c.operador === nome).length;
    const detalhe1 = ativos + " ativos + " + (meus.length - ativos) + " reserva";
    const detalhe2 = conexoes + " conexões recentes";
    const linha = elem("div", "linha-de-operador");
    linha.append(elem("span", "selo-de-operador " + classeDe(nome), nome), elem("span", "", " " + detalhe1), elem("span", "apagado", "  " + detalhe2));
    ops.append(linha);
    operadoresDoMapa.push({ nome, cor: corDe(nome), detalhe1, detalhe2 });
  }
  if (nomes.length === 0) ops.append(elem("div", "apagado", "Nenhum pool ativo."));

  // Um painel de tabela por operador
  const pools = $("dash-pools");
  pools.replaceChildren();
  for (const nome of nomes) {
    const linhas = r.gateways.filter((g) => g.operador === nome).map(linhaDoGateway);
    pools.append(painel("Pool · " + nome, tabela(CABECALHO_DO_POOL, linhas), "pool " + classeDe(nome)));
  }
  $("dash-sem-pool").hidden = nomes.length > 0;

  // Conexões recentes (mais nova primeiro) e eventos
  const cx = $("dash-conexoes");
  cx.replaceChildren();
  const linhasCx = r.conexoes.map((c) => { // o balanceador já manda a mais nova primeiro
    const g = gatewayDaConexao(c);
    return [[c.quando, "apagado"], [c.destino], [g ? nomeCurto(g.nome) : c.gateway], [c.ip_saida || "...", "ip-de-saida"], [c.operador || "", c.operador ? classeDe(c.operador) + " cor-do-operador" : ""]];
  });
  cx.append(tabela(["Hora", "Destino", "Gateway", "Saída", "Operador"], linhasCx));
  $("dash-sem-conexoes").hidden = r.conexoes.length > 0;

  const ev = $("dash-eventos");
  ev.replaceChildren();
  for (const linha of r.eventos.slice().reverse()) ev.append(elem("div", "evento", linha));
  $("dash-sem-eventos").hidden = r.eventos.length > 0;

  if (dashMapa) dashMapa.atualiza(operadoresDoMapa, r.gateways, novas);
}

function atualizaStatusDoDashboard(falhou) {
  const el = $("dash-status");
  if (dashUltimoRetrato === 0) {
    el.textContent = falhou ? "sem resposta do controlador" : "carregando…";
    el.className = falhou ? "erro" : "apagado";
    return;
  }
  const idade = Math.round((Date.now() - dashUltimoRetrato) / 1000);
  if (falhou) {
    el.textContent = "sem resposta do controlador: dados de " + duracaoCurta(idade) + " atrás";
    el.className = "erro";
  } else {
    el.textContent = "atualizado há " + duracaoCurta(idade);
    el.className = "apagado";
  }
}

async function buscaDashboard() {
  if (dashBuscando) return;
  dashBuscando = true;
  try {
    const resp = await api("GET", "/admin/dashboard");
    if (!resp.ok) {
      if (resp.status === 401 || resp.status === 403) {
        mensagem(await textoDoErro(resp), true);
        paraDashboard();
        return;
      }
      atualizaStatusDoDashboard(true);
      return;
    }
    desenhaDashboard(await resp.json());
    dashUltimoRetrato = Date.now();
    atualizaStatusDoDashboard(false);
  } catch (e) {
    atualizaStatusDoDashboard(true);
  } finally {
    dashBuscando = false;
  }
}

function agendaDashboard() {
  clearTimeout(dashTimer);
  if (!dashAtivo) return;
  dashTimer = setTimeout(async () => {
    if (!document.hidden) await buscaDashboard();
    else atualizaStatusDoDashboard(false);
    agendaDashboard();
  }, INTERVALO_DO_DASHBOARD_MS);
}

function iniciaDashboard() {
  if (!dashMapa) {
    dashMapa = criaMapa($("dash-mapa"));
    $("mapa-mais").addEventListener("click", () => dashMapa.amplia());
    $("mapa-menos").addEventListener("click", () => dashMapa.reduz());
    $("mapa-ajusta").addEventListener("click", () => dashMapa.enquadraTudo());
  }
  dashAtivo = true;
  dashMapa.retoma();
  buscaDashboard();
  agendaDashboard();
}

function paraDashboard() {
  dashAtivo = false;
  clearTimeout(dashTimer);
  if (dashMapa) dashMapa.pausa();
}

// Ao sair, nada do retrato fica na página: o próximo login começa do zero.
function limpaDashboard() {
  paraDashboard();
  dashUltimoRetrato = 0;
  dashVistas = null;
  for (const id of ["dash-resumo", "dash-recursos", "dash-operadores", "dash-pools", "dash-conexoes", "dash-eventos"]) {
    $(id).replaceChildren();
  }
  $("dash-status").textContent = "";
}

// Voltar à aba do navegador atualiza na hora, sem esperar o próximo ciclo.
document.addEventListener("visibilitychange", () => {
  if (dashAtivo && !document.hidden) buscaDashboard();
});
