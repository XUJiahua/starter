// Package access owns application authorization. Identity, data bounds and delegation
// are checked independently; no role, login method or navigation entry is an admin bypass.
package access

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"sort"
	"strings"
)

var (
	ErrForbidden   = errors.New("permission denied")
	ErrUnavailable = errors.New("authorization storage unavailable")
	ErrInvalid     = errors.New("invalid authorization request")
	ErrNotFound    = errors.New("authorization resource not found")
	ErrConflict    = errors.New("authorization changed; refresh and retry")
	tenantPattern  = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_-]{0,99}$`)
	modulePattern  = regexp.MustCompile(`^[a-z][a-z0-9]*$`)
)

type Permission struct {
	Key    string   `json:"key"`
	Mode   string   `json:"mode"`
	Ranges []string `json:"ranges"`
}
type Action struct {
	Name     string   `json:"name"`
	Required []string `json:"required"`
}
type ModuleSpec struct {
	ID          string       `json:"id"`
	Permissions []Permission `json:"permissions"`
	Actions     []Action     `json:"actions"`
}
type Catalog struct {
	Modules []ModuleSpec `json:"modules"`
}

func CRUDSpec(id string) ModuleSpec {
	s := ModuleSpec{ID: id}
	for _, a := range []string{"read", "create", "update", "delete"} {
		mode := "write"
		ranges := []string{"own", "tenant"}
		required := []string{id + "." + a}
		if a == "read" {
			mode = "read"
		}
		if a == "create" {
			ranges = []string{"own"}
		}
		if a == "update" || a == "delete" {
			required = []string{id + ".read", id + "." + a}
		}
		s.Permissions = append(s.Permissions, Permission{id + "." + a, mode, ranges})
		s.Actions = append(s.Actions, Action{a, required})
	}
	return s
}
func CoreCatalog() Catalog {
	c := Catalog{}
	for _, id := range []string{"projects", "customers", "attachments"} {
		c.Modules = append(c.Modules, CRUDSpec(id))
	}
	add := func(id string, verbs []string, deps map[string][]string, scope string) {
		m := ModuleSpec{ID: id}
		for _, verb := range verbs {
			key := id + "." + verb
			m.Permissions = append(m.Permissions, Permission{Key: key, Mode: "manage", Ranges: []string{scope}})
			required := append([]string{key}, deps[verb]...)
			m.Actions = append(m.Actions, Action{Name: verb, Required: required})
		}
		c.Modules = append(c.Modules, m)
	}
	add("tenant", []string{"read", "update"}, map[string][]string{"update": {"tenant.read"}}, "tenant")
	add("members", []string{"read", "manage"}, map[string][]string{"manage": {"members.read"}}, "tenant")
	add("accounts", []string{"search", "create"}, map[string][]string{"search": {"members.read", "members.manage"}, "create": {"members.read", "members.manage"}}, "tenant")
	add("roles", []string{"read", "manage"}, map[string][]string{"manage": {"roles.read"}}, "tenant")
	add("assignments", []string{"read", "manage"}, map[string][]string{"read": {"members.read", "roles.read"}, "manage": {"assignments.read", "members.read", "roles.read"}}, "tenant")
	add("audit", []string{"read"}, nil, "tenant")
	m := ModuleSpec{ID: "platform"}
	for _, group := range []struct {
		name  string
		verbs []string
	}{
		{"accounts", []string{"read", "create", "update", "resetPassword", "manageIdentities"}},
		{"tenants", []string{"read", "create", "update", "addMember", "assignOwner"}},
		{"assignments", []string{"read", "manage"}},
		{"providers", []string{"read", "manage"}},
		{"audit", []string{"read"}},
		{"modules", []string{"read", "manage"}},
	} {
		for _, v := range group.verbs {
			key := "platform." + group.name + "." + v
			m.Permissions = append(m.Permissions, Permission{Key: key, Mode: "manage", Ranges: []string{"platform"}})
			deps := []string{key}
			if v != "read" {
				deps = append(deps, "platform."+group.name+".read")
			}
			if group.name == "tenants" && (v == "create" || v == "addMember" || v == "assignOwner") || group.name == "assignments" && v == "manage" {
				deps = append(deps, "platform.accounts.read")
			}
			m.Actions = append(m.Actions, Action{Name: group.name + "." + v, Required: deps})
		}
	}
	c.Modules = append(c.Modules, m)
	return c
}
func (c Catalog) Validate() error {
	seen := map[string]bool{}
	for _, m := range c.Modules {
		if !modulePattern.MatchString(m.ID) {
			return ErrInvalid
		}
		for _, p := range m.Permissions {
			if seen[p.Key] || !strings.HasPrefix(p.Key, m.ID+".") {
				return fmt.Errorf("invalid or duplicate permission: %s", p.Key)
			}
			seen[p.Key] = true
			if p.Mode != "read" && p.Mode != "write" && p.Mode != "manage" {
				return ErrInvalid
			}
			if len(p.Ranges) == 0 {
				return ErrInvalid
			}
			for _, r := range p.Ranges {
				if r != "own" && r != "tenant" && r != "platform" {
					return ErrInvalid
				}
			}
		}
		for _, a := range m.Actions {
			if len(a.Required) == 0 {
				return ErrInvalid
			}
			for _, k := range a.Required {
				if !seen[k] { // Check the entire module rather than declaration order.
					found := false
					for _, p := range m.Permissions {
						found = found || p.Key == k
					}
					if !found {
						return ErrInvalid
					}
				}
			}
		}
	}
	return nil
}
func (c Catalog) Permission(key string) (Permission, bool) {
	for _, m := range c.Modules {
		for _, p := range m.Permissions {
			if p.Key == key {
				return p, true
			}
		}
	}
	return Permission{}, false
}
func (c Catalog) Hash() string  { b, _ := json.Marshal(c); return fmt.Sprintf("%x", sha256.Sum256(b)) }
func ValidTenant(t string) bool { return tenantPattern.MatchString(t) }
func Namespace(tenant string) string {
	if tenant == "" {
		return "platform"
	}
	return "tenant:" + tenant
}
func Rank(s string) int {
	switch s {
	case "own":
		return 1
	case "tenant", "platform":
		return 2
	}
	return 0
}
func validScope(s string) bool { return s == "none" || s == "own" || s == "tenant" }
func sortedKeys(m map[string]string) []string {
	keys := []string{}
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}
