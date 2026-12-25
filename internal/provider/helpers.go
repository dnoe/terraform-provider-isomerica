package provider

import (
	"encoding/json"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/types"
)

func strOrNull(m map[string]any, key string) types.String {
	if v, ok := m[key].(string); ok && v != "" {
		return types.StringValue(v)
	}
	return types.StringNull()
}

func boolOrDefault(m map[string]any, key string, def bool) types.Bool {
	if v, ok := m[key].(bool); ok {
		return types.BoolValue(v)
	}
	return types.BoolValue(def)
}

func int64OrDefault(m map[string]any, key string, def int64) types.Int64 {
	switch v := m[key].(type) {
	case float64:
		return types.Int64Value(int64(v))
	case int64:
		return types.Int64Value(v)
	case int:
		return types.Int64Value(int64(v))
	}
	return types.Int64Value(def)
}

func int64OrNull(m map[string]any, key string) types.Int64 {
	switch v := m[key].(type) {
	case float64:
		return types.Int64Value(int64(v))
	case int64:
		return types.Int64Value(v)
	case int:
		return types.Int64Value(int64(v))
	}
	return types.Int64Null()
}

func unwrapNestedObj(m map[string]any, key string) map[string]any {
	if sub, ok := m[key].(map[string]any); ok {
		return sub
	}
	return m
}

func parseCompositeID(raw string) (service, id string, ok bool) {
	parts := strings.SplitN(strings.TrimSpace(raw), "/", 2)
	if len(parts) != 2 || strings.TrimSpace(parts[0]) == "" || strings.TrimSpace(parts[1]) == "" {
		return "", "", false
	}
	return strings.ToLower(strings.TrimSpace(parts[0])), strings.TrimSpace(parts[1]), true
}

func decodeJSONRaw(raw string) (any, error) {
	var v any
	if err := json.Unmarshal([]byte(raw), &v); err != nil {
		return nil, err
	}
	return v, nil
}
