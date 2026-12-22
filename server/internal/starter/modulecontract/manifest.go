// Package modulecontract defines the versioned development-time module input.
// Production services do not interpret manifests.
package modulecontract

import (
	"bytes"
	"encoding/json"
	"fmt"
	"github.com/XUJiahua/starter/server/internal/starter/httpinput"
	"go/token"
	"os"
	"regexp"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

const Version = "starter-crud/v2"
const Policy = "tenant-permissions-v2"

type Field struct {
	Name       string            `json:"name"`
	Label      string            `json:"label"`
	Type       string            `json:"type"`
	MaxLength  int               `json:"maxLength,omitempty"`
	Enum       []string          `json:"enum,omitempty"`
	EnumLabels map[string]string `json:"enumLabels,omitempty"`
	EnumTones  map[string]string `json:"enumTones,omitempty"`
	Minimum    *int64            `json:"minimum,omitempty"`
	Maximum    *int64            `json:"maximum,omitempty"`
}

func (f Field) GoName() string {
	parts := strings.Split(f.Name, "_")
	for i, p := range parts {
		parts[i] = strings.ToUpper(p[:1]) + p[1:]
	}
	return strings.Join(parts, "")
}
func (f Field) GoType() string {
	switch f.Type {
	case "integer":
		return "int64"
	case "boolean":
		return "bool"
	default:
		return "string"
	}
}

type Manifest struct {
	Contract     string            `json:"contract"`
	Name         string            `json:"name"`
	Version      int               `json:"version"`
	Label        string            `json:"label"`
	Policy       string            `json:"policy"`
	Migration    string            `json:"migration"`
	Fields       []Field           `json:"fields"`
	DisplayField string            `json:"displayField,omitempty"`
	Locales      map[string]Locale `json:"locales"`
	Query        *QuerySpec        `json:"query"`
	Presentation *Presentation     `json:"presentation"`
	Acceptance   struct {
		Create json.RawMessage `json:"create"`
		Update json.RawMessage `json:"update"`
	} `json:"acceptance"`
}

func ValidName(name string) bool {
	return regexp.MustCompile(`^[a-z][a-z0-9]{2,31}$`).MatchString(name) && !token.Lookup(name).IsKeyword()
}
func validLabel(s string) bool {
	if strings.TrimSpace(s) != s || utf8.RuneCountInString(s) < 1 || utf8.RuneCountInString(s) > 60 {
		return false
	}
	for _, r := range s {
		if unicode.IsControl(r) || unicode.Is(unicode.Cf, r) || r == '<' || r == '>' || r == '{' || r == '}' {
			return false
		}
	}
	return true
}
func Decode(data []byte) (Manifest, error) {
	var m Manifest
	if !utf8.Valid(data) {
		return m, fmt.Errorf("manifest must be UTF-8")
	}
	if len(data) > 65536 {
		return m, fmt.Errorf("manifest exceeds 64 KiB")
	}
	if err := httpinput.Decode(data, &m); err != nil {
		return m, err
	}
	return m, m.Validate()
}
func Read(path string) (Manifest, error) {
	info, err := os.Lstat(path)
	if err != nil {
		return Manifest{}, err
	}
	if !info.Mode().IsRegular() || info.Size() > 65536 {
		return Manifest{}, fmt.Errorf("manifest must be a regular file of at most 64 KiB")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return Manifest{}, err
	}
	return Decode(data)
}
func (m Manifest) Canonical() []byte {
	data, _ := json.MarshalIndent(m, "", "  ")
	return append(data, '\n')
}
func (m Manifest) Validate() error {
	if m.Contract != Version || m.Version != 1 || m.Policy != Policy || !ValidName(m.Name) || !validLabel(m.Label) {
		return fmt.Errorf("unsupported module contract, policy, version or name/label")
	}
	for _, reserved := range []string{"projects", "auth", "me", "tenants", "modules", "generated", "members", "capabilities", "attachments", "customers", "tunnel"} {
		if m.Name == reserved {
			return fmt.Errorf("reserved module name")
		}
	}
	if len(m.Migration) != 5+len(m.Name) || m.Migration[4:] != "_"+m.Name {
		return fmt.Errorf("migration must be NNNN_<name>")
	}
	seq, err := strconv.Atoi(m.Migration[:4])
	if !regexp.MustCompile(`^[0-9]{4}$`).MatchString(m.Migration[:4]) || err != nil || seq < 3 || seq > 9999 {
		return fmt.Errorf("migration sequence must be 0003..9999")
	}
	if len(m.Fields) < 1 || len(m.Fields) > 12 {
		return fmt.Errorf("module requires 1..12 fields")
	}
	seen := map[string]bool{}
	goNames := map[string]bool{}
	reserved := map[string]bool{}
	for _, s := range strings.Fields("id tenantid ownerid version createdat updatedat tablename select from where order group table drop insert update delete create alter index limit offset primary references constraint values default check") {
		reserved[s] = true
	}
	for _, f := range m.Fields {
		if !regexp.MustCompile(`^[a-z][a-z0-9]*(?:_[a-z0-9]+)*$`).MatchString(f.Name) || len(f.Name) > 32 || seen[f.Name] || goNames[f.GoName()] || reserved[strings.ReplaceAll(f.Name, "_", "")] || !validLabel(f.Label) {
			return fmt.Errorf("invalid, duplicate or reserved field %q", f.Name)
		}
		if (f.EnumLabels != nil && len(f.Enum) == 0) || len(f.EnumLabels) != len(f.Enum) {
			return fmt.Errorf("enumLabels must exactly cover enum for %s", f.Name)
		}
		for key, caption := range f.EnumLabels {
			found := false
			for _, value := range f.Enum {
				found = found || value == key
			}
			if !found || !validLabel(caption) {
				return fmt.Errorf("invalid enum caption for %s", f.Name)
			}
		}
		if f.EnumTones != nil && len(f.Enum) == 0 {
			return fmt.Errorf("enumTones requires an enum for %s", f.Name)
		}
		for key, tone := range f.EnumTones {
			found := false
			for _, value := range f.Enum {
				found = found || value == key
			}
			if !found {
				return fmt.Errorf("unknown enumTones key for %s", f.Name)
			}
			switch tone {
			case "neutral", "info", "success", "warning", "danger":
			default:
				return fmt.Errorf("invalid enum tone for %s", f.Name)
			}
		}
		seen[f.Name] = true
		goNames[f.GoName()] = true
		switch f.Type {
		case "string":
			if f.MaxLength < 1 || f.MaxLength > 2000 || f.Minimum != nil || f.Maximum != nil || len(f.Enum) > 12 {
				return fmt.Errorf("invalid string constraints for %s", f.Name)
			}
			enums := map[string]bool{}
			for _, value := range f.Enum {
				if !regexp.MustCompile(`^[a-z][a-z0-9_-]{0,31}$`).MatchString(value) || enums[value] || len(value) > f.MaxLength {
					return fmt.Errorf("invalid enum for %s", f.Name)
				}
				enums[value] = true
			}
		case "integer":
			if f.Minimum == nil || f.Maximum == nil || *f.Minimum > *f.Maximum || *f.Minimum < -1000000 || *f.Maximum > 1000000 || f.MaxLength != 0 || len(f.Enum) > 0 {
				return fmt.Errorf("invalid integer constraints for %s", f.Name)
			}
		case "boolean":
			if f.Minimum != nil || f.Maximum != nil || f.MaxLength != 0 || len(f.Enum) > 0 {
				return fmt.Errorf("invalid boolean constraints for %s", f.Name)
			}
		default:
			return fmt.Errorf("unsupported type for %s", f.Name)
		}
	}
	if err := m.validatePresentation(); err != nil {
		return err
	}
	if m.DisplayField != "" {
		found := false
		for _, f := range m.Fields {
			found = found || (f.Name == m.DisplayField && f.Type == "string" && len(f.Enum) == 0)
		}
		if !found {
			return fmt.Errorf("displayField must reference a declared non-enum string")
		}
	}
	for _, payload := range []json.RawMessage{m.Acceptance.Create, m.Acceptance.Update} {
		if err := m.ValidateValues(payload); err != nil {
			return err
		}
	}
	var create, update interface{}
	_ = json.Unmarshal(m.Acceptance.Create, &create)
	_ = json.Unmarshal(m.Acceptance.Update, &update)
	a, _ := json.Marshal(create)
	b, _ := json.Marshal(update)
	if bytes.Equal(a, b) {
		return fmt.Errorf("acceptance create/update must differ")
	}
	return nil
}
func (m Manifest) ValidateValues(data []byte) error {
	var values map[string]json.RawMessage
	if err := json.Unmarshal(data, &values); err != nil || len(values) != len(m.Fields) {
		return fmt.Errorf("acceptance values must contain exactly the declared fields")
	}
	for _, f := range m.Fields {
		raw, ok := values[f.Name]
		if !ok || bytes.Equal(raw, []byte("null")) {
			return fmt.Errorf("missing acceptance field %s", f.Name)
		}
		switch f.Type {
		case "string":
			var v string
			if json.Unmarshal(raw, &v) != nil || strings.TrimSpace(v) != v || utf8.RuneCountInString(v) < 1 || utf8.RuneCountInString(v) > f.MaxLength {
				return fmt.Errorf("invalid string value for %s", f.Name)
			}
			if len(f.Enum) > 0 {
				found := false
				for _, e := range f.Enum {
					found = found || v == e
				}
				if !found {
					return fmt.Errorf("invalid enum value for %s", f.Name)
				}
			}
		case "integer":
			var v int64
			if json.Unmarshal(raw, &v) != nil || v < *f.Minimum || v > *f.Maximum {
				return fmt.Errorf("invalid integer value for %s", f.Name)
			}
		case "boolean":
			var v bool
			if json.Unmarshal(raw, &v) != nil {
				return fmt.Errorf("invalid boolean value for %s", f.Name)
			}
		}
	}
	return nil
}

// DisplayFields orders only the static view; storage and DTO field order are unchanged.
func (m Manifest) DisplayFields() []Field {
	fields := []Field{}
	if m.Presentation == nil {
		return fields
	}
	for _, name := range m.Presentation.Columns {
		for _, field := range m.Fields {
			if field.Name == name {
				fields = append(fields, field)
			}
		}
	}
	return fields
}

// TableMinWidth keeps one outer keyboard scroll region; column sizing is static.
func (m Manifest) TableMinWidth() int {
	width := 340 + len(m.DisplayFields())*120
	if m.DisplayField != "" {
		width += 80
	}
	return width
}
