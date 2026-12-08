package main

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"
)

// contasFalsas anota o que a API pediria ao sistema, sem criar conta nenhuma.
type contasFalsas struct {
	chamadas []string
	chaves   map[string]string // usuário -> chave pública instalada
	erro     map[string]error  // "Cria"/"TrocaChave"/"Remove" -> erro a devolver
}

func (f *contasFalsas) registra(op, usuario, chave string, aplica func()) error {
	f.chamadas = append(f.chamadas, op+" "+usuario)
	if err := f.erro[op]; err != nil {
		return err
	}
	aplica()
	return nil
}
func (f *contasFalsas) Cria(u, k string) error {
	return f.registra("Cria", u, k, func() { f.chaves[u] = k })
}
func (f *contasFalsas) TrocaChave(u, k string) error {
	return f.registra("TrocaChave", u, k, func() { f.chaves[u] = k })
}
func (f *contasFalsas) Remove(u string) error {
	return f.registra("Remove", u, "", func() { delete(f.chaves, u) })
}

func novoServidorDeUsuarios(t *testing.T) (*httptest.Server, *Controlador, *contasFalsas, *[]string) {
	t.Helper()
	srv, c, chamadas := novoServidorDeTokens(t, "adm")
	f := &contasFalsas{chaves: map[string]string{}, erro: map[string]error{}}
	c.contas = f
	c.usuarios = AbreUsuarios(filepath.Join(t.TempDir(), "users.json"))
	return srv, c, f, chamadas
}

type respostaDeCriacao struct {
	Usuario       string `json:"usuario"`
	Descricao     string `json:"descricao"`
	TokenID       string `json:"token_id"`
	Token         string `json:"token"`
	ChavePrivada  string `json:"chave_privada"`
	Fingerprint   string `json:"fingerprint"`
	ChaveCriadaEm string `json:"chave_criada_em"`
}

func criaUsuarioPorAPI(t *testing.T, srv *httptest.Server, corpo string) (respostaDeCriacao, int) {
	t.Helper()
	status, resp := requisita(t, http.MethodPost, srv.URL+"/admin/usuarios", "adm", corpo)
	var r respostaDeCriacao
	json.Unmarshal([]byte(resp), &r)
	return r, status
}

func TestRotasDeUsuariosExigemAdmin(t *testing.T) {
	srv, _, _, _ := novoServidorDeUsuarios(t)
	semAdmin, _, _ := novoServidorDeTokens(t, "")
	rotas := []struct{ metodo, caminho, corpo string }{
		{http.MethodGet, "/admin/usuarios", ""},
		{http.MethodPost, "/admin/usuarios", `{"nome":"x"}`},
		{http.MethodPost, "/admin/usuarios/cyc-ana/chave", ""},
		{http.MethodDelete, "/admin/usuarios/cyc-ana", ""},
	}
	for _, r := range rotas {
		for _, bearer := range []string{"", "errado", "tok-ana"} {
			if got, _ := requisita(t, r.metodo, srv.URL+r.caminho, bearer, r.corpo); got != http.StatusUnauthorized {
				t.Errorf("%s %s com bearer %q: esperava 401, veio %d", r.metodo, r.caminho, bearer, got)
			}
		}
		if got, _ := requisita(t, r.metodo, semAdmin.URL+r.caminho, "qualquer", r.corpo); got != http.StatusForbidden {
			t.Errorf("%s %s sem ADMIN_TOKEN: esperava 403, veio %d", r.metodo, r.caminho, got)
		}
	}
}

func TestCriaUsuarioDevolveChaveETokenUmaVez(t *testing.T) {
	srv, c, f, _ := novoServidorDeUsuarios(t)
	status, corpo := requisita(t, http.MethodPost, srv.URL+"/admin/usuarios", "adm", `{"nome":"carla","descricao":"scraping de preços"}`)
	if status != http.StatusCreated {
		t.Fatalf("esperava 201, veio %d: %s", status, corpo)
	}
	var r respostaDeCriacao
	json.Unmarshal([]byte(corpo), &r)
	if r.Usuario != "cyc-carla" || r.Descricao != "scraping de preços" {
		t.Errorf("resposta: %+v", r)
	}
	if !regexp.MustCompile(`^[0-9a-f]{48}$`).MatchString(r.Token) {
		t.Errorf("token fora do formato: %q", r.Token)
	}
	if !strings.HasPrefix(r.ChavePrivada, "-----BEGIN OPENSSH PRIVATE KEY-----") {
		t.Errorf("sem chave privada na resposta: %q", r.ChavePrivada)
	}

	// O token foi criado e está associado ao usuário.
	if op, ok := c.tokens.Operador(r.Token); !ok || op != "carla" {
		t.Errorf("o token novo deveria existir com o rótulo carla: %q %v", op, ok)
	}
	u, ok := c.usuarios.Busca("cyc-carla")
	if !ok || u.TokenID != idDoToken(r.Token) || r.TokenID != u.TokenID {
		t.Errorf("usuário não ficou associado ao token: %+v %v", u, ok)
	}
	// A conta foi pedida ao sistema com a chave PÚBLICA que casa com o fingerprint.
	if got, err := FingerprintDe(f.chaves["cyc-carla"]); err != nil || got != r.Fingerprint || u.Fingerprint != r.Fingerprint {
		t.Errorf("fingerprint não bate: sistema=%q resposta=%q guardado=%q (%v)", got, r.Fingerprint, u.Fingerprint, err)
	}
	if time.Since(u.ChaveCriadaEm) > time.Minute || time.Since(u.ChaveCriadaEm) < -time.Minute {
		t.Errorf("data da chave estranha: %v", u.ChaveCriadaEm)
	}
}

func TestCriaUsuarioNadaSecretoFicaGuardadoNemNoLog(t *testing.T) {
	var log strings.Builder
	defer capturaLog(&log)()
	srv, c, _, _ := novoServidorDeUsuarios(t)
	r, status := criaUsuarioPorAPI(t, srv, `{"nome":"carla","descricao":"x"}`)
	if status != http.StatusCreated {
		t.Fatalf("status %d", status)
	}
	corpoDoArquivo, _ := os.ReadFile(c.usuarios.caminho)
	miolo := strings.Split(strings.TrimSpace(r.ChavePrivada), "\n")[1]
	for nome, onde := range map[string]string{"users.json": string(corpoDoArquivo), "log": log.String()} {
		if strings.Contains(onde, r.Token) || strings.Contains(onde, miolo) {
			t.Errorf("segredo vazou para %s: %s", nome, onde)
		}
	}
	if !strings.Contains(log.String(), "cyc-carla") {
		t.Errorf("a criação deveria constar no log: %q", log.String())
	}
	// E a resposta não pode ser guardada em cache.
	req, _ := http.NewRequest(http.MethodPost, srv.URL+"/admin/usuarios", strings.NewReader(`{"nome":"dora"}`))
	req.Header.Set("Authorization", "Bearer adm")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.Header.Get("Cache-Control") != "no-store" {
		t.Errorf("Cache-Control = %q, esperava no-store", resp.Header.Get("Cache-Control"))
	}
}

func TestCriaUsuarioValidaEntradaSemTocarNoSistema(t *testing.T) {
	srv, c, f, _ := novoServidorDeUsuarios(t)
	antes := len(c.tokens.Lista())
	ruins := []string{
		`{}`, `{"nome":""}`, `{"nome":"Ana"}`, `{"nome":"a b"}`, `{"nome":"../x"}`,
		`{"nome":"ok","descricao":"` + strings.Repeat("x", 201) + `"}`,
		`{"nome":"ok","descricao":"duas\nlinhas"}`,
		`nao é json`,
	}
	for _, corpo := range ruins {
		if _, status := criaUsuarioPorAPI(t, srv, corpo); status != http.StatusBadRequest {
			t.Errorf("corpo %q: esperava 400, veio %d", corpo, status)
		}
	}
	if len(f.chamadas) != 0 || len(c.tokens.Lista()) != antes || len(c.usuarios.Lista()) != 0 {
		t.Errorf("entrada inválida não pode criar nada: contas=%v tokens=%d usuarios=%d", f.chamadas, len(c.tokens.Lista()), len(c.usuarios.Lista()))
	}
}

func TestCriaUsuarioConflitos(t *testing.T) {
	srv, c, f, _ := novoServidorDeUsuarios(t)
	if _, status := criaUsuarioPorAPI(t, srv, `{"nome":"carla"}`); status != http.StatusCreated {
		t.Fatal(status)
	}
	f.chamadas = nil
	// Mesmo usuário de novo.
	if _, status := criaUsuarioPorAPI(t, srv, `{"nome":"carla"}`); status != http.StatusConflict {
		t.Errorf("usuário repetido: esperava 409, veio %d", status)
	}
	// "ana" já é rótulo de um token (tok-ana): o rótulo do operador é único.
	if _, status := criaUsuarioPorAPI(t, srv, `{"nome":"ana"}`); status != http.StatusConflict {
		t.Errorf("rótulo já usado: esperava 409, veio %d", status)
	}
	if len(f.chamadas) != 0 {
		t.Errorf("conflito não pode criar conta: %v", f.chamadas)
	}
	if len(c.tokens.Lista()) != 2 { // tok-ana + carla
		t.Errorf("conflito não pode deixar token sobrando: %+v", c.tokens.Lista())
	}
}

// Se o sistema não consegue criar a conta, o token recém-criado não pode
// ficar valendo sem dono.
func TestCriaUsuarioDesfazOTokenSeAContaFalha(t *testing.T) {
	srv, c, f, _ := novoServidorDeUsuarios(t)
	f.erro["Cria"] = errors.New("useradd: falhou")
	_, status := criaUsuarioPorAPI(t, srv, `{"nome":"carla"}`)
	if status != http.StatusInternalServerError {
		t.Fatalf("esperava 500, veio %d", status)
	}
	if len(c.tokens.Lista()) != 1 {
		t.Errorf("o token da tentativa falha deveria ter sido revogado: %+v", c.tokens.Lista())
	}
	if len(c.usuarios.Lista()) != 0 {
		t.Error("não pode registrar usuário que não foi criado")
	}
}

func TestListaUsuariosMostraIdadeEFaixaSemSegredos(t *testing.T) {
	srv, c, _, _ := novoServidorDeUsuarios(t)
	r, _ := criaUsuarioPorAPI(t, srv, `{"nome":"carla","descricao":"preços"}`)
	c.pools[r.Token] = &PoolOperador{Operador: "carla"}
	c.usuarios.Adiciona(Usuario{
		Usuario: "cyc-velho", Descricao: "antigo", Fingerprint: "SHA256:zzz",
		ChaveCriadaEm: time.Now().Add(-45 * 24 * time.Hour), TokenID: "ffffffffffffffff", // token já revogado
	})
	c.usuarios.Adiciona(Usuario{
		Usuario: "cyc-vermelho", ChaveCriadaEm: time.Now().Add(-90 * 24 * time.Hour), TokenID: idDoToken("tok-ana"),
	})

	status, corpo := requisita(t, http.MethodGet, srv.URL+"/admin/usuarios", "adm", "")
	if status != http.StatusOK {
		t.Fatalf("status %d", status)
	}
	if strings.Contains(corpo, r.Token) || strings.Contains(corpo, "chave_privada") || strings.Contains(corpo, "tok-ana") {
		t.Fatalf("a lista vazou segredo: %s", corpo)
	}
	var lista []struct {
		Usuario   string `json:"usuario"`
		Descricao string `json:"descricao"`
		Operador  string `json:"operador"`
		IdadeDias int    `json:"idade_dias"`
		Faixa     string `json:"faixa"`
		Pool      bool   `json:"pool"`
	}
	if err := json.Unmarshal([]byte(corpo), &lista); err != nil || len(lista) != 3 {
		t.Fatalf("resposta inesperada: %v %s", err, corpo)
	}
	por := map[string]int{}
	for i, u := range lista {
		por[u.Usuario] = i
	}
	carla, velho, vermelho := lista[por["cyc-carla"]], lista[por["cyc-velho"]], lista[por["cyc-vermelho"]]
	if carla.Descricao != "preços" || carla.Operador != "carla" || carla.Faixa != "ok" || carla.IdadeDias != 0 || !carla.Pool {
		t.Errorf("carla: %+v", carla)
	}
	if velho.IdadeDias != 45 || velho.Faixa != "atencao" || velho.Operador != "" || velho.Pool {
		t.Errorf("velho (token revogado, sem operador): %+v", velho)
	}
	if vermelho.IdadeDias != 90 || vermelho.Faixa != "rotacionar" || vermelho.Operador != "ana" {
		t.Errorf("vermelho: %+v", vermelho)
	}
}

func TestTrocaChaveSemRecriarOUsuario(t *testing.T) {
	srv, c, f, _ := novoServidorDeUsuarios(t)
	r, _ := criaUsuarioPorAPI(t, srv, `{"nome":"carla","descricao":"preços"}`)
	// Envelhece a chave pra provar que a data é renovada.
	velha := time.Now().Add(-70 * 24 * time.Hour)
	c.usuarios.AtualizaChave("cyc-carla", r.Fingerprint, velha)
	f.chamadas = nil

	status, corpo := requisita(t, http.MethodPost, srv.URL+"/admin/usuarios/cyc-carla/chave", "adm", "")
	if status != http.StatusOK {
		t.Fatalf("esperava 200, veio %d: %s", status, corpo)
	}
	var n respostaDeCriacao
	json.Unmarshal([]byte(corpo), &n)
	if !strings.HasPrefix(n.ChavePrivada, "-----BEGIN OPENSSH PRIVATE KEY-----") || n.ChavePrivada == r.ChavePrivada {
		t.Errorf("deveria devolver uma chave privada nova: %q", n.ChavePrivada)
	}
	if n.Fingerprint == "" || n.Fingerprint == r.Fingerprint {
		t.Errorf("fingerprint deveria mudar: %q", n.Fingerprint)
	}
	if strings.Contains(corpo, r.Token) || n.Token != "" {
		t.Errorf("trocar a chave não reemite o token: %s", corpo)
	}
	if len(f.chamadas) != 1 || f.chamadas[0] != "TrocaChave cyc-carla" {
		t.Errorf("só deveria trocar a chave, sem recriar a conta: %v", f.chamadas)
	}
	if got, _ := FingerprintDe(f.chaves["cyc-carla"]); got != n.Fingerprint {
		t.Errorf("o sistema ficou com outra chave: %q", got)
	}
	u, _ := c.usuarios.Busca("cyc-carla")
	if u.Fingerprint != n.Fingerprint || time.Since(u.ChaveCriadaEm) > time.Minute || u.Descricao != "preços" || u.TokenID != r.TokenID {
		t.Errorf("registro depois da troca: %+v", u)
	}
	if op, ok := c.tokens.Operador(r.Token); !ok || op != "carla" {
		t.Error("o token tem de continuar valendo")
	}
}

func TestTrocaChaveErros(t *testing.T) {
	srv, c, f, _ := novoServidorDeUsuarios(t)
	r, _ := criaUsuarioPorAPI(t, srv, `{"nome":"carla"}`)
	if got, _ := requisita(t, http.MethodPost, srv.URL+"/admin/usuarios/cyc-nao-existe/chave", "adm", ""); got != http.StatusNotFound {
		t.Errorf("usuário desconhecido: esperava 404, veio %d", got)
	}
	// "root" e afins não estão no users.json: o controlador só mexe no que criou.
	if got, _ := requisita(t, http.MethodPost, srv.URL+"/admin/usuarios/root/chave", "adm", ""); got != http.StatusNotFound {
		t.Errorf("root: esperava 404, veio %d", got)
	}
	f.erro["TrocaChave"] = errors.New("disco cheio")
	if got, _ := requisita(t, http.MethodPost, srv.URL+"/admin/usuarios/cyc-carla/chave", "adm", ""); got != http.StatusInternalServerError {
		t.Errorf("falha do sistema: esperava 500, veio %d", got)
	}
	if u, _ := c.usuarios.Busca("cyc-carla"); u.Fingerprint != r.Fingerprint {
		t.Error("se a troca falhou, o registro não pode mudar")
	}
	if got, _ := requisita(t, http.MethodGet, srv.URL+"/admin/usuarios/cyc-carla/chave", "adm", ""); got != http.StatusMethodNotAllowed {
		t.Errorf("GET na chave: esperava 405, veio %d", got)
	}
}

func TestRemoveUsuarioApagaContaTokenEPool(t *testing.T) {
	srv, c, f, chamadas := novoServidorDeUsuarios(t)
	r, _ := criaUsuarioPorAPI(t, srv, `{"nome":"carla"}`)
	c.pools[r.Token] = &PoolOperador{Operador: "carla"}
	f.chamadas = nil

	if got, corpo := requisita(t, http.MethodDelete, srv.URL+"/admin/usuarios/cyc-carla", "adm", ""); got != http.StatusNoContent {
		t.Fatalf("esperava 204, veio %d: %s", got, corpo)
	}
	if len(f.chamadas) != 1 || f.chamadas[0] != "Remove cyc-carla" {
		t.Errorf("a conta deveria ter sido removida: %v", f.chamadas)
	}
	if _, ok := c.tokens.Operador(r.Token); ok {
		t.Error("o token deveria ter sido revogado")
	}
	if _, ok := c.usuarios.Busca("cyc-carla"); ok {
		t.Error("o registro deveria ter sido apagado")
	}
	if _, existe := c.pools[r.Token]; existe {
		t.Error("o pool deveria ter sido derrubado")
	}
	if len(*chamadas) != 1 || (*chamadas)[0] != "DELETE /pools/"+r.Token {
		t.Errorf("o balanceador deveria ter sido avisado: %v", *chamadas)
	}
	if got, _ := requisita(t, http.MethodDelete, srv.URL+"/admin/usuarios/cyc-carla", "adm", ""); got != http.StatusNotFound {
		t.Errorf("remover de novo: esperava 404, veio %d", got)
	}
}

// Se a conta não saiu do sistema, nada mais é apagado: o admin pode tentar de
// novo, e não fica uma conta viva sem registro.
func TestRemoveUsuarioMantemTudoSeOSistemaFalha(t *testing.T) {
	srv, c, f, _ := novoServidorDeUsuarios(t)
	r, _ := criaUsuarioPorAPI(t, srv, `{"nome":"carla"}`)
	f.erro["Remove"] = errors.New("userdel falhou")
	if got, _ := requisita(t, http.MethodDelete, srv.URL+"/admin/usuarios/cyc-carla", "adm", ""); got != http.StatusInternalServerError {
		t.Fatalf("esperava 500, veio %d", got)
	}
	if _, ok := c.usuarios.Busca("cyc-carla"); !ok {
		t.Error("o registro tem de ficar")
	}
	if _, ok := c.tokens.Operador(r.Token); !ok {
		t.Error("o token tem de ficar")
	}
}

// Só o que o controlador criou: sem registro no users.json nada é removido.
func TestRemoveUsuarioNaoTocaNoQueNaoECriado(t *testing.T) {
	srv, _, f, _ := novoServidorDeUsuarios(t)
	for _, nome := range []string{"root", "kali", "cyc-nao-criado", "..%2Fetc"} {
		if got, _ := requisita(t, http.MethodDelete, srv.URL+"/admin/usuarios/"+nome, "adm", ""); got != http.StatusNotFound {
			t.Errorf("%q: esperava 404, veio %d", nome, got)
		}
	}
	if len(f.chamadas) != 0 {
		t.Errorf("não podia chamar o sistema: %v", f.chamadas)
	}
}

func TestUsuariosSemSuporteDoSistema(t *testing.T) {
	srv, c, _, _ := novoServidorDeUsuarios(t)
	c.contas = nil // não é Linux, ou não é root
	if got, _ := requisita(t, http.MethodGet, srv.URL+"/admin/usuarios", "adm", ""); got != http.StatusOK {
		t.Errorf("listar continua funcionando, veio %d", got)
	}
	for _, r := range []struct{ m, p, corpo string }{
		{http.MethodPost, "/admin/usuarios", `{"nome":"carla"}`},
		{http.MethodPost, "/admin/usuarios/cyc-x/chave", ""},
		{http.MethodDelete, "/admin/usuarios/cyc-x", ""},
	} {
		if got, _ := requisita(t, r.m, srv.URL+r.p, "adm", r.corpo); got != http.StatusNotImplemented {
			t.Errorf("%s %s: esperava 501, veio %d", r.m, r.p, got)
		}
	}
	if len(c.tokens.Lista()) != 1 {
		t.Error("sem suporte do sistema, nenhum token pode ter sido criado")
	}
}
