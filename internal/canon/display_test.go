package canon

import (
	"strings"
	"testing"
)

func TestDisplayDomain(t *testing.T) {
	cases := []struct{ in, want string }{
		{"xn--bcher-kva.example", "bücher.example"},
		{"xn--rksmrgs-5wao1o.se", "räksmörgås.se"},
		{"XN--BCHER-KVA.example", "bücher.example"},
		{"news.xn--mnchen-3ya.de", "news.münchen.de"},
		{"example.com", "example.com"},
		{"", ""},
		{"xn--.se", "xn--.se"},                 // empty payload
		{"xn--zzzzzzzz.se", "xn--zzzzzzzz.se"}, // overflow / out of range
		{"xn--abc-.se", "xn--abc-.se"},         // decodes to ASCII only
		{"xn--bcher-kva.xn--!!.se", "xn--bcher-kva.xn--!!.se"},
		{"xn--bücher.se", "xn--bücher.se"}, // non-ASCII payload
		{"xn---abc.se", "xn---abc.se"},     // delimiter with no basic part
	}
	for _, c := range cases {
		if got := DisplayDomain(c.in); got != c.want {
			t.Errorf("DisplayDomain(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}

// toASCII encodes a Unicode domain with the encoder, label by label.
func toASCII(t *testing.T, domain string) string {
	t.Helper()
	labels := strings.Split(domain, ".")
	for i, l := range labels {
		if !isASCII(l) {
			enc, ok := punycodeEncode(l)
			if !ok {
				t.Fatalf("encode %q failed", l)
			}
			labels[i] = "xn--" + enc
		}
	}
	return strings.Join(labels, ".")
}

func TestDisplayDomainRoundTrip(t *testing.T) {
	for _, d := range []string{
		"bücher.example",
		"räksmörgås.se",
		"例え.テスト",
		"www.bücher.例え.com",
		"ñ.es",
		"ü",
		"日本語ドメイン.jp",
	} {
		ascii := toASCII(t, d)
		if ascii == d {
			t.Fatalf("%q did not encode", d)
		}
		if got := DisplayDomain(ascii); got != d {
			t.Errorf("DisplayDomain(%q) = %q, want %q", ascii, got, d)
		}
	}
}

// RFC 3492 section 7.1 samples (labels only).
func TestPunycodeDecodeRFC(t *testing.T) {
	cases := map[string]string{
		"egbpdaj6bu4bxfgehfvwxn":                   "ليهمابتكلموشعربي؟",
		"ihqwcrb4cv8a8dqg056pqjye":                 "他们为什么不说中文",
		"Proprostnemluvesky-uyb24dma41a":           "Pročprostěnemluvíčesky",
		"3B-ww4c5e180e575a65lsy2b":                 "3年B組金八先生",
		"-with-SUPER-MONKEYS-pc58ag80a8qai00g7n9n": "安室奈美恵-with-SUPER-MONKEYS",
	}
	for in, want := range cases {
		got, ok := punycodeDecode(in)
		if !ok || got != want {
			t.Errorf("punycodeDecode(%q) = %q, %v; want %q", in, got, ok, want)
		}
	}
}

func FuzzDisplayDomain(f *testing.F) {
	for _, s := range []string{
		"xn--bcher-kva.example", "xn--rksmrgs-5wao1o.se", "xn--r8jz45g.xn--zckzah",
		"example.com", "xn--", "xn--zzzzzzzzzz", "xn---", "a.xn--ab-.b", "",
	} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		_ = DisplayDomain(s)
		// Every label the decoder accepts must re-encode to itself, up to
		// case (the decoder accepts upper-case digits, the encoder writes
		// lower case for code points it inserts).
		dec, ok := punycodeDecode(s)
		if !ok {
			return
		}
		enc, ok := punycodeEncode(dec)
		if !ok {
			t.Fatalf("decode(%q) = %q, which does not encode", s, dec)
		}
		if !strings.EqualFold(enc, s) {
			t.Fatalf("encode(decode(%q)) = %q", s, enc)
		}
	})
}
