// Package towns normalizes town names ("  Београд ", "Belgrade", "Grad Beograd" -> "beograd") and finds the
// town a charger belongs to from its coordinates ("Bolji grad").
package towns

import (
	"math"
	"regexp"
	"strings"
	"unicode"

	"golang.org/x/text/unicode/norm"
)

var cyrillicToLatin = map[rune]string{
	'а': "a", 'б': "b", 'в': "v", 'г': "g", 'д': "d", 'ђ': "dj", 'е': "e", 'ж': "z",
	'з': "z", 'и': "i", 'ј': "j", 'к': "k", 'л': "l", 'љ': "lj", 'м': "m", 'н': "n",
	'њ': "nj", 'о': "o", 'п': "p", 'р': "r", 'с': "s", 'т': "t", 'ћ': "c", 'у': "u",
	'ф': "f", 'х': "h", 'ц': "c", 'ч': "c", 'џ': "dz", 'ш': "s", 'đ': "dj",
}

// Words OCM adds around a town name: "Novi Sad Municipality", "Градска општина Гроцка", "Belgrade, Serbia".
// Longer phrases come first, so "urban municipality" is removed whole and not only "municipality".
// \b in Go only knows ASCII letters, which is enough: by then the text has only a-z and spaces.
var noise = regexp.MustCompile(`\b(?:` + strings.Join([]string{
	"urban municipality", "municipality", "gradska opstina", "opstina",
	"city of", "city", "republika srbija", "republic of serbia", "srbija", "serbia",
}, "|") + `)\b`)

// "Grad Beograd", "Grad Novi Sad". Only at the start: "Stari grad" is a part of Belgrade.
var leadingGrad = regexp.MustCompile(`^grad\s+`)

var notLetters = regexp.MustCompile(`[^a-z]+`)

// Other names for the same town, already normalized: English, Hungarian and German names,
// and parts of a city that people write instead of the city itself.
var townAliases = map[string]string{
	"belgrade": "beograd", "belgrad": "beograd",
	"novi beograd": "beograd", "zemun": "beograd", "vozdovac": "beograd", "vracar": "beograd",
	"zvezdara": "beograd", "palilula": "beograd", "savski venac": "beograd", "stari grad": "beograd",
	"cukarica": "beograd", "rakovica": "beograd", "surcin": "beograd", "grocka": "beograd",
	"borca": "beograd", "krnjaca": "beograd", "banovo brdo": "beograd", "karaburma": "beograd",
	"mirijevo": "beograd", "kaludjerica": "beograd", "batajnica": "beograd", "zarkovo": "beograd",
	"ujvidek": "novi sad", "neusatz": "novi sad", "petrovaradin": "novi sad", "sremska kamenica": "novi sad",
	"medijana": "nis", "pantelej": "nis", "crveni krst": "nis",
	"szabadka": "subotica", "zombor": "sombor", "nagybecskerek": "zrenjanin", "pancsova": "pancevo",
	"versec": "vrsac", "zenta": "senta", "topolya": "backa topola", "magyarkanizsa": "kanjiza",
}

// Town is a bigger town of Serbia with its coordinates: a town a charger can be assigned to.
type Town struct {
	Name     string
	Lat, Lon float64
}

// Coordinates lists the known towns. A slice, not a map, so that the order (and so the result of
// NearestTown when two towns are equally far) is always the same.
var Coordinates = []Town{
	{"Beograd", 44.8176, 20.4633}, {"Novi Sad", 45.2671, 19.8335}, {"Niš", 43.3209, 21.8958},
	{"Kragujevac", 44.0128, 20.9114}, {"Subotica", 46.1003, 19.6656}, {"Zrenjanin", 45.3816, 20.3906},
	{"Pančevo", 44.8708, 20.6403}, {"Čačak", 43.8914, 20.3497}, {"Kraljevo", 43.7258, 20.6894},
	{"Novi Pazar", 43.1367, 20.5122}, {"Smederevo", 44.6628, 20.9300}, {"Leskovac", 42.9981, 21.9461},
	{"Kruševac", 43.5800, 21.3267}, {"Valjevo", 44.2751, 19.8982}, {"Užice", 43.8586, 19.8488},
	{"Vranje", 42.5514, 21.9000}, {"Šabac", 44.7489, 19.6908}, {"Sombor", 45.7742, 19.1122},
	{"Požarevac", 44.6200, 21.1847}, {"Pirot", 43.1531, 22.5861}, {"Zaječar", 43.9042, 22.2847},
	{"Kikinda", 45.8297, 20.4653}, {"Sremska Mitrovica", 44.9764, 19.6122}, {"Jagodina", 43.9772, 21.2611},
	{"Vršac", 45.1167, 21.3036}, {"Bor", 44.0750, 22.0958}, {"Prokuplje", 43.2342, 21.5881},
	{"Loznica", 44.5333, 19.2258}, {"Inđija", 45.0483, 20.0817}, {"Stara Pazova", 44.9850, 20.1608},
	{"Ruma", 45.0081, 19.8222}, {"Bačka Palanka", 45.2500, 19.3917}, {"Vrbas", 45.5714, 19.6408},
	{"Aranđelovac", 44.3067, 20.5600}, {"Gornji Milanovac", 44.0247, 20.4614}, {"Paraćin", 43.8608, 21.4078},
	{"Ćuprija", 43.9275, 21.3700}, {"Negotin", 44.2264, 22.5308}, {"Smederevska Palanka", 44.3653, 20.9589},
	{"Obrenovac", 44.6547, 20.2003}, {"Lazarevac", 44.3853, 20.2557}, {"Mladenovac", 44.4381, 20.6981},
	{"Kula", 45.6083, 19.5272}, {"Bečej", 45.6164, 20.0478}, {"Senta", 45.9275, 20.0772},
	{"Kanjiža", 46.0667, 20.0500}, {"Apatin", 45.6711, 18.9847}, {"Bačka Topola", 45.8153, 19.6350},
	{"Vrnjačka Banja", 43.6236, 20.8953}, {"Trstenik", 43.6167, 21.0025}, {"Aleksinac", 43.5417, 21.7078},
	{"Knjaževac", 43.5664, 22.2569}, {"Prijepolje", 43.3906, 19.6486}, {"Priboj", 43.5836, 19.5258},
	{"Ivanjica", 43.5814, 20.2297}, {"Zlatibor", 43.7290, 19.7000}, {"Kopaonik", 43.2856, 20.8131},
	{"Sokobanja", 43.6431, 21.8694}, {"Svilajnac", 44.2342, 21.1947}, {"Velika Plana", 44.3336, 21.0756},
	{"Kovin", 44.7475, 20.9761}, {"Bela Crkva", 44.8975, 21.4167}, {"Šid", 45.1283, 19.2264},
	{"Pećinci", 44.9089, 19.9653}, {"Temerin", 45.4083, 19.8867}, {"Bujanovac", 42.4592, 21.7667},
	{"Despotovac", 44.0917, 21.4417}, {"Majdanpek", 44.4214, 21.9356}, {"Kladovo", 44.6067, 22.6136},
	{"Sjenica", 43.2706, 19.9967}, {"Tutin", 42.9900, 20.3375}, {"Raška", 43.2856, 20.6136},
	{"Novi Bečej", 45.5978, 20.1353}, {"Požega", 43.8458, 20.0372}, {"Arilje", 43.7531, 20.0956},
	{"Topola", 44.2547, 20.6825}, {"Ub", 44.4556, 20.0742}, {"Lajkovac", 44.3697, 20.1650},
	{"Bogatić", 44.8389, 19.4808}, {"Bajina Bašta", 43.9708, 19.5675}, {"Dimitrovgrad", 43.0161, 22.7756},
	{"Bela Palanka", 43.2178, 22.3133}, {"Vlasotince", 42.9658, 22.1267}, {"Surdulica", 42.6886, 22.1703},
	{"Preševo", 42.3089, 21.6492}, {"Kuršumlija", 43.1408, 21.2717}, {"Aleksandrovac", 43.4583, 21.0464},
	{"Petrovac na Mlavi", 44.3783, 21.4189}, {"Veliko Gradište", 44.7639, 21.5203},
	{"Niška Banja", 43.2950, 22.0061}, {"Srbobran", 45.5492, 19.7931}, {"Lapovo", 44.1842, 21.0989},
}

const (
	// TrustedTownRadiusKm: a town name in the data is trusted only if the charger is this close to that town.
	// "Beograd" written for a charger near Niš is a mistake, and the coordinates win.
	TrustedTownRadiusKm = 30
	// NearestTownMaxKm: farther than this from every known town, the coordinates don't point to one of them
	// (a remote place, or coordinates outside Serbia), so we keep OCM's text instead.
	NearestTownMaxKm = 40
)

// Known holds the same towns, keyed by their normalized name: "cacak" -> {"Čačak", 43.89, 20.35}.
var Known = map[string]Town{}

// keys[i] is the normalized name of Coordinates[i], so NearestTown doesn't normalize on every call.
var keys []string

func init() {
	for _, town := range Coordinates {
		key := Normalize(town.Name)
		Known[key] = town
		keys = append(keys, key)
	}
}

// Normalize: "  Београд ", "Belgrade", "BEOGRAD", "Grad Beograd" -> "beograd". Used both when writing
// and when searching.
func Normalize(text string) string {
	text = strings.ToLower(strings.TrimSpace(text))
	// 1. Cyrillic to Latin, letter by letter ("đ" too, which NFKD doesn't split)
	var latin strings.Builder
	for _, letter := range text {
		if replacement, ok := cyrillicToLatin[letter]; ok {
			latin.WriteString(replacement)
		} else {
			latin.WriteRune(letter)
		}
	}
	// 2. no diacritics: NFKD splits "č" into "c" + a combining mark, which we drop
	var plain strings.Builder
	for _, r := range norm.NFKD.String(latin.String()) {
		if !unicode.Is(unicode.Mn, r) {
			plain.WriteRune(r)
		}
	}
	// 3. only letters: "11000 Beograd," -> " beograd "
	text = notLetters.ReplaceAllString(plain.String(), " ")
	// 4. without the noise words, single spaces
	text = leadingGrad.ReplaceAllString(strings.TrimSpace(noise.ReplaceAllString(text, " ")), "")
	text = strings.Join(strings.Fields(text), " ")
	// 5. other names of the same town
	if alias, ok := townAliases[text]; ok {
		return alias
	}
	return text
}

// DistanceKm is the great-circle distance (haversine).
func DistanceKm(lat1, lon1, lat2, lon2 float64) float64 {
	rad := func(degrees float64) float64 { return degrees * math.Pi / 180 }
	lat1, lon1, lat2, lon2 = rad(lat1), rad(lon1), rad(lat2), rad(lon2)
	a := math.Pow(math.Sin((lat2-lat1)/2), 2) + math.Cos(lat1)*math.Cos(lat2)*math.Pow(math.Sin((lon2-lon1)/2), 2)
	return 2 * 6371 * math.Asin(math.Sqrt(a))
}

// NearestTown returns the known town closest to the point, and how far it is: ("cacak", 9.3).
func NearestTown(lat, lon float64) (string, float64) {
	nearest, nearestKm := "", math.Inf(1)
	for i, town := range Coordinates {
		if km := DistanceKm(lat, lon, town.Lat, town.Lon); km < nearestKm {
			nearest, nearestKm = keys[i], km
		}
	}
	return nearest, nearestKm
}

// Name: "cacak" -> "Čačak". A town we don't know keeps its normalized name, with capital letters.
func Name(town string) string {
	if known, ok := Known[town]; ok {
		return known.Name
	}
	words := strings.Fields(town)
	for i, word := range words {
		words[i] = strings.ToUpper(word[:1]) + word[1:]
	}
	return strings.Join(words, " ")
}

// FromAddress returns the town we store for a charger (normalized), from OCM's town text and coordinates:
//   - OCM's town text, if it is a town we know and the charger is near it;
//   - otherwise the nearest known town to the charger's coordinates (no text, a village, a typo, a wrong town);
//   - when there is no known town near the coordinates, or no coordinates, OCM's text as it is, or "".
func FromAddress(townText string, lat, lon *float64) string {
	text := Normalize(townText)
	if lat == nil || lon == nil {
		return text
	}
	if known, ok := Known[text]; ok && DistanceKm(*lat, *lon, known.Lat, known.Lon) <= TrustedTownRadiusKm {
		return text
	}
	if town, km := NearestTown(*lat, *lon); km <= NearestTownMaxKm {
		return town
	}
	return text
}
