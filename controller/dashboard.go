package main

import (
	"fmt"
	"net"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"
)

// Dashboard mostra o estado do controlador no terminal, ao vivo, no lugar
// do log cru. É montado só quando DASHBOARD está ligado.
type Dashboard struct {
	app             *tview.Application
	pages           *tview.Pages
	layout          *tview.Flex
	resumo          *tview.TextView
	recursos        *tview.TextView
	tabelasGateways *tview.Flex
	tabelaAtivos    *tview.Table
	tabelaReservas  *tview.Table
	conexoes        *tview.Table
	eventos         *tview.TextView
	atalhos         *tview.TextView

	cpuAnterior    cpuAmostra
	cpuTemAnterior bool

	linhaCPU string
	linhaRAM string
	linhaNet string

	bytesUpAnterior, bytesDownAnterior int64
	temAmostraDeRede                   bool
	amostraDeRedeQuando                time.Time

	linhasEscuta []linhaEscuta

	temaIndice   int
	arquivoPrefs string

	aoRenovar     func()
	aoSair        func()
	resumoDaSaida func() (pools, gateways int)
	pausado       bool
}

// tema devolve a paleta ativa no momento.
func (d *Dashboard) tema() Tema {
	return temas[d.temaIndice]
}

// linhaEscuta é um endereço onde o proxy SOCKS5 está acessível, junto da
// chave i18n do rótulo que explica esse endereço (local, rede interna, ou
// todas as interfaces). O texto traduzido só é resolvido na hora de
// desenhar (textoEnderecosEscuta), pra acompanhar trocas de idioma em tempo
// real, igual o resto do dashboard.
type linhaEscuta struct {
	endereco string
	chave    string
}

// DefinirEnderecoEscuta monta, uma vez, as linhas que mostram onde o proxy
// SOCKS5 está acessível, de acordo com o SOCKS_BIND_IP configurado:
//   - "127.0.0.1": só local.
//   - "0.0.0.0": local, mais cada IP de rede detectada no host, mais o
//     wildcard (que não é um endereço conectável, só indica "todas").
//   - qualquer outra IP: local, mais essa IP específica (é o que
//     CriaBalanceador também publica nesse caso, então as duas linhas
//     realmente funcionam).
//
// Chamada uma vez na montagem, com o modo e a porta publicados; os
// endereços de rede não mudam durante a execução.
func (d *Dashboard) DefinirEnderecoEscuta(bindIP, porta string) {
	d.linhasEscuta = []linhaEscuta{
		{net.JoinHostPort("127.0.0.1", porta), "listen_local"},
	}
	switch bindIP {
	case "127.0.0.1":
		// só a linha local acima.
	case "0.0.0.0", "":
		for _, ip := range enderecosLocaisIPv4() {
			d.linhasEscuta = append(d.linhasEscuta, linhaEscuta{net.JoinHostPort(ip, porta), "listen_lan"})
		}
		d.linhasEscuta = append(d.linhasEscuta, linhaEscuta{net.JoinHostPort("0.0.0.0", porta), "listen_all"})
	default:
		d.linhasEscuta = append(d.linhasEscuta, linhaEscuta{net.JoinHostPort(bindIP, porta), "listen_lan"})
	}
}

// mostraEnderecosEscuta abre, sob demanda (atalho "i"), um modal com os
// endereços de DefinirEnderecoEscuta. Não fica fixo na tela de propósito:
// uma linha por endereço faria o painel de resumo crescer (mais interfaces
// de rede detectadas, mais linhas fixas), roubando espaço permanente das
// tabelas de gateway — effect mais visível com fonte maior no terminal
// (menos linhas de caractere cabem no total).
func (d *Dashboard) mostraEnderecosEscuta() {
	t := d.tema()
	modal := tview.NewModal().
		SetText(d.textoEnderecosEscuta()).
		SetBackgroundColor(t.Fundo).
		SetTextColor(t.Texto).
		SetButtonBackgroundColor(t.Apagado).
		SetButtonTextColor(t.Branco).
		AddButtons([]string{T("listen_modal_close")}).
		SetDoneFunc(func(indice int, rotulo string) {
			d.pages.RemovePage("enderecos")
		})
	modal.SetTitle(T("panel_listen"))
	d.pages.AddPage("enderecos", modal, true, true)
}

// textoEnderecosEscuta desenha as linhas de DefinirEnderecoEscuta, uma por
// endereço, alinhando os rótulos entre parênteses pela coluna mais larga:
//
//	· 127.0.0.1:1080    (local)
//	· 192.168.1.50:1080 (rede interna)
func (d *Dashboard) textoEnderecosEscuta() string {
	if len(d.linhasEscuta) == 0 {
		return ""
	}
	largura := 0
	for _, l := range d.linhasEscuta {
		if len(l.endereco) > largura {
			largura = len(l.endereco)
		}
	}
	linhas := make([]string, len(d.linhasEscuta))
	for i, l := range d.linhasEscuta {
		linhas[i] = fmt.Sprintf("· %-*s (%s)", largura, l.endereco, T(l.chave))
	}
	return strings.Join(linhas, "\n")
}

// NovoDashboard monta o dashboard e já carrega idioma/tema salvos em
// arquivoPrefs (da execução anterior), se houver. "" desliga a persistência:
// cada execução parte sempre do idioma do DASH_LANG e do tema padrão.
func NovoDashboard(arquivoPrefs string) *Dashboard {
	d := &Dashboard{
		app:            tview.NewApplication(),
		resumo:         tview.NewTextView().SetDynamicColors(true),
		recursos:       tview.NewTextView().SetDynamicColors(true),
		tabelaAtivos:   tview.NewTable().SetBorders(false).SetFixed(1, 0),
		tabelaReservas: tview.NewTable().SetBorders(false).SetFixed(1, 0),
		conexoes:       tview.NewTable().SetBorders(false).SetFixed(1, 0),
		eventos:        tview.NewTextView().SetDynamicColors(true).SetScrollable(true).SetMaxLines(500),
		atalhos:        tview.NewTextView().SetDynamicColors(true),
	}
	d.eventos.SetChangedFunc(func() { d.eventos.ScrollToEnd() })

	d.resumo.SetBorder(true).SetTitle(" cyclops-wg ")
	d.recursos.SetBorder(true)
	d.tabelaAtivos.SetBorder(true)
	d.tabelaReservas.SetBorder(true)
	d.conexoes.SetBorder(true)
	d.eventos.SetBorder(true)
	d.atalhos.SetBorder(true)

	d.tabelasGateways = tview.NewFlex().SetDirection(tview.FlexColumn).
		AddItem(d.tabelaAtivos, 0, 1, false).
		AddItem(d.tabelaReservas, 0, 1, false)
	d.tabelasGateways.SetBorder(true)

	d.arquivoPrefs = arquivoPrefs
	prefs := carregaPreferencias(arquivoPrefs)
	if prefs.Idioma != "" {
		DefineIdioma(idiomaDeString(prefs.Idioma))
	}
	if indice, ok := indiceDoTema(prefs.Tema); ok {
		d.temaIndice = indice
	}

	d.aplicaIdioma()

	rodape := tview.NewFlex().SetDirection(tview.FlexColumn).
		AddItem(d.eventos, 0, 3, false).
		AddItem(d.atalhos, 0, 1, false)

	d.layout = tview.NewFlex().SetDirection(tview.FlexRow).
		AddItem(d.resumo, 3, 0, false).
		AddItem(d.recursos, 5, 0, false).
		AddItem(d.tabelasGateways, 0, 2, false).
		AddItem(d.conexoes, 0, 2, false).
		AddItem(rodape, 0, 1, false)

	d.pages = tview.NewPages().AddPage("main", d.layout, true, true)
	d.app.SetRoot(d.pages, true)
	d.aplicaTema()
	d.app.SetInputCapture(func(evento *tcell.EventKey) *tcell.EventKey {
		if frente, _ := d.pages.GetFrontPage(); frente != "main" {
			// Com algum modal de confirmação aberto, deixa só ele tratar o
			// teclado (setas/enter pra escolher o botão); nenhum atalho do
			// dashboard roda por baixo enquanto a pergunta está na tela.
			return evento
		}
		switch {
		case evento.Rune() == 'q' || evento.Key() == tcell.KeyCtrlC:
			d.mostraConfirmacaoDeSaida()
			return nil
		case evento.Rune() == 'r':
			d.mostraConfirmacaoDeRenovar()
			return nil
		case evento.Rune() == 'p':
			d.pausado = !d.pausado
			return nil
		case evento.Rune() == 'c':
			d.eventos.Clear()
			return nil
		case evento.Rune() == 'i':
			d.mostraEnderecosEscuta()
			return nil
		case evento.Rune() == 'l':
			ProximoIdioma()
			d.aplicaIdioma()
			d.salvaPreferencias()
			return nil
		case evento.Rune() == 'L':
			AnteriorIdioma()
			d.aplicaIdioma()
			d.salvaPreferencias()
			return nil
		case evento.Rune() == 't':
			d.temaIndice = (d.temaIndice + 1) % len(temas)
			d.aplicaTema()
			d.salvaPreferencias()
			return nil
		case evento.Rune() == 'T':
			d.temaIndice = (d.temaIndice - 1 + len(temas)) % len(temas)
			d.aplicaTema()
			d.salvaPreferencias()
			return nil
		}
		return evento
	})

	return d
}

// aplicaIdioma redesenha os títulos e textos estáticos dos painéis no
// idioma ativo. Chamada na montagem do dashboard e de novo toda vez que o
// atalho "l" troca o idioma, já que esses textos não são redesenhados
// pelos tickers normais (ao contrário dos cabeçalhos de tabela, que são
// recalculados em toda atualização).
func (d *Dashboard) aplicaIdioma() {
	d.recursos.SetTitle(T("panel_resources"))
	d.tabelasGateways.SetTitle(T("panel_gateways"))
	d.tabelaAtivos.SetTitle(T("panel_active"))
	d.tabelaReservas.SetTitle(T("panel_spare"))
	d.conexoes.SetTitle(T("panel_connections"))
	d.eventos.SetTitle(T("panel_events"))
	d.atalhos.SetTitle(T("panel_shortcuts"))
	d.redesenhaAtalhos()
}

// redesenhaAtalhos monta o texto do painel de atalhos: a tecla na cor de
// cabeçalho do tema, a descrição na cor de texto normal. Separado da
// tradução (shortcut_*) porque a cor depende do tema, não do idioma — e os
// dois podem mudar em momentos diferentes.
func (d *Dashboard) redesenhaAtalhos() {
	t := d.tema()
	corChave := fmt.Sprintf("#%06x", t.Cabecalho.Hex())
	corDesc := fmt.Sprintf("#%06x", t.Texto.Hex())
	linha := func(tecla, chave string) string {
		return fmt.Sprintf("[%s]%s[%s]  %s", corChave, tecla, corDesc, T(chave))
	}
	d.atalhos.SetText(strings.Join([]string{
		linha("q", "shortcut_quit"),
		linha("r", "shortcut_renew"),
		linha("p", "shortcut_pause"),
		linha("c", "shortcut_clear"),
		linha("i", "shortcut_listen"),
		linha("l/L", "shortcut_language"),
		linha("t/T", "shortcut_theme"),
	}, "\n"))
}

// caixaTematizavel é o conjunto de setters de cor que tview promove de Box
// pra qualquer widget que o embute (TextView, Table, Flex), usado aqui só
// pra poder repetir a aplicação de cor num slice em vez de uma linha por
// painel.
type caixaTematizavel interface {
	SetBackgroundColor(tcell.Color) *tview.Box
	SetBorderColor(tcell.Color) *tview.Box
	SetTitleColor(tcell.Color) *tview.Box
}

// aplicaTema redesenha fundo, borda e título de cada painel na paleta
// ativa, e atualiza os defaults globais do tview (Styles) usados por
// qualquer célula de tabela nova (preencheTabelaGateways/AtualizaConexoes
// recriam todas as células a cada atualização, então pegam a cor nova no
// próximo ciclo automaticamente). Chamada na montagem do dashboard e de
// novo toda vez que o atalho "t"/"T" troca o tema.
func (d *Dashboard) aplicaTema() {
	t := d.tema()

	tview.Styles.PrimitiveBackgroundColor = t.Fundo
	tview.Styles.ContrastBackgroundColor = t.Fundo
	tview.Styles.PrimaryTextColor = t.Texto
	tview.Styles.BorderColor = t.Apagado
	tview.Styles.TitleColor = t.Branco
	tview.Styles.GraphicsColor = t.Apagado

	d.pages.SetBackgroundColor(t.Fundo)
	for _, caixa := range []caixaTematizavel{
		d.resumo, d.recursos, d.tabelasGateways, d.tabelaAtivos,
		d.tabelaReservas, d.conexoes, d.eventos, d.atalhos,
	} {
		caixa.SetBackgroundColor(t.Fundo).SetBorderColor(t.Apagado).SetTitleColor(t.Branco)
	}
	d.redesenhaAtalhos()
}

// salvaPreferencias grava o idioma e o tema atuais em arquivoPrefs, pra
// próxima execução já abrir no mesmo estado. Chamada depois de qualquer
// troca pelos atalhos l/L/t/T. Sem arquivoPrefs configurado (PREFS_FILE
// vazio), não faz nada.
func (d *Dashboard) salvaPreferencias() {
	if d.arquivoPrefs == "" {
		return
	}
	preferenciasDashboard{
		Idioma: idiomaParaString(IdiomaAtual()),
		Tema:   temas[d.temaIndice].Nome,
	}.salva(d.arquivoPrefs)
}

// DefinirAoRenovar registra a função chamada quando o usuário aperta "r".
// Quem chama é responsável por rodar em segundo plano (a rotação demora),
// pra não travar a tela enquanto ela acontece.
func (d *Dashboard) DefinirAoRenovar(f func()) {
	d.aoRenovar = f
}

// DefinirAoSair registra a função chamada quando o usuário confirma a saída.
// Sair sempre desliga tudo: o controlador guarda os pools só em memória, então
// com ele parado os containers viram órfãos e o proxy fica sem gestão. Quem
// chama roda isso de forma síncrona, antes de parar o app: remover os
// containers pode levar alguns segundos.
func (d *Dashboard) DefinirAoSair(f func()) {
	d.aoSair = f
}

// DefinirResumoDaSaida registra quem diz quantos pools e gateways estão ativos,
// pra primeira pergunta de saída mostrar o tamanho do estrago.
func (d *Dashboard) DefinirResumoDaSaida(f func() (pools, gateways int)) {
	d.resumoDaSaida = f
}

// resumoDaSaida conta os pools com pelo menos um gateway e o total de gateways.
func resumoDaSaida(pools map[string]*PoolOperador) (nPools, nGateways int) {
	for _, p := range pools {
		if len(p.Slots) > 0 {
			nPools++
			nGateways += len(p.Slots)
		}
	}
	return nPools, nGateways
}

// confirmaSaida monta um modal de duas opções, com a segunda ("voltar") focada
// por padrão: um Enter apertado sem querer nunca desliga nada.
func (d *Dashboard) confirmaSaida(pagina, texto, sim, nao string, aoConfirmar func()) {
	t := d.tema()
	modal := tview.NewModal().
		SetText(texto).
		SetBackgroundColor(t.Fundo).
		SetTextColor(t.Texto).
		SetButtonBackgroundColor(t.Apagado).
		SetButtonTextColor(t.Branco).
		AddButtons([]string{sim, nao}).
		SetFocus(1).
		SetDoneFunc(func(indice int, _ string) {
			d.pages.RemovePage(pagina)
			if indice == 0 {
				aoConfirmar()
			}
		})
	d.pages.AddPage(pagina, modal, true, true)
}

// desligaETermina remove os containers e para o dashboard.
func (d *Dashboard) desligaETermina() {
	if d.aoSair != nil {
		d.aoSair()
	}
	d.app.Stop()
}

// mostraConfirmacaoDeSaida pergunta antes de sair, e como sair desliga todos
// os pools ativos, pergunta duas vezes: a primeira com os números, a segunda
// como última chance. Sem nenhum pool ativo, uma pergunta só basta.
func (d *Dashboard) mostraConfirmacaoDeSaida() {
	pools, gateways := 0, 0
	if d.resumoDaSaida != nil {
		pools, gateways = d.resumoDaSaida()
	}
	if pools == 0 {
		d.confirmaSaida("sair", T("confirm_quit_empty_text"), T("confirm_quit_empty_yes"), T("confirm_quit_cancel"), d.desligaETermina)
		return
	}
	d.confirmaSaida("sair", T("confirm_quit_text", pools, gateways), T("confirm_quit_continue"), T("confirm_quit_cancel"), func() {
		d.confirmaSaida("sair2", T("confirm_quit2_text"), T("confirm_quit2_yes"), T("confirm_quit2_back"), d.desligaETermina)
	})
}

// mostraConfirmacaoDeRenovar pergunta antes de disparar a rotação completa:
// troca o servidor de todos os gateways de uma vez, até os que não
// falharam, então vale confirmar em vez de disparar sozinho num "r"
// apertado sem querer. "Não" vem focado por padrão (SetFocus(1)).
func (d *Dashboard) mostraConfirmacaoDeRenovar() {
	t := d.tema()
	modal := tview.NewModal().
		SetText(T("confirm_renew_text")).
		SetBackgroundColor(t.Fundo).
		SetTextColor(t.Texto).
		SetButtonBackgroundColor(t.Apagado).
		SetButtonTextColor(t.Branco).
		AddButtons([]string{T("confirm_renew_yes"), T("confirm_renew_no")}).
		SetFocus(1).
		SetDoneFunc(func(indice int, rotulo string) {
			if indice == 0 && d.aoRenovar != nil {
				d.aoRenovar()
			}
			d.pages.RemovePage("renovar")
		})
	d.pages.AddPage("renovar", modal, true, true)
}

// Write faz o Dashboard servir de saída para o log padrão: cada linha
// logada vira uma linha no painel de eventos, em vez de ir pro stdout cru.
func (d *Dashboard) Write(p []byte) (int, error) {
	linha := strings.TrimRight(string(p), "\n")
	d.app.QueueUpdateDraw(func() {
		fmt.Fprintln(d.eventos, tview.Escape(linha))
	})
	return len(p), nil
}

// Atualiza redesenha o resumo e as tabelas de ativos/reservas a partir de
// uma cópia do estado atual dos slots, tirada com o mutex do controlador
// já liberado.
func (d *Dashboard) Atualiza(inicio time.Time, slots []*Slot) {
	d.app.QueueUpdateDraw(func() {
		var ativos, reservas []*Slot
		ativosOk, reservaOk := 0, 0
		for _, s := range slots {
			if s.Papel == papelAtivo {
				ativos = append(ativos, s)
				if s.Falhas == 0 {
					ativosOk++
				}
			} else {
				reservas = append(reservas, s)
				if s.Falhas == 0 && !s.EmReparo {
					reservaOk++
				}
			}
		}
		sort.Slice(ativos, func(i, j int) bool { return numeroDoGateway(ativos[i].Nome) < numeroDoGateway(ativos[j].Nome) })
		sort.Slice(reservas, func(i, j int) bool { return numeroDoGateway(reservas[i].Nome) < numeroDoGateway(reservas[j].Nome) })

		uptime := time.Since(inicio).Round(time.Second)
		pausa := ""
		if d.pausado {
			pausa = T("paused_suffix")
		}
		linhaResumo := T("summary_line", ativosOk, len(ativos), reservaOk, len(reservas), uptime, pausa)
		texto := linhaResumo + d.rotuloTemaIdioma(linhaResumo)
		d.resumo.SetText(texto)

		if d.pausado {
			return
		}
		tema := d.tema()
		preencheTabelaGateways(d.tabelaAtivos, ativos, tema)
		preencheTabelaGateways(d.tabelaReservas, reservas, tema)
	})
}

// rotuloTemaIdioma monta "tema · idioma" pra mostrar no canto direito da
// primeira linha do resumo, preenchido com espaços a partir da largura real
// do painel (GetInnerRect) pra ficar encostado na borda direita. Antes do
// primeiro desenho a largura ainda pode vir zerada; nesse caso só um espaço
// separa o texto, e o alinhamento se acerta sozinho no próximo ciclo.
func (d *Dashboard) rotuloTemaIdioma(linhaEsquerda string) string {
	t := d.tema()
	rotulo := fmt.Sprintf("[#%06x]%s · %s[-]", t.Apagado.Hex(), t.Nome, nomeIdioma(IdiomaAtual()))
	tamanhoVisivel := len(t.Nome) + 3 + len(nomeIdioma(IdiomaAtual()))

	_, _, largura, _ := d.resumo.GetInnerRect()
	preenchimento := largura - len(linhaEsquerda) - tamanhoVisivel
	if preenchimento < 1 {
		preenchimento = 1
	}
	return strings.Repeat(" ", preenchimento) + rotulo
}

// preencheTabelaGateways redesenha uma das duas tabelas de gateway (ativos
// ou reservas). O papel não precisa de coluna própria: já está no título
// de qual das duas tabelas é essa.
func preencheTabelaGateways(tabela *tview.Table, slots []*Slot, tema Tema) {
	tabela.Clear()
	cabecalho := []string{
		T("col_gateway"), T("col_operator"), T("col_server"), T("col_internal_ip"), T("col_exit_ip"),
		T("col_ping"), T("col_last_switch"), T("col_failures"), T("col_state"),
	}
	for col, titulo := range cabecalho {
		tabela.SetCell(0, col, tview.NewTableCell(titulo).
			SetTextColor(tema.Cabecalho).
			SetSelectable(false))
	}

	for i, s := range slots {
		estado, cor := T("state_healthy"), tema.Saudavel
		// degradado = conexão ok (sem falhas), mas lenta o bastante pra avisar
		// sem tirar o gateway da rotação: isso quem decide é o HEALTH_FAILS.
		switch estadoDoSlot(s) {
		case "reparando":
			estado, cor = T("state_repairing"), tema.Degradado
		case "falhando":
			estado, cor = T("state_failing"), tema.Falhando
		case "degradado":
			estado, cor = T("state_degraded"), tema.Degradado
		}
		linha := i + 1
		tabela.SetCell(linha, 0, tview.NewTableCell(s.Nome).SetTextColor(tema.Texto))
		tabela.SetCell(linha, 1, tview.NewTableCell(s.Operador).SetTextColor(tema.Apagado))
		tabela.SetCell(linha, 2, tview.NewTableCell(s.Servidor).SetTextColor(tema.Texto))
		tabela.SetCell(linha, 3, tview.NewTableCell(s.IP).SetTextColor(tema.Texto))

		ipSaida := s.IPSaida
		if ipSaida == "" {
			ipSaida = "..."
		}
		tabela.SetCell(linha, 4, tview.NewTableCell(ipSaida).SetTextColor(tema.Destaque))

		ping := "-"
		if s.PingMs > 0 {
			ping = fmt.Sprintf("%dms", s.PingMs)
		}
		tabela.SetCell(linha, 5, tview.NewTableCell(ping).SetTextColor(corPing(s.PingMs, tema)))

		troca := "-"
		if !s.UltimaTroca.IsZero() {
			troca = T("time_ago", duracaoResumida(time.Since(s.UltimaTroca)))
		}
		tabela.SetCell(linha, 6, tview.NewTableCell(troca).SetTextColor(tema.Apagado))

		tabela.SetCell(linha, 7, tview.NewTableCell(fmt.Sprintf("%d", s.Falhas)).SetTextColor(tema.Texto))
		tabela.SetCell(linha, 8, tview.NewTableCell(estado).SetTextColor(cor))
	}
}

// limiarPingBomMs e limiarPingRuimMs marcam as faixas de cor da coluna de
// ping: abaixo do primeiro fica verde, entre os dois fica amarelo, acima do
// segundo fica vermelho. São só um ponto de partida razoável pra túneis
// WireGuard de distâncias bem variadas; ajuste se achar que não bate com o
// que você considera "bom" ou "ruim" na sua rede.
const (
	limiarPingBomMs  = 150
	limiarPingRuimMs = 350
)

// corPing escolhe a cor da coluna de ping pelo mesmo princípio da coluna de
// estado: um jeito de bater o olho e já saber se tá bom, no limite ou ruim,
// sem precisar comparar números.
func corPing(ms int64, tema Tema) tcell.Color {
	switch {
	case ms <= 0:
		return tema.Apagado
	case ms < limiarPingBomMs:
		return tema.Saudavel
	case ms < limiarPingRuimMs:
		return tema.Degradado
	default:
		return tema.Falhando
	}
}

// AtualizaConexoes redesenha a tabela de conexões recentes, mais nova
// primeiro. ipSaida e operadorPorIP mapeiam o IP interno de cada gateway (o
// que aparece em c.Gateway, antes dos dois-pontos da porta) pro IP público
// do túnel WireGuard dele e pro rótulo do operador dono daquele pool.
func (d *Dashboard) AtualizaConexoes(conexoes []Conexao, ipSaida, operadorPorIP map[string]string) {
	d.app.QueueUpdateDraw(func() {
		if d.pausado {
			return
		}
		tema := d.tema()
		d.conexoes.Clear()
		cabecalho := []string{T("col_time"), T("col_source"), T("col_destination"), T("col_gateway"), T("col_exit_ip"), T("col_operator")}
		for col, titulo := range cabecalho {
			d.conexoes.SetCell(0, col, tview.NewTableCell(titulo).
				SetTextColor(tema.Cabecalho).
				SetSelectable(false))
		}
		for i, c := range conexoes {
			linha := i + 1
			d.conexoes.SetCell(linha, 0, tview.NewTableCell(c.Quando.Format("15:04:05")).
				SetTextColor(tema.Apagado))
			d.conexoes.SetCell(linha, 1, tview.NewTableCell(c.Origem).
				SetTextColor(tema.Branco))
			d.conexoes.SetCell(linha, 2, tview.NewTableCell(c.Destino).
				SetTextColor(tema.Alerta))
			d.conexoes.SetCell(linha, 3, tview.NewTableCell(c.Gateway).
				SetTextColor(tema.Destaque))

			host, _, err := net.SplitHostPort(c.Gateway)
			saida := "..."
			operador := ""
			if err == nil {
				if ip := ipSaida[host]; ip != "" {
					saida = ip
				}
				operador = operadorPorIP[host]
			}
			d.conexoes.SetCell(linha, 4, tview.NewTableCell(saida).
				SetTextColor(tema.Destaque))
			d.conexoes.SetCell(linha, 5, tview.NewTableCell(operador).
				SetTextColor(tema.Apagado))
		}
	})
}

// AtualizaRecursos lê o uso de CPU e RAM do host e redesenha o painel de
// recursos, com uma barra ASCII pra cada um. Usa só caracteres ASCII (não os
// blocos Unicode ▁▂▃.../█/░) porque esses têm largura ambígua e bagunçavam o
// desenho em alguns terminais (ex: dentro de tmux).
func (d *Dashboard) AtualizaRecursos() {
	atual, errCPU := lerCPUAmostra()
	var cpuPct float64
	if errCPU == nil {
		if d.cpuTemAnterior {
			cpuPct = percentualCPU(d.cpuAnterior, atual)
		}
		d.cpuAnterior = atual
		d.cpuTemAnterior = true
	}
	ramPct, ramUsado, ramTotal, errRAM := usoRAM()

	d.app.QueueUpdateDraw(func() {
		if d.pausado {
			return
		}
		d.linhaCPU = fmt.Sprintf("CPU  %3.0f%%  (%s)", cpuPct, barraBlocos(cpuPct, 20))
		if errCPU != nil {
			d.linhaCPU = fmt.Sprintf("CPU  --%%  %s", T("no_reading", errCPU))
		}
		d.linhaRAM = fmt.Sprintf("RAM  %3.0f%%  (%s)   %.1f/%.1f GB", ramPct, barraBlocos(ramPct, 20), ramUsado, ramTotal)
		if errRAM != nil {
			d.linhaRAM = fmt.Sprintf("RAM  --%%  %s", T("no_reading", errRAM))
		}
		d.redesenhaRecursos()
	})
}

// AtualizaThroughput recebe os totais acumulados de bytes do balanceador e
// calcula a taxa de upload/download comparando com a leitura anterior, do
// mesmo jeito que AtualizaRecursos calcula o uso de CPU a partir de duas
// amostras de /proc/stat.
func (d *Dashboard) AtualizaThroughput(uploadBytes, downloadBytes int64) {
	agora := time.Now()
	d.app.QueueUpdateDraw(func() {
		if d.temAmostraDeRede {
			decorrido := agora.Sub(d.amostraDeRedeQuando).Seconds()
			if decorrido > 0 {
				up := float64(uploadBytes-d.bytesUpAnterior) / decorrido
				down := float64(downloadBytes-d.bytesDownAnterior) / decorrido
				if up < 0 {
					up = 0
				}
				if down < 0 {
					down = 0
				}
				d.linhaNet = fmt.Sprintf("NET  up %s/s  down %s/s", formataTaxa(up), formataTaxa(down))
			}
		}
		d.bytesUpAnterior = uploadBytes
		d.bytesDownAnterior = downloadBytes
		d.amostraDeRedeQuando = agora
		d.temAmostraDeRede = true

		if !d.pausado {
			d.redesenhaRecursos()
		}
	})
}

// redesenhaRecursos junta as linhas de CPU, RAM e rede já formatadas num
// único SetText. Só pode ser chamada de dentro de um QueueUpdateDraw que já
// esteja rodando: chamar QueueUpdateDraw de novo aqui de dentro travaria,
// porque o canal só é lido pelo próprio loop que estaria bloqueado chamando
// esta função.
func (d *Dashboard) redesenhaRecursos() {
	texto := d.linhaCPU + "\n" + d.linhaRAM
	if d.linhaNet != "" {
		texto += "\n" + d.linhaNet
	}
	d.recursos.SetText(texto)
}

// formataTaxa escolhe a unidade (B, KB, MB por segundo) de acordo com a
// grandeza, em vez de sempre mostrar um número de bytes cru.
func formataTaxa(bytesPorSegundo float64) string {
	switch {
	case bytesPorSegundo >= 1<<20:
		return fmt.Sprintf("%.1f MB", bytesPorSegundo/(1<<20))
	case bytesPorSegundo >= 1<<10:
		return fmt.Sprintf("%.1f KB", bytesPorSegundo/(1<<10))
	default:
		return fmt.Sprintf("%.0f B", bytesPorSegundo)
	}
}

// numeroDoGateway extrai o número final do nome do container (ex:
// "cyclops-gw-10" -> 10), pra ordenar as tabelas numericamente em vez de
// alfabético — "cyclops-gw-10" < "cyclops-gw-2" como string, o que colocava
// o 10 logo depois do 1 em vez de depois do 9.
func numeroDoGateway(nome string) int {
	partes := strings.Split(nome, "-")
	n, err := strconv.Atoi(partes[len(partes)-1])
	if err != nil {
		return 0
	}
	return n
}

// duracaoResumida formata uma duração sem o nível de detalhe de segundos
// quando já passou mais de um minuto. time.Duration.String() sempre inclui
// segundos (ex: "5m0s"), o que fica poluído numa coluna que atualiza a
// cada segundo.
func duracaoResumida(d time.Duration) string {
	d = d.Round(time.Second)
	switch {
	case d < time.Minute:
		return fmt.Sprintf("%ds", int(d.Seconds()))
	case d < time.Hour:
		return fmt.Sprintf("%dm", int(d.Minutes()))
	default:
		return fmt.Sprintf("%dh%dm", int(d.Hours()), int(d.Minutes())%60)
	}
}

func barraBlocos(percentual float64, largura int) string {
	switch {
	case percentual < 0:
		percentual = 0
	case percentual > 100:
		percentual = 100
	}
	preenchido := int(percentual / 100 * float64(largura))
	return strings.Repeat("#", preenchido) + strings.Repeat("-", largura-preenchido)
}

// Executa bloqueia rodando o loop de interface até o usuário sair (q ou ctrl-c).
func (d *Dashboard) Executa() error {
	return d.app.Run()
}
