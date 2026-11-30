package cli

import (
	"html"
	"net/mail"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"
)

// This file holds the pure helpers of the mail commands; mail_test.go
// covers them with tables.

// Limits of the mail commands (spec: Limits).
const (
	maxTop          = 50
	defaultTop      = 20
	defaultMaxChars = 3000
	maxMaxChars     = 30000
	// maxAttachTotal caps attachments, per download and per message.
	maxAttachTotal = 150 << 20
	// smallAttachMax: smaller files go inline as contentBytes, larger ones
	// through an upload session.
	smallAttachMax = 3 << 20
	// uploadChunk is a multiple of 320 KiB, as upload sessions require, and
	// at most 4 MiB.
	uploadChunk = 12 * 320 << 10
)

// forwardPrefixes are localized subject prefixes of forwards: English,
// German, French, Spanish, Finnish/Swedish, Italian, Dutch, Portuguese.
var forwardPrefixes = map[string]bool{
	"fw": true, "fwd": true, "wg": true, "tr": true, "rv": true, "vs": true, "i": true,
	"doorst": true, "enc": true, "wtr": true,
}

// replyPrefixes may stand before a forward prefix ("AW: WG: ...").
var replyPrefixes = map[string]bool{
	"re": true, "aw": true, "sv": true, "antw": true, "réf": true, "ref": true, "rif": true, "r": true,
}

var (
	// prefixRe reads one "XY:" or "XY[2]:" at the start.
	prefixRe = regexp.MustCompile(`^([\p{L}]{1,6})\s*(?:\[\d+\]|\(\d+\))?\s*[:：]\s*`)
	// tagRe reads one "[EXTERNAL]"-style tag at the start.
	tagRe = regexp.MustCompile(`^\[[^\]]{1,40}\]\s*`)
)

// isForward reports whether a subject marks a forward: a forward prefix
// within the leading chain of tags and reply/forward prefixes.
func isForward(subject string) bool {
	s := strings.TrimSpace(subject)
	for i := 0; i < 10 && s != ""; i++ {
		if m := tagRe.FindString(s); m != "" {
			s = s[len(m):]
			continue
		}
		m := prefixRe.FindStringSubmatch(s)
		if m == nil {
			return false
		}
		p := strings.ToLower(m[1])
		if forwardPrefixes[p] {
			return true
		}
		if !replyPrefixes[p] {
			return false
		}
		s = s[len(m[0]):]
	}
	return false
}

// parseRecipients reads --to/--cc/--bcc values: each repeatable flag value
// may hold several comma-separated addresses, each "Name <addr>" or "addr".
func parseRecipients(vals []string) ([]*mail.Address, error) {
	var out []*mail.Address
	for _, v := range vals {
		if strings.TrimSpace(v) == "" {
			continue
		}
		list, err := mail.ParseAddressList(v)
		if err != nil {
			return nil, err
		}
		out = append(out, list...)
	}
	return out, nil
}

// windowsReserved are device names Windows refuses as file names, with or
// without an extension.
var windowsReserved = map[string]bool{
	"CON": true, "PRN": true, "AUX": true, "NUL": true, "CONIN$": true, "CONOUT$": true,
	"COM1": true, "COM2": true, "COM3": true, "COM4": true, "COM5": true, "COM6": true, "COM7": true, "COM8": true, "COM9": true,
	"LPT1": true, "LPT2": true, "LPT3": true, "LPT4": true, "LPT5": true, "LPT6": true, "LPT7": true, "LPT8": true, "LPT9": true,
	// Windows also treats the superscript digits 1 to 3 as device numbers.
	"COM¹": true, "COM²": true, "COM³": true, "LPT¹": true, "LPT²": true, "LPT³": true,
}

// maxNameBytes keeps names well below the 255-byte limit of most file
// systems.
const maxNameBytes = 200

// sanitizeFilename turns an attachment name from a mail (attacker
// controlled) into a plain file name: no directory part, no control or
// direction-override characters, nothing Windows refuses, no leading dot
// (no hidden files such as .envrc), not empty.
func sanitizeFilename(name string) string {
	if i := strings.LastIndexAny(name, `/\`); i >= 0 {
		name = name[i+1:]
	}
	var b strings.Builder
	for _, r := range name {
		switch {
		case r == utf8.RuneError, unicode.IsControl(r), unicode.Is(unicode.Cf, r):
			continue // includes bidi overrides (U+202E) and zero-width characters
		case strings.ContainsRune(`<>:"|?*`, r):
			b.WriteRune('_')
		default:
			b.WriteRune(r)
		}
	}
	name = strings.TrimSpace(b.String())
	name = strings.TrimLeft(name, ". ")
	name = strings.TrimRight(name, ". ")
	if name == "" {
		return "attachment"
	}
	base, _, _ := strings.Cut(name, ".")
	if windowsReserved[strings.ToUpper(strings.TrimSpace(base))] {
		name = "_" + name
	}
	if len(name) > maxNameBytes {
		ext := ""
		if i := strings.LastIndex(name, "."); i > 0 && len(name)-i <= 16 {
			ext = name[i:]
		}
		keep := maxNameBytes - len(ext)
		for keep > 0 && !utf8.RuneStart(name[keep]) {
			keep--
		}
		name = name[:keep] + ext
	}
	return name
}

// chunkRanges splits an upload of total bytes into [start, end) ranges of
// uploadChunk bytes; the last one takes the rest.
func chunkRanges(total int64) [][2]int64 {
	var out [][2]int64
	for start := int64(0); start < total; start += uploadChunk {
		end := min(start+uploadChunk, total)
		out = append(out, [2]int64{start, end})
	}
	return out
}

// withSignoff appends the sign-off after a blank line. HTML bodies get it
// escaped, with line breaks.
func withSignoff(body, signoff string, isHTML bool) string {
	if strings.TrimSpace(signoff) == "" {
		return body
	}
	if strings.TrimSpace(body) == "" {
		if isHTML {
			return strings.ReplaceAll(html.EscapeString(signoff), "\n", "<br>")
		}
		return signoff
	}
	if isHTML {
		s := strings.ReplaceAll(html.EscapeString(signoff), "\n", "<br>")
		return body + "<br><br>" + s
	}
	return strings.TrimRight(body, "\n") + "\n\n" + signoff
}

// blankLinesRe separates paragraphs: one or more lines holding only
// whitespace.
var blankLinesRe = regexp.MustCompile(`\n[ \t]*(?:\n[ \t]*)+\n?`)

// textToHTML turns a plain-text comment into HTML for createReply and
// createForward. Graph inserts the comment into the (HTML) body as HTML, so
// bare line breaks would vanish (measured): paragraphs become <p>, single
// line breaks <br>, and everything is escaped.
func textToHTML(s string) string {
	s = strings.ReplaceAll(s, "\r\n", "\n")
	s = strings.ReplaceAll(s, "\r", "\n")
	s = strings.Trim(s, "\n")
	if strings.TrimSpace(s) == "" {
		return ""
	}
	var b strings.Builder
	for _, block := range blankLinesRe.Split(s, -1) {
		block = strings.Trim(block, "\n")
		if strings.TrimSpace(block) == "" {
			continue
		}
		b.WriteString("<p>")
		b.WriteString(strings.ReplaceAll(html.EscapeString(block), "\n", "<br>"))
		b.WriteString("</p>")
	}
	return b.String()
}

// searchQuery quotes words for Graph's $search: inside double quotes, with
// backslashes and double quotes escaped.
func searchQuery(words []string) string {
	s := strings.Join(words, " ")
	s = strings.ReplaceAll(s, `\`, `\\`)
	s = strings.ReplaceAll(s, `"`, `\"`)
	return `"` + s + `"`
}

// wellKnownFolders maps the names the CLI accepts to Graph's well-known
// folder names.
var wellKnownFolders = map[string]string{
	"inbox": "inbox", "sent": "sentitems", "sentitems": "sentitems", "drafts": "drafts",
	"archive": "archive", "deleted": "deleteditems", "deleteditems": "deleteditems",
	"junk": "junkemail", "junkemail": "junkemail",
}

// matchFolder picks the folders whose display name equals name, ignoring
// case.
func matchFolder(name string, folders []folderEntry) []folderEntry {
	var hits []folderEntry
	for _, f := range folders {
		if strings.EqualFold(strings.TrimSpace(f.Name), strings.TrimSpace(name)) {
			hits = append(hits, f)
		}
	}
	return hits
}

type folderEntry struct {
	ID   string `json:"id"`
	Name string `json:"displayName"`
}

// validID accepts what can be a Graph id: no whitespace, no control
// characters, not a path.
func validID(id string) bool {
	if id == "" || len(id) > 512 {
		return false
	}
	for _, r := range id {
		if unicode.IsSpace(r) || unicode.IsControl(r) || r == '/' || r == '\\' || r == '?' || r == '#' {
			return false
		}
	}
	return id != "." && id != ".."
}
