// Carrega a especificação do próprio controlador (mesma origem, então o
// "Try it out" passa pelo mesmo túnel SSH ou VPN que serviu esta página).
// persistAuthorization fica desligado de propósito: o token digitado em
// "Authorize" não é gravado no navegador.
window.onload = function () {
  window.ui = SwaggerUIBundle({
    url: "openapi.json",
    dom_id: "#swagger-ui",
    deepLinking: true,
    persistAuthorization: false,
  });
};
