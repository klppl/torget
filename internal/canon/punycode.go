package canon

import "strings"

// Punycode encoding (RFC 3492) for IDN host labels, so "bücher.de" and
// "xn--bcher-kva.de" canonicalize to the same host. The canonical form is the
// ASCII (xn--) form; decoding is only used to show domains to people
// (DisplayDomain). No IDNA mapping beyond lowercasing is applied.

const (
	pcBase        = 36
	pcTMin        = 1
	pcTMax        = 26
	pcSkew        = 38
	pcDamp        = 700
	pcInitialBias = 72
	pcInitialN    = 128
	maxLabelRunes = 63
)

func pcAdapt(delta, numPoints int, first bool) int {
	if first {
		delta /= pcDamp
	} else {
		delta /= 2
	}
	delta += delta / numPoints
	k := 0
	for delta > ((pcBase-pcTMin)*pcTMax)/2 {
		delta /= pcBase - pcTMin
		k += pcBase
	}
	return k + (pcBase-pcTMin+1)*delta/(delta+pcSkew)
}

func pcDigit(d int) byte {
	if d < 26 {
		return byte('a' + d)
	}
	return byte('0' + d - 26)
}

// punycodeEncode encodes one label (without the "xn--" prefix). It reports
// false for labels too long to be valid.
func punycodeEncode(label string) (string, bool) {
	runes := []rune(label)
	if len(runes) == 0 || len(runes) > maxLabelRunes {
		return "", false
	}
	out := make([]byte, 0, len(label)+8)
	for _, r := range runes {
		if r < 0x80 {
			out = append(out, byte(r))
		}
	}
	b := len(out)
	h := b
	if b > 0 {
		out = append(out, '-')
	}
	n, delta, bias := pcInitialN, 0, pcInitialBias
	for h < len(runes) {
		m := rune(0x7fffffff)
		for _, r := range runes {
			if int(r) >= n && r < m {
				m = r
			}
		}
		delta += (int(m) - n) * (h + 1)
		n = int(m)
		for _, r := range runes {
			if int(r) < n {
				delta++
			}
			if int(r) == n {
				q := delta
				for k := pcBase; ; k += pcBase {
					t := k - bias
					if t < pcTMin {
						t = pcTMin
					} else if t > pcTMax {
						t = pcTMax
					}
					if q < t {
						break
					}
					out = append(out, pcDigit(t+(q-t)%(pcBase-t)))
					q = (q - t) / (pcBase - t)
				}
				out = append(out, pcDigit(q))
				bias = pcAdapt(delta, h+1, h == b)
				delta = 0
				h++
			}
		}
		delta++
		n++
	}
	return string(out), true
}

// pcDecodeDigit returns the value of one punycode digit, or -1.
func pcDecodeDigit(c byte) int {
	switch {
	case 'a' <= c && c <= 'z':
		return int(c - 'a')
	case 'A' <= c && c <= 'Z':
		return int(c - 'A')
	case '0' <= c && c <= '9':
		return int(c-'0') + 26
	}
	return -1
}

// punycodeDecode decodes one label (without the "xn--" prefix) as in RFC 3492
// section 6.2. It reports false for anything the encoder above would not
// produce: non-ASCII input, overflow, basic code points in the encoded part,
// invalid runes, an empty or all-ASCII result, or more than maxLabelRunes.
func punycodeDecode(label string) (string, bool) {
	const maxInt = 1<<31 - 1 // RFC 3492 works in 32-bit arithmetic
	if label == "" || len(label) > 4*maxLabelRunes {
		return "", false
	}
	for i := 0; i < len(label); i++ {
		if label[i] >= 0x80 {
			return "", false
		}
	}
	var out []rune
	pos := 0
	if d := strings.LastIndexByte(label, '-'); d > 0 {
		for i := 0; i < d; i++ {
			out = append(out, rune(label[i]))
		}
		pos = d + 1
	} else if d == 0 {
		return "", false // the encoder never writes a delimiter without basic code points
	}
	n, i, bias := pcInitialN, 0, pcInitialBias
	for pos < len(label) {
		oldi, w := i, 1
		for k := pcBase; ; k += pcBase {
			if pos >= len(label) {
				return "", false
			}
			digit := pcDecodeDigit(label[pos])
			pos++
			if digit < 0 || digit > (maxInt-i)/w {
				return "", false
			}
			i += digit * w
			t := k - bias
			if t < pcTMin {
				t = pcTMin
			} else if t > pcTMax {
				t = pcTMax
			}
			if digit < t {
				break
			}
			if w > maxInt/(pcBase-t) {
				return "", false
			}
			w *= pcBase - t
		}
		size := len(out) + 1
		bias = pcAdapt(i-oldi, size, oldi == 0)
		if i/size > maxInt-n {
			return "", false
		}
		n += i / size
		i %= size
		if n < pcInitialN || n > 0x10ffff || (n >= 0xd800 && n <= 0xdfff) || size > maxLabelRunes {
			return "", false
		}
		out = append(out, 0)
		copy(out[i+1:], out[i:])
		out[i] = rune(n)
		i++
	}
	if !hasNonASCII(out) {
		return "", false
	}
	return string(out), true
}

func hasNonASCII(rs []rune) bool {
	for _, r := range rs {
		if r >= 0x80 {
			return true
		}
	}
	return false
}
