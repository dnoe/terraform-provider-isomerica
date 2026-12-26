package provider

import (
	"bytes"
	"context"
	"encoding/json"
	"strconv"
	"strings"

	"github.com/dnoe/terraform-provider-isomerica/internal/client"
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

func parseInt64Value(val any) (int64, bool) {
	switch v := val.(type) {
	case json.Number:
		if i, err := v.Int64(); err == nil {
			return i, true
		}
		if f, err := v.Float64(); err == nil {
			return int64(f), true
		}
		return 0, false
	case int64:
		return v, true
	case int:
		return int64(v), true
	case float64:
		return int64(v), true
	case string:
		if i, err := strconv.ParseInt(strings.TrimSpace(v), 10, 64); err == nil {
			return i, true
		}
		return 0, false
	default:
		return 0, false
	}
}

func int64OrDefault(m map[string]any, key string, def int64) types.Int64 {
	if i, ok := parseInt64Value(m[key]); ok {
		return types.Int64Value(i)
	}
	return types.Int64Value(def)
}

func int64OrNull(m map[string]any, key string) types.Int64 {
	if i, ok := parseInt64Value(m[key]); ok {
		return types.Int64Value(i)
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
	if len(parts) != 2 {
		return "", "", false
	}
	svc := strings.ToLower(strings.TrimSpace(parts[0]))
	itemID := strings.TrimSpace(parts[1])
	if _, err := client.ValidatePathSegment(svc, "service"); err != nil {
		return "", "", false
	}
	if _, err := client.ValidatePathSegment(itemID, "id"); err != nil {
		return "", "", false
	}
	return svc, itemID, true
}

func safePathSeg(raw, name string) (string, error) {
	return client.ValidatePathSegment(raw, name)
}

func decodeJSONRaw(raw string) (any, error) {
	dec := json.NewDecoder(bytes.NewReader([]byte(raw)))
	dec.UseNumber()
	var v any
	if err := dec.Decode(&v); err != nil {
		return nil, err
	}
	return v, nil
}

func stringListFromAny(ctx context.Context, v any) (types.List, bool) {
	rawList, ok := v.([]any)
	if !ok {
		return types.ListNull(types.StringType), false
	}
	if len(rawList) == 0 {
		return types.ListNull(types.StringType), true
	}
	out := make([]string, 0, len(rawList))
	for _, item := range rawList {
		if s, ok := item.(string); ok {
			out = append(out, s)
		}
	}
	lv, diags := types.ListValueFrom(ctx, types.StringType, out)
	if diags.HasError() {
		return types.ListNull(types.StringType), false
	}
	return lv, true
}

func resolveUnknownString(v *types.String) {
	if v.IsUnknown() {
		*v = types.StringNull()
	}
}
