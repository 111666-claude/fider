// Package customfield defines the supported feedback custom field types and the
// shared value validation used by post creation, post editing and the management
// API so that every entry point enforces the same rules.
package customfield

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

// Supported field types. Stored values are always persisted as canonical strings;
// the type only governs validation and rendering.
const (
	TypeText    = "text"
	TypeNumber  = "number"
	TypeVersion = "version"
	TypeBoolean = "boolean"
)

// KeyPattern constrains the machine-readable field key used in post payloads.
// It is stable for the lifetime of the field and unique per tenant.
var KeyPattern = regexp.MustCompile(`^[a-z][a-z0-9_]{0,63}$`)

// VersionPattern accepts a SemVer-like version: an optional leading "v",
// MAJOR.MINOR.PATCH numeric components and optional prerelease/build suffixes,
// e.g. "1.4.2", "v2.0.0-rc.1", "1.2.3+build.42".
var VersionPattern = regexp.MustCompile(`^[vV]?\d+\.\d+\.\d+(?:-[0-9A-Za-z-]+(?:\.[0-9A-Za-z-]+)*)?(?:\+[0-9A-Za-z-]+(?:\.[0-9A-Za-z-]+)*)?$`)

// MaxValueLength bounds stored string values (the column is TEXT, but the API
// contract keeps submissions sane).
const MaxValueLength = 1000

// MaxFieldsPerTenant is the deliberate "limited" scope of this feature.
const MaxFieldsPerTenant = 25

// MaxTagsPerField limits the tag bindings of a single field.
const MaxTagsPerField = 10

// Types returns all supported field types in display order.
func Types() []string {
	return []string{TypeText, TypeNumber, TypeVersion, TypeBoolean}
}

// IsValidType reports whether t is a supported field type.
func IsValidType(t string) bool {
	for _, candidate := range Types() {
		if t == candidate {
			return true
		}
	}
	return false
}

// IsValidKey reports whether key is a valid machine-readable field key.
func IsValidKey(key string) bool {
	return KeyPattern.MatchString(key)
}

// ValidateValue validates a submitted (already string-coerced) value against
// the given field type. It returns a human-readable reason when the value is
// invalid and an empty string when it is valid. Empty values are handled by the
// caller's requiredness check.
func ValidateValue(fieldType, value string) string {
	value = strings.TrimSpace(value)
	if value == "" {
		return ""
	}
	if len(value) > MaxValueLength {
		return fmt.Sprintf("must be at most %d characters", MaxValueLength)
	}

	switch fieldType {
	case TypeText:
		return ""
	case TypeNumber:
		if _, err := strconv.ParseFloat(value, 64); err != nil {
			return "must be a number"
		}
		return ""
	case TypeBoolean:
		switch strings.ToLower(value) {
		case "true", "false", "1", "0", "yes", "no":
			return ""
		default:
			return "must be a boolean (true/false)"
		}
	case TypeVersion:
		if !VersionPattern.MatchString(value) {
			return "must be a version number like 1.2.3 (MAJOR.MINOR.PATCH, optional v prefix and prerelease suffix)"
		}
		return ""
	default:
		return fmt.Sprintf("unsupported field type %q", fieldType)
	}
}

// CoerceScalar turns a JSON scalar decoded into a RawMessage into its canonical
// stored string form. JSON strings are unquoted; numbers and booleans keep their
// literal representation.
func CoerceScalar(raw []byte) (string, error) {
	trimmed := strings.TrimSpace(string(raw))
	if trimmed == "" || trimmed == "null" {
		return "", nil
	}
	if trimmed[0] == '"' {
		var s string
		if err := json.Unmarshal(raw, &s); err != nil {
			return "", err
		}
		return s, nil
	}
	return trimmed, nil
}
