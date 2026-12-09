// Mapa ao vivo do dashboard: uma matriz de pontos do mundo desenhada num
// <canvas> (sem biblioteca e sem recurso externo, por causa da CSP). Os
// operadores ficam numa coluna à esquerda; de cada um saem as rotas até os
// gateways dele. Um pacote só viaja quando o balanceador registra uma conexão
// nova: o movimento é o tráfego real, não enfeite.
"use strict";

// Contornos grosseiros dos continentes, em [longitude, latitude]. Só servem pra
// decidir quais pontos da matriz acendem.
const TERRA = [
  [[-168, 66], [-162, 70], [-140, 70], [-125, 70], [-95, 72], [-80, 73], [-62, 66], [-56, 52], [-66, 45], [-70, 42], [-76, 35], [-81, 31], [-80, 25], [-83, 29], [-90, 29], [-97, 26], [-97, 21], [-92, 18], [-88, 21], [-87, 16], [-83, 10], [-78, 8], [-80, 7], [-86, 11], [-92, 14], [-105, 20], [-110, 24], [-115, 30], [-117, 33], [-121, 35], [-124, 40], [-124, 48], [-130, 55], [-140, 60], [-152, 59], [-160, 58], [-165, 62]],
  [[-55, 60], [-45, 60], [-20, 70], [-20, 82], [-45, 83], [-65, 80], [-70, 76], [-55, 70]],
  [[-78, 8], [-72, 12], [-62, 10], [-52, 5], [-50, 0], [-44, -2], [-35, -6], [-35, -9], [-40, -20], [-48, -26], [-53, -34], [-58, -38], [-65, -42], [-68, -52], [-72, -54], [-75, -48], [-73, -38], [-71, -28], [-70, -18], [-76, -14], [-81, -5], [-80, 0], [-77, 4]],
  [[-10, 36], [-9, 43], [-2, 43], [-1, 46], [-4, 48], [2, 51], [8, 54], [10, 57], [6, 58], [5, 62], [14, 68], [25, 71], [40, 68], [60, 69], [70, 73], [100, 77], [115, 74], [140, 72], [160, 70], [180, 68], [180, 65], [170, 60], [160, 58], [156, 51], [142, 48], [140, 41], [130, 35], [126, 38], [122, 40], [121, 31], [117, 23], [110, 20], [108, 12], [105, 9], [100, 13], [100, 3], [104, 1], [98, 8], [97, 17], [92, 22], [88, 22], [80, 15], [78, 8], [73, 17], [67, 25], [57, 25], [56, 27], [50, 30], [48, 29], [51, 25], [55, 24], [59, 22], [52, 16], [43, 13], [35, 28], [34, 31], [36, 36], [30, 36], [26, 38], [26, 40], [28, 41], [23, 40], [20, 40], [16, 38], [18, 41], [12, 44], [8, 44], [3, 43], [0, 38], [-6, 36]],
  [[-17, 21], [-16, 28], [-6, 36], [10, 37], [11, 33], [20, 31], [32, 31], [34, 28], [43, 12], [51, 12], [48, 5], [40, -3], [40, -15], [35, -24], [32, -29], [26, -34], [18, -34], [12, -18], [13, -8], [9, -1], [9, 4], [5, 6], [-8, 4], [-13, 8], [-17, 15]],
  [[114, -22], [122, -18], [130, -12], [137, -12], [142, -11], [146, -19], [153, -26], [150, -37], [142, -38], [135, -34], [129, -31], [115, -34], [113, -26]],
  [[-5, 50], [1, 51], [2, 53], [-2, 57], [-5, 58], [-6, 55], [-3, 54], [-5, 52]],
  [[130, 31], [135, 34], [140, 36], [142, 40], [141, 44], [145, 44], [143, 41], [140, 37], [136, 36], [132, 33]],
];

function dentro(x, y, poligono) {
  let d = false;
  for (let i = 0, j = poligono.length - 1; i < poligono.length; j = i++) {
    const [xi, yi] = poligono[i];
    const [xj, yj] = poligono[j];
    if ((yi > y) !== (yj > y) && x < ((xj - xi) * (y - yi)) / (yj - yi) + xi) d = !d;
  }
  return d;
}

const LAT_TOPO = 82;
const LAT_BASE = -56;
const MARGEM = 10;
const COLUNA_ESQUERDA = 150; // espaço dos operadores
const RAIO_DO_ICONE = 17;
const ZOOM_MAX = 16;
const ZOOM_DO_ENQUADRAMENTO = 5; // o enquadramento automático não passa daqui: um gateway só não vira rua

// A vista é {lon, lat, z}: centro em graus e ampliação (1 = mundo inteiro).
// A janela mostra 360/z graus de longitude e (LAT_TOPO-LAT_BASE)/z de latitude.
function limitaVista(v) {
  const z = Math.min(ZOOM_MAX, Math.max(1, v.z));
  const meioLon = 180 / z;
  const meioLat = (LAT_TOPO - LAT_BASE) / z / 2;
  return {
    z,
    lon: Math.min(180 - meioLon, Math.max(-180 + meioLon, v.lon)),
    lat: Math.min(LAT_TOPO - meioLat, Math.max(LAT_BASE + meioLat, v.lat)),
  };
}

// enquadra devolve a vista que cabe todos os pontos {lat, lon}, com folga.
function enquadra(pontos, zMax = ZOOM_MAX) {
  if (pontos.length === 0) return limitaVista({ lon: 0, lat: 0, z: 1 });
  const lons = pontos.map((p) => p.lon);
  const lats = pontos.map((p) => p.lat);
  const spanLon = Math.max(Math.max(...lons) - Math.min(...lons), 6) * 1.4;
  const spanLat = Math.max(Math.max(...lats) - Math.min(...lats), 4) * 1.4;
  const z = Math.min(zMax, 360 / spanLon, (LAT_TOPO - LAT_BASE) / spanLat);
  return limitaVista({
    z,
    lon: (Math.max(...lons) + Math.min(...lons)) / 2,
    lat: (Math.max(...lats) + Math.min(...lats)) / 2,
  });
}

// zoomEm amplia (fator > 1) ou reduz (< 1) mantendo o ponto {lon, lat} no
// mesmo lugar da tela, que é o que se espera do zoom no cursor.
function zoomEm(v, fator, lon, lat) {
  const z = Math.min(ZOOM_MAX, Math.max(1, v.z * fator));
  const razao = v.z / z;
  return limitaVista({ z, lon: lon - (lon - v.lon) * razao, lat: lat - (lat - v.lat) * razao });
}

function cssVar(nome) {
  return getComputedStyle(document.documentElement).getPropertyValue(nome).trim();
}

function retangulosSeSobrepoem(a, b) {
  return a.x < b.x + b.w && b.x < a.x + a.w && a.y < b.y + b.h && b.y < a.y + a.h;
}

// criaMapa liga o desenho a um <canvas>. atualiza() recebe o retrato mais
// recente; pausa() e retoma() param e religam a animação (aba escondida).
function criaMapa(canvas) {
  const ctx = canvas.getContext("2d");
  const reduzMovimento = window.matchMedia("(prefers-reduced-motion: reduce)");
  let largura = 0;
  let altura = 0;
  let fundo = null; // matriz de pontos já desenhada
  let dados = { operadores: [], gateways: [] };
  let nos = [];
  let icones = [];
  let pacotes = [];
  let rodando = false;
  let quadroPedido = 0;

  let vista = limitaVista({ lon: 0, lat: 0, z: 1 });
  let automatico = true; // enquadra os gateways sozinho até o usuário mexer no mapa
  let dprAtual = 1;

  const areaW = () => largura - COLUNA_ESQUERDA - MARGEM;
  const areaH = () => altura - 2 * MARGEM;
  const spanLon = () => 360 / vista.z;
  const spanLat = () => (LAT_TOPO - LAT_BASE) / vista.z;
  const px = (lon) => COLUNA_ESQUERDA + ((lon - (vista.lon - spanLon() / 2)) / spanLon()) * areaW();
  const py = (lat) => MARGEM + (((vista.lat + spanLat() / 2) - lat) / spanLat()) * areaH();
  const lonDe = (x) => vista.lon - spanLon() / 2 + ((x - COLUNA_ESQUERDA) / areaW()) * spanLon();
  const latDe = (y) => vista.lat + spanLat() / 2 - ((y - MARGEM) / areaH()) * spanLat();

  function desenhaFundo(dpr) {
    fundo = document.createElement("canvas");
    fundo.width = Math.round(largura * dpr);
    fundo.height = Math.round(altura * dpr);
    const c = fundo.getContext("2d");
    c.scale(dpr, dpr);
    c.fillStyle = cssVar("--ponto-do-mapa");
    // Só a janela visível, com o espaçamento em graus diminuindo com o zoom:
    // a quantidade de pontos na tela fica a mesma, e o desenho continua barato.
    const passo = 2.6 / vista.z;
    const lonIni = Math.floor((vista.lon - spanLon() / 2) / passo) * passo;
    const lonFim = vista.lon + spanLon() / 2;
    const latTopo = Math.min(LAT_TOPO, vista.lat + spanLat() / 2);
    const latBaixo = Math.max(LAT_BASE, vista.lat - spanLat() / 2);
    for (let lat = Math.ceil(latTopo / passo) * passo; lat >= latBaixo; lat -= passo) {
      for (let lon = lonIni; lon <= lonFim; lon += passo) {
        const x = px(lon);
        if (x < COLUNA_ESQUERDA - 24) continue;
        if (TERRA.some((p) => dentro(lon, lat, p))) {
          c.beginPath();
          c.arc(x, py(lat), 1.15, 0, 7);
          c.fill();
        }
      }
    }
    c.strokeStyle = cssVar("--ponto-do-mapa");
    c.lineWidth = 1;
    c.beginPath();
    c.moveTo(COLUNA_ESQUERDA - 24, MARGEM);
    c.lineTo(COLUNA_ESQUERDA - 24, altura - MARGEM);
    c.stroke();
  }

  function dimensiona() {
    const dpr = window.devicePixelRatio || 1;
    dprAtual = dpr;
    largura = canvas.clientWidth;
    altura = canvas.clientHeight;
    if (largura === 0 || altura === 0) return;
    canvas.width = Math.round(largura * dpr);
    canvas.height = Math.round(altura * dpr);
    ctx.setTransform(dpr, 0, 0, dpr, 0, 0);
    desenhaFundo(dpr);
    posiciona();
    desenha(performance.now());
  }

  // Posições na tela: gateways do mesmo país abrem em leque pra não empilhar, e
  // cada rótulo tenta quatro cantos até achar um sem sobreposição.
  function posiciona() {
    icones = dados.operadores.map((op, i) => ({
      ...op,
      x: 34,
      y: (altura * (i + 1)) / (dados.operadores.length + 1),
    }));
    const porOperador = Object.fromEntries(icones.map((i) => [i.nome, i]));
    const grupos = {};
    nos = [];
    for (const g of dados.gateways) {
      if (typeof g.lat !== "number" || typeof g.lon !== "number") continue;
      const chave = g.pais_codigo || g.nome;
      grupos[chave] = (grupos[chave] || 0) + 1;
      const k = grupos[chave] - 1;
      const ang = k * 2.4;
      const desvio = k === 0 ? 0 : 7 + 2 * k;
      const x = px(g.lon) + Math.cos(ang) * desvio;
      const y = py(g.lat) + Math.sin(ang) * desvio;
      nos.push({
        g,
        x,
        y,
        op: porOperador[g.operador],
        // fora da janela (ou por cima da coluna dos operadores): não desenha nem rotula
        visivel: x >= COLUNA_ESQUERDA - 10 && x <= largura - 2 && y >= 2 && y <= altura - 2,
      });
    }
    ctx.font = "600 10px " + cssVar("--fonte-dados");
    const ocupados = icones.map((i) => ({ x: i.x - 20, y: i.y - 20, w: 130, h: 52 }));
    for (const n of nos) {
      n.lx = null; // sem lugar livre, o rótulo some (a dica ao passar o mouse continua)
      if (!n.visivel) continue;
      // Afastado, só a cidade; ampliado, a cidade e o IP de saída.
      const ip = n.g.ip_saida || "...";
      n.rotulo = n.g.cidade ? (vista.z >= 2 ? n.g.cidade + " · " + ip : n.g.cidade) : ip;
      const w = ctx.measureText(n.rotulo).width;
      const candidatos = [
        [10, 3], [-10 - w, 3], [10, 15], [-10 - w, -9], [10, -9], [-10 - w, 15], [-w / 2, 22], [-w / 2, -14],
      ];
      let escolhido = null;
      for (const [dx, dy] of candidatos) {
        const r = { x: n.x + dx, y: n.y + dy - 10, w, h: 13 };
        if (r.x < 0 || r.x + r.w > largura || r.y < 0 || r.y + r.h > altura) continue;
        if (!ocupados.some((o) => retangulosSeSobrepoem(o, r))) {
          escolhido = { dx, dy, r };
          break;
        }
      }
      if (!escolhido) continue;
      n.lx = n.x + escolhido.dx;
      n.ly = n.y + escolhido.dy;
      ocupados.push(escolhido.r);
    }
  }

  const arco = (a, b, t) => {
    const mx = (a.x + b.x) / 2;
    const my = (a.y + b.y) / 2 - Math.hypot(b.x - a.x, b.y - a.y) * 0.16;
    const u = (1 - t) * (1 - t);
    const v = 2 * (1 - t) * t;
    const w = t * t;
    return [u * a.x + v * mx + w * b.x, u * a.y + v * my + w * b.y, mx, my];
  };

  function desenha(agora) {
    if (largura === 0 || altura === 0 || !fundo) return;
    ctx.clearRect(0, 0, largura, altura);
    ctx.drawImage(fundo, 0, 0, largura, altura);
    const fonte = cssVar("--fonte-dados");

    // Rotas: só dos gateways ativos; tracejada quando o gateway está falhando.
    for (const n of nos) {
      if (!n.visivel || !n.op || n.g.papel !== "ativo") continue;
      const [, , mx, my] = arco(n.op, n, 0.5);
      ctx.beginPath();
      ctx.moveTo(n.op.x, n.op.y);
      ctx.quadraticCurveTo(mx, my, n.x, n.y);
      ctx.strokeStyle = n.op.cor;
      ctx.globalAlpha = n.g.estado === "falhando" ? 0.25 : 0.4;
      ctx.lineWidth = 1;
      ctx.setLineDash(n.g.estado === "falhando" ? [3, 4] : []);
      ctx.stroke();
      ctx.setLineDash([]);
      ctx.globalAlpha = 1;
    }

    // Pacotes: um por conexão nova.
    pacotes = pacotes.filter((p) => p.t < 1.25);
    const porNome = new Map(nos.map((n) => [n.g.nome, n]));
    for (const p of pacotes) {
      const no = porNome.get(p.nome); // pela posição atual: o mapa pode ter sido movido no meio do voo
      if (no && no.visivel && no.op && p.t >= 0) {
        for (let k = 0; k < 8; k++) {
          const t = Math.max(0, p.t - k * 0.018);
          const [x, y] = arco(no.op, no, Math.min(t, 1));
          ctx.beginPath();
          ctx.arc(x, y, 3.2 - k * 0.34, 0, 7);
          ctx.fillStyle = no.op.cor;
          ctx.globalAlpha = (1 - k / 8) * (p.t > 1 ? Math.max(0, 1 - (p.t - 1) * 5) : 1);
          ctx.fill();
        }
        ctx.globalAlpha = 1;
      }
      if (!reduzMovimento.matches) p.t += p.v;
    }

    // Operadores à esquerda: ícone de pessoa na cor dele, nome e atividade.
    for (const op of icones) {
      ctx.beginPath();
      ctx.arc(op.x, op.y, RAIO_DO_ICONE, 0, 7);
      ctx.fillStyle = op.cor;
      ctx.globalAlpha = 0.15;
      ctx.fill();
      ctx.globalAlpha = 1;
      ctx.lineWidth = 2;
      ctx.strokeStyle = op.cor;
      ctx.stroke();
      ctx.beginPath();
      ctx.arc(op.x, op.y - 3, 5.5, 0, 7);
      ctx.fillStyle = op.cor;
      ctx.fill();
      ctx.beginPath();
      ctx.arc(op.x, op.y + 15, 11, Math.PI * 1.15, Math.PI * 1.85);
      ctx.stroke();
      ctx.font = "700 12px " + fonte;
      ctx.fillStyle = op.cor;
      ctx.fillText(op.nome, op.x + 26, op.y - 1);
      ctx.font = "500 10px " + fonte;
      ctx.fillStyle = cssVar("--apagado");
      ctx.fillText(op.detalhe1, op.x + 26, op.y + 12);
      ctx.fillText(op.detalhe2, op.x + 26, op.y + 24);
    }

    // Gateways: pontos na cor do estado, pulsando; reserva tem anel tracejado.
    nos.forEach((n, i) => {
      if (!n.visivel) return;
      const cor = cssVar("--estado-" + n.g.estado) || cssVar("--texto");
      const f = reduzMovimento.matches ? 0 : ((agora / 1100) + i * 0.13) % 1;
      ctx.beginPath();
      ctx.arc(n.x, n.y, 4, 0, 7);
      ctx.fillStyle = cor;
      ctx.fill();
      if (n.g.papel !== "ativo" && n.op) {
        ctx.strokeStyle = n.op.cor;
        ctx.lineWidth = 1.5;
        ctx.setLineDash([2, 2]);
        ctx.beginPath();
        ctx.arc(n.x, n.y, 7, 0, 7);
        ctx.stroke();
        ctx.setLineDash([]);
      }
      if (f > 0) {
        ctx.beginPath();
        ctx.arc(n.x, n.y, 4 + f * 14, 0, 7);
        ctx.strokeStyle = cor;
        ctx.globalAlpha = (1 - f) * 0.7;
        ctx.lineWidth = 1.5;
        ctx.stroke();
        ctx.globalAlpha = 1;
      }
      ctx.font = "600 10px " + fonte;
      ctx.fillStyle = n.op ? n.op.cor : cssVar("--texto");
      if (n.lx !== null) {
        ctx.fillText(n.rotulo, n.lx, n.ly);
        if (n.g.estado === "falhando") {
          ctx.fillStyle = cor;
          ctx.fillText("sem resposta", n.lx, n.ly + 12);
        }
      }
    });
  }

  function quadro(agora) {
    quadroPedido = 0;
    desenha(agora);
    if (rodando && !reduzMovimento.matches) quadroPedido = requestAnimationFrame(quadro);
  }

  function pedeQuadro() {
    if (rodando && !quadroPedido) quadroPedido = requestAnimationFrame(quadro);
  }

  new ResizeObserver(dimensiona).observe(canvas);
  reduzMovimento.addEventListener("change", pedeQuadro);

  // ---- zoom e movimento do mapa ----
  function aplicaVista(nova, manual) {
    if (manual) automatico = false;
    vista = limitaVista(nova);
    if (largura === 0 || altura === 0) return;
    desenhaFundo(dprAtual);
    posiciona();
    desenha(performance.now());
  }

  function zoomNoPonto(fator, x, y) {
    aplicaVista(zoomEm(vista, fator, lonDe(x), latDe(y)), true);
  }

  function noMapa(x) {
    return x >= COLUNA_ESQUERDA - 24;
  }

  let arrasto = null;
  canvas.addEventListener("pointerdown", (e) => {
    if (e.button !== 0 || !noMapa(e.offsetX)) return;
    arrasto = { x: e.clientX, y: e.clientY, lon: vista.lon, lat: vista.lat };
    canvas.setPointerCapture(e.pointerId);
    canvas.classList.add("arrastando");
  });
  canvas.addEventListener("pointermove", (e) => {
    if (arrasto) {
      const dx = e.clientX - arrasto.x;
      const dy = e.clientY - arrasto.y;
      aplicaVista({ z: vista.z, lon: arrasto.lon - (dx / areaW()) * spanLon(), lat: arrasto.lat + (dy / areaH()) * spanLat() }, true);
      return;
    }
    // Dica do gateway sob o cursor (os rótulos podem ter sumido por falta de espaço).
    const perto = nos.find((n) => n.visivel && Math.hypot(n.x - e.offsetX, n.y - e.offsetY) <= 9);
    canvas.title = perto ? [perto.g.cidade, perto.g.pais, perto.g.ip_saida, perto.g.operador].filter(Boolean).join(" · ") : "";
  });
  const soltou = () => {
    arrasto = null;
    canvas.classList.remove("arrastando");
  };
  canvas.addEventListener("pointerup", soltou);
  canvas.addEventListener("pointercancel", soltou);
  // Só com Ctrl (ou Cmd): a roda sozinha continua rolando a página.
  canvas.addEventListener(
    "wheel",
    (e) => {
      if (!(e.ctrlKey || e.metaKey) || !noMapa(e.offsetX)) return;
      e.preventDefault();
      zoomNoPonto(e.deltaY < 0 ? 1.25 : 0.8, e.offsetX, e.offsetY);
    },
    { passive: false },
  );

  return {
    amplia() {
      zoomNoPonto(1.6, COLUNA_ESQUERDA + areaW() / 2, MARGEM + areaH() / 2);
    },
    reduz() {
      zoomNoPonto(1 / 1.6, COLUNA_ESQUERDA + areaW() / 2, MARGEM + areaH() / 2);
    },
    // Volta a enquadrar os gateways e a acompanhá-los quando mudarem.
    enquadraTudo() {
      automatico = true;
      aplicaVista(enquadra(dados.gateways.filter((g) => typeof g.lat === "number" && typeof g.lon === "number"), ZOOM_DO_ENQUADRAMENTO), false);
    },
    // operadores: [{nome, cor, detalhe1, detalhe2}]; gateways: do retrato;
    // novas: nomes dos gateways por onde passou conexão nova desde a última vez.
    atualiza(operadores, gateways, novas) {
      dados = { operadores, gateways };
      if (automatico) {
        const nova = enquadra(gateways.filter((g) => typeof g.lat === "number" && typeof g.lon === "number"), ZOOM_DO_ENQUADRAMENTO);
        if (nova.z !== vista.z || nova.lon !== vista.lon || nova.lat !== vista.lat) {
          vista = nova;
          if (largura > 0 && altura > 0) desenhaFundo(dprAtual);
        }
      }
      posiciona();
      for (const nome of novas) {
        const no = nos.find((n) => n.g.nome === nome);
        if (no && no.op && !reduzMovimento.matches) pacotes.push({ nome, t: -Math.random() * 0.9, v: 0.005 + Math.random() * 0.003 });
      }
      if (!rodando || reduzMovimento.matches) desenha(performance.now());
      pedeQuadro();
    },
    retoma() {
      rodando = true;
      dimensiona();
      pedeQuadro();
    },
    pausa() {
      rodando = false;
      if (quadroPedido) cancelAnimationFrame(quadroPedido);
      quadroPedido = 0;
    },
    redesenha() {
      dimensiona();
    },
  };
}
