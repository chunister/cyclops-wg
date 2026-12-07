package main

import "strings"

// nomesDePaises traduz o código de país (ISO 3166-1 alfa-3, minúsculo) que
// prefixa o nome de cada servidor do catálogo (servers/usa-kansas-city.conf)
// no nome do país. Cobre os países do catálogo; há um teste que falha se um
// servidor novo trouxer um país que não está aqui.
var nomesDePaises = map[string]string{
	"alb": "Albania",
	"and": "Andorra",
	"are": "United Arab Emirates",
	"arg": "Argentina",
	"arm": "Armenia",
	"aus": "Australia",
	"aut": "Austria",
	"aze": "Azerbaijan",
	"bel": "Belgium",
	"bgd": "Bangladesh",
	"bgr": "Bulgaria",
	"bhs": "Bahamas",
	"bih": "Bosnia and Herzegovina",
	"blz": "Belize",
	"bol": "Bolivia",
	"bra": "Brazil",
	"brn": "Brunei",
	"btn": "Bhutan",
	"can": "Canada",
	"che": "Switzerland",
	"chl": "Chile",
	"col": "Colombia",
	"cri": "Costa Rica",
	"cyp": "Cyprus",
	"cze": "Czechia",
	"deu": "Germany",
	"dnk": "Denmark",
	"dza": "Algeria",
	"ecu": "Ecuador",
	"egy": "Egypt",
	"esp": "Spain",
	"est": "Estonia",
	"fin": "Finland",
	"fra": "France",
	"gbr": "United Kingdom",
	"geo": "Georgia",
	"gha": "Ghana",
	"grc": "Greece",
	"grl": "Greenland",
	"hkg": "Hong Kong",
	"hrv": "Croatia",
	"hun": "Hungary",
	"idn": "Indonesia",
	"imn": "Isle of Man",
	"ind": "India",
	"irl": "Ireland",
	"isl": "Iceland",
	"isr": "Israel",
	"ita": "Italy",
	"jpn": "Japan",
	"kaz": "Kazakhstan",
	"khm": "Cambodia",
	"kor": "South Korea",
	"lao": "Laos",
	"lie": "Liechtenstein",
	"lka": "Sri Lanka",
	"ltu": "Lithuania",
	"lux": "Luxembourg",
	"lva": "Latvia",
	"mac": "Macao",
	"mar": "Morocco",
	"mco": "Monaco",
	"mda": "Moldova",
	"mex": "Mexico",
	"mkd": "North Macedonia",
	"mlt": "Malta",
	"mmr": "Myanmar",
	"mne": "Montenegro",
	"mng": "Mongolia",
	"mys": "Malaysia",
	"nga": "Nigeria",
	"nld": "Netherlands",
	"nor": "Norway",
	"npl": "Nepal",
	"nzl": "New Zealand",
	"pak": "Pakistan",
	"pan": "Panama",
	"per": "Peru",
	"phl": "Philippines",
	"pol": "Poland",
	"pri": "Puerto Rico",
	"prt": "Portugal",
	"pry": "Paraguay",
	"rou": "Romania",
	"sau": "Saudi Arabia",
	"sgp": "Singapore",
	"srb": "Serbia",
	"svk": "Slovakia",
	"svn": "Slovenia",
	"swe": "Sweden",
	"tha": "Thailand",
	"tur": "Turkey",
	"twn": "Taiwan",
	"ukr": "Ukraine",
	"ury": "Uruguay",
	"usa": "United States",
	"uzb": "Uzbekistan",
	"ven": "Venezuela",
	"vnm": "Vietnam",
	"zaf": "South Africa",
}

// localDoServidor separa o nome de um servidor ("usa-kansas-city") em código
// do país ("USA"), nome do país ("United States") e cidade ("Kansas City"),
// só pelo nome, sem consultar nenhum serviço externo. Se o país não estiver
// na tabela, devolve o código no lugar do nome; se o nome não seguir o padrão
// país-cidade, devolve tudo vazio.
//
// É o local que o provedor de VPN declara pro servidor, o que normalmente,
// mas nem sempre, coincide com o que um banco de GeoIP dirá do IP de saída.
func localDoServidor(servidor string) (codigo, pais, cidade string) {
	cod, resto, ok := strings.Cut(servidor, "-")
	if !ok || cod == "" || resto == "" {
		return "", "", ""
	}
	codigo = strings.ToUpper(cod)
	pais = nomesDePaises[strings.ToLower(cod)]
	if pais == "" {
		pais = codigo
	}
	palavras := strings.Split(resto, "-")
	for i, p := range palavras {
		if p != "" {
			palavras[i] = strings.ToUpper(p[:1]) + p[1:]
		}
	}
	return codigo, pais, strings.Join(palavras, " ")
}
