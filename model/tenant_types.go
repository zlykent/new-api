package model

import (
	"bytes"
	"database/sql/driver"
	"fmt"
	"strings"

	"github.com/QuantumNous/new-api/common"
)

// JSONObject stores a JSON object column. It persists as TEXT so SQLite,
// MySQL and PostgreSQL behave identically, and exposes itself to API callers
// as a plain JSON object.
type JSONObject map[string]any

// Value implements driver.Valuer. It must return string or nil:
// PostgreSQL's simple protocol encodes []byte as bytea.
func (j JSONObject) Value() (driver.Value, error) {
	if j == nil {
		return nil, nil
	}
	data, err := common.Marshal(map[string]any(j))
	if err != nil {
		return nil, err
	}
	return string(data), nil
}

func (j *JSONObject) Scan(value any) error {
	raw, err := jsonColumnText(value)
	if err != nil {
		return err
	}
	if raw == "" || raw == "null" {
		*j = nil
		return nil
	}
	var obj map[string]any
	if err := common.UnmarshalJsonStr(raw, &obj); err != nil {
		return err
	}
	*j = obj
	return nil
}

func (j JSONObject) MarshalJSON() ([]byte, error) {
	if j == nil {
		return []byte("{}"), nil
	}
	return common.Marshal(map[string]any(j))
}

func (j *JSONObject) UnmarshalJSON(data []byte) error {
	trimmed := bytes.TrimSpace(data)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		*j = nil
		return nil
	}
	var obj map[string]any
	if err := common.Unmarshal(trimmed, &obj); err != nil {
		return err
	}
	*j = obj
	return nil
}

// StringList stores a JSON string array column.
type StringList []string

func (s StringList) Value() (driver.Value, error) {
	if len(s) == 0 {
		return nil, nil
	}
	data, err := common.Marshal([]string(s))
	if err != nil {
		return nil, err
	}
	return string(data), nil
}

func (s *StringList) Scan(value any) error {
	raw, err := jsonColumnText(value)
	if err != nil {
		return err
	}
	if raw == "" || raw == "null" {
		*s = nil
		return nil
	}
	var list []string
	if err := common.UnmarshalJsonStr(raw, &list); err != nil {
		return err
	}
	*s = list
	return nil
}

func (s StringList) MarshalJSON() ([]byte, error) {
	if s == nil {
		return []byte("[]"), nil
	}
	return common.Marshal([]string(s))
}

func (s *StringList) UnmarshalJSON(data []byte) error {
	trimmed := bytes.TrimSpace(data)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		*s = nil
		return nil
	}
	if trimmed[0] == '"' {
		// Accept a comma-separated string as a convenience for API callers.
		var joined string
		if err := common.Unmarshal(trimmed, &joined); err != nil {
			return err
		}
		*s = splitAndTrimList(joined)
		return nil
	}
	var list []string
	if err := common.Unmarshal(trimmed, &list); err != nil {
		return err
	}
	*s = normalizeStringList(list)
	return nil
}

// ModelLimitMap stores per-model numeric limits as a JSON object column.
type ModelLimitMap map[string]int64

func (m ModelLimitMap) Value() (driver.Value, error) {
	if len(m) == 0 {
		return nil, nil
	}
	data, err := common.Marshal(map[string]int64(m))
	if err != nil {
		return nil, err
	}
	return string(data), nil
}

func (m *ModelLimitMap) Scan(value any) error {
	raw, err := jsonColumnText(value)
	if err != nil {
		return err
	}
	if raw == "" || raw == "null" {
		*m = nil
		return nil
	}
	var limits map[string]int64
	if err := common.UnmarshalJsonStr(raw, &limits); err != nil {
		return err
	}
	*m = limits
	return nil
}

func (m ModelLimitMap) MarshalJSON() ([]byte, error) {
	if m == nil {
		return []byte("{}"), nil
	}
	return common.Marshal(map[string]int64(m))
}

func (m *ModelLimitMap) UnmarshalJSON(data []byte) error {
	trimmed := bytes.TrimSpace(data)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		*m = nil
		return nil
	}
	var limits map[string]int64
	if err := common.Unmarshal(trimmed, &limits); err != nil {
		return err
	}
	*m = limits
	return nil
}

func jsonColumnText(value any) (string, error) {
	switch v := value.(type) {
	case nil:
		return "", nil
	case []byte:
		return strings.TrimSpace(string(v)), nil
	case string:
		return strings.TrimSpace(v), nil
	default:
		return "", fmt.Errorf("unsupported JSON column value type %T", value)
	}
}

func splitAndTrimList(joined string) StringList {
	var list StringList
	for part := range strings.SplitSeq(joined, ",") {
		if trimmed := strings.TrimSpace(part); trimmed != "" {
			list = append(list, trimmed)
		}
	}
	return list
}

func normalizeStringList(list []string) StringList {
	var normalized StringList
	seen := make(map[string]struct{}, len(list))
	for _, item := range list {
		trimmed := strings.TrimSpace(item)
		if trimmed == "" {
			continue
		}
		if _, exists := seen[trimmed]; exists {
			continue
		}
		seen[trimmed] = struct{}{}
		normalized = append(normalized, trimmed)
	}
	return normalized
}
