package api

import (
	"encoding/json"
	"os"
	"time"

	"github.com/wir-drei-digital/m365-cli/internal/config"
)

// Throttle remembers, across processes, until when Microsoft 365 asked us to
// stay away from a mailbox. The next call before that time fails fast instead
// of adding to the pressure. Path "" disables it.
type Throttle struct {
	Path string
	Now  func() time.Time
}

func (t *Throttle) now() time.Time {
	if t.Now != nil {
		return t.Now()
	}
	return time.Now()
}

func (t *Throttle) load() map[string]time.Time {
	m := map[string]time.Time{}
	if t == nil || t.Path == "" {
		return m
	}
	raw, err := os.ReadFile(t.Path)
	if err != nil {
		return m
	}
	_ = json.Unmarshal(raw, &m) // a corrupt file only loses the memory
	return m
}

// Until returns the remembered end of a throttle for key, or the zero time
// when none is active.
func (t *Throttle) Until(key string) time.Time {
	if u, ok := t.load()[key]; ok && u.After(t.now()) {
		return u
	}
	return time.Time{}
}

// Active returns every throttle still in force, keyed by mailbox.
func (t *Throttle) Active() map[string]time.Time {
	out := map[string]time.Time{}
	now := t.now()
	for k, u := range t.load() {
		if u.After(now) {
			out[k] = u
		}
	}
	return out
}

// Remember records that key is throttled until u. Expired entries are
// dropped on the way. Errors are ignored: losing the memory only costs one
// extra request.
func (t *Throttle) Remember(key string, u time.Time) {
	if t == nil || t.Path == "" {
		return
	}
	m := t.Active()
	m[key] = u.UTC().Truncate(time.Second).Add(time.Second)
	raw, err := json.Marshal(m)
	if err != nil {
		return
	}
	_ = config.WriteFileAtomic(t.Path, raw)
}
