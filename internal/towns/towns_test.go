package towns

import "testing"

func ptr(f float64) *float64 { return &f }

func TestSameTownWrittenDifferently(t *testing.T) {
	for _, text := range []string{"Beograd", "  Београд ", "BEOGRAD", "beograd", "Belgrade", "Grad Beograd", "Belgrade, Serbia", "11000 Beograd"} {
		if got := Normalize(text); got != "beograd" {
			t.Errorf("Normalize(%q) = %q, want beograd", text, got)
		}
	}
}

func TestLatinCyrillicAndDiacritics(t *testing.T) {
	cases := map[string]string{
		"Čačak": "cacak", "Cacak": "cacak", "Чачак": "cacak",
		"Inđija": "indjija", "Инђија": "indjija", "Indjija": "indjija",
		"Ниш": "nis", "Újvidék": "novi sad",
	}
	for text, want := range cases {
		if got := Normalize(text); got != want {
			t.Errorf("Normalize(%q) = %q, want %q", text, got, want)
		}
	}
}

func TestSpacesAndNoiseWords(t *testing.T) {
	cases := map[string]string{
		"Novi Sad ":             "novi sad",
		"  novi    sad":         "novi sad",
		"Novi Sad Municipality": "novi sad",
		"Градска општина Гроцка": "beograd",
		"Stari grad": "beograd",
	}
	for text, want := range cases {
		if got := Normalize(text); got != want {
			t.Errorf("Normalize(%q) = %q, want %q", text, got, want)
		}
	}
}

func TestMissing(t *testing.T) {
	for _, text := range []string{"", "   ", "11000"} {
		if got := Normalize(text); got != "" {
			t.Errorf("Normalize(%q) = %q, want empty", text, got)
		}
	}
}

func TestEveryKnownTownHasItsOwnKey(t *testing.T) {
	if len(Known) != len(Coordinates) {
		t.Errorf("%d towns, but only %d different normalized names", len(Coordinates), len(Known))
	}
}

func TestName(t *testing.T) {
	cases := map[string]string{"cacak": "Čačak", "novi sad": "Novi Sad", "pristina": "Pristina", "gornja dobrinja": "Gornja Dobrinja"}
	for town, want := range cases {
		if got := Name(town); got != want {
			t.Errorf("Name(%q) = %q, want %q", town, got, want)
		}
	}
}

func TestFromAddress(t *testing.T) {
	cases := []struct {
		name     string
		text     string
		lat, lon *float64
		want     string
	}{
		{"known town near the charger", "Novi Sad ", ptr(45.236), ptr(19.826), "novi sad"},
		{"village becomes the nearest town", "Baluga", ptr(43.8987), ptr(20.4082), "cacak"},
		{"no town text", "", ptr(44.80), ptr(20.40), "beograd"},
		{"wrong town text loses to coordinates", "Beograd", ptr(43.32), ptr(21.89), "nis"},
		{"far from every known town keeps the text", "Priština", ptr(42.663), ptr(21.166), "pristina"},
		{"no coordinates", "Kragujevac", nil, nil, "kragujevac"},
		{"nothing at all", "", nil, nil, ""},
	}
	for _, c := range cases {
		if got := FromAddress(c.text, c.lat, c.lon); got != c.want {
			t.Errorf("%s: FromAddress(%q) = %q, want %q", c.name, c.text, got, c.want)
		}
	}
}
