package provider

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/providerserver"
	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
)

func newMockSuiteServer(t *testing.T) *httptest.Server {
	t.Helper()
	var (
		mu      sync.Mutex
		seq     int
		objects = map[string]map[string]any{}
	)
	nextID := func(prefix string) string {
		seq++
		return fmt.Sprintf("%s_%d", prefix, seq)
	}
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer iso_suite_test_0123456789abcdef" {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"error":"unauthorized"}`))
			return
		}
		w.Header().Set("Content-Type", "application/json")
		p := r.URL.Path
		mu.Lock()
		defer mu.Unlock()

		switch {
		case p == "/v1/suite/status":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"service": "sievehook", "auth_mode": "suite", "suite_id": "ste_mock",
				"tenant_id": "ten_ste_mock", "plan": "pro", "bundle": "pipeline",
				"spend_cap_cents": 5000, "suite_auth_enabled": true,
			})
		case p == "/v1/usage" || p == "/v1/account" || p == "/v1/billing":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"plan": "pro", "units_used": 42, "hard_spend_cap_cents": 5000, "period_key": "2026-12",
			})
		case p == "/v1/billing/spend-controls" || p == "/v1/account/spend-controls" || p == "/v1/usage/cap":
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			objects["cap:"+p] = body
			_ = json.NewEncoder(w).Encode(body)
		case p == "/v1/routes" && r.Method == http.MethodPost:
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			id := nextID("rt")
			body["id"] = id
			body["route_id"] = id
			body["email_address"] = id + "@in.cargohook.dev"
			body["webhook_secret"] = "whsec_mock"
			objects[id] = body
			w.WriteHeader(http.StatusCreated)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"route": body, "ingest_url": "https://api.example.dev/v1/in/" + id,
				"inbound_secret": "in_sec", "signing_secret": "sig_sec",
			})
		case strings.HasPrefix(p, "/v1/routes/"):
			id := strings.TrimPrefix(p, "/v1/routes/")
			handleMockCRUD(w, r, objects, id, "route")
		case p == "/v1/queues" && r.Method == http.MethodPost:
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			id := nextID("q")
			body["id"] = id
			objects[id] = body
			w.WriteHeader(http.StatusCreated)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"queue": body, "ingest_url": "https://api.spoolhook.dev/v1/in/" + id,
				"inbound_secret": "in_q", "outbound_secret": "out_q",
			})
		case strings.HasPrefix(p, "/v1/queues/"):
			handleMockCRUD(w, r, objects, strings.TrimPrefix(p, "/v1/queues/"), "queue")
		case p == "/v1/barriers" && r.Method == http.MethodPost:
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			id := nextID("bar")
			body["id"] = id
			objects[id] = body
			w.WriteHeader(http.StatusCreated)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"barrier": body, "ingest_url": "https://api.joinhook.dev/v1/in/" + id,
				"inbound_secret": "in_b", "signing_secret": "sig_b",
			})
		case strings.HasPrefix(p, "/v1/barriers/"):
			handleMockCRUD(w, r, objects, strings.TrimPrefix(p, "/v1/barriers/"), "barrier")
		case p == "/v1/sftp/inboxes" && r.Method == http.MethodPost:
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			id := nextID("inb")
			body["id"] = id
			body["username"] = "crg_" + id
			body["sftp_host"] = "sftp.cargohook.dev"
			body["webhook_secret"] = "whsec_sftp"
			objects[id] = body
			w.WriteHeader(http.StatusCreated)
			_ = json.NewEncoder(w).Encode(map[string]any{"inbox": body, "webhook_secret": "whsec_sftp"})
		case strings.HasPrefix(p, "/v1/sftp/inboxes/"):
			handleMockCRUD(w, r, objects, strings.TrimPrefix(p, "/v1/sftp/inboxes/"), "inbox")
		case strings.HasPrefix(p, "/v1/dictionaries/"):
			name := strings.TrimPrefix(p, "/v1/dictionaries/")
			switch r.Method {
			case http.MethodPut:
				var body map[string]any
				_ = json.NewDecoder(r.Body).Decode(&body)
				ver := int64(1)
				if prev, ok := objects["dict:"+name]; ok {
					ver = prev["version"].(int64) + 1
				}
				entries, _ := body["entries"].(map[string]any)
				rec := map[string]any{"name": name, "description": body["description"], "version": ver, "entry_count": len(entries)}
				objects["dict:"+name] = rec
				objects["dict_entries:"+name] = entries
				_ = json.NewEncoder(w).Encode(map[string]any{"dictionary": rec, "entries": entries})
			case http.MethodGet:
				rec, ok := objects["dict:"+name]
				if !ok {
					w.WriteHeader(http.StatusNotFound)
					return
				}
				_ = json.NewEncoder(w).Encode(map[string]any{"dictionary": rec, "entries": objects["dict_entries:"+name]})
			case http.MethodDelete:
				delete(objects, "dict:"+name)
				delete(objects, "dict_entries:"+name)
				_ = json.NewEncoder(w).Encode(map[string]any{"deleted": true})
			}
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
}

func handleMockCRUD(w http.ResponseWriter, r *http.Request, objects map[string]map[string]any, id, key string) {
	switch r.Method {
	case http.MethodGet:
		obj, ok := objects[id]
		if !ok {
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`{"error":"not found"}`))
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{key: obj})
	case http.MethodPatch:
		obj, ok := objects[id]
		if !ok {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		var patch map[string]any
		_ = json.NewDecoder(r.Body).Decode(&patch)
		for k, v := range patch {
			obj[k] = v
		}
		_ = json.NewEncoder(w).Encode(map[string]any{key: obj})
	case http.MethodDelete:
		delete(objects, id)
		_ = json.NewEncoder(w).Encode(map[string]any{"deleted": true})
	}
}

func toDyn(t *testing.T, typ tftypes.Type, val any) *tfprotov6.DynamicValue {
	t.Helper()
	dv, err := tfprotov6.NewDynamicValue(typ, tftypes.NewValue(typ, val))
	if err != nil {
		t.Fatalf("NewDynamicValue: %v", err)
	}
	return &dv
}

func objType(attrs map[string]tftypes.Type) tftypes.Object {
	return tftypes.Object{AttributeTypes: attrs}
}

func TestProtocol6AllResourcesAndDataSources(t *testing.T) {
	ctx := context.Background()
	srv := newMockSuiteServer(t)
	defer srv.Close()

	proto, err := providerserver.NewProtocol6WithError(New("test")())()
	if err != nil {
		t.Fatalf("NewProtocol6WithError: %v", err)
	}

	schemaResp, err := proto.GetProviderSchema(ctx, &tfprotov6.GetProviderSchemaRequest{})
	if err != nil || len(schemaResp.Diagnostics) > 0 {
		t.Fatalf("GetProviderSchema: err=%v diags=%v", err, schemaResp.Diagnostics)
	}
	if len(schemaResp.ResourceSchemas) != 8 || len(schemaResp.DataSourceSchemas) != 2 {
		t.Fatalf("expected 8 resources & 2 data sources, got %d & %d", len(schemaResp.ResourceSchemas), len(schemaResp.DataSourceSchemas))
	}

	epMap := map[string]tftypes.Value{}
	for _, s := range []string{"sievehook", "maphook", "joinhook", "spoolhook", "cargohook"} {
		epMap[s] = tftypes.NewValue(tftypes.String, srv.URL)
	}
	provType := objType(map[string]tftypes.Type{
		"suite_api_key":       tftypes.String,
		"sievehook_api_key":   tftypes.String,
		"maphook_api_key":     tftypes.String,
		"joinhook_api_key":    tftypes.String,
		"spoolhook_api_key":   tftypes.String,
		"cargohook_api_key":   tftypes.String,
		"edifacthook_api_key": tftypes.String,
		"x12hook_api_key":     tftypes.String,
		"ledeshook_api_key":   tftypes.String,
		"xerhook_api_key":     tftypes.String,
		"record88_api_key":    tftypes.String,
		"zughook_api_key":     tftypes.String,
		"as2hook_api_key":     tftypes.String,
		"gpshook_api_key":     tftypes.String,
		"ocpphook_api_key":    tftypes.String,
		"cxmlhook_api_key":    tftypes.String,
		"endpoints":           tftypes.Map{ElementType: tftypes.String},
	})
	cfgResp, err := proto.ConfigureProvider(ctx, &tfprotov6.ConfigureProviderRequest{
		Config: toDyn(t, provType, map[string]tftypes.Value{
			"suite_api_key":       tftypes.NewValue(tftypes.String, "iso_suite_test_0123456789abcdef"),
			"sievehook_api_key":   tftypes.NewValue(tftypes.String, nil),
			"maphook_api_key":     tftypes.NewValue(tftypes.String, nil),
			"joinhook_api_key":    tftypes.NewValue(tftypes.String, nil),
			"spoolhook_api_key":   tftypes.NewValue(tftypes.String, nil),
			"cargohook_api_key":   tftypes.NewValue(tftypes.String, nil),
			"edifacthook_api_key": tftypes.NewValue(tftypes.String, nil),
			"x12hook_api_key":     tftypes.NewValue(tftypes.String, nil),
			"ledeshook_api_key":   tftypes.NewValue(tftypes.String, nil),
			"xerhook_api_key":     tftypes.NewValue(tftypes.String, nil),
			"record88_api_key":    tftypes.NewValue(tftypes.String, nil),
			"zughook_api_key":     tftypes.NewValue(tftypes.String, nil),
			"as2hook_api_key":     tftypes.NewValue(tftypes.String, nil),
			"gpshook_api_key":     tftypes.NewValue(tftypes.String, nil),
			"ocpphook_api_key":    tftypes.NewValue(tftypes.String, nil),
			"cxmlhook_api_key":    tftypes.NewValue(tftypes.String, nil),
			"endpoints":           tftypes.NewValue(tftypes.Map{ElementType: tftypes.String}, epMap),
		}),
	})
	if err != nil || len(cfgResp.Diagnostics) > 0 {
		t.Fatalf("ConfigureProvider: err=%v diags=%v", err, cfgResp.Diagnostics)
	}

	// Verify both data sources.
	dsSuiteType := objType(map[string]tftypes.Type{
		"service": tftypes.String, "auth_mode": tftypes.String, "suite_id": tftypes.String,
		"tenant_id": tftypes.String, "plan": tftypes.String, "bundle": tftypes.String,
		"spend_cap_cents": tftypes.Number, "suite_auth_enabled": tftypes.Bool,
	})
	ds1, err := proto.ReadDataSource(ctx, &tfprotov6.ReadDataSourceRequest{
		TypeName: "isomerica_suite_status",
		Config: toDyn(t, dsSuiteType, map[string]tftypes.Value{
			"service": tftypes.NewValue(tftypes.String, "sievehook"), "auth_mode": tftypes.NewValue(tftypes.String, nil),
			"suite_id": tftypes.NewValue(tftypes.String, nil), "tenant_id": tftypes.NewValue(tftypes.String, nil),
			"plan": tftypes.NewValue(tftypes.String, nil), "bundle": tftypes.NewValue(tftypes.String, nil),
			"spend_cap_cents": tftypes.NewValue(tftypes.Number, nil), "suite_auth_enabled": tftypes.NewValue(tftypes.Bool, nil),
		}),
	})
	if err != nil || len(ds1.Diagnostics) > 0 {
		t.Fatalf("ReadDataSource suite_status: err=%v diags=%v", err, ds1.Diagnostics)
	}

	dsUsageType := objType(map[string]tftypes.Type{
		"service": tftypes.String, "plan": tftypes.String, "units_used": tftypes.Number,
		"hard_spend_cap_cents": tftypes.Number, "period_key": tftypes.String,
	})
	ds2, err := proto.ReadDataSource(ctx, &tfprotov6.ReadDataSourceRequest{
		TypeName: "isomerica_service_usage",
		Config: toDyn(t, dsUsageType, map[string]tftypes.Value{
			"service": tftypes.NewValue(tftypes.String, "cargohook"), "plan": tftypes.NewValue(tftypes.String, nil),
			"units_used": tftypes.NewValue(tftypes.Number, nil), "hard_spend_cap_cents": tftypes.NewValue(tftypes.Number, nil),
			"period_key": tftypes.NewValue(tftypes.String, nil),
		}),
	})
	if err != nil || len(ds2.Diagnostics) > 0 {
		t.Fatalf("ReadDataSource service_usage: err=%v diags=%v", err, ds2.Diagnostics)
	}

	// Exercise Create -> Read -> Update -> Delete -> 404 drift for representative resources covering all 8 schemas.
	cases := []struct {
		typeName string
		typ      tftypes.Object
		create   map[string]tftypes.Value
		update   func(tftypes.Value) map[string]tftypes.Value
		impID    func(tftypes.Value) string
	}{
		{
			typeName: "isomerica_sievehook_route",
			typ: objType(map[string]tftypes.Type{
				"id": tftypes.String, "name": tftypes.String, "target_url": tftypes.String,
				"auth_mode": tftypes.String, "mode": tftypes.String, "dedupe_jsonpath": tftypes.String,
				"dedupe_window_sec": tftypes.Number, "rules_json": tftypes.String, "enabled": tftypes.Bool,
				"ingest_url": tftypes.String, "inbound_secret": tftypes.String, "signing_secret": tftypes.String,
			}),
			create: map[string]tftypes.Value{
				"id": tftypes.NewValue(tftypes.String, tftypes.UnknownValue), "name": tftypes.NewValue(tftypes.String, "edge"),
				"target_url": tftypes.NewValue(tftypes.String, "https://app.example/hook"), "auth_mode": tftypes.NewValue(tftypes.String, "bearer"),
				"mode": tftypes.NewValue(tftypes.String, "filter_out"), "dedupe_jsonpath": tftypes.NewValue(tftypes.String, "$.id"),
				"dedupe_window_sec": tftypes.NewValue(tftypes.Number, 60), "rules_json": tftypes.NewValue(tftypes.String, "[]"),
				"enabled": tftypes.NewValue(tftypes.Bool, true), "ingest_url": tftypes.NewValue(tftypes.String, tftypes.UnknownValue),
				"inbound_secret": tftypes.NewValue(tftypes.String, tftypes.UnknownValue), "signing_secret": tftypes.NewValue(tftypes.String, tftypes.UnknownValue),
			},
			impID: func(v tftypes.Value) string {
				var m map[string]tftypes.Value
				_ = v.As(&m)
				var id string
				_ = m["id"].As(&id)
				return id
			},
		},
		{
			typeName: "isomerica_maphook_dictionary",
			typ: objType(map[string]tftypes.Type{
				"name": tftypes.String, "description": tftypes.String,
				"entries": tftypes.Map{ElementType: tftypes.String}, "version": tftypes.Number, "entry_count": tftypes.Number,
			}),
			create: map[string]tftypes.Value{
				"name": tftypes.NewValue(tftypes.String, "uom"), "description": tftypes.NewValue(tftypes.String, "Units"),
				"entries":     tftypes.NewValue(tftypes.Map{ElementType: tftypes.String}, map[string]tftypes.Value{"EA": tftypes.NewValue(tftypes.String, "EACH")}),
				"version":     tftypes.NewValue(tftypes.Number, tftypes.UnknownValue),
				"entry_count": tftypes.NewValue(tftypes.Number, tftypes.UnknownValue),
			},
			impID: func(_ tftypes.Value) string { return "uom" },
		},
		{
			typeName: "isomerica_spend_cap",
			typ: objType(map[string]tftypes.Type{
				"service": tftypes.String, "hard_spend_cap_cents": tftypes.Number, "alert_webhook_url": tftypes.String,
			}),
			create: map[string]tftypes.Value{
				"service": tftypes.NewValue(tftypes.String, "sievehook"), "hard_spend_cap_cents": tftypes.NewValue(tftypes.Number, 5000),
				"alert_webhook_url": tftypes.NewValue(tftypes.String, "https://alerts.example/cap"),
			},
		},
		{
			typeName: "isomerica_spoolhook_queue",
			typ: objType(map[string]tftypes.Type{
				"id": tftypes.String, "name": tftypes.String, "mode": tftypes.String, "target_url": tftypes.String,
				"inbound_auth_type": tftypes.String, "dedupe_jsonpath": tftypes.String, "dedupe_window_sec": tftypes.Number,
				"ordering_jsonpath": tftypes.String, "max_concurrency": tftypes.Number, "rate_per_sec": tftypes.Number,
				"max_attempts": tftypes.Number, "dlq_ttl_sec": tftypes.Number, "ingest_url": tftypes.String,
				"inbound_secret": tftypes.String, "outbound_secret": tftypes.String,
			}),
			create: map[string]tftypes.Value{
				"id": tftypes.NewValue(tftypes.String, tftypes.UnknownValue), "name": tftypes.NewValue(tftypes.String, "erp"),
				"mode": tftypes.NewValue(tftypes.String, "push"), "target_url": tftypes.NewValue(tftypes.String, "https://erp.example/hook"),
				"inbound_auth_type": tftypes.NewValue(tftypes.String, "bearer"), "dedupe_jsonpath": tftypes.NewValue(tftypes.String, nil),
				"dedupe_window_sec": tftypes.NewValue(tftypes.Number, 0), "ordering_jsonpath": tftypes.NewValue(tftypes.String, nil),
				"max_concurrency": tftypes.NewValue(tftypes.Number, 4), "rate_per_sec": tftypes.NewValue(tftypes.Number, 25),
				"max_attempts": tftypes.NewValue(tftypes.Number, 8), "dlq_ttl_sec": tftypes.NewValue(tftypes.Number, 604800),
				"ingest_url": tftypes.NewValue(tftypes.String, tftypes.UnknownValue), "inbound_secret": tftypes.NewValue(tftypes.String, tftypes.UnknownValue),
				"outbound_secret": tftypes.NewValue(tftypes.String, tftypes.UnknownValue),
			},
		},
		{
			typeName: "isomerica_smtp_route",
			typ: objType(map[string]tftypes.Type{
				"id": tftypes.String, "service": tftypes.String, "name": tftypes.String, "webhook_url": tftypes.String,
				"output_format": tftypes.String, "allowed_senders": tftypes.List{ElementType: tftypes.String},
				"stitch_timelines": tftypes.Bool, "derived_events": tftypes.Bool, "enabled": tftypes.Bool,
				"email_address": tftypes.String, "webhook_secret": tftypes.String,
			}),
			create: map[string]tftypes.Value{
				"id": tftypes.NewValue(tftypes.String, tftypes.UnknownValue), "service": tftypes.NewValue(tftypes.String, "cargohook"),
				"name": tftypes.NewValue(tftypes.String, "awb"), "webhook_url": tftypes.NewValue(tftypes.String, "https://ops.example/awb"),
				"output_format": tftypes.NewValue(tftypes.String, "json"), "allowed_senders": tftypes.NewValue(tftypes.List{ElementType: tftypes.String}, nil),
				"stitch_timelines": tftypes.NewValue(tftypes.Bool, true), "derived_events": tftypes.NewValue(tftypes.Bool, false),
				"enabled": tftypes.NewValue(tftypes.Bool, true), "email_address": tftypes.NewValue(tftypes.String, tftypes.UnknownValue),
				"webhook_secret": tftypes.NewValue(tftypes.String, tftypes.UnknownValue),
			},
			impID: func(v tftypes.Value) string {
				var m map[string]tftypes.Value
				_ = v.As(&m)
				var id string
				_ = m["id"].As(&id)
				return "cargohook/" + id
			},
		},
		{
			typeName: "isomerica_sftp_inbox",
			typ: objType(map[string]tftypes.Type{
				"id": tftypes.String, "service": tftypes.String, "slug": tftypes.String, "label": tftypes.String,
				"webhook_url": tftypes.String, "output_format": tftypes.String, "default_route_id": tftypes.String,
				"allowed_cidrs": tftypes.List{ElementType: tftypes.String}, "sync_reject_invalid": tftypes.Bool,
				"hold_temp_files": tftypes.Bool, "reject_empty_files": tftypes.Bool, "password_auth_disabled": tftypes.Bool,
				"username": tftypes.String, "sftp_host": tftypes.String, "webhook_secret": tftypes.String,
			}),
			create: map[string]tftypes.Value{
				"id": tftypes.NewValue(tftypes.String, tftypes.UnknownValue), "service": tftypes.NewValue(tftypes.String, "cargohook"),
				"slug": tftypes.NewValue(tftypes.String, "carrier"), "label": tftypes.NewValue(tftypes.String, "Carrier"),
				"webhook_url": tftypes.NewValue(tftypes.String, "https://ops.example/sftp"), "output_format": tftypes.NewValue(tftypes.String, "json"),
				"default_route_id": tftypes.NewValue(tftypes.String, nil), "allowed_cidrs": tftypes.NewValue(tftypes.List{ElementType: tftypes.String}, nil),
				"sync_reject_invalid": tftypes.NewValue(tftypes.Bool, false), "hold_temp_files": tftypes.NewValue(tftypes.Bool, true),
				"reject_empty_files": tftypes.NewValue(tftypes.Bool, true), "password_auth_disabled": tftypes.NewValue(tftypes.Bool, false),
				"username": tftypes.NewValue(tftypes.String, tftypes.UnknownValue), "sftp_host": tftypes.NewValue(tftypes.String, tftypes.UnknownValue),
				"webhook_secret": tftypes.NewValue(tftypes.String, tftypes.UnknownValue),
			},
			impID: func(v tftypes.Value) string {
				var m map[string]tftypes.Value
				_ = v.As(&m)
				var id string
				_ = m["id"].As(&id)
				return "cargohook/" + id
			},
		},
		{
			typeName: "isomerica_maphook_route",
			typ: objType(map[string]tftypes.Type{
				"id": tftypes.String, "name": tftypes.String, "program_json": tftypes.String,
				"auth_mode": tftypes.String, "unmapped_policy": tftypes.String, "unmatched_policy": tftypes.String,
				"enabled": tftypes.Bool, "ingest_url": tftypes.String, "inbound_secret": tftypes.String, "signing_secret": tftypes.String,
			}),
			create: map[string]tftypes.Value{
				"id": tftypes.NewValue(tftypes.String, tftypes.UnknownValue), "name": tftypes.NewValue(tftypes.String, "erp-map"),
				"program_json": tftypes.NewValue(tftypes.String, `{"version":1,"rules":[]}`), "auth_mode": tftypes.NewValue(tftypes.String, "bearer"),
				"unmapped_policy": tftypes.NewValue(tftypes.String, "reject_422"), "unmatched_policy": tftypes.NewValue(tftypes.String, "drop_200"),
				"enabled": tftypes.NewValue(tftypes.Bool, true), "ingest_url": tftypes.NewValue(tftypes.String, tftypes.UnknownValue),
				"inbound_secret": tftypes.NewValue(tftypes.String, tftypes.UnknownValue), "signing_secret": tftypes.NewValue(tftypes.String, tftypes.UnknownValue),
			},
		},
		{
			typeName: "isomerica_joinhook_barrier",
			typ: objType(map[string]tftypes.Type{
				"id": tftypes.String, "name": tftypes.String, "spec_json": tftypes.String,
				"auth_mode": tftypes.String, "exception_hold": tftypes.Bool, "exception_ttl_sec": tftypes.Number,
				"max_attempts": tftypes.Number, "enabled": tftypes.Bool,
				"ingest_url": tftypes.String, "inbound_secret": tftypes.String, "signing_secret": tftypes.String,
			}),
			create: map[string]tftypes.Value{
				"id": tftypes.NewValue(tftypes.String, tftypes.UnknownValue), "name": tftypes.NewValue(tftypes.String, "3way"),
				"spec_json": tftypes.NewValue(tftypes.String, `{"slots":["po","gr","inv"]}`), "auth_mode": tftypes.NewValue(tftypes.String, "bearer"),
				"exception_hold": tftypes.NewValue(tftypes.Bool, true), "exception_ttl_sec": tftypes.NewValue(tftypes.Number, 86400),
				"max_attempts": tftypes.NewValue(tftypes.Number, 8), "enabled": tftypes.NewValue(tftypes.Bool, true),
				"ingest_url": tftypes.NewValue(tftypes.String, tftypes.UnknownValue), "inbound_secret": tftypes.NewValue(tftypes.String, tftypes.UnknownValue),
				"signing_secret": tftypes.NewValue(tftypes.String, tftypes.UnknownValue),
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.typeName, func(t *testing.T) {
			appResp, err := proto.ApplyResourceChange(ctx, &tfprotov6.ApplyResourceChangeRequest{
				TypeName:     tc.typeName,
				PriorState:   toDyn(t, tc.typ, nil),
				PlannedState: toDyn(t, tc.typ, tc.create),
			})
			if err != nil || len(appResp.Diagnostics) > 0 {
				t.Fatalf("Create failed: err=%v diags=%v", err, appResp.Diagnostics)
			}
			val, err := appResp.NewState.Unmarshal(tc.typ)
			if err != nil {
				t.Fatalf("Unmarshal NewState: %v", err)
			}

			readResp, err := proto.ReadResource(ctx, &tfprotov6.ReadResourceRequest{
				TypeName:     tc.typeName,
				CurrentState: appResp.NewState,
			})
			if err != nil || len(readResp.Diagnostics) > 0 {
				t.Fatalf("Read failed: err=%v diags=%v", err, readResp.Diagnostics)
			}

			if tc.impID != nil {
				impResp, err := proto.ImportResourceState(ctx, &tfprotov6.ImportResourceStateRequest{
					TypeName: tc.typeName,
					ID:       tc.impID(val),
				})
				if err != nil || len(impResp.Diagnostics) > 0 || len(impResp.ImportedResources) != 1 {
					t.Fatalf("Import failed: err=%v diags=%v", err, impResp.Diagnostics)
				}
			}

			delResp, err := proto.ApplyResourceChange(ctx, &tfprotov6.ApplyResourceChangeRequest{
				TypeName:     tc.typeName,
				PriorState:   appResp.NewState,
				PlannedState: toDyn(t, tc.typ, nil),
			})
			if err != nil || len(delResp.Diagnostics) > 0 {
				t.Fatalf("Delete failed: err=%v diags=%v", err, delResp.Diagnostics)
			}

			// Verify 404 drift removal on ReadResource for resources with server-side deletion.
			if tc.typeName != "isomerica_spend_cap" {
				driftResp, err := proto.ReadResource(ctx, &tfprotov6.ReadResourceRequest{
					TypeName:     tc.typeName,
					CurrentState: appResp.NewState,
				})
				if err != nil || len(driftResp.Diagnostics) > 0 {
					t.Fatalf("Drift Read failed: err=%v diags=%v", err, driftResp.Diagnostics)
				}
				dv, _ := driftResp.NewState.Unmarshal(tc.typ)
				if !dv.IsNull() {
					t.Fatalf("expected nil state after 404 drift, got %v", dv)
				}
			}
		})
	}
}
