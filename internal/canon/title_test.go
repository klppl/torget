package canon

import (
	"slices"
	"testing"
)

func TestTitleTokens(t *testing.T) {
	cases := []struct {
		in   string
		want []string
	}{
		{"Show HN: Foo – a tiny bar", []string{"foo", "tiny", "bar"}},
		{"Foo: a tiny bar", []string{"foo", "tiny", "bar"}},
		{"Ask HN: Technical books for learning AI?", []string{"technical", "books", "learning", "ai"}},
		{"Launch HN: Acme (YC W26) – Widgets for everyone", []string{"acme", "yc", "w26", "widgets", "everyone"}},
		{"A Statement from Cryptography Researchers [pdf]", []string{"statement", "cryptography", "researchers"}},
		{"The Mythical Man-Month (1975) [pdf]", []string{"mythical", "man", "month"}},
		{"Some talk about compilers [video] (2019)", []string{"some", "talk", "compilers"}},
		{"GPT-6.3 Astra", []string{"gpt", "6.3", "astra"}},
		{"Cosmopolitan v5.0", []string{"cosmopolitan", "v5.0"}},
		{"Top 5 tips", []string{"top", "5", "tips"}},
		{"The Atlantic Ocean is warming - The Atlantic", []string{"atlantic", "ocean", "warming"}},
		{"Election results | BBC News", []string{"election", "results"}},
		{"Foo - Bar", []string{"foo", "bar"}}, // too short to strip a suffix
		{"Chainalysis buys Gen Labs out of stealth in estimated $100 million deal, CTech reports",
			[]string{"chainalysis", "buys", "gen", "labs", "out", "stealth", "estimated", "100", "million", "deal"}},
		{"Astra resurrects the Sutro Baths in Blender, @sharifshameem says",
			[]string{"astra", "resurrects", "sutro", "baths", "blender"}},
		{"X posts mock Fury's performance and a 114-114 scorecard",
			[]string{"posts", "mock", "fury", "performance", "114", "scorecard"}},
		{"Räksmörgås är gott på fredagar", []string{"raksmorgas", "gott", "fredagar"}},
		{"Apple HomeView får stöd för ChatGPT, Gemini och Claude",
			[]string{"apple", "homeview", "far", "stod", "chatgpt", "gemini", "claude"}},
		{"Straße Œuvre Ærø", []string{"strasse", "oeuvre", "aero"}},
		{"  ", nil},
		{"the of a", nil},
	}
	for _, c := range cases {
		if got := TitleTokens(c.in); !slices.Equal(got, c.want) {
			t.Errorf("TitleTokens(%q)\n got  %q\n want %q", c.in, got, c.want)
		}
	}
}

func TestSimilarity(t *testing.T) {
	sim := func(a, b string) float64 { return Similarity(TitleTokens(a), TitleTokens(b)) }

	// Pairs that are the same story and must reach the given threshold.
	same := []struct {
		a, b      string
		threshold float64
	}{
		{"Show HN: Foo – a tiny bar", "Foo: a tiny bar", TitleOnlyThreshold},
		{"Jank is being renamed to ClojureNative", "Jank is being renamed to ClojureNative (2026)", TitleOnlyThreshold},
		{"Portable Markdown – A PDF Alternative", "Portable Markdown: a PDF alternative", TitleOnlyThreshold},
		{"TensorFlow Enters Maintenance Mode", "TensorFlow enters maintenance mode, Google says", TitleOnlyThreshold},
		{"Chainalysis buys Gen Labs out of stealth in $100 million deal",
			"Chainalysis buys Gen Labs out of stealth in estimated $100 million deal, CTech reports", TitleOnlyThreshold},
		{"Don McLean has died", "Don McLean has died - The Guardian", TitleOnlyThreshold},
		{"Apple HomeView får stöd för ChatGPT, Gemini och Claude",
			"Apple Homeview far stod for ChatGPT, Gemini och Claude", TitleOnlyThreshold},
		// Same domain, lightly edited titles.
		{"MSNightmare, researcher who disclosed 14 Windows zero days, reportedly dead",
			"Researcher who disclosed 14 Windows zero days reportedly dead", SameDomainThreshold},
		{"I Upgraded My Home Network to 10 Gb/s for 8 Gb/s Internet",
			"Upgrading my home network to 10 Gb/s for 8 Gb/s internet", SameDomainThreshold},
		{"Notes on the TRACE Act", "Some notes on the TRACE Act", SameDomainThreshold},
	}
	for _, c := range same {
		if s := sim(c.a, c.b); s < c.threshold {
			t.Errorf("Similarity(%q, %q) = %.2f, want >= %.2f", c.a, c.b, s, c.threshold)
		}
	}

	// Different stories that must stay below the given threshold.
	differ := []struct {
		a, b      string
		threshold float64
	}{
		{"GPT-6.3 Astra", "GPT-6.2 Astra", SameDomainThreshold},
		{"GPT-6.3 Astra", "Maidaboii says GPT-6.3 Astra made a 3D watch you can dismantle", TitleOnlyThreshold},
		{"Dario Amodei wants to destroy open LLMs through the TRACE Act?", "Notes on the TRACE Act", SameDomainThreshold},
		{"Reported WSJ account says OpenAI missed Q4 product-revenue goals after GPT-6.2 Astra",
			"GPT-6.3 Astra is 1 point behind Claude Fable 5.2 at ~4x lower cost per task", SameDomainThreshold},
		{"Cosmopolitan v5.0", "Cosmopolitan v4.0", SameDomainThreshold},
		{"Show HN: I built a retro game console for my kids", "Show HN: AI Era: an open timeline of artificial intelligence since 1700", SameDomainThreshold},
		{"Qualcomm says an affiliate has acquired eye-tracking startup Ganzin",
			"Zeta Global says it has closed its Tealium acquisition", SameDomainThreshold},
		{"YouTube testar flera tumnaglar per video", "Lite gameplay från Resident Evil Veronica", SameDomainThreshold},
		{"The Ardent Titan, part 1", "The Ardent Titan, part 2", SameDomainThreshold},
	}
	for _, c := range differ {
		if s := sim(c.a, c.b); s >= c.threshold {
			t.Errorf("Similarity(%q, %q) = %.2f, want < %.2f", c.a, c.b, s, c.threshold)
		}
	}

	// Basic properties.
	if s := Similarity(nil, nil); s != 0 {
		t.Errorf("Similarity(nil, nil) = %v, want 0", s)
	}
	if s := Similarity([]string{"a"}, nil); s != 0 {
		t.Errorf("Similarity(x, nil) = %v, want 0", s)
	}
	if s := Similarity([]string{"a", "b", "b"}, []string{"b", "a"}); s != 1 {
		t.Errorf("Similarity with duplicates = %v, want 1", s)
	}
	if s := Similarity([]string{"a", "b"}, []string{"b", "c"}); s != 1.0/3 {
		t.Errorf("Similarity({a,b},{b,c}) = %v, want 1/3", s)
	}
	a, b := TitleTokens("Jank is being renamed"), TitleTokens("Jank renamed to ClojureNative")
	if Similarity(a, b) != Similarity(b, a) {
		t.Error("Similarity is not symmetric")
	}
}
