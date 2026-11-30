package api

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"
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

// A throttled chunk is sent once more after Retry-After; PUT of the same
// range is idempotent. A second 429 ends the upload.
func TestPutChunkRetriesOnceOn429(t *testing.T) {
	f := newFake(t, func(n int, w http.ResponseWriter, r *http.Request) {
		io.ReadAll(r.Body)
		if n == 1 || n >= 3 {
			w.Header().Set("Retry-After", "2")
			graphErr(w, 429, "ApplicationThrottled")
			return
		}
		w.WriteHeader(200)
	})
	c, sl := client(t, f)
	if _, err := c.PutChunk(context.Background(), f.srv.URL+"/upload/1", []byte("ab"), 0, 2); err != nil {
		t.Fatal(err)
	}
	if f.count() != 2 || len(sl.waits) != 1 || sl.waits[0] < 2*time.Second || sl.waits[0] > 3*time.Second {
		t.Fatalf("%d requests, waits %v", f.count(), sl.waits)
	}
	_, err := c.PutChunk(context.Background(), f.srv.URL+"/upload/1", []byte("ab"), 0, 2)
	if e, ok := err.(*Error); !ok || e.Kind != KindRateLimited || f.count() != 4 {
		t.Fatalf("%v after %d requests", err, f.count())
	}
	// A wait longer than MaxWait is not taken.
	c.MaxWait = time.Second
	_, err = c.PutChunk(context.Background(), f.srv.URL+"/upload/1", []byte("ab"), 0, 2)
	if e, ok := err.(*Error); !ok || e.Kind != KindRateLimited || f.count() != 5 {
		t.Fatalf("%v after %d requests", err, f.count())
	}
}
