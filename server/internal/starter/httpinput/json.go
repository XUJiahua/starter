package httpinput

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"slices"
)

// Decode rejects duplicate keys at every depth as well as unknown struct fields.
func Decode(data []byte, target interface{}) error {
	return DecodeFields(data, target)
}

// DecodeFields additionally restricts spelling across all object keys. The
// target still defines which fields can occur at each level. This prevents
// case-insensitive aliases such as "version" and "Version" in a single DTO.
func DecodeFields(data []byte, target any, allowed ...string) error {
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.UseNumber()
	var walk func() error
	walk = func() error {
		item, err := decoder.Token()
		if err != nil {
			return err
		}
		delim, ok := item.(json.Delim)
		if !ok {
			return nil
		}
		switch delim {
		case '{':
			seen := map[string]bool{}
			for decoder.More() {
				key, err := decoder.Token()
				if err != nil {
					return err
				}
				s, ok := key.(string)
				if !ok || seen[s] {
					return fmt.Errorf("duplicate JSON key")
				}
				if len(allowed) != 0 && !slices.Contains(allowed, s) {
					return fmt.Errorf("unexpected JSON key")
				}
				seen[s] = true
				if err := walk(); err != nil {
					return err
				}
			}
			_, err = decoder.Token()
			return err
		case '[':
			for decoder.More() {
				if err := walk(); err != nil {
					return err
				}
			}
			_, err = decoder.Token()
			return err
		default:
			return fmt.Errorf("invalid JSON")
		}
	}
	if err := walk(); err != nil {
		return err
	}
	if _, err := decoder.Token(); err != io.EOF {
		return fmt.Errorf("unexpected JSON suffix")
	}
	strict := json.NewDecoder(bytes.NewReader(data))
	strict.DisallowUnknownFields()
	return strict.Decode(target)
}
