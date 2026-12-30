package config

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"gopkg.in/yaml.v3"
	"howett.net/plist"
)

// ApplyManaged overlays macOS managed preferences onto cfg. Keys present in
// the preference domain replace the current values.
func ApplyManaged(cfg Config) (Config, error) {
	overlay, ok, err := loadManagedMap()
	if err != nil {
		return Config{}, err
	}
	if !ok {
		return cfg, nil
	}
	merged := configMap(cfg)
	mergeMaps(merged, overlay)
	out, err := decodeMap(merged)
	if err != nil {
		return Config{}, err
	}
	out.managed = true
	out.applyDefaults()
	return out, nil
}

// MarshalManagedPlist encodes cfg as an XML plist for ManagedPrefsDomain.
func MarshalManagedPlist(cfg Config) ([]byte, error) {
	cfg.applyDefaults()
	raw := configMap(cfg.RedactedSecretsForPlist())
	var buf bytes.Buffer
	enc := plist.NewEncoder(&buf)
	enc.Indent("  ")
	if err := enc.Encode(raw); err != nil {
		return nil, err
	}
	out := buf.Bytes()
	if len(out) > 0 && out[len(out)-1] != '\n' {
		out = append(out, '\n')
	}
	return out, nil
}

// RedactedSecretsForPlist keeps the full key map and leaves secret values in
// place so MDM can force tokens. Callers that publish a world-readable
// profile can clear GitHubToken and Auth.SigningKey first.
func (c Config) RedactedSecretsForPlist() Config {
	return c
}

func loadManagedMap() (map[string]any, bool, error) {
	if p := strings.TrimSpace(os.Getenv(EnvManagedPlist)); p != "" {
		m, err := loadManagedPlistFile(p)
		if err != nil && os.IsNotExist(err) {
			return nil, false, nil
		}
		if err != nil {
			return nil, false, err
		}
		return m, len(m) > 0, nil
	}
	if runtime.GOOS != "darwin" {
		return nil, false, nil
	}
	var paths []string
	paths = append(paths, filepath.Join("/Library/Managed Preferences", ManagedPrefsDomain+".plist"))
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		paths = append(paths, filepath.Join(home, "Library/Managed Preferences", ManagedPrefsDomain+".plist"))
	}
	var merged map[string]any
	found := false
	for _, p := range paths {
		m, err := loadManagedPlistFile(p)
		if err != nil {
			if os.IsNotExist(err) {
				continue
			}
			return nil, false, err
		}
		if merged == nil {
			merged = map[string]any{}
		}
		mergeMaps(merged, m)
		found = true
	}
	return merged, found, nil
}

func loadManagedPlistFile(path string) (map[string]any, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	m, err := mapFromManagedPlist(data)
	if err != nil {
		return nil, fmt.Errorf("managed preferences %s: %w", path, err)
	}
	return m, nil
}

func mapFromManagedPlist(data []byte) (map[string]any, error) {
	var raw map[string]any
	if _, err := plist.Unmarshal(data, &raw); err != nil {
		return nil, fmt.Errorf("parse plist: %w", err)
	}
	raw = unwrapManagedPlist(raw)
	converted, ok := plistToYAMLValue(raw).(map[string]any)
	if !ok || converted == nil {
		converted = map[string]any{}
	}
	return converted, nil
}

func unwrapManagedPlist(raw map[string]any) map[string]any {
	if raw == nil {
		return nil
	}
	if hasManagedConfigKeys(raw) {
		return raw
	}
	if mcx, ok := asMap(raw["mcx_preference_settings"]); ok {
		return unwrapManagedPlist(mcx)
	}
	for _, key := range []string{"Forced", "forced"} {
		arr, ok := raw[key].([]any)
		if !ok || len(arr) == 0 {
			continue
		}
		if d, ok := asMap(arr[0]); ok {
			if inner, ok := asMap(d["mcx_preference_settings"]); ok {
				return unwrapManagedPlist(inner)
			}
			return unwrapManagedPlist(d)
		}
	}
	return raw
}

func hasManagedConfigKeys(raw map[string]any) bool {
	for _, k := range []string{"config_file", "config_dir", "server", "tls", "library", "home", "crate", "github_token", "auth", "schedule", "products"} {
		if _, ok := raw[k]; ok {
			return true
		}
	}
	return false
}

func plistToYAMLValue(v any) any {
	switch x := v.(type) {
	case map[string]any:
		out := make(map[string]any, len(x))
		for k, val := range x {
			out[k] = plistToYAMLValue(val)
		}
		return out
	case map[any]any:
		out := make(map[string]any, len(x))
		for k, val := range x {
			out[fmt.Sprint(k)] = plistToYAMLValue(val)
		}
		return out
	case []any:
		out := make([]any, len(x))
		for i, val := range x {
			out[i] = plistToYAMLValue(val)
		}
		return out
	case []byte:
		return string(x)
	default:
		return x
	}
}

// WriteManagedPlist writes MarshalManagedPlist to path, or stdout when path is empty or "-".
func WriteManagedPlist(cfg Config, path string) error {
	data, err := MarshalManagedPlist(cfg)
	if err != nil {
		return err
	}
	if path == "" || path == "-" {
		_, err := os.Stdout.Write(data)
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil && filepath.Dir(path) != "." {
		return err
	}
	return os.WriteFile(path, data, 0o644)
}

// LoadManagedProducts returns the products dictionary from managed preferences.
// ok is true when the products key is present, even if the dictionary is empty.
func LoadManagedProducts() (map[string]any, bool, error) {
	overlay, found, err := loadManagedMap()
	if err != nil || !found {
		return nil, false, err
	}
	raw, ok := overlay["products"]
	if !ok {
		return nil, false, nil
	}
	m, ok := asMap(raw)
	if !ok {
		return nil, true, fmt.Errorf("managed products must be a dictionary")
	}
	if m == nil {
		m = map[string]any{}
	}
	return m, true, nil
}

// MarshalManagedPlistWithProducts encodes cfg and library products as an MDM plist.
func MarshalManagedPlistWithProducts(cfg Config, products map[string]any) ([]byte, error) {
	cfg.applyDefaults()
	raw := configMap(cfg.RedactedSecretsForPlist())
	if len(products) > 0 {
		raw["products"] = products
	}
	var buf bytes.Buffer
	enc := plist.NewEncoder(&buf)
	enc.Indent("  ")
	if err := enc.Encode(raw); err != nil {
		return nil, err
	}
	out := buf.Bytes()
	if len(out) > 0 && out[len(out)-1] != '\n' {
		out = append(out, '\n')
	}
	return out, nil
}

// WriteManagedPlistWithProducts writes MarshalManagedPlistWithProducts to path, or stdout when path is empty or "-".
func WriteManagedPlistWithProducts(cfg Config, products map[string]any, path string) error {
	data, err := MarshalManagedPlistWithProducts(cfg, products)
	if err != nil {
		return err
	}
	if path == "" || path == "-" {
		_, err := os.Stdout.Write(data)
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil && filepath.Dir(path) != "." {
		return err
	}
	return os.WriteFile(path, data, 0o644)
}

// ParseManagedPlist is used by tests to round-trip a generated profile.
func ParseManagedPlist(data []byte) (Config, error) {
	m, err := mapFromManagedPlist(data)
	if err != nil {
		return Config{}, err
	}
	yamlBytes, err := yaml.Marshal(m)
	if err != nil {
		return Config{}, err
	}
	var cfg Config
	if err := yaml.Unmarshal(yamlBytes, &cfg); err != nil {
		return Config{}, err
	}
	cfg.managed = true
	return cfg, nil
}
