package unifi

import (
	"slices"
	"strings"
)

const redactedValue = "[redacted]"

var keyStripper = strings.NewReplacer("_", "", "-", "")

var sensitiveSubstrings = []string{
	"password",
	"passwd",
	"passphrase",
	"secret",
	"presharedkey",
	"privatekey",
	"apikey",
	"authkey",
	"iappkey",
	"syslogkey",
	"accesstoken",
	"refreshtoken",
	"bearertoken",
	"communitystring",
	"snmpcommunity",
	"sshkey",
}

// Sanitize recursively clones a decoded JSON value while redacting sensitive
// credential fields and scrubbing any occurrences of extraSecrets from strings.
func Sanitize(v any, extraSecrets ...string) any {
	var secrets []string
	for _, s := range extraSecrets {
		if len(s) >= 8 {
			secrets = append(secrets, s)
		}
	}
	return sanitizeValue(v, secrets)
}

func sanitizeValue(v any, secrets []string) any {
	switch val := v.(type) {
	case map[string]any:
		out := make(map[string]any, len(val))
		for k, item := range val {
			if _, isBool := item.(bool); !isBool && isSensitiveKey(k) {
				out[k] = redactedValue
				continue
			}
			out[k] = sanitizeValue(item, secrets)
		}
		return out
	case []any:
		out := make([]any, len(val))
		for i, item := range val {
			out[i] = sanitizeValue(item, secrets)
		}
		return out
	case string:
		return scrubString(val, secrets)
	default:
		return val
	}
}

// redactFields replaces the values of the named fields at any depth. It covers
// credentials whose field name is harmless elsewhere, such as a voucher's "code".
func redactFields(v any, names []string) any {
	switch val := v.(type) {
	case map[string]any:
		out := make(map[string]any, len(val))
		for k, item := range val {
			if slices.Contains(names, k) {
				out[k] = redactedValue
				continue
			}
			out[k] = redactFields(item, names)
		}
		return out
	case []any:
		out := make([]any, len(val))
		for i, item := range val {
			out[i] = redactFields(item, names)
		}
		return out
	default:
		return val
	}
}

func isSensitiveKey(key string) bool {
	lower := strings.ToLower(strings.TrimSpace(key))
	if strings.HasPrefix(lower, "x_") {
		return true
	}
	stripped := keyStripper.Replace(lower)
	for _, sub := range sensitiveSubstrings {
		if strings.Contains(stripped, sub) {
			return true
		}
	}
	if strings.HasSuffix(stripped, "token") || strings.HasSuffix(stripped, "tokens") {
		return true
	}
	if stripped == "psk" || strings.HasSuffix(stripped, "psk") || strings.HasSuffix(stripped, "psks") {
		return true
	}
	return false
}

func scrubString(s string, secrets []string) string {
	for _, sec := range secrets {
		if strings.Contains(s, sec) {
			s = strings.ReplaceAll(s, sec, redactedValue)
		}
	}
	return s
}
