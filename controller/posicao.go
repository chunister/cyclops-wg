package main

import "strings"

// posicoesDePaises guarda a latitude e a longitude aproximadas (perto da capital
// ou do centro) de cada país do catálogo, indexadas pelo mesmo código de local.go.
// Servem só pra desenhar o gateway no mapa do dashboard: é o local que o
// provedor declara pro servidor, não uma geolocalização do IP de saída.
var posicoesDePaises = map[string][2]float64{
	"alb": {41.3, 19.8}, "and": {42.5, 1.5}, "are": {24.5, 54.4}, "arg": {-34.6, -58.4}, "arm": {40.2, 44.5},
	"aus": {-33.9, 151.2}, "aut": {48.2, 16.4}, "aze": {40.4, 49.9}, "bel": {50.8, 4.4}, "bgd": {23.8, 90.4},
	"bgr": {42.7, 23.3}, "bhs": {25.0, -77.4}, "bih": {43.9, 18.4}, "blz": {17.3, -88.8}, "bol": {-16.5, -68.1},
	"bra": {-23.5, -46.6}, "brn": {4.9, 114.9}, "btn": {27.5, 89.6}, "can": {43.7, -79.4}, "che": {47.4, 8.5},
	"chl": {-33.4, -70.7}, "col": {4.7, -74.1}, "cri": {9.9, -84.1}, "cyp": {35.2, 33.4}, "cze": {50.1, 14.4},
	"deu": {52.5, 13.4}, "dnk": {55.7, 12.6}, "dza": {36.8, 3.1}, "ecu": {-0.2, -78.5}, "egy": {30.0, 31.2},
	"esp": {40.4, -3.7}, "est": {59.4, 24.7}, "fin": {60.2, 24.9}, "fra": {48.9, 2.4}, "gbr": {51.5, -0.1},
	"geo": {41.7, 44.8}, "gha": {5.6, -0.2}, "grc": {38.0, 23.7}, "grl": {64.2, -51.7}, "hkg": {22.3, 114.2},
	"hrv": {45.8, 16.0}, "hun": {47.5, 19.0}, "idn": {-6.2, 106.8}, "imn": {54.2, -4.5}, "ind": {19.1, 72.9},
	"irl": {53.3, -6.3}, "isl": {64.1, -21.9}, "isr": {32.1, 34.8}, "ita": {45.5, 9.2}, "jpn": {35.7, 139.7},
	"kaz": {51.2, 71.4}, "khm": {11.6, 104.9}, "kor": {37.6, 127.0}, "lao": {17.97, 102.6}, "lie": {47.1, 9.5},
	"lka": {6.9, 79.9}, "ltu": {54.7, 25.3}, "lux": {49.6, 6.1}, "lva": {56.9, 24.1}, "mac": {22.2, 113.5},
	"mar": {33.6, -7.6}, "mco": {43.7, 7.4}, "mda": {47.0, 28.9}, "mex": {19.4, -99.1}, "mkd": {42.0, 21.4},
	"mlt": {35.9, 14.5}, "mmr": {16.8, 96.2}, "mne": {42.4, 19.3}, "mng": {47.9, 106.9}, "mys": {3.1, 101.7},
	"nga": {6.5, 3.4}, "nld": {52.4, 4.9}, "nor": {59.9, 10.8}, "npl": {27.7, 85.3}, "nzl": {-36.8, 174.8},
	"pak": {24.9, 67.0}, "pan": {9.0, -79.5}, "per": {-12.0, -77.0}, "phl": {14.6, 121.0}, "pol": {52.2, 21.0},
	"pri": {18.5, -66.1}, "prt": {38.7, -9.1}, "pry": {-25.3, -57.6}, "rou": {44.4, 26.1}, "sau": {24.7, 46.7},
	"sgp": {1.35, 103.8}, "srb": {44.8, 20.5}, "svk": {48.1, 17.1}, "svn": {46.1, 14.5}, "swe": {59.3, 18.1},
	"tha": {13.8, 100.5}, "tur": {41.0, 29.0}, "twn": {25.0, 121.5}, "ukr": {50.5, 30.5}, "ury": {-34.9, -56.2},
	"usa": {39.8, -98.6}, "uzb": {41.3, 69.2}, "ven": {10.5, -66.9}, "vnm": {10.8, 106.7}, "zaf": {-26.2, 28.0},
}

// posicaoDoPais devolve {latitude, longitude} do país pelo código de três
// letras (maiúsculo ou minúsculo). Código fora do catálogo: ok == false.
func posicaoDoPais(codigo string) (pos [2]float64, ok bool) {
	pos, ok = posicoesDePaises[strings.ToLower(codigo)]
	return pos, ok
}
