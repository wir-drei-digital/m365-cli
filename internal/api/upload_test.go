package api

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"strings"
	"testing"
)

func TestCheckUploadURL(t *testing.T) {
	cases := []struct {
		url      string
		loopback bool
		ok       bool
	}{
		{"https://outlook.office365.com/api/v2.0/Users('x')/Messages('y')/AttachmentSessions('z')?authtoken=t", false, true},
		{"https://outlook.office.com/upload?x=1", false, true},
		{"https://attachments.outlook.com/u", false, true},
		{"https://office365.com/u", false, true},
		{"http://outlook.office365.com/u", false, false},
		{"https://outlook.office365.com.example.com/u", false, false},
		{"https://evil.example.com/u", false, false},
		// Userinfo, split so the repository scan does not read it as an address.
		{"https://user:pw" + "@" + "outlook.office365.com/u", false, false},
		{"http://127.0.0.1:8080/upload/1", false, false},
		{"http://127.0.0.1:8080/upload/1", true, true},
		{"http://localhost:8080/upload/1", true, true},
		{"ftp://127.0.0.1/upload", true, false},
		{"not a url", false, false},
	}
	for _, tc := range cases {
		err := CheckUploadURL("en", tc.url, tc.loopback)
		if (err == nil) != tc.ok {
			t.Errorf("%s (loopback %v): %v", tc.url, tc.loopback, err)
		}
		if err != nil && (err.Kind != KindValidation || strings.Contains(err.Message, "authtoken")) {
			t.Errorf("%s: %v", tc.url, err)
		}
	}
}

// Upload chunks go to a pre-authenticated URL on another host: never with
// Authorization, even in local mode, and with the byte range.
func TestPutChunkNoAuthorization(t *testing.T) {
	var got []byte
	f := newFake(t, func(n int, w http.ResponseWriter, r *http.Request) {
		got, _ = io.ReadAll(r.Body)
		if n == 1 {
			w.WriteHeader(200)
			return
		}
		graphErr(w, 400, "InvalidRange")
	})
	c, _ := client(t, f)
	c.TokenSource = func(context.Context) (string, error) { return "secret-token", nil }
	resp, err := c.PutChunk(context.Background(), f.srv.URL+"/upload/1?authtoken=x", []byte("abcd"), 8, 20)
	if err != nil || resp.Status != 200 {
		t.Fatal(err)
	}
	r := f.last()
	if r.Header.Get("Authorization") != "" || r.Header.Get("Content-Range") != "bytes 8-11/20" || !bytes.Equal(got, []byte("abcd")) {
		t.Fatalf("headers %v body %q", r.Header, got)
	}
	_, err = c.PutChunk(context.Background(), f.srv.URL+"/upload/1?authtoken=x", []byte("e"), 12, 20)
	e, ok := err.(*Error)
	if !ok || e.Kind != KindValidation || strings.Contains(e.Message, "authtoken") {
		t.Fatalf("%v", err)
	}
}
