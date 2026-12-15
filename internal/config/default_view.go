package config

import (
	"encoding/json"
	"fmt"
	"strings"
)

// ParseDefaultView normalizes a default_view setting to one of "split",
// "mixed", "editor" or "rich". Empty input defaults to "split" with ok=true;
// any unrecognised value returns "split" with ok=false.
func ParseDefaultView(raw string) (string, bool) {
	v := strings.ToLower(strings.TrimSpace(raw))
	switch v {
	case "", "split":
		return "split", true
	case "mixed", "editor", "rich":
		return v, true
	default:
		return "split", false
	}
}

// SetDefaultView atomically writes default_view into the config file at path,
// preserving every other key (including unknown keys). It returns an error if
// v is not one of "split", "mixed", "editor" or "rich".
func SetDefaultView(path, v string) error {
	norm, ok := ParseDefaultView(v)
	if !ok || strings.TrimSpace(v) == "" {
		return fmt.Errorf("unknown default_view %q", v)
	}
	encoded, err := json.Marshal(norm)
	if err != nil {
		return err
	}
	_, err = editFile(path, func(top map[string]json.RawMessage) (bool, error) {
		if raw, exists := top["default_view"]; exists && string(raw) == string(encoded) {
			return false, nil
		}
		top["default_view"] = encoded
		return true, nil
	})
	return err
}
