package identityhttp

import (
	"github.com/XUJiahua/starter/server/internal/starter/passwordauth"
	"sync"
	"time"
)

// This bounded, process-local attempt counter only selects when a captcha is
// required. The independent rate limiters apply to every attempt on every path.
type captchaAttempt struct {
	failures int
	expires  time.Time
}
type captchaAttempts struct {
	mu      sync.Mutex
	entries map[string]captchaAttempt
}

func (a *captchaAttempts) required(ip string) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	entry := a.entries[passwordauth.Hash(ip)]
	saturated := a.entries["saturated"]
	return entry.failures >= 5 && time.Now().Before(entry.expires) || saturated.failures > 0 && time.Now().Before(saturated.expires)
}
func (a *captchaAttempts) record(ip string, success bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	now := time.Now()
	key := passwordauth.Hash(ip)
	if success {
		delete(a.entries, key)
		return
	}
	if a.entries == nil {
		a.entries = map[string]captchaAttempt{}
	}
	for k, entry := range a.entries {
		if now.After(entry.expires) {
			delete(a.entries, k)
		}
	}
	// Saturation fails closed into captcha for a shared bucket; no unbounded input map.
	if len(a.entries) >= 10000 {
		key = "saturated"
	}
	entry := a.entries[key]
	entry.failures++
	entry.expires = now.Add(15 * time.Minute)
	a.entries[key] = entry
}
