// Package clean tidies the text of a mail for reading. Graph already drops
// quoted history (uniqueBody); what is left here is noise that carries no
// meaning: link wrappers, tracking parameters, invisible fill characters,
// image placeholders and runs of blank lines.
//
// Cleaning never rewrites or shortens content: words, numbers and the order
// of lines stay as they are. Anything it cannot decode with certainty is
// left untouched.
package clean

import (
	"encoding/base64"
	"net/url"
	"regexp"
	"strings"
	"unicode"
)

// Text returns s cleaned for reading.
func Text(s string) string {
	s = strings.ReplaceAll(s, "\r\n", "\n")
	s = strings.ReplaceAll(s, "\r", "\n")
	s = invisible.Replace(s)
	s = placeholderRe.ReplaceAllString(s, "")
	s = urlRe.ReplaceAllStringFunc(s, func(m string) string {
		core, tail := splitTrailing(m)
		return URL(core) + tail
	})
	lines := strings.Split(s, "\n")
	out := make([]string, 0, len(lines))
	blank := 0
	for _, l := range lines {
		l = strings.TrimRight(l, " \t")
		if l == "" {
			blank++
			if blank > 2 {
				continue
			}
		} else {
			blank = 0
		}
		out = append(out, l)
	}
	return strings.Trim(strings.Join(out, "\n"), "\n")
}

// invisible removes fill characters that render as nothing and turns
// non-breaking and figure spaces into plain spaces. The two joiners carry
// meaning in some places and stay there: U+200D between emoji (family and
// profession sequences), U+200C between letters (Persian, Indic scripts).
var invisible = joinerAware{strings.NewReplacer(
	"\u200b", "", "\u2060", "", "\ufeff", "",
	"\u034f", "", "\u00ad", "",
	"\u00a0", " ", "\u2007", " ",
)}

type joinerAware struct{ r *strings.Replacer }

const (
	zwnj = '\u200c'
	zwj  = '\u200d'
)

func (j joinerAware) Replace(s string) string {
	s = j.r.Replace(s)
	if !strings.ContainsAny(s, string([]rune{zwnj, zwj})) {
		return s
	}
	// Joiners first, so a non-joiner is judged by what stays next to it.
	rs := keepIf([]rune(s), zwj, func(rs []rune, i int) bool { return emojiBefore(rs, i) && emojiAt(rs, i+1) })
	// A non-joiner stays only between two letters (or combining marks);
	// another non-joiner never counts as a neighbour, so runs go.
	rs = keepIf(rs, zwnj, func(rs []rune, i int) bool {
		return i > 0 && i+1 < len(rs) && wordRune(rs[i-1]) && wordRune(rs[i+1])
	})
	return string(rs)
}

// keepIf drops every c in rs for which keep is false.
func keepIf(rs []rune, c rune, keep func(rs []rune, i int) bool) []rune {
	out := make([]rune, 0, len(rs))
	for i, r := range rs {
		if r != c || keep(rs, i) {
			out = append(out, r)
		}
	}
	return out
}

func wordRune(r rune) bool { return unicode.IsLetter(r) || unicode.In(r, unicode.Mn, unicode.Mc) }

// emojiModifier reports variation selectors and skin tones, which sit
// between an emoji and a following joiner.
func emojiModifier(r rune) bool {
	return r == '\ufe0f' || r == '\ufe0e' || (r >= 0x1f3fb && r <= 0x1f3ff)
}

func emoji(r rune) bool {
	return unicode.Is(unicode.So, r) || (r >= 0x1f000 && r <= 0x1faff)
}

func emojiBefore(rs []rune, i int) bool {
	k := i - 1
	for k >= 0 && emojiModifier(rs[k]) {
		k--
	}
	return k >= 0 && emoji(rs[k])
}

func emojiAt(rs []rune, i int) bool { return i < len(rs) && emoji(rs[i]) }

// placeholderRe matches what mail clients leave where an inline image was.
var placeholderRe = regexp.MustCompile(`(?i)\[(?:cid:[^\]\n]*|image:[^\]\n]*|bild(?::[^\]\n]*)?)\]`)

// urlRe finds http(s) links in plain text. Outlook writes links as
// "text<https://...>", so '<' and '>' end a link, as do whitespace and quotes.
var urlRe = regexp.MustCompile(`https?://[^\s<>"'\x60]+`)

// splitTrailing separates punctuation that ends a sentence from the link
// before it. A closing parenthesis stays when the link opened one.
func splitTrailing(m string) (core, tail string) {
	core = m
	for len(core) > 0 {
		last := core[len(core)-1]
		switch last {
		case '.', ',', ';', ':', '!', '?', ']', '*':
		case ')':
			if strings.Count(core, "(") >= strings.Count(core, ")") {
				return core, m[len(core):]
			}
		default:
			return core, m[len(core):]
		}
		core = core[:len(core)-1]
	}
	return core, m[len(core):]
}

// maxUnwrap bounds nested wrappers (a Safe Link inside a Proofpoint link).
const maxUnwrap = 5

// URL unwraps Safe Links and Proofpoint URL Defense links and removes
// tracking parameters. A URL it cannot parse is returned unchanged.
func URL(raw string) string {
	u := raw
	for i := 0; i < maxUnwrap; i++ {
		next, ok := unwrap(u)
		if !ok {
			break
		}
		u = next
	}
	return stripTracking(u)
}

func unwrap(raw string) (string, bool) {
	p, err := url.Parse(raw)
	if err != nil || p.Host == "" {
		return "", false
	}
	host := strings.ToLower(p.Hostname())
	switch {
	case strings.HasSuffix(host, ".safelinks.protection.outlook.com"):
		target := p.Query().Get("url")
		if isHTTP(target) {
			return target, true
		}
	case host == "urldefense.proofpoint.com" && strings.HasPrefix(p.Path, "/v2/url"):
		enc := p.Query().Get("u")
		if enc == "" {
			return "", false
		}
		// v2 writes '%' as '-' and '/' as '_' inside u.
		dec, err := url.QueryUnescape(strings.NewReplacer("-", "%", "_", "/").Replace(enc))
		if err == nil && isHTTP(dec) {
			return dec, true
		}
	case host == "urldefense.com" && strings.HasPrefix(p.Path, "/v3/__"):
		return unwrapV3(raw)
	}
	return "", false
}

// unwrapV3 decodes https://urldefense.com/v3/__<url>__;<base64>!!<sig>.
// Characters the wrapper replaced with '*' come from the base64 part, in
// order. Run-length encodings ("**") are not decoded; such links stay
// wrapped rather than risk a wrong target.
func unwrapV3(raw string) (string, bool) {
	i := strings.Index(raw, "/v3/__")
	if i < 0 {
		return "", false
	}
	rest := raw[i+len("/v3/__"):]
	end := strings.Index(rest, "__;")
	if end < 0 {
		end = strings.LastIndex(rest, "__")
		if end < 0 {
			return "", false
		}
	}
	target := rest[:end]
	if strings.Count(target, "*") > 0 {
		if strings.Contains(target, "**") || !strings.HasPrefix(rest[end:], "__;") {
			return "", false
		}
		enc := rest[end+3:]
		if j := strings.Index(enc, "!!"); j >= 0 {
			enc = enc[:j]
		}
		dec, err := base64.RawURLEncoding.DecodeString(strings.TrimRight(enc, "="))
		if err != nil {
			return "", false
		}
		chars := []rune(string(dec))
		if len(chars) != strings.Count(target, "*") {
			return "", false
		}
		var b strings.Builder
		k := 0
		for _, r := range target {
			if r == '*' {
				b.WriteRune(chars[k])
				k++
				continue
			}
			b.WriteRune(r)
		}
		target = b.String()
	}
	if !isHTTP(target) {
		return "", false
	}
	return target, true
}

func isHTTP(s string) bool {
	l := strings.ToLower(s)
	return strings.HasPrefix(l, "http://") || strings.HasPrefix(l, "https://")
}

// tracking names query parameters that only serve analytics.
func tracking(key string) bool {
	k := strings.ToLower(key)
	if strings.HasPrefix(k, "utm_") {
		return true
	}
	switch k {
	case "fbclid", "gclid", "mc_cid", "mc_eid":
		return true
	}
	return false
}

// stripTracking drops tracking parameters and keeps everything else of the
// URL byte for byte, including the order and encoding of the other
// parameters and the fragment.
func stripTracking(raw string) string {
	q := strings.IndexByte(raw, '?')
	if q < 0 {
		return raw
	}
	base, rest := raw[:q], raw[q+1:]
	frag := ""
	if h := strings.IndexByte(rest, '#'); h >= 0 {
		rest, frag = rest[:h], rest[h:]
	}
	parts := strings.Split(rest, "&")
	kept := parts[:0]
	removed := false
	for _, p := range parts {
		k, _, _ := strings.Cut(p, "=")
		if dk, err := url.QueryUnescape(k); err == nil {
			k = dk
		}
		if tracking(k) {
			removed = true
			continue
		}
		kept = append(kept, p)
	}
	if !removed {
		return raw
	}
	if len(kept) == 0 {
		return base + frag
	}
	return base + "?" + strings.Join(kept, "&") + frag
}
