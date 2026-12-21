package advanced

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
)

func TestReviewedDeclaration(t *testing.T) {
	f, e := os.Open("../../../../contracts/advanced/tunnel.json")
	if e != nil {
		t.Fatal(e)
	}
	defer f.Close()
	m, e := Decode(f)
	if e != nil {
		t.Fatal(e)
	}
	if e = ValidateSet([]Manifest{m}, "1.0.0"); e != nil {
		t.Fatal(e)
	}
	if e = ValidateSet(nil, "1.0.0"); e != nil {
		t.Fatal(e)
	}
	if ValidateSet([]Manifest{m, m}, "1.0.0") == nil {
		t.Fatal("duplicate module accepted")
	}
	if ValidateSet([]Manifest{m}, "2.0.0") == nil {
		t.Fatal("incompatible base accepted")
	}
}
func TestRejectUnreviewedFootprints(t *testing.T) {
	cases := map[string]func(*Manifest){
		"unknown module":     func(m *Manifest) { m.ID = "plugin" },
		"version":            func(m *Manifest) { m.Version = "1.0.1" },
		"dependency":         func(m *Manifest) { m.Dependencies = append(m.Dependencies, "arbitrary") },
		"anonymous entry":    func(m *Manifest) { m.Entries = append(m.Entries, Entry{"anonymous", "/*"}) },
		"duplicate entry":    func(m *Manifest) { m.Entries = append(m.Entries, m.Entries[0]) },
		"secret value":       func(m *Manifest) { m.Secrets = []string{"literal-secret"} },
		"worker":             func(m *Manifest) { m.Workers = []string{"shell"} },
		"lease":              func(m *Manifest) { m.Budget.LeaseSeconds = 11 },
		"capacity":           func(m *Manifest) { m.Budget.Streams = 17 },
		"pending overflow":   func(m *Manifest) { m.Budget.PendingRequests = 17 },
		"pending missing":    func(m *Manifest) { m.Budget.PendingRequests = 0 },
		"stacked wait":       func(m *Manifest) { m.Budget.AdmissionMilliseconds = 4000 },
		"operator overflow":  func(m *Manifest) { m.Budget.MaxAdmissionMilliseconds = 5001 },
		"operator unbounded": func(m *Manifest) { m.Budget.MaxAdmissionMilliseconds = 0 },
	}
	for name, change := range cases {
		t.Run(name, func(t *testing.T) {
			m := Tunnel()
			change(&m)
			if ValidateSet([]Manifest{m}, "1.0.0") == nil {
				t.Fatal("unreviewed declaration accepted")
			}
		})
	}
}
func TestStrictJSON(t *testing.T) {
	b, _ := json.Marshal(Tunnel())
	valid := string(b)
	for _, s := range []string{
		strings.Replace(valid, `"id":"tunnel"`, `"id":"tunnel","id":"tunnel"`, 1),
		strings.Replace(valid, `"edges":2`, `"edges":2,"edges":2`, 1),
		strings.Replace(valid, `"id":"tunnel"`, `"id":"tunnel","hook":"run"`, 1),
		valid + ` {}`, strings.Repeat(" ", 32769), `null`, `[]`,
	} {
		m, e := Decode(strings.NewReader(s))
		if e == nil && ValidateSet([]Manifest{m}, "1.0.0") == nil {
			t.Fatal("invalid declaration accepted")
		}
	}
}
