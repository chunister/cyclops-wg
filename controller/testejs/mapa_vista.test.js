// Testa a matemática de zoom do mapa (limites, enquadramento, zoom no cursor).
// Roda com: node testejs/mapa_vista.test.js (o Go chama isso em mapa_vista_test.go).
"use strict";
const fs = require("fs");
const vm = require("vm");
const assert = require("assert");

const fonte = fs.readFileSync(__dirname + "/../admin/mapa.js", "utf8");
const m = vm.runInNewContext(fonte + "\n;({ limitaVista, enquadra, zoomEm, ZOOM_MAX, LAT_TOPO, LAT_BASE })", {});
const perto = (a, b, msg) => assert.ok(Math.abs(a - b) < 1e-6, msg + ": " + a + " != " + b);

// vista inicial: o mundo inteiro, centrado
{
  const v = m.limitaVista({ lon: 50, lat: 50, z: 1 });
  perto(v.lon, 0, "z=1 centra a longitude");
  perto(v.lat, (m.LAT_TOPO + m.LAT_BASE) / 2, "z=1 centra a latitude");
}
// zoom fora dos limites é cortado
assert.strictEqual(m.limitaVista({ lon: 0, lat: 0, z: 0.2 }).z, 1);
assert.strictEqual(m.limitaVista({ lon: 0, lat: 0, z: 999 }).z, m.ZOOM_MAX);
// a vista nunca sai do mundo: com zoom 4 o centro fica a pelo menos meia janela das bordas
{
  const v = m.limitaVista({ lon: 179, lat: 80, z: 4 });
  assert.ok(v.lon + 360 / 4 / 2 <= 180 + 1e-9, "borda leste");
  assert.ok(v.lat + (m.LAT_TOPO - m.LAT_BASE) / 4 / 2 <= m.LAT_TOPO + 1e-9, "borda norte");
}
// enquadra: sem pontos, o mundo todo
assert.strictEqual(m.enquadra([]).z, 1);
// enquadra: vários pontos ficam todos dentro da janela, com folga
{
  const pontos = [{ lat: 40, lon: -75 }, { lat: 52, lon: 14 }, { lat: 32, lon: 35 }, { lat: -1, lon: -78 }];
  const v = m.enquadra(pontos);
  assert.ok(v.z > 1, "deve ampliar");
  const meioLon = 360 / v.z / 2, meioLat = (m.LAT_TOPO - m.LAT_BASE) / v.z / 2;
  for (const p of pontos) {
    assert.ok(Math.abs(p.lon - v.lon) < meioLon, "lon " + p.lon + " fora da janela");
    assert.ok(Math.abs(p.lat - v.lat) < meioLat, "lat " + p.lat + " fora da janela");
  }
}
// enquadra: um ponto só não vira zoom absurdo
assert.strictEqual(m.enquadra([{ lat: 48, lon: 2 }]).z <= m.ZOOM_MAX, true);
assert.strictEqual(m.enquadra([{ lat: 48, lon: 2 }], 3).z, 3);
assert.ok(m.enquadra([{ lat: 48, lon: 2 }]).z >= 4, "um ponto só amplia bastante");
// zoomEm mantém o ponto sob o cursor no mesmo lugar da tela
{
  const antes = m.limitaVista({ lon: 10, lat: 30, z: 2 });
  const foco = { lon: 20, lat: 40 };
  const depois = m.zoomEm(antes, 2, foco.lon, foco.lat);
  assert.strictEqual(depois.z, 4);
  const fr = (v, p) => [(p.lon - v.lon) * v.z, (p.lat - v.lat) * v.z]; // posição relativa na janela
  const a = fr(antes, foco), b = fr(depois, foco);
  perto(a[0], b[0], "foco em x");
  perto(a[1], b[1], "foco em y");
}
// ampliar e reduzir volta ao mundo inteiro
{
  const v0 = m.limitaVista({ lon: 0, lat: 0, z: 1 });
  const ida = m.zoomEm(v0, 2, 30, 20);
  const volta = m.zoomEm(ida, 0.5, 30, 20);
  perto(volta.z, 1, "volta ao zoom 1");
  perto(volta.lon, v0.lon, "volta ao centro");
}
console.log("mapa_vista ok");
