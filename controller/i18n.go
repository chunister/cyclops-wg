package main

import (
	"fmt"
	"sync/atomic"
)

// idioma é o idioma ativo do dashboard e das mensagens de log do
// controlador. Guardado como atomic.Int32 porque é lido por goroutines em
// segundo plano (health check, rotação) e escrito pelo atalho "l" do
// dashboard, que roda em outra goroutine.
type idioma int32

const (
	idiomaEN idioma = iota
	idiomaPT
	idiomaES
)

func idiomaDeString(s string) idioma {
	switch s {
	case "pt", "pt-br", "pt_BR", "pt-BR":
		return idiomaPT
	case "es", "es-ES", "es_ES":
		return idiomaES
	default:
		return idiomaEN
	}
}

var idiomaAtivo atomic.Int32 // valores da const idioma; padrão idiomaEN (zero)

func DefineIdioma(i idioma) {
	idiomaAtivo.Store(int32(i))
}

func IdiomaAtual() idioma {
	return idioma(idiomaAtivo.Load())
}

// ProximoIdioma avança o ciclo en -> pt-br -> es -> en, usado pelo atalho
// "l" do dashboard, e devolve o novo idioma ativo.
func ProximoIdioma() idioma {
	novo := (IdiomaAtual() + 1) % 3
	DefineIdioma(novo)
	return novo
}

// AnteriorIdioma anda o ciclo no sentido contrário (en -> es -> pt-br -> en),
// usado pelo atalho "L" (shift+l) do dashboard.
func AnteriorIdioma() idioma {
	novo := (IdiomaAtual() - 1 + 3) % 3
	DefineIdioma(novo)
	return novo
}

// nomeIdioma devolve um rótulo curto, pro canto do resumo do dashboard.
func nomeIdioma(i idioma) string {
	switch i {
	case idiomaPT:
		return "PT-BR"
	case idiomaES:
		return "ES"
	default:
		return "EN"
	}
}

// T busca o texto de chave no idioma ativo e formata com args, como
// fmt.Sprintf. Cai pro inglês se a chave não existir no idioma ativo.
func T(chave string, args ...interface{}) string {
	modelo, ok := textos[IdiomaAtual()][chave]
	if !ok {
		if modelo, ok = textos[idiomaEN][chave]; !ok {
			return chave
		}
	}
	if len(args) == 0 {
		return modelo
	}
	return fmt.Sprintf(modelo, args...)
}

var textos = map[idioma]map[string]string{
	idiomaEN: {
		"panel_resources":               " resources (host) ",
		"panel_gateways":                " gateways ",
		"panel_active":                  " active ",
		"panel_spare":                   " spare ",
		"panel_connections":             " recent connections ",
		"panel_events":                  " events ",
		"panel_shortcuts":               " shortcuts ",
		"panel_listen":                  " listening addresses ",
		"shortcut_quit":                 "quit",
		"shortcut_renew":                "renew all tunnels",
		"shortcut_pause":                "pause/resume screen",
		"shortcut_clear":                "clear events",
		"shortcut_listen":               "show listening addresses",
		"shortcut_language":             "change language",
		"shortcut_theme":                "change theme",
		"listen_modal_close":            "Close",
		"confirm_quit_text":             "Quit? This shuts down ALL active pools (%d pools, %d gateways) and cuts every operator's proxy.",
		"confirm_quit_continue":         "Continue",
		"confirm_quit_cancel":           "Cancel",
		"confirm_quit2_text":            "Last confirmation: every container will be removed now and operators lose the proxy. Shut everything down and quit?",
		"confirm_quit2_yes":             "Yes, shut everything down and quit",
		"confirm_quit2_back":            "Go back",
		"confirm_quit_empty_text":       "Quit? No pool is active; only the balancer container will be removed.",
		"confirm_quit_empty_yes":        "Quit",
		"confirm_renew_text":            "Renew all gateways? This switches every gateway's server at once, even the ones that haven't failed, with a brief interruption on each.",
		"confirm_renew_yes":             "Yes",
		"confirm_renew_no":              "No",
		"col_gateway":                   "GATEWAY",
		"col_operator":                  "OPERATOR",
		"col_server":                    "SERVER",
		"col_internal_ip":               "INTERNAL IP",
		"col_exit_ip":                   "EXIT IP",
		"col_ping":                      "PING",
		"col_last_switch":               "LAST SWITCH",
		"col_failures":                  "FAILURES",
		"col_state":                     "STATE",
		"col_time":                      "TIME",
		"col_source":                    "SOURCE",
		"col_destination":               "DESTINATION",
		"state_healthy":                 "healthy",
		"state_repairing":               "repairing",
		"state_failing":                 "failing",
		"state_degraded":                "degraded",
		"time_ago":                      "%s ago",
		"summary_line":                  "active healthy: [green]%d[white]/%d    spare healthy: [green]%d[white]/%d    up for %s%s",
		"listen_local":                  "local",
		"listen_lan":                    "internal network",
		"listen_all":                    "all interfaces",
		"paused_suffix":                 "    [yellow]PAUSED (press p to resume)[white]",
		"no_reading":                    "(no reading: %v)",
		"err_wg_key_required":           "set WG_PRIVATE_KEY in the environment",
		"err_internal_secret":           "could not generate the internal secret: %v",
		"log_admin_disabled":            "ADMIN_TOKEN is not set: GET /status, GET /status/ips and POST /rotate are disabled (403)",
		"log_users_unavailable":         "SSH user management needs Linux and root: creating, rotating keys and removing users is disabled (501); listing still works",
		"err_docker":                    "docker: %v",
		"err_network":                   "network: %v",
		"err_build":                     "build: %v",
		"err_catalog":                   "server catalog: %v",
		"log_latency_initial_scan":      "latency filter on: pinging all %d catalog servers before boot (this takes a few seconds)...",
		"log_latency_check_failed":      "couldn't check latency for %s: %v",
		"err_initial_boot":              "initial boot: %v",
		"log_bringing_up_gateway":       "bringing up %s with %s",
		"log_waiting_tunnels":           "waiting for tunnels to come up...",
		"log_no_ip_yet":                 "no IP yet for %s: %v",
		"log_exit_ip_lookup_failed":     "couldn't find the exit IP for %s: %v",
		"log_health_check_failed":       "%s (%s) failed the health check (%d): %v",
		"log_sick_no_spare":             "%s is sick, but no healthy spare is available; restarting the container",
		"log_degraded_too_long":         "%s has been degraded (high ping) for more than %ds, promoting a spare even without an outright failure",
		"log_pool_created":              "new pool for %s: %d active + %d spare",
		"log_pool_removed":              "pool released: %s",
		"log_token_created":             "token created for %s (id %s)",
		"log_token_revoked":             "token revoked for %s (id %s); its pool, if any, was released",
		"log_user_created":              "SSH user %s created, linked to token id %s",
		"log_user_key_rotated":          "SSH key of user %s replaced",
		"log_user_removed":              "SSH user %s removed; token id %s revoked and its pool released",
		"log_user_failed":               "SSH user %s: operation failed: %v",
		"log_pool_ceiling_reached":      "pool request from %s needs %d containers, which would exceed the MAX_GATEWAYS=%d ceiling; rejecting",
		"log_restart_failed":            "restarting %s failed: %v",
		"log_promoting":                 "promoting %s in place of %s",
		"log_balancer_update_failed":    "updating the balancer: %v",
		"log_no_free_server":            "no free server for %s right now: %v",
		"log_running_check_failed":      "couldn't check whether %s is running: %v",
		"log_not_running_restarting":    "%s isn't running (probably crashed); restarting before switching servers",
		"log_not_running_in_time":       "%s didn't come back up in time",
		"log_switch_server_failed":      "switch-server on %s failed: %v",
		"log_now_points_to":             "%s now points to %s",
		"log_new_exit_ip_lookup_failed": "couldn't find the new exit IP for %s: %v",
		"log_rotation_already_running":  "a full rotation is already running, ignoring the new request",
		"log_rotation_start":            "full rotation: switching the server of %d gateways",
		"log_removing_containers":       "removing all containers (gateways + balancer)...",
		"log_rotation_done":             "full rotation done",
		"log_status_server_error":       "controller status server: %v",
		"log_status_server_listening":   "controller status at %s/status",
		"log_invalid_env_int":           "invalid value in %s=%q, using %d",
		"log_invalid_env_bool":          "invalid value in %s=%q, using %v",
		"log_invalid_bind_ip":           "%s=%s doesn't match any local network interface, falling back to 127.0.0.1 (local only)",
		"log_file_open_failed":          "couldn't open the log file %s: %v",
	},
	idiomaPT: {
		"panel_resources":               " recursos (host) ",
		"panel_gateways":                " gateways ",
		"panel_active":                  " ativos ",
		"panel_spare":                   " reservas ",
		"panel_connections":             " conexões recentes ",
		"panel_events":                  " eventos ",
		"panel_shortcuts":               " atalhos ",
		"panel_listen":                  " endereços de escuta ",
		"shortcut_quit":                 "sair",
		"shortcut_renew":                "renovar todos os túneis",
		"shortcut_pause":                "pausar/retomar a tela",
		"shortcut_clear":                "limpar eventos",
		"shortcut_listen":               "mostrar endereços de escuta",
		"shortcut_language":             "mudar idioma",
		"shortcut_theme":                "mudar tema",
		"listen_modal_close":            "Fechar",
		"confirm_quit_text":             "Sair? Isso desliga TODOS os pools ativos (%d pools, %d gateways) e derruba o proxy de todos os operadores.",
		"confirm_quit_continue":         "Continuar",
		"confirm_quit_cancel":           "Cancelar",
		"confirm_quit2_text":            "Última confirmação: todos os containers serão removidos agora e os operadores perdem o proxy. Desligar tudo e sair?",
		"confirm_quit2_yes":             "Sim, desligar tudo e sair",
		"confirm_quit2_back":            "Voltar",
		"confirm_quit_empty_text":       "Sair? Nenhum pool está ativo; só o container do balanceador será removido.",
		"confirm_quit_empty_yes":        "Sair",
		"confirm_renew_text":            "Renovar todos os gateways? Isso troca o servidor de todos de uma vez, mesmo os que não falharam, com uma interrupção breve em cada um.",
		"confirm_renew_yes":             "Sim",
		"confirm_renew_no":              "Não",
		"col_gateway":                   "GATEWAY",
		"col_operator":                  "OPERADOR",
		"col_server":                    "SERVIDOR",
		"col_internal_ip":               "IP INTERNO",
		"col_exit_ip":                   "IP SAÍDA",
		"col_ping":                      "PING",
		"col_last_switch":               "ÚLT. TROCA",
		"col_failures":                  "FALHAS",
		"col_state":                     "ESTADO",
		"col_time":                      "HORA",
		"col_source":                    "ORIGEM",
		"col_destination":               "DESTINO",
		"state_healthy":                 "saudável",
		"state_repairing":               "reparando",
		"state_failing":                 "falhando",
		"state_degraded":                "degradado",
		"time_ago":                      "há %s",
		"summary_line":                  "ativos saudáveis: [green]%d[white]/%d    reservas saudáveis: [green]%d[white]/%d    no ar há %s%s",
		"listen_local":                  "local",
		"listen_lan":                    "rede interna",
		"listen_all":                    "todas as interfaces",
		"paused_suffix":                 "    [yellow]PAUSADO (aperte p pra retomar)[white]",
		"no_reading":                    "(sem leitura: %v)",
		"err_wg_key_required":           "defina WG_PRIVATE_KEY no ambiente",
		"err_internal_secret":           "não consegui gerar o segredo interno: %v",
		"log_admin_disabled":            "ADMIN_TOKEN não definido: GET /status, GET /status/ips e POST /rotate ficam desabilitados (403)",
		"log_users_unavailable":         "a gestão de usuários SSH exige Linux e root: criar, trocar chave e remover usuários ficam desabilitados (501); listar continua funcionando",
		"err_docker":                    "docker: %v",
		"err_network":                   "rede: %v",
		"err_build":                     "build: %v",
		"err_catalog":                   "catálogo de servidores: %v",
		"log_latency_initial_scan":      "filtro de latência ligado: pingando os %d servidores do catálogo antes de subir (leva alguns segundos)...",
		"log_latency_check_failed":      "não consegui checar a latência de %s: %v",
		"err_initial_boot":              "subida inicial: %v",
		"log_bringing_up_gateway":       "subindo %s com %s",
		"log_waiting_tunnels":           "esperando os túneis subirem...",
		"log_no_ip_yet":                 "sem IP ainda para %s: %v",
		"log_exit_ip_lookup_failed":     "não consegui descobrir o IP de saída de %s: %v",
		"log_health_check_failed":       "%s (%s) falhou a verificação (%d): %v",
		"log_sick_no_spare":             "%s doente, mas sem reserva saudável; reiniciando o container",
		"log_degraded_too_long":         "%s está degradado (ping alto) há mais de %ds, promovendo uma reserva mesmo sem falha de verdade",
		"log_pool_created":              "pool novo pra %s: %d ativos + %d reservas",
		"log_pool_removed":              "pool liberado: %s",
		"log_token_created":             "token criado para %s (id %s)",
		"log_token_revoked":             "token revogado de %s (id %s); o pool dele, se havia, foi liberado",
		"log_user_created":              "usuário SSH %s criado, associado ao token id %s",
		"log_user_key_rotated":          "chave SSH do usuário %s substituída",
		"log_user_removed":              "usuário SSH %s removido; token id %s revogado e pool liberado",
		"log_user_failed":               "usuário SSH %s: a operação falhou: %v",
		"log_pool_ceiling_reached":      "pedido de pool de %s precisa de %d containers, o que passaria do teto MAX_GATEWAYS=%d; rejeitando",
		"log_restart_failed":            "reinício de %s falhou: %v",
		"log_promoting":                 "promovendo %s no lugar de %s",
		"log_balancer_update_failed":    "atualizar balanceador: %v",
		"log_no_free_server":            "sem servidor livre para %s agora: %v",
		"log_running_check_failed":      "não consegui checar se %s está rodando: %v",
		"log_not_running_restarting":    "%s não está rodando (provavelmente caiu); reiniciando antes de trocar o servidor",
		"log_not_running_in_time":       "%s não voltou a rodar a tempo",
		"log_switch_server_failed":      "switch-server em %s falhou: %v",
		"log_now_points_to":             "%s agora aponta para %s",
		"log_new_exit_ip_lookup_failed": "não consegui descobrir o novo IP de saída de %s: %v",
		"log_rotation_already_running":  "rotação completa já em andamento, ignorando novo pedido",
		"log_rotation_start":            "rotação completa: trocando o servidor dos %d gateways",
		"log_removing_containers":       "removendo todos os containers (gateways + balanceador)...",
		"log_rotation_done":             "rotação completa concluída",
		"log_status_server_error":       "status do controlador: %v",
		"log_status_server_listening":   "status do controlador em %s/status",
		"log_invalid_env_int":           "valor inválido em %s=%q, usando %d",
		"log_invalid_env_bool":          "valor inválido em %s=%q, usando %v",
		"log_invalid_bind_ip":           "%s=%s não corresponde a nenhuma interface de rede local, caindo para 127.0.0.1 (só local)",
		"log_file_open_failed":          "não consegui abrir o arquivo de log %s: %v",
	},
	idiomaES: {
		"panel_resources":               " recursos (host) ",
		"panel_gateways":                " gateways ",
		"panel_active":                  " activos ",
		"panel_spare":                   " reserva ",
		"panel_connections":             " conexiones recientes ",
		"panel_events":                  " eventos ",
		"panel_shortcuts":               " atajos ",
		"panel_listen":                  " direcciones de escucha ",
		"shortcut_quit":                 "salir",
		"shortcut_renew":                "renovar todos los túneles",
		"shortcut_pause":                "pausar/reanudar la pantalla",
		"shortcut_clear":                "limpiar eventos",
		"shortcut_listen":               "mostrar direcciones de escucha",
		"shortcut_language":             "cambiar idioma",
		"shortcut_theme":                "cambiar tema",
		"listen_modal_close":            "Cerrar",
		"confirm_quit_text":             "¿Salir? Esto apaga TODOS los pools activos (%d pools, %d gateways) y corta el proxy de todos los operadores.",
		"confirm_quit_continue":         "Continuar",
		"confirm_quit_cancel":           "Cancelar",
		"confirm_quit2_text":            "Última confirmación: todos los containers se eliminarán ahora y los operadores pierden el proxy. ¿Apagar todo y salir?",
		"confirm_quit2_yes":             "Sí, apagar todo y salir",
		"confirm_quit2_back":            "Volver",
		"confirm_quit_empty_text":       "¿Salir? Ningún pool está activo; solo se eliminará el container del balanceador.",
		"confirm_quit_empty_yes":        "Salir",
		"confirm_renew_text":            "¿Renovar todos los gateways? Esto cambia el servidor de todos a la vez, incluso los que no fallaron, con una interrupción breve en cada uno.",
		"confirm_renew_yes":             "Sí",
		"confirm_renew_no":              "No",
		"col_gateway":                   "GATEWAY",
		"col_operator":                  "OPERADOR",
		"col_server":                    "SERVIDOR",
		"col_internal_ip":               "IP INTERNO",
		"col_exit_ip":                   "IP DE SALIDA",
		"col_ping":                      "PING",
		"col_last_switch":               "ÚLT. CAMBIO",
		"col_failures":                  "FALLOS",
		"col_state":                     "ESTADO",
		"col_time":                      "HORA",
		"col_source":                    "ORIGEN",
		"col_destination":               "DESTINO",
		"state_healthy":                 "sano",
		"state_repairing":               "reparando",
		"state_failing":                 "fallando",
		"state_degraded":                "degradado",
		"time_ago":                      "hace %s",
		"summary_line":                  "activos sanos: [green]%d[white]/%d    reserva sana: [green]%d[white]/%d    activo hace %s%s",
		"listen_local":                  "local",
		"listen_lan":                    "red interna",
		"listen_all":                    "todas las interfaces",
		"paused_suffix":                 "    [yellow]PAUSADO (pulsa p para reanudar)[white]",
		"no_reading":                    "(sin lectura: %v)",
		"err_wg_key_required":           "define WG_PRIVATE_KEY en el entorno",
		"err_internal_secret":           "no pude generar el secreto interno: %v",
		"log_admin_disabled":            "ADMIN_TOKEN no definido: GET /status, GET /status/ips y POST /rotate quedan deshabilitados (403)",
		"log_users_unavailable":         "la gestión de usuarios SSH exige Linux y root: crear, cambiar clave y eliminar usuarios quedan deshabilitados (501); listar sigue funcionando",
		"err_docker":                    "docker: %v",
		"err_network":                   "red: %v",
		"err_build":                     "build: %v",
		"err_catalog":                   "catálogo de servidores: %v",
		"log_latency_initial_scan":      "filtro de latencia activado: pingando los %d servidores del catálogo antes de arrancar (tarda unos segundos)...",
		"log_latency_check_failed":      "no pude comprobar la latencia de %s: %v",
		"err_initial_boot":              "arranque inicial: %v",
		"log_bringing_up_gateway":       "levantando %s con %s",
		"log_waiting_tunnels":           "esperando a que los túneles suban...",
		"log_no_ip_yet":                 "todavía sin IP para %s: %v",
		"log_exit_ip_lookup_failed":     "no pude averiguar la IP de salida de %s: %v",
		"log_health_check_failed":       "%s (%s) falló la verificación (%d): %v",
		"log_sick_no_spare":             "%s está mal, pero no hay reserva sana disponible; reiniciando el contenedor",
		"log_degraded_too_long":         "%s está degradado (ping alto) hace más de %ds, promoviendo una reserva aunque no haya un fallo real",
		"log_pool_created":              "pool nuevo para %s: %d activos + %d reservas",
		"log_pool_removed":              "pool liberado: %s",
		"log_token_created":             "token creado para %s (id %s)",
		"log_token_revoked":             "token revocado de %s (id %s); su pool, si lo había, fue liberado",
		"log_user_created":              "usuario SSH %s creado, asociado al token id %s",
		"log_user_key_rotated":          "clave SSH del usuario %s reemplazada",
		"log_user_removed":              "usuario SSH %s eliminado; token id %s revocado y su pool liberado",
		"log_user_failed":               "usuario SSH %s: la operación falló: %v",
		"log_pool_ceiling_reached":      "el pedido de pool de %s necesita %d containers, lo que superaría el límite MAX_GATEWAYS=%d; rechazando",
		"log_restart_failed":            "el reinicio de %s falló: %v",
		"log_promoting":                 "promoviendo %s en lugar de %s",
		"log_balancer_update_failed":    "actualizar el balanceador: %v",
		"log_no_free_server":            "sin servidor libre para %s ahora mismo: %v",
		"log_running_check_failed":      "no pude comprobar si %s está corriendo: %v",
		"log_not_running_restarting":    "%s no está corriendo (probablemente se cayó); reiniciando antes de cambiar de servidor",
		"log_not_running_in_time":       "%s no volvió a tiempo",
		"log_switch_server_failed":      "switch-server en %s falló: %v",
		"log_now_points_to":             "%s ahora apunta a %s",
		"log_new_exit_ip_lookup_failed": "no pude averiguar la nueva IP de salida de %s: %v",
		"log_rotation_already_running":  "ya hay una rotación completa en curso, ignorando el nuevo pedido",
		"log_rotation_start":            "rotación completa: cambiando el servidor de %d gateways",
		"log_removing_containers":       "eliminando todos los containers (gateways + balanceador)...",
		"log_rotation_done":             "rotación completa terminada",
		"log_status_server_error":       "estado del controlador: %v",
		"log_status_server_listening":   "estado del controlador en %s/status",
		"log_invalid_env_int":           "valor inválido en %s=%q, usando %d",
		"log_invalid_env_bool":          "valor inválido en %s=%q, usando %v",
		"log_invalid_bind_ip":           "%s=%s no corresponde a ninguna interfaz de red local, usando 127.0.0.1 (solo local)",
		"log_file_open_failed":          "no pude abrir el archivo de log %s: %v",
	},
}
