package clean

import (
	"encoding/base64"
	"testing"
)

func TestURL(t *testing.T) {
	cases := []struct{ name, in, want string }{
		{"plain", "https://example.com/a?b=1", "https://example.com/a?b=1"},
		{"safe link", "https://eur01.safelinks.protection.outlook.com/?url=https%3A%2F%2Fexample.com%2Fpath%3Fx%3D1&data=05%7C02&sdata=abc&reserved=0",
			"https://example.com/path?x=1"},
		{"safe link with utm", "https://nam12.safelinks.protection.outlook.com/?url=https%3A%2F%2Fexample.com%2F%3Futm_source%3Dnews%26id%3D7&data=x",
			"https://example.com/?id=7"},
		{"proofpoint v2", "https://urldefense.proofpoint.com/v2/url?u=https-3A__example.com_path_page.html&d=DwMF&c=abc",
			"https://example.com/path/page.html"},
		{"proofpoint v3", "https://urldefense.com/v3/__https://example.com/news__;!!ABC!def$",
			"https://example.com/news"},
		{"proofpoint v3 stars", "https://urldefense.com/v3/__https://example.com/a*b__;" + base64.RawURLEncoding.EncodeToString([]byte("?")) + "!!X$",
			"https://example.com/a?b"},
		{"proofpoint v3 run length stays", "https://urldefense.com/v3/__https://example.com/a**Ab__;Pw!!X$",
			"https://urldefense.com/v3/__https://example.com/a**Ab__;Pw!!X$"},
		{"utm only", "https://example.com/?utm_source=a&utm_medium=b", "https://example.com/"},
		{"utm middle", "https://example.com/p?a=1&utm_campaign=x&b=%20two#frag", "https://example.com/p?a=1&b=%20two#frag"},
		{"click ids", "https://example.com/?fbclid=1&gclid=2&mc_cid=3&mc_eid=4&keep=5", "https://example.com/?keep=5"},
		{"uppercase UTM", "https://example.com/?UTM_Source=x&q=1", "https://example.com/?q=1"},
		{"no tracking keeps encoding", "https://example.com/?q=a+b&r=%C3%A4", "https://example.com/?q=a+b&r=%C3%A4"},
		{"safe link without url", "https://eur01.safelinks.protection.outlook.com/?data=1", "https://eur01.safelinks.protection.outlook.com/?data=1"},
		{"safe link to javascript stays", "https://eur01.safelinks.protection.outlook.com/?url=javascript%3Aalert(1)", "https://eur01.safelinks.protection.outlook.com/?url=javascript%3Aalert(1)"},
	}
	for _, tc := range cases {
		if got := URL(tc.in); got != tc.want {
			t.Errorf("%s:\n got %s\nwant %s", tc.name, got, tc.want)
		}
	}
}

func TestText(t *testing.T) {
	cases := []struct{ name, in, want string }{
		{"umlauts untouched", "Grüezi Frau Müller,\n\ndie Offerte über CHF 1'250.50 folgt.\nGrüsse",
			"Grüezi Frau Müller,\n\ndie Offerte über CHF 1'250.50 folgt.\nGrüsse"},
		{"crlf and trailing spaces", "Hallo  \r\nWelt\t\r\n", "Hallo\nWelt"},
		{"invisible characters", "Pre\u200bheader\u200c\u200d\u2060\ufeff\u034f text\u00ad", "Preheader text"},
		{"family emoji keeps its joiners", "Family: \U0001F468\u200d\U0001F469\u200d\U0001F467 ok", "Family: \U0001F468\u200d\U0001F469\u200d\U0001F467 ok"},
		{"skin tone and variation selector", "\U0001F469\U0001F3FD\u200d\U0001F4BB and \u2764\ufe0f\u200d\U0001F525", "\U0001F469\U0001F3FD\u200d\U0001F4BB and \u2764\ufe0f\u200d\U0001F525"},
		{"joiner between letters goes", "ab\u200dcd \U0001F468\u200d x", "abcd \U0001F468 x"},
		{"persian zwnj stays", "\u0645\u06cc\u200c\u062e\u0648\u0627\u0647\u0645", "\u0645\u06cc\u200c\u062e\u0648\u0627\u0647\u0645"},
		{"zwnj runs go", "Hi\u200c\u200c\u200c\u200cthere", "Hithere"},
		{"zwnj run between spaces goes", "pre \u200c\u200c\u200c\u200c\u200c end", "pre  end"},
		{"zwnj run before newline goes", "a\n\u200c\u200c\u200c\nb", "a\n\nb"},
		{"zwnj next to digits or punctuation goes", "1\u200c2 a\u200c. ", "12 a."},
		{"zwnj before combining mark stays", "\u0915\u200c\u094d", "\u0915\u200c\u094d"},
		{"zwnj at edges goes", "\u200cstart end\u200c\nword \u200cnext\u200c word", "start end\nword next word"},
		{"non-breaking spaces", "CHF\u00a0100 and 1\u20070", "CHF 100 and 1 0"},
		{"placeholders", "Logo [cid:image001.png@01DA0000.00000000] here\n[image: banner]\n[Bild]\n[Bild: Logo]\nend",
			"Logo  here\n\n\nend"},
		{"blank runs collapse to two", "a\n\n\n\n\n\nb\n \n\t\n\n\nc", "a\n\n\nb\n\n\nc"},
		{"leading and trailing blank lines", "\n\n\nhello\n\n", "hello"},
		{"reply text", "Danke, passt so.\n\nGruss\nAnna", "Danke, passt so.\n\nGruss\nAnna"},
		{"link in angle brackets", "Details<https://eur01.safelinks.protection.outlook.com/?url=https%3A%2F%2Fexample.com%2Fd&data=1> lesen",
			"Details<https://example.com/d> lesen"},
		{"link at sentence end", "See https://example.com/x?utm_source=n. Then (https://example.com/y?utm_medium=m) and https://example.com/(z)",
			"See https://example.com/x. Then (https://example.com/y) and https://example.com/(z)"},
		{"forward", "---------- Forwarded message ---------\nFrom: Someone <someone@example.com>\nSubject: Offer\n\nThe offer is attached.",
			"---------- Forwarded message ---------\nFrom: Someone <someone@example.com>\nSubject: Offer\n\nThe offer is attached."},
		{"newsletter", "\u200b\u200b\u200bNEWS\u00a0#12\n\n\n\n[image: header]\nRead more: https://example.com/a?utm_source=nl&utm_medium=email&id=12\n\n\n\n\nUnsubscribe: https://example.com/u?mc_eid=abc",
			"NEWS #12\n\n\nRead more: https://example.com/a?id=12\n\n\nUnsubscribe: https://example.com/u"},
		{"numbers and order", "1. eins\n2. zwei\n3. drei", "1. eins\n2. zwei\n3. drei"},
	}
	for _, tc := range cases {
		if got := Text(tc.in); got != tc.want {
			t.Errorf("%s:\n got %q\nwant %q", tc.name, got, tc.want)
		}
	}
}
