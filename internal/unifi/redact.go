package unifi

import (
	"encoding/json"
	"strings"
)

// redact replaces credentials the console includes in its answers, such as WiFi
// passwords. It goes by field name, and by "code" too if codes is set.
func redact(v any, codes bool) any {
	switch v := v.(type) {
	case map[string]any:
		for name, value := range v {
			if secretField(name) || codes && name == "code" {
				v[name] = hide(value, codes)
			} else {
				v[name] = redact(value, codes)
			}
		}
	case []any:
		for i := range v {
			v[i] = redact(v[i], codes)
		}
	}
	return v
}

// hide handles the value of a secret field. Objects in it can hold harmless
// fields as well, so those are still judged by name.
func hide(v any, codes bool) any {
	switch v := v.(type) {
	case string, json.Number:
		return "[redacted]"
	case []any:
		for i := range v {
			v[i] = hide(v[i], codes)
		}
		return v
	default:
		return redact(v, codes)
	}
}

func secretField(name string) bool {
	name = strings.ToLower(name)
	for _, part := range []string{"password", "passphrase", "passwd", "secret", "psk", "token", "credential"} {
		if strings.Contains(name, part) {
			return true
		}
	}
	return strings.HasSuffix(name, "key") || strings.HasSuffix(name, "keys")
}
