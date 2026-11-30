package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf8"
)

func TestIsForward(t *testing.T) {
	cases := map[string]bool{
		"FW: Offer":                   true,
		"Fwd: Offer":                  true,
		"fwd:Offer":                   true,
		"WG: Offerte":                 true,
		"TR: Devis":                   true,
		"RV: Oferta":                  true,
		"VS: Tarjous":                 true,
		"I: Offerta":                  true,
		"[EXTERNAL] FW: Offer":        true,
		"[Extern] WG: Offerte":        true,
		"[EXTERNAL] [Spam?] Fwd: x":   true,
		"AW: WG: Offerte":             true,
		"RE: FW: Offer":               true,
		"Re[2]: Fwd: Offer":           true,
		"  wg : Offerte":              true,
		"RE: Offer":                   false,
		"AW: Offerte":                 false,
		"Offer FW: inside":            false,
		"Agenda: next week":           false,
		"Information about the FW":    false,
		"":                            false,
		"[EXTERNAL] Weekly report":    false,
		"Fwdx: not a prefix":          false,
		"Wichtig: WG: nicht am Start": false,
	}
	for subj, want := range cases {
		if got := isForward(subj); got != want {
			t.Errorf("isForward(%q) = %v, want %v", subj, got, want)
		}
	}
}

func TestParseRecipients(t *testing.T) {
	got, err := parseRecipients([]string{"someone@example.com, Anna Example <anna@example.com>", `"Doe, Jo" <jo@example.com>`, ""})
	if err != nil || len(got) != 3 || got[1].Name != "Anna Example" || got[1].Address != "anna@example.com" || got[2].Name != "Doe, Jo" {
		t.Fatalf("%v %v", got, err)
	}
	for _, bad := range []string{"not-an-address", "a@example.com,, b", "<>"} {
		if _, err := parseRecipients([]string{bad}); err == nil {
			t.Errorf("%q accepted", bad)
		}
	}
}

func TestSanitizeFilename(t *testing.T) {
	cases := map[string]string{
		"report.pdf":             "report.pdf",
		"../../etc/passwd":       "passwd",
		`..\..\Windows\win.ini`:  "win.ini",
		`C:\Users\x\evil.exe`:    "evil.exe",
		"/abs/path.txt":          "path.txt",
		"..":                     "attachment",
		".":                      "attachment",
		"":                       "attachment",
		"   ":                    "attachment",
		".envrc":                 "envrc",
		"CON":                    "_CON",
		"con.txt":                "_con.txt",
		"LPT1.log":               "_LPT1.log",
		"COM10.txt":              "COM10.txt",
		"COM¹":                   "_COM¹",
		"com².txt":               "_com².txt",
		"COM³.log":               "_COM³.log",
		"LPT¹":                   "_LPT¹",
		"lpt².txt":               "_lpt².txt",
		"LPT³.doc":               "_LPT³.doc",
		"COM⁴.txt":               "COM⁴.txt",
		"a\x00b\x1fc\x7f.txt":    "abc.txt",
		"invoice\u202efdp.exe":   "invoicefdp.exe",
		`what?<>:"|*.txt`:        "what_______.txt",
		"trailing. . .":          "trailing",
		"Offerte Müller AG.docx": "Offerte Müller AG.docx",
		"dir/":                   "attachment",
	}
	for in, want := range cases {
		if got := sanitizeFilename(in); got != want {
			t.Errorf("sanitizeFilename(%q) = %q, want %q", in, got, want)
		}
	}
	long := strings.Repeat("ä", 300) + ".pdf"
	got := sanitizeFilename(long)
	if len(got) > maxNameBytes || !strings.HasSuffix(got, ".pdf") || !utf8.ValidString(got) {
		t.Fatalf("long name %d bytes %q", len(got), got[len(got)-10:])
	}
}

func TestAttachmentTarget(t *testing.T) {
	dir := t.TempDir()
	for _, name := range []string{"../../x.txt", `..\..\x.txt`, "/etc/x.txt", "..", "a/../../x.txt"} {
		got, err := attachmentTarget(dir, name)
		if err != nil {
			t.Fatal(err)
		}
		if filepath.Dir(got) != filepath.Clean(dir) {
			t.Errorf("%q escaped to %q", name, got)
		}
	}
	file := filepath.Join(dir, "chosen.bin")
	if got, err := attachmentTarget(file, "../../x"); err != nil || got != file {
		t.Fatalf("explicit file: %q %v", got, err)
	}
	if _, err := attachmentTarget(filepath.Join(dir, "missing", "x.bin"), "x"); err == nil {
		t.Fatal("missing parent directory accepted")
	}
	if _, err := attachmentTarget(filepath.Join(dir, "missing")+string(os.PathSeparator), "x"); err == nil {
		t.Fatal("missing directory accepted")
	}
}

func TestChunkRanges(t *testing.T) {
	if uploadChunk%(320<<10) != 0 || uploadChunk > 4<<20 {
		t.Fatalf("chunk size %d", uploadChunk)
	}
	for _, total := range []int64{smallAttachMax, smallAttachMax + 1, uploadChunk, uploadChunk + 1, 2 * uploadChunk, 10<<20 + 7} {
		rs := chunkRanges(total)
		var next int64
		for i, r := range rs {
			if r[0] != next || r[1] <= r[0] {
				t.Fatalf("total %d: range %d %v", total, i, r)
			}
			if i < len(rs)-1 && r[1]-r[0] != uploadChunk {
				t.Fatalf("total %d: non-final chunk %d has %d bytes", total, i, r[1]-r[0])
			}
			next = r[1]
		}
		if next != total {
			t.Fatalf("total %d: covered %d", total, next)
		}
	}
	if len(chunkRanges(uploadChunk)) != 1 || len(chunkRanges(uploadChunk+1)) != 2 {
		t.Fatal("boundary")
	}
}

func TestWithSignoff(t *testing.T) {
	cases := []struct {
		body, signoff string
		html          bool
		want          string
	}{
		{"Hallo\n", "Gruss\nAnna", false, "Hallo\n\nGruss\nAnna"},
		{"Hallo", "", false, "Hallo"},
		{"", "Gruss", false, "Gruss"},
		{"", "A & B", true, "A &amp; B"},
		{"Hallo", "  ", false, "Hallo"},
		{"<p>Hallo</p>", "Anna & Co\n<b>", true, "<p>Hallo</p><br><br>Anna &amp; Co<br>&lt;b&gt;"},
	}
	for _, tc := range cases {
		if got := withSignoff(tc.body, tc.signoff, tc.html); got != tc.want {
			t.Errorf("got %q want %q", got, tc.want)
		}
	}
}

func TestSearchQuery(t *testing.T) {
	if got := searchQuery([]string{`say "hi"`, `back\slash`}); got != `"say \"hi\" back\\slash"` {
		t.Fatalf("%s", got)
	}
}

func TestMailboxPrefix(t *testing.T) {
	if (mailbox{}).prefix() != "/me" {
		t.Fatal("own")
	}
	if p := (mailbox{alias: "office", address: "office@example.com"}).prefix(); p != "/users/office@example.com" {
		t.Fatalf("%s", p)
	}
	if p := (mailbox{address: "a/b@example.com"}).prefix(); strings.Count(p, "/") != 2 {
		t.Fatalf("a slash in the address must not add a segment: %s", p)
	}
}

func TestValidID(t *testing.T) {
	for _, ok := range []string{"AAMkAD-_=", "msg-0001"} {
		if !validID(ok) {
			t.Errorf("%q", ok)
		}
	}
	for _, bad := range []string{"", "a/b", "a b", "..", "a?b", "a#b", `a\b`, strings.Repeat("x", 600)} {
		if validID(bad) {
			t.Errorf("%q accepted", bad)
		}
	}
}

func TestChooseText(t *testing.T) {
	m := graphMessage{Subject: "RE: Offer", Body: &graphBody{Content: "new\n\nold quoted"}, UniqueBody: &graphBody{Content: "new"}}
	if txt, src := chooseText(m, false); txt != "new" || src != "unique_body" {
		t.Fatal(txt, src)
	}
	if txt, _ := chooseText(m, true); txt != "new\n\nold quoted" {
		t.Fatal(txt)
	}
	m.Subject = "[EXTERNAL] WG: Offer"
	if txt, src := chooseText(m, false); txt != "new\n\nold quoted" || src != "body" {
		t.Fatal(txt, src)
	}
	m.Subject, m.UniqueBody = "Hello", &graphBody{Content: " \n"}
	if txt, _ := chooseText(m, false); txt != "new\n\nold quoted" {
		t.Fatal(txt)
	}
}

func TestCheckLength(t *testing.T) {
	a := &app{lang: "en"}
	if checkLength(a, strings.Repeat("ä", 3000), 3000) != nil {
		t.Fatal("at the limit is fine (characters, not bytes)")
	}
	err := checkLength(a, strings.Repeat("x", 3001), 3000)
	if err == nil || !strings.Contains(err.Error(), "3001") || !strings.Contains(err.Error(), "--max-chars") {
		t.Fatal(err)
	}
	if err := checkLength(a, strings.Repeat("x", 30001), 30000); err == nil || strings.Contains(err.Error(), "--max-chars") {
		t.Fatal(err)
	}
}

func TestTextToHTML(t *testing.T) {
	cases := []struct{ in, want string }{
		{"", ""},
		{"Danke.", "<p>Danke.</p>"},
		{"line one\nline two\n\nparagraph two", "<p>line one<br>line two</p><p>paragraph two</p>"},
		{"a\r\nb\r\n\r\nc\n\n\n\nd\n\n", "<p>a<br>b</p><p>c</p><p>d</p>"},
		{"<b>Tom & Jerry</b> \"quoted\" 'x'", "<p>&lt;b&gt;Tom &amp; Jerry&lt;/b&gt; &#34;quoted&#34; &#39;x&#39;</p>"},
		{"Grüezi\n \nAnna", "<p>Grüezi</p><p>Anna</p>"},
		{withSignoff("Danke.", "Gruss\nAnna", false), "<p>Danke.</p><p>Gruss<br>Anna</p>"},
	}
	for _, tc := range cases {
		if got := textToHTML(tc.in); got != tc.want {
			t.Errorf("textToHTML(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}
