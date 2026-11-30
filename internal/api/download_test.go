package api

import (
	"bytes"
	"context"
	"net/http"
	"strings"
	"testing"
	"time"
)

func streamReq(sink *bytes.Buffer, max int64) Request {
	return Request{Method: "GET", Path: "/me/messages/m/attachments/a/$value", Sink: sink, MaxBody: max}
}

// A download that keeps delivering data may take longer than the
// per-attempt timeout; only a stall ends it.
func TestDownloadIdleTimeoutNotWallClock(t *testing.T) {
	f := newFake(t, func(n int, w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(200)
		for i := 0; i < 6; i++ {
			w.Write([]byte("chunk"))
			w.(http.Flusher).Flush()
			time.Sleep(40 * time.Millisecond)
		}
	})
	c, _ := client(t, f)
	c.Timeout = 100 * time.Millisecond // the whole body takes ~240 ms
	var sink bytes.Buffer
	resp, err := c.Do(context.Background(), streamReq(&sink, 1<<20))
	if err != nil {
		t.Fatal(err)
	}
	if sink.String() != strings.Repeat("chunk", 6) || resp.Written != 30 || resp.Body != nil {
		t.Fatalf("%q %d", sink.String(), resp.Written)
	}
}

// A stall after some bytes ends the download as transport and is not
// retried: the bytes would have to be fetched again.
func TestDownloadStallNotRetried(t *testing.T) {
	f := newFake(t, func(n int, w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(200)
		w.Write([]byte("partial"))
		w.(http.Flusher).Flush()
		select {
		case <-r.Context().Done():
		case <-time.After(2 * time.Second):
		}
	})
	c, _ := client(t, f)
	c.Timeout = 100 * time.Millisecond
	var sink bytes.Buffer
	_, err := c.Do(context.Background(), streamReq(&sink, 1<<20))
	e, ok := err.(*Error)
	if !ok || e.Kind != KindTransport || !strings.Contains(e.Message, "no data") {
		t.Fatalf("%v", err)
	}
	if f.count() != 1 {
		t.Fatalf("%d attempts", f.count())
	}
}

// The limit is enforced while reading.
func TestDownloadLimit(t *testing.T) {
	f := newFake(t, func(n int, w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(200)
		w.Write(bytes.Repeat([]byte("x"), 2000))
	})
	c, _ := client(t, f)
	var sink bytes.Buffer
	_, err := c.Do(context.Background(), streamReq(&sink, 1000))
	if e, ok := err.(*Error); !ok || e.Kind != KindRefused {
		t.Fatalf("%v", err)
	}
	if sink.Len() > 1001 {
		t.Fatalf("read %d bytes past the limit", sink.Len())
	}
	sink.Reset()
	if _, err := c.Do(context.Background(), streamReq(&sink, 2000)); err != nil || sink.Len() != 2000 {
		t.Fatalf("exactly at the limit: %v %d", err, sink.Len())
	}
}

// An error answer before any byte reached the sink is retried as usual, and
// the sink only gets the successful body.
func TestDownloadRetryBeforeBytes(t *testing.T) {
	f := newFake(t, func(n int, w http.ResponseWriter, r *http.Request) {
		if n == 1 {
			graphErr(w, 500, "InternalServerError")
			return
		}
		w.WriteHeader(200)
		w.Write([]byte("ok"))
	})
	c, _ := client(t, f)
	var sink bytes.Buffer
	if _, err := c.Do(context.Background(), streamReq(&sink, 100)); err != nil || sink.String() != "ok" || f.count() != 2 {
		t.Fatalf("%v %q %d", err, sink.String(), f.count())
	}
}
