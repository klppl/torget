package canon

import "strings"

// DisplayDomain returns a domain for showing to people: punycode labels
// (xn--…) decoded to Unicode, so "xn--rksmrgs-5wao1o.se" reads
// "räksmörgås.se". Other labels are kept as they are. If any xn-- label is
// not valid punycode the whole input is returned unchanged, so a bad domain
// is never shown half-decoded.
func DisplayDomain(domain string) string {
	if !strings.Contains(strings.ToLower(domain), "xn--") {
		return domain
	}
	labels := strings.Split(domain, ".")
	for i, l := range labels {
		if len(l) < 4 || !strings.EqualFold(l[:4], "xn--") {
			continue
		}
		// Host names are case-insensitive; lower-case so basic code points
		// do not come out in capitals.
		dec, ok := punycodeDecode(strings.ToLower(l[4:]))
		if !ok {
			return domain
		}
		labels[i] = dec
	}
	return strings.Join(labels, ".")
}
