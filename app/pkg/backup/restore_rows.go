package backup

import (
	"database/sql"
	"encoding/json"
	"time"
)

// Row accessors for the loosely typed JSON maps produced by the exporter.
// The exporter (see export.go) encodes integral values as int and everything
// else via encoding/json, which turns numbers into float64 on re-decode. Both
// shapes are therefore accepted here.

func intRow(row backupRow, column string) int {
	switch value := row[column].(type) {
	case int:
		return value
	case int64:
		return int(value)
	case float64:
		return int(value)
	case json.Number:
		n, _ := value.Int64()
		return int(n)
	case nil:
		return 0
	default:
		return 0
	}
}

func nullableIntRow(row backupRow, column string) *int {
	if row[column] == nil {
		return nil
	}
	value := intRow(row, column)
	return &value
}

func stringRow(row backupRow, column string) string {
	switch value := row[column].(type) {
	case string:
		return value
	case nil:
		return ""
	default:
		return ""
	}
}

func boolRow(row backupRow, column string) bool {
	switch value := row[column].(type) {
	case bool:
		return value
	case nil:
		return false
	default:
		return false
	}
}

// timeRow decodes a timestamp column. The exporter writes time.Time values,
// which JSON-marshal to RFC3339 strings.
func timeRow(row backupRow, column string) time.Time {
	raw, ok := row[column].(string)
	if !ok || raw == "" {
		return time.Now().UTC()
	}
	for _, layout := range []string{time.RFC3339Nano, time.RFC3339} {
		if parsed, err := time.Parse(layout, raw); err == nil {
			return parsed
		}
	}
	return time.Now().UTC()
}

// nullableTimeRow returns nil for SQL NULL timestamps.
func nullableTimeRow(row backupRow, column string) sql.NullTime {
	raw, ok := row[column].(string)
	if !ok || raw == "" {
		return sql.NullTime{}
	}
	for _, layout := range []string{time.RFC3339Nano, time.RFC3339} {
		if parsed, err := time.Parse(layout, raw); err == nil {
			return sql.NullTime{Time: parsed, Valid: true}
		}
	}
	return sql.NullTime{}
}

// nullableStringRow maps an empty string to SQL NULL.
func nullableStringRow(row backupRow, column string) sql.NullString {
	value := stringRow(row, column)
	if value == "" {
		return sql.NullString{}
	}
	return sql.NullString{String: value, Valid: true}
}

func nullableInt64Row(row backupRow, column string) sql.NullInt64 {
	if row[column] == nil {
		return sql.NullInt64{}
	}
	return sql.NullInt64{Int64: int64(intRow(row, column)), Valid: true}
}
