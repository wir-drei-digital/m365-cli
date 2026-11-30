package api

import (
	"errors"
	"math/rand/v2"
	"net"
	"net/http"
	"strconv"
	"time"
)

// presend reports whether a transport error happened before the request
// left the process (dial or DNS failure), which makes even a write safe to
// retry.
func presend(err error) bool {
	var opErr *net.OpError
	var dnsErr *net.DNSError
	return (errors.As(err, &opErr) && opErr.Op == "dial") || errors.As(err, &dnsErr)
}

// retryAfter returns the Retry-After delay in seconds or as an HTTP date,
// else the fallback.
func retryAfter(h http.Header, now time.Time, fallback time.Duration) time.Duration {
	v := h.Get("Retry-After")
	if v == "" {
		return fallback
	}
	if secs, err := strconv.Atoi(v); err == nil && secs >= 0 {
		return time.Duration(secs) * time.Second
	}
	if t, err := http.ParseTime(v); err == nil {
		if d := t.Sub(now); d > 0 {
			return d
		}
		return 0
	}
	return fallback
}

// jitter spreads retries so parallel processes do not resynchronise.
func jitter() time.Duration { return time.Duration(rand.Int64N(int64(500 * time.Millisecond))) }
