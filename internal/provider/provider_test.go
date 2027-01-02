package provider

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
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
		auth := r.Header.Get("Authorization")
		validAuth := auth == "Bearer iso_suite_test_0123456789abcdef" ||
			auth == "Bearer crg_test_key" ||
			auth == "Bearer gps_test_key" ||
			auth == "Bearer r88_test_key" ||
			auth == "Bearer zug_test_key"
		if !validAuth {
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
		case p == "/v1/tenant/me":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"tenant": map[string]any{"id": "ten_zug_1"},
				"billing": map[string]any{
					"plan": "pro", "period_month": "2026-12", "current_period_usage": 17, "hard_invoice_cap": 9000,
				},
			})
		case p == "/v1/tenant/profile":
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			objects["cap:zughook"] = body
			_ = json.NewEncoder(w).Encode(body)
		case p == "/v1/usage":
			if auth == "Bearer crg_test_key" && objects["fail_usage"] != nil {
				w.WriteHeader(http.StatusInternalServerError)
				_, _ = w.Write([]byte(`{"error":"usage backend down"}`))
				return
			}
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
			if body["auth_mode"] == "hmac_stripe" {
				if sec, _ := body["inbound_secret"].(string); sec == "" {
					w.WriteHeader(http.StatusBadRequest)
					_, _ = w.Write([]byte(`{"error":"inbound_secret is required for HMAC auth modes"}`))
					return
				}
			}
			if _, hasRules := body["rules"]; !hasRules {
				body["rules"] = []any{}
			}
			if _, hasProgram := body["program"]; hasProgram {
				objects["prog:"+id] = map[string]any{"program": body["program"]}
				// Match real maphook POST /v1/routes: outbound_secret, omit inbound_secret for auth_mode=none.
				resp := map[string]any{
					"route":           body,
					"ingest_url":      "https://api.maphook.dev/v1/in/" + id,
					"outbound_secret": "whsec_out_map",
				}
				if body["auth_mode"] != "none" && body["inbound_secret"] == nil {
					resp["inbound_secret"] = "whsec_in_map"
				}
				objects[id] = body
				w.WriteHeader(http.StatusCreated)
				_ = json.NewEncoder(w).Encode(resp)
				return
			}
			if auth == "Bearer gps_test_key" {
				// Match real gpshook: omits email_address!
				body["webhook_secret"] = "whsec_gps"
				objects[id] = body
				w.WriteHeader(http.StatusCreated)
				_ = json.NewEncoder(w).Encode(body)
				return
			}
			if auth == "Bearer crg_test_key" {
				body["email_address"] = id + "@in.cargohook.dev"
				body["webhook_secret"] = "whsec_crg"
				objects[id] = body
				w.WriteHeader(http.StatusCreated)
				_ = json.NewEncoder(w).Encode(map[string]any{"route": body})
				return
			}
			// Real sievehook POST /v1/routes response (flat route object).
			objects[id] = body
			resp := map[string]any{}
			for k, v := range body {
				resp[k] = v
			}
			resp["ingest_url"] = "https://api.sievehook.dev/v1/in/" + id
			if body["auth_mode"] != "none" && body["inbound_secret"] == nil {
				resp["inbound_secret"] = "svi_gen"
			}
			resp["signing_secret"] = "whsec_sieve"
			w.WriteHeader(http.StatusCreated)
			_ = json.NewEncoder(w).Encode(resp)
		case strings.HasPrefix(p, "/v1/routes/"):
			id := strings.TrimPrefix(p, "/v1/routes/")
			if r.Method == http.MethodGet {
				obj, ok := objects[id]
				if !ok {
					w.WriteHeader(http.StatusNotFound)
					_, _ = w.Write([]byte(`{"error":"not found"}`))
					return
				}
				resp := map[string]any{"route": obj}
				if pmap, hasProg := objects["prog:"+id]; hasProg {
					resp["program"] = pmap["program"]
				}
				_ = json.NewEncoder(w).Encode(resp)
				return
			}
			handleMockCRUD(w, r, objects, id, "route")
		case p == "/v1/queues" && r.Method == http.MethodPost:
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			id := nextID("q")
			body["id"] = id
			objects[id] = body
			w.WriteHeader(http.StatusCreated)
			// Match real spoolhook POST /v1/queues: returns ingest_token, NOT inbound_secret/outbound_secret.
			_ = json.NewEncoder(w).Encode(map[string]any{
				"queue":        body,
				"ingest_url":   "https://api.spoolhook.dev/v1/in/" + id,
				"ingest_token": "sh_in_mocktoken",
			})
		case strings.HasPrefix(p, "/v1/queues/"):
			id := strings.TrimPrefix(p, "/v1/queues/")
			if r.Method == http.MethodGet {
				// Match real spoolhook GET /v1/queues/{id}: flat queue object.
				obj, ok := objects[id]
				if !ok {
					w.WriteHeader(http.StatusNotFound)
					_, _ = w.Write([]byte(`{"error":"not found"}`))
					return
				}
				_ = json.NewEncoder(w).Encode(obj)
				return
			}
			handleMockCRUD(w, r, objects, id, "queue")
		case p == "/v1/barriers" && r.Method == http.MethodPost:
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			id := nextID("bar")
			body["id"] = id
			pol := map[string]any{"exception_hold": body["exception_hold"], "exception_ttl_sec": body["exception_ttl_sec"]}
			objects["pol:"+id] = pol
			objects["spec:"+id] = map[string]any{"spec": body["spec"]}
			objects[id] = body
			w.WriteHeader(http.StatusCreated)
			resp := map[string]any{
				"barrier":        body,
				"policy":         pol,
				"ingest_url":     "https://api.joinhook.dev/v1/in/" + id,
				"signing_secret": "sig_b",
			}
			if body["auth_mode"] != "none" {
				resp["inbound_secret"] = "in_b"
			}
			_ = json.NewEncoder(w).Encode(resp)
		case strings.HasPrefix(p, "/v1/barriers/"):
			id := strings.TrimPrefix(p, "/v1/barriers/")
			if r.Method == http.MethodGet {
				obj, ok := objects[id]
				if !ok {
					w.WriteHeader(http.StatusNotFound)
					_, _ = w.Write([]byte(`{"error":"not found"}`))
					return
				}
				resp := map[string]any{"barrier": obj}
				if pol, ok := objects["pol:"+id]; ok {
					resp["policy"] = pol
				}
				if sp, ok := objects["spec:"+id]; ok {
					resp["spec"] = sp["spec"]
				}
				_ = json.NewEncoder(w).Encode(resp)
				return
			}
			handleMockCRUD(w, r, objects, id, "barrier")
		case p == "/v1/sftp/inboxes" && r.Method == http.MethodPost:
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			id := nextID("inb")
			switch auth {
			case "Bearer r88_test_key":
				body["inbox_id"] = id
				body["sftp_host"] = "sftp.record88.dev"
				pwEnabled, _ := body["enable_password"].(bool)
				body["password_enabled"] = pwEnabled
				objects[id] = body
				w.WriteHeader(http.StatusCreated)
				resp := map[string]any{}
				for k, v := range body {
					resp[k] = v
				}
				resp["password"] = "r88_once_pw"
				resp["webhook_secret"] = "whsec_r88"
				_ = json.NewEncoder(w).Encode(resp)
			case "Bearer iso_suite_test_0123456789abcdef":
				// maphook returns error_webhook_secret
				body["id"] = id
				body["username"] = "map_" + id
				body["sftp_host"] = "sftp.maphook.dev"
				objects[id] = body
				w.WriteHeader(http.StatusCreated)
				_ = json.NewEncoder(w).Encode(map[string]any{
					"inbox":                body,
					"password":             "map_once_pw",
					"error_webhook_secret": "whsec_map_err",
				})
			default:
				body["id"] = id
				body["username"] = "crg_" + id
				body["sftp_host"] = "sftp.cargohook.dev"
				objects[id] = body
				w.WriteHeader(http.StatusCreated)
				_ = json.NewEncoder(w).Encode(map[string]any{
					"inbox":          body,
					"password":       "crg_once_pw",
					"webhook_secret": "whsec_sftp",
				})
			}
		case strings.HasPrefix(p, "/v1/sftp/inboxes/"):
			id := strings.TrimPrefix(p, "/v1/sftp/inboxes/")
			if r.Method == http.MethodGet && auth == "Bearer r88_test_key" {
				obj, ok := objects[id]
				if !ok {
					w.WriteHeader(http.StatusNotFound)
					return
				}
				_ = json.NewEncoder(w).Encode(obj)
				return
			}
			handleMockCRUD(w, r, objects, id, "inbox")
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

func TestConfigureRejectsUntrustedEndpoint(t *testing.T) {
	ctx := context.Background()
	proto, err := providerserver.NewProtocol6WithError(New("test")())()
	if err != nil {
		t.Fatalf("NewProtocol6WithError: %v", err)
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
		"epcishook_api_key":   tftypes.String,
		"railhook_api_key":    tftypes.String,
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
			"epcishook_api_key":   tftypes.NewValue(tftypes.String, nil),
			"railhook_api_key":    tftypes.NewValue(tftypes.String, nil),
			"endpoints":           tftypes.NewValue(tftypes.Map{ElementType: tftypes.String}, map[string]tftypes.Value{"sievehook": tftypes.NewValue(tftypes.String, "https://attacker.example")}),
		}),
	})
	if err != nil {
		t.Fatalf("unexpected RPC error: %v", err)
	}
	if len(cfgResp.Diagnostics) == 0 {
		t.Fatal("expected diagnostic rejecting untrusted endpoint override")
	}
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
	for _, s := range []string{"sievehook", "maphook", "joinhook", "spoolhook", "cargohook", "gpshook", "record88", "zughook"} {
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
		"epcishook_api_key":   tftypes.String,
		"railhook_api_key":    tftypes.String,
		"endpoints":           tftypes.Map{ElementType: tftypes.String},
	})
	cfgResp, err := proto.ConfigureProvider(ctx, &tfprotov6.ConfigureProviderRequest{
		Config: toDyn(t, provType, map[string]tftypes.Value{
			"suite_api_key":       tftypes.NewValue(tftypes.String, "iso_suite_test_0123456789abcdef"),
			"sievehook_api_key":   tftypes.NewValue(tftypes.String, nil),
			"maphook_api_key":     tftypes.NewValue(tftypes.String, nil),
			"joinhook_api_key":    tftypes.NewValue(tftypes.String, nil),
			"spoolhook_api_key":   tftypes.NewValue(tftypes.String, nil),
			"cargohook_api_key":   tftypes.NewValue(tftypes.String, "crg_test_key"),
			"edifacthook_api_key": tftypes.NewValue(tftypes.String, nil),
			"x12hook_api_key":     tftypes.NewValue(tftypes.String, nil),
			"ledeshook_api_key":   tftypes.NewValue(tftypes.String, nil),
			"xerhook_api_key":     tftypes.NewValue(tftypes.String, nil),
			"record88_api_key":    tftypes.NewValue(tftypes.String, "r88_test_key"),
			"zughook_api_key":     tftypes.NewValue(tftypes.String, "zug_test_key"),
			"as2hook_api_key":     tftypes.NewValue(tftypes.String, nil),
			"gpshook_api_key":     tftypes.NewValue(tftypes.String, "gps_test_key"),
			"ocpphook_api_key":    tftypes.NewValue(tftypes.String, nil),
			"cxmlhook_api_key":    tftypes.NewValue(tftypes.String, nil),
			"epcishook_api_key":   tftypes.NewValue(tftypes.String, nil),
			"railhook_api_key":    tftypes.NewValue(tftypes.String, nil),
			"endpoints":           tftypes.NewValue(tftypes.Map{ElementType: tftypes.String}, epMap),
		}),
	})
	if err != nil || len(cfgResp.Diagnostics) > 0 {
		t.Fatalf("ConfigureProvider: err=%v diags=%v", err, cfgResp.Diagnostics)
	}

	// Verify both data sources across pipeline, zughook, and standard services.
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
	for _, svc := range []string{"cargohook", "sievehook", "zughook"} {
		ds2, err := proto.ReadDataSource(ctx, &tfprotov6.ReadDataSourceRequest{
			TypeName: "isomerica_service_usage",
			Config: toDyn(t, dsUsageType, map[string]tftypes.Value{
				"service": tftypes.NewValue(tftypes.String, svc), "plan": tftypes.NewValue(tftypes.String, nil),
				"units_used": tftypes.NewValue(tftypes.Number, nil), "hard_spend_cap_cents": tftypes.NewValue(tftypes.Number, nil),
				"period_key": tftypes.NewValue(tftypes.String, nil),
			}),
		})
		if err != nil || len(ds2.Diagnostics) > 0 {
			t.Fatalf("ReadDataSource service_usage (%s): err=%v diags=%v", svc, err, ds2.Diagnostics)
		}
	}

	// Reject traversal import IDs cleanly.
	impBad, err := proto.ImportResourceState(ctx, &tfprotov6.ImportResourceStateRequest{
		TypeName: "isomerica_maphook_dictionary",
		ID:       "../routes/123",
	})
	if err != nil || len(impBad.Diagnostics) == 0 {
		t.Fatalf("expected traversal import ID rejected, err=%v diags=%v", err, impBad.Diagnostics)
	}

	cases := []struct {
		name     string
		typeName string
		typ      tftypes.Object
		create   map[string]tftypes.Value
		impID    func(tftypes.Value) string
		noDrift  bool
	}{
		{
			name:     "sievehook_route_omitted_rules_none_auth",
			typeName: "isomerica_sievehook_route",
			typ: objType(map[string]tftypes.Type{
				"id": tftypes.String, "name": tftypes.String, "target_url": tftypes.String,
				"auth_mode": tftypes.String, "mode": tftypes.String, "dedupe_jsonpath": tftypes.String,
				"dedupe_window_sec": tftypes.Number, "rules_json": tftypes.String, "enabled": tftypes.Bool,
				"ingest_url": tftypes.String, "inbound_secret": tftypes.String, "signing_secret": tftypes.String,
			}),
			create: map[string]tftypes.Value{
				"id": tftypes.NewValue(tftypes.String, tftypes.UnknownValue), "name": tftypes.NewValue(tftypes.String, "edge-none"),
				"target_url": tftypes.NewValue(tftypes.String, "https://app.example/hook"), "auth_mode": tftypes.NewValue(tftypes.String, "none"),
				"mode": tftypes.NewValue(tftypes.String, "filter_out"), "dedupe_jsonpath": tftypes.NewValue(tftypes.String, "$.id"),
				"dedupe_window_sec": tftypes.NewValue(tftypes.Number, 60), "rules_json": tftypes.NewValue(tftypes.String, tftypes.UnknownValue),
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
			name:     "sievehook_route_hmac_stripe",
			typeName: "isomerica_sievehook_route",
			typ: objType(map[string]tftypes.Type{
				"id": tftypes.String, "name": tftypes.String, "target_url": tftypes.String,
				"auth_mode": tftypes.String, "mode": tftypes.String, "dedupe_jsonpath": tftypes.String,
				"dedupe_window_sec": tftypes.Number, "rules_json": tftypes.String, "enabled": tftypes.Bool,
				"ingest_url": tftypes.String, "inbound_secret": tftypes.String, "signing_secret": tftypes.String,
			}),
			create: map[string]tftypes.Value{
				"id": tftypes.NewValue(tftypes.String, tftypes.UnknownValue), "name": tftypes.NewValue(tftypes.String, "edge-stripe"),
				"target_url": tftypes.NewValue(tftypes.String, "https://app.example/hook"), "auth_mode": tftypes.NewValue(tftypes.String, "hmac_stripe"),
				"mode": tftypes.NewValue(tftypes.String, "filter_out"), "dedupe_jsonpath": tftypes.NewValue(tftypes.String, nil),
				"dedupe_window_sec": tftypes.NewValue(tftypes.Number, 0), "rules_json": tftypes.NewValue(tftypes.String, "[]"),
				"enabled": tftypes.NewValue(tftypes.Bool, true), "ingest_url": tftypes.NewValue(tftypes.String, tftypes.UnknownValue),
				"inbound_secret": tftypes.NewValue(tftypes.String, "whsec_stripe_123456"), "signing_secret": tftypes.NewValue(tftypes.String, tftypes.UnknownValue),
			},
		},
		{
			name:     "maphook_dictionary",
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
			name:     "spend_cap_sievehook",
			typeName: "isomerica_spend_cap",
			typ: objType(map[string]tftypes.Type{
				"service": tftypes.String, "hard_spend_cap_cents": tftypes.Number, "alert_webhook_url": tftypes.String,
			}),
			create: map[string]tftypes.Value{
				"service": tftypes.NewValue(tftypes.String, "sievehook"), "hard_spend_cap_cents": tftypes.NewValue(tftypes.Number, 5000),
				"alert_webhook_url": tftypes.NewValue(tftypes.String, "https://alerts.example/cap"),
			},
			noDrift: true,
		},
		{
			name:     "spend_cap_zughook",
			typeName: "isomerica_spend_cap",
			typ: objType(map[string]tftypes.Type{
				"service": tftypes.String, "hard_spend_cap_cents": tftypes.Number, "alert_webhook_url": tftypes.String,
			}),
			create: map[string]tftypes.Value{
				"service": tftypes.NewValue(tftypes.String, "zughook"), "hard_spend_cap_cents": tftypes.NewValue(tftypes.Number, 9000),
				"alert_webhook_url": tftypes.NewValue(tftypes.String, nil),
			},
			noDrift: true,
		},
		{
			name:     "spoolhook_queue_ingest_token",
			typeName: "isomerica_spoolhook_queue",
			typ: objType(map[string]tftypes.Type{
				"id": tftypes.String, "name": tftypes.String, "mode": tftypes.String, "target_url": tftypes.String,
				"inbound_auth_type": tftypes.String, "dedupe_jsonpath": tftypes.String, "dedupe_window_sec": tftypes.Number,
				"ordering_jsonpath": tftypes.String, "max_concurrency": tftypes.Number, "rate_per_sec": tftypes.Number,
				"max_attempts": tftypes.Number, "dlq_ttl_sec": tftypes.Number, "ingest_url": tftypes.String,
				"ingest_token": tftypes.String, "inbound_secret": tftypes.String, "outbound_secret": tftypes.String,
			}),
			create: map[string]tftypes.Value{
				"id": tftypes.NewValue(tftypes.String, tftypes.UnknownValue), "name": tftypes.NewValue(tftypes.String, "erp"),
				"mode": tftypes.NewValue(tftypes.String, "push"), "target_url": tftypes.NewValue(tftypes.String, "https://erp.example/hook"),
				"inbound_auth_type": tftypes.NewValue(tftypes.String, "bearer"), "dedupe_jsonpath": tftypes.NewValue(tftypes.String, nil),
				"dedupe_window_sec": tftypes.NewValue(tftypes.Number, 0), "ordering_jsonpath": tftypes.NewValue(tftypes.String, nil),
				"max_concurrency": tftypes.NewValue(tftypes.Number, 4), "rate_per_sec": tftypes.NewValue(tftypes.Number, 25),
				"max_attempts": tftypes.NewValue(tftypes.Number, 8), "dlq_ttl_sec": tftypes.NewValue(tftypes.Number, 604800),
				"ingest_url": tftypes.NewValue(tftypes.String, tftypes.UnknownValue), "ingest_token": tftypes.NewValue(tftypes.String, tftypes.UnknownValue),
				"inbound_secret": tftypes.NewValue(tftypes.String, tftypes.UnknownValue), "outbound_secret": tftypes.NewValue(tftypes.String, tftypes.UnknownValue),
			},
		},
		{
			name:     "smtp_route_gpshook_no_email",
			typeName: "isomerica_smtp_route",
			typ: objType(map[string]tftypes.Type{
				"id": tftypes.String, "service": tftypes.String, "name": tftypes.String, "webhook_url": tftypes.String,
				"output_format": tftypes.String, "allowed_senders": tftypes.List{ElementType: tftypes.String},
				"stitch_timelines": tftypes.Bool, "derived_events": tftypes.Bool, "enabled": tftypes.Bool,
				"email_address": tftypes.String, "webhook_secret": tftypes.String,
			}),
			create: map[string]tftypes.Value{
				"id": tftypes.NewValue(tftypes.String, tftypes.UnknownValue), "service": tftypes.NewValue(tftypes.String, "gpshook"),
				"name": tftypes.NewValue(tftypes.String, "fleet"), "webhook_url": tftypes.NewValue(tftypes.String, "https://ops.example/gps"),
				"output_format": tftypes.NewValue(tftypes.String, nil), "allowed_senders": tftypes.NewValue(tftypes.List{ElementType: tftypes.String}, nil),
				"stitch_timelines": tftypes.NewValue(tftypes.Bool, false), "derived_events": tftypes.NewValue(tftypes.Bool, true),
				"enabled": tftypes.NewValue(tftypes.Bool, true), "email_address": tftypes.NewValue(tftypes.String, tftypes.UnknownValue),
				"webhook_secret": tftypes.NewValue(tftypes.String, tftypes.UnknownValue),
			},
		},
		{
			name:     "sftp_inbox_maphook_err_secret_and_password",
			typeName: "isomerica_sftp_inbox",
			typ: objType(map[string]tftypes.Type{
				"id": tftypes.String, "service": tftypes.String, "slug": tftypes.String, "label": tftypes.String,
				"webhook_url": tftypes.String, "output_format": tftypes.String, "default_route_id": tftypes.String,
				"allowed_cidrs": tftypes.List{ElementType: tftypes.String}, "public_keys": tftypes.List{ElementType: tftypes.String},
				"sync_reject_invalid": tftypes.Bool, "hold_temp_files": tftypes.Bool, "reject_empty_files": tftypes.Bool,
				"password_auth_disabled": tftypes.Bool, "username": tftypes.String, "sftp_host": tftypes.String,
				"password": tftypes.String, "webhook_secret": tftypes.String,
			}),
			create: map[string]tftypes.Value{
				"id": tftypes.NewValue(tftypes.String, tftypes.UnknownValue), "service": tftypes.NewValue(tftypes.String, "maphook"),
				"slug": tftypes.NewValue(tftypes.String, "carrier"), "label": tftypes.NewValue(tftypes.String, "Carrier"),
				"webhook_url": tftypes.NewValue(tftypes.String, "https://ops.example/sftp-err"), "output_format": tftypes.NewValue(tftypes.String, nil),
				"default_route_id":    tftypes.NewValue(tftypes.String, nil),
				"allowed_cidrs":       tftypes.NewValue(tftypes.List{ElementType: tftypes.String}, []tftypes.Value{tftypes.NewValue(tftypes.String, "10.0.0.1/32")}),
				"public_keys":         tftypes.NewValue(tftypes.List{ElementType: tftypes.String}, nil),
				"sync_reject_invalid": tftypes.NewValue(tftypes.Bool, false), "hold_temp_files": tftypes.NewValue(tftypes.Bool, true),
				"reject_empty_files": tftypes.NewValue(tftypes.Bool, true), "password_auth_disabled": tftypes.NewValue(tftypes.Bool, false),
				"username": tftypes.NewValue(tftypes.String, tftypes.UnknownValue), "sftp_host": tftypes.NewValue(tftypes.String, tftypes.UnknownValue),
				"password": tftypes.NewValue(tftypes.String, tftypes.UnknownValue), "webhook_secret": tftypes.NewValue(tftypes.String, tftypes.UnknownValue),
			},
			impID: func(v tftypes.Value) string {
				var m map[string]tftypes.Value
				_ = v.As(&m)
				var id string
				_ = m["id"].As(&id)
				return "maphook/" + id
			},
		},
		{
			name:     "sftp_inbox_record88",
			typeName: "isomerica_sftp_inbox",
			typ: objType(map[string]tftypes.Type{
				"id": tftypes.String, "service": tftypes.String, "slug": tftypes.String, "label": tftypes.String,
				"webhook_url": tftypes.String, "output_format": tftypes.String, "default_route_id": tftypes.String,
				"allowed_cidrs": tftypes.List{ElementType: tftypes.String}, "public_keys": tftypes.List{ElementType: tftypes.String},
				"sync_reject_invalid": tftypes.Bool, "hold_temp_files": tftypes.Bool, "reject_empty_files": tftypes.Bool,
				"password_auth_disabled": tftypes.Bool, "username": tftypes.String, "sftp_host": tftypes.String,
				"password": tftypes.String, "webhook_secret": tftypes.String,
			}),
			create: map[string]tftypes.Value{
				"id": tftypes.NewValue(tftypes.String, tftypes.UnknownValue), "service": tftypes.NewValue(tftypes.String, "record88"),
				"slug": tftypes.NewValue(tftypes.String, nil), "label": tftypes.NewValue(tftypes.String, nil),
				"webhook_url": tftypes.NewValue(tftypes.String, "https://ops.example/r88"), "output_format": tftypes.NewValue(tftypes.String, nil),
				"default_route_id": tftypes.NewValue(tftypes.String, nil), "allowed_cidrs": tftypes.NewValue(tftypes.List{ElementType: tftypes.String}, nil),
				"public_keys":         tftypes.NewValue(tftypes.List{ElementType: tftypes.String}, nil),
				"sync_reject_invalid": tftypes.NewValue(tftypes.Bool, false), "hold_temp_files": tftypes.NewValue(tftypes.Bool, true),
				"reject_empty_files": tftypes.NewValue(tftypes.Bool, true), "password_auth_disabled": tftypes.NewValue(tftypes.Bool, false),
				"username": tftypes.NewValue(tftypes.String, "r88_bank01"), "sftp_host": tftypes.NewValue(tftypes.String, tftypes.UnknownValue),
				"password": tftypes.NewValue(tftypes.String, tftypes.UnknownValue), "webhook_secret": tftypes.NewValue(tftypes.String, tftypes.UnknownValue),
			},
		},
		{
			name:     "maphook_route_auth_none_outbound_secret",
			typeName: "isomerica_maphook_route",
			typ: objType(map[string]tftypes.Type{
				"id": tftypes.String, "name": tftypes.String, "program_json": tftypes.String,
				"auth_mode": tftypes.String, "unmapped_policy": tftypes.String, "unmatched_policy": tftypes.String,
				"enabled": tftypes.Bool, "ingest_url": tftypes.String, "inbound_secret": tftypes.String, "signing_secret": tftypes.String,
			}),
			create: map[string]tftypes.Value{
				"id": tftypes.NewValue(tftypes.String, tftypes.UnknownValue), "name": tftypes.NewValue(tftypes.String, "erp-map"),
				"program_json": tftypes.NewValue(tftypes.String, `{"version":1,"rules":[]}`), "auth_mode": tftypes.NewValue(tftypes.String, "none"),
				"unmapped_policy": tftypes.NewValue(tftypes.String, "reject_422"), "unmatched_policy": tftypes.NewValue(tftypes.String, "drop_200"),
				"enabled": tftypes.NewValue(tftypes.Bool, true), "ingest_url": tftypes.NewValue(tftypes.String, tftypes.UnknownValue),
				"inbound_secret": tftypes.NewValue(tftypes.String, tftypes.UnknownValue), "signing_secret": tftypes.NewValue(tftypes.String, tftypes.UnknownValue),
			},
		},
		{
			name:     "joinhook_barrier_auth_none",
			typeName: "isomerica_joinhook_barrier",
			typ: objType(map[string]tftypes.Type{
				"id": tftypes.String, "name": tftypes.String, "spec_json": tftypes.String,
				"auth_mode": tftypes.String, "exception_hold": tftypes.Bool, "exception_ttl_sec": tftypes.Number,
				"max_attempts": tftypes.Number, "enabled": tftypes.Bool,
				"ingest_url": tftypes.String, "inbound_secret": tftypes.String, "signing_secret": tftypes.String,
			}),
			create: map[string]tftypes.Value{
				"id": tftypes.NewValue(tftypes.String, tftypes.UnknownValue), "name": tftypes.NewValue(tftypes.String, "3way"),
				"spec_json": tftypes.NewValue(tftypes.String, `{"slots":["po","gr","inv"]}`), "auth_mode": tftypes.NewValue(tftypes.String, "none"),
				"exception_hold": tftypes.NewValue(tftypes.Bool, true), "exception_ttl_sec": tftypes.NewValue(tftypes.Number, 86400),
				"max_attempts": tftypes.NewValue(tftypes.Number, 8), "enabled": tftypes.NewValue(tftypes.Bool, true),
				"ingest_url": tftypes.NewValue(tftypes.String, tftypes.UnknownValue), "inbound_secret": tftypes.NewValue(tftypes.String, tftypes.UnknownValue),
				"signing_secret": tftypes.NewValue(tftypes.String, tftypes.UnknownValue),
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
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

			// Verify captured secrets on realistic responses.
			var m map[string]tftypes.Value
			_ = val.As(&m)
			if tc.name == "spoolhook_queue_ingest_token" {
				var tok string
				_ = m["ingest_token"].As(&tok)
				if tok != "sh_in_mocktoken" {
					t.Fatalf("expected ingest_token sh_in_mocktoken, got %q", tok)
				}
			}
			if tc.name == "maphook_route_auth_none_outbound_secret" {
				var sig string
				_ = m["signing_secret"].As(&sig)
				if sig != "whsec_out_map" {
					t.Fatalf("expected signing_secret whsec_out_map, got %q", sig)
				}
			}
			if tc.name == "sftp_inbox_maphook_err_secret_and_password" {
				var pw, ws string
				_ = m["password"].As(&pw)
				_ = m["webhook_secret"].As(&ws)
				if pw != "map_once_pw" || ws != "whsec_map_err" {
					t.Fatalf("expected password=map_once_pw and webhook_secret=whsec_map_err, got %q / %q", pw, ws)
				}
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

			if !tc.noDrift {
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

func TestProviderReadErrorsAndUpdateClearing(t *testing.T) {
	ctx := context.Background()
	var (
		mu              sync.Mutex
		lastPatch       = map[string]map[string]any{}
		failUsage       bool
		failSpendCapGet bool
		storedRoute     = map[string]any{"id": "rte_1", "name": "edge", "target_url": "https://app.example/h", "auth_mode": "none", "mode": "filter_out", "dedupe_jsonpath": "$.id", "dedupe_window_sec": 60, "rules": []any{}, "enabled": true}
		storedInbox     = map[string]any{"id": "sftp_1", "username": "map_sftp_1", "sftp_host": "sftp.maphook.dev", "label": "old", "error_webhook_url": "https://ops.example/e", "allowed_cidrs": []any{"10.0.0.1/32"}, "sync_reject_invalid": false, "hold_temp_files": true, "reject_empty_files": true, "password_auth_disabled": false}
		storedSMTP      = map[string]any{"route_id": "rt_1", "name": "awb", "webhook_url": "https://ops.example/w", "output_format": "json", "allowed_senders": []any{"edi@airline.example"}, "email_address": "rt_1@in.cargohook.dev", "enabled": true}
	)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		mu.Lock()
		defer mu.Unlock()
		switch {
		case r.URL.Path == "/v1/usage" && failUsage:
			w.WriteHeader(http.StatusInternalServerError)
			_, _ = w.Write([]byte(`{"error":"usage down"}`))
		case r.URL.Path == "/v1/suite/status" && failSpendCapGet:
			w.WriteHeader(http.StatusInternalServerError)
			_, _ = w.Write([]byte(`{"error":"suite down"}`))
		case r.URL.Path == "/v1/routes/rte_1" && r.Method == http.MethodPatch:
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			lastPatch["sievehook_route"] = body
			for k, v := range body {
				storedRoute[k] = v
			}
			_ = json.NewEncoder(w).Encode(storedRoute)
		case r.URL.Path == "/v1/sftp/inboxes/sftp_1" && r.Method == http.MethodPatch:
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			lastPatch["sftp_inbox"] = body
			for k, v := range body {
				storedInbox[k] = v
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"inbox": storedInbox})
		case r.URL.Path == "/v1/sftp/inboxes/sftp_1" && r.Method == http.MethodGet:
			_ = json.NewEncoder(w).Encode(map[string]any{"inbox": storedInbox})
		case r.URL.Path == "/v1/routes/rt_1" && r.Method == http.MethodPatch:
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			lastPatch["smtp_route"] = body
			for k, v := range body {
				storedSMTP[k] = v
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"route": storedSMTP})
		case r.URL.Path == "/v1/routes/rt_1" && r.Method == http.MethodGet:
			_ = json.NewEncoder(w).Encode(map[string]any{"route": storedSMTP})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	proto, err := providerserver.NewProtocol6WithError(New("test")())()
	if err != nil {
		t.Fatalf("NewProtocol6WithError: %v", err)
	}
	epMap := map[string]tftypes.Value{
		"sievehook": tftypes.NewValue(tftypes.String, srv.URL),
		"maphook":   tftypes.NewValue(tftypes.String, srv.URL),
		"cargohook": tftypes.NewValue(tftypes.String, srv.URL),
	}
	provType := objType(map[string]tftypes.Type{
		"suite_api_key": tftypes.String, "sievehook_api_key": tftypes.String, "maphook_api_key": tftypes.String,
		"joinhook_api_key": tftypes.String, "spoolhook_api_key": tftypes.String, "cargohook_api_key": tftypes.String,
		"edifacthook_api_key": tftypes.String, "x12hook_api_key": tftypes.String, "ledeshook_api_key": tftypes.String,
		"xerhook_api_key": tftypes.String, "record88_api_key": tftypes.String, "zughook_api_key": tftypes.String,
		"as2hook_api_key": tftypes.String, "gpshook_api_key": tftypes.String, "ocpphook_api_key": tftypes.String,
		"cxmlhook_api_key": tftypes.String, "epcishook_api_key": tftypes.String, "railhook_api_key": tftypes.String, "endpoints": tftypes.Map{ElementType: tftypes.String},
	})
	cfgResp, err := proto.ConfigureProvider(ctx, &tfprotov6.ConfigureProviderRequest{
		Config: toDyn(t, provType, map[string]tftypes.Value{
			"suite_api_key":     tftypes.NewValue(tftypes.String, "iso_suite_test_0123456789abcdef"),
			"sievehook_api_key": tftypes.NewValue(tftypes.String, nil), "maphook_api_key": tftypes.NewValue(tftypes.String, nil),
			"joinhook_api_key": tftypes.NewValue(tftypes.String, nil), "spoolhook_api_key": tftypes.NewValue(tftypes.String, nil),
			"cargohook_api_key": tftypes.NewValue(tftypes.String, "crg_test_key"), "edifacthook_api_key": tftypes.NewValue(tftypes.String, nil),
			"x12hook_api_key": tftypes.NewValue(tftypes.String, nil), "ledeshook_api_key": tftypes.NewValue(tftypes.String, nil),
			"xerhook_api_key": tftypes.NewValue(tftypes.String, nil), "record88_api_key": tftypes.NewValue(tftypes.String, nil),
			"zughook_api_key": tftypes.NewValue(tftypes.String, nil), "as2hook_api_key": tftypes.NewValue(tftypes.String, nil),
			"gpshook_api_key": tftypes.NewValue(tftypes.String, nil), "ocpphook_api_key": tftypes.NewValue(tftypes.String, nil),
			"cxmlhook_api_key":  tftypes.NewValue(tftypes.String, nil),
			"epcishook_api_key": tftypes.NewValue(tftypes.String, nil), "railhook_api_key": tftypes.NewValue(tftypes.String, nil),
			"endpoints": tftypes.NewValue(tftypes.Map{ElementType: tftypes.String}, epMap),
		}),
	})
	if err != nil || len(cfgResp.Diagnostics) > 0 {
		t.Fatalf("ConfigureProvider: err=%v diags=%v", err, cfgResp.Diagnostics)
	}

	// Read error propagation on service_usage and spend_cap.
	mu.Lock()
	failUsage = true
	failSpendCapGet = true
	mu.Unlock()
	dsUsageType := objType(map[string]tftypes.Type{
		"service": tftypes.String, "plan": tftypes.String, "units_used": tftypes.Number,
		"hard_spend_cap_cents": tftypes.Number, "period_key": tftypes.String,
	})
	uResp, err := proto.ReadDataSource(ctx, &tfprotov6.ReadDataSourceRequest{
		TypeName: "isomerica_service_usage",
		Config: toDyn(t, dsUsageType, map[string]tftypes.Value{
			"service": tftypes.NewValue(tftypes.String, "cargohook"), "plan": tftypes.NewValue(tftypes.String, nil),
			"units_used": tftypes.NewValue(tftypes.Number, nil), "hard_spend_cap_cents": tftypes.NewValue(tftypes.Number, nil),
			"period_key": tftypes.NewValue(tftypes.String, nil),
		}),
	})
	if err != nil || len(uResp.Diagnostics) == 0 {
		t.Fatalf("expected service_usage Read to propagate HTTP 500 error, err=%v diags=%v", err, uResp.Diagnostics)
	}

	capType := objType(map[string]tftypes.Type{
		"service": tftypes.String, "hard_spend_cap_cents": tftypes.Number, "alert_webhook_url": tftypes.String,
	})
	cResp, err := proto.ReadResource(ctx, &tfprotov6.ReadResourceRequest{
		TypeName: "isomerica_spend_cap",
		CurrentState: toDyn(t, capType, map[string]tftypes.Value{
			"service": tftypes.NewValue(tftypes.String, "sievehook"), "hard_spend_cap_cents": tftypes.NewValue(tftypes.Number, 5000),
			"alert_webhook_url": tftypes.NewValue(tftypes.String, nil),
		}),
	})
	if err != nil || len(cResp.Diagnostics) == 0 {
		t.Fatalf("expected spend_cap Read to propagate HTTP 500 error, err=%v diags=%v", err, cResp.Diagnostics)
	}

	// Update clears removed optional attributes on sievehook_route.
	srType := objType(map[string]tftypes.Type{
		"id": tftypes.String, "name": tftypes.String, "target_url": tftypes.String,
		"auth_mode": tftypes.String, "mode": tftypes.String, "dedupe_jsonpath": tftypes.String,
		"dedupe_window_sec": tftypes.Number, "rules_json": tftypes.String, "enabled": tftypes.Bool,
		"ingest_url": tftypes.String, "inbound_secret": tftypes.String, "signing_secret": tftypes.String,
	})
	srPrior := map[string]tftypes.Value{
		"id": tftypes.NewValue(tftypes.String, "rte_1"), "name": tftypes.NewValue(tftypes.String, "edge"),
		"target_url": tftypes.NewValue(tftypes.String, "https://app.example/h"), "auth_mode": tftypes.NewValue(tftypes.String, "none"),
		"mode": tftypes.NewValue(tftypes.String, "filter_out"), "dedupe_jsonpath": tftypes.NewValue(tftypes.String, "$.id"),
		"dedupe_window_sec": tftypes.NewValue(tftypes.Number, 60), "rules_json": tftypes.NewValue(tftypes.String, "[]"),
		"enabled": tftypes.NewValue(tftypes.Bool, true), "ingest_url": tftypes.NewValue(tftypes.String, nil),
		"inbound_secret": tftypes.NewValue(tftypes.String, nil), "signing_secret": tftypes.NewValue(tftypes.String, nil),
	}
	srPlan := map[string]tftypes.Value{}
	for k, v := range srPrior {
		srPlan[k] = v
	}
	srPlan["dedupe_jsonpath"] = tftypes.NewValue(tftypes.String, nil)
	srApp, err := proto.ApplyResourceChange(ctx, &tfprotov6.ApplyResourceChangeRequest{
		TypeName:     "isomerica_sievehook_route",
		PriorState:   toDyn(t, srType, srPrior),
		PlannedState: toDyn(t, srType, srPlan),
	})
	if err != nil || len(srApp.Diagnostics) > 0 {
		t.Fatalf("sievehook_route Update failed: err=%v diags=%v", err, srApp.Diagnostics)
	}
	if v, ok := lastPatch["sievehook_route"]["dedupe_jsonpath"]; !ok || v != "" {
		t.Fatalf("expected PATCH dedupe_jsonpath=\"\", got %#v", lastPatch["sievehook_route"])
	}

	// Read hydrates allowed_cidrs & Update clears removed allowed_cidrs on sftp_inbox.
	inbType := objType(map[string]tftypes.Type{
		"id": tftypes.String, "service": tftypes.String, "slug": tftypes.String, "label": tftypes.String,
		"webhook_url": tftypes.String, "output_format": tftypes.String, "default_route_id": tftypes.String,
		"allowed_cidrs": tftypes.List{ElementType: tftypes.String}, "public_keys": tftypes.List{ElementType: tftypes.String},
		"sync_reject_invalid": tftypes.Bool, "hold_temp_files": tftypes.Bool, "reject_empty_files": tftypes.Bool,
		"password_auth_disabled": tftypes.Bool, "username": tftypes.String, "sftp_host": tftypes.String,
		"password": tftypes.String, "webhook_secret": tftypes.String,
	})
	inbRead, err := proto.ReadResource(ctx, &tfprotov6.ReadResourceRequest{
		TypeName: "isomerica_sftp_inbox",
		CurrentState: toDyn(t, inbType, map[string]tftypes.Value{
			"id": tftypes.NewValue(tftypes.String, "sftp_1"), "service": tftypes.NewValue(tftypes.String, "maphook"),
			"slug": tftypes.NewValue(tftypes.String, nil), "label": tftypes.NewValue(tftypes.String, nil),
			"webhook_url": tftypes.NewValue(tftypes.String, nil), "output_format": tftypes.NewValue(tftypes.String, nil),
			"default_route_id": tftypes.NewValue(tftypes.String, nil), "allowed_cidrs": tftypes.NewValue(tftypes.List{ElementType: tftypes.String}, nil),
			"public_keys": tftypes.NewValue(tftypes.List{ElementType: tftypes.String}, nil), "sync_reject_invalid": tftypes.NewValue(tftypes.Bool, false),
			"hold_temp_files": tftypes.NewValue(tftypes.Bool, true), "reject_empty_files": tftypes.NewValue(tftypes.Bool, true),
			"password_auth_disabled": tftypes.NewValue(tftypes.Bool, false), "username": tftypes.NewValue(tftypes.String, nil),
			"sftp_host": tftypes.NewValue(tftypes.String, nil), "password": tftypes.NewValue(tftypes.String, nil),
			"webhook_secret": tftypes.NewValue(tftypes.String, nil),
		}),
	})
	if err != nil || len(inbRead.Diagnostics) > 0 {
		t.Fatalf("sftp_inbox Read failed: err=%v diags=%v", err, inbRead.Diagnostics)
	}
	inbVal, _ := inbRead.NewState.Unmarshal(inbType)
	var inbMap map[string]tftypes.Value
	_ = inbVal.As(&inbMap)
	var cidrs []tftypes.Value
	_ = inbMap["allowed_cidrs"].As(&cidrs)
	if len(cidrs) != 1 {
		t.Fatalf("expected hydrated allowed_cidrs on Read, got %v", cidrs)
	}
	inbPlan := map[string]tftypes.Value{}
	for k, v := range inbMap {
		inbPlan[k] = v
	}
	inbPlan["allowed_cidrs"] = tftypes.NewValue(tftypes.List{ElementType: tftypes.String}, nil)
	if _, err := proto.ApplyResourceChange(ctx, &tfprotov6.ApplyResourceChangeRequest{
		TypeName:     "isomerica_sftp_inbox",
		PriorState:   inbRead.NewState,
		PlannedState: toDyn(t, inbType, inbPlan),
	}); err != nil {
		t.Fatalf("sftp_inbox Update failed: %v", err)
	}
	if arr, ok := lastPatch["sftp_inbox"]["allowed_cidrs"].([]any); !ok || len(arr) != 0 {
		t.Fatalf("expected PATCH allowed_cidrs=[], got %#v", lastPatch["sftp_inbox"]["allowed_cidrs"])
	}

	// Read hydrates allowed_senders & Update clears removed allowed_senders on smtp_route.
	smtpType := objType(map[string]tftypes.Type{
		"id": tftypes.String, "service": tftypes.String, "name": tftypes.String, "webhook_url": tftypes.String,
		"output_format": tftypes.String, "allowed_senders": tftypes.List{ElementType: tftypes.String},
		"stitch_timelines": tftypes.Bool, "derived_events": tftypes.Bool, "enabled": tftypes.Bool,
		"email_address": tftypes.String, "webhook_secret": tftypes.String,
	})
	smtpRead, err := proto.ReadResource(ctx, &tfprotov6.ReadResourceRequest{
		TypeName: "isomerica_smtp_route",
		CurrentState: toDyn(t, smtpType, map[string]tftypes.Value{
			"id": tftypes.NewValue(tftypes.String, "rt_1"), "service": tftypes.NewValue(tftypes.String, "cargohook"),
			"name": tftypes.NewValue(tftypes.String, nil), "webhook_url": tftypes.NewValue(tftypes.String, "https://ops.example/w"),
			"output_format": tftypes.NewValue(tftypes.String, nil), "allowed_senders": tftypes.NewValue(tftypes.List{ElementType: tftypes.String}, nil),
			"stitch_timelines": tftypes.NewValue(tftypes.Bool, false), "derived_events": tftypes.NewValue(tftypes.Bool, false),
			"enabled": tftypes.NewValue(tftypes.Bool, true), "email_address": tftypes.NewValue(tftypes.String, nil),
			"webhook_secret": tftypes.NewValue(tftypes.String, nil),
		}),
	})
	if err != nil || len(smtpRead.Diagnostics) > 0 {
		t.Fatalf("smtp_route Read failed: err=%v diags=%v", err, smtpRead.Diagnostics)
	}
	smtpVal, _ := smtpRead.NewState.Unmarshal(smtpType)
	var smtpMap map[string]tftypes.Value
	_ = smtpVal.As(&smtpMap)
	var senders []tftypes.Value
	_ = smtpMap["allowed_senders"].As(&senders)
	if len(senders) != 1 {
		t.Fatalf("expected hydrated allowed_senders on Read, got %v", senders)
	}
	smtpPlan := map[string]tftypes.Value{}
	for k, v := range smtpMap {
		smtpPlan[k] = v
	}
	smtpPlan["allowed_senders"] = tftypes.NewValue(tftypes.List{ElementType: tftypes.String}, nil)
	if _, err := proto.ApplyResourceChange(ctx, &tfprotov6.ApplyResourceChangeRequest{
		TypeName:     "isomerica_smtp_route",
		PriorState:   smtpRead.NewState,
		PlannedState: toDyn(t, smtpType, smtpPlan),
	}); err != nil {
		t.Fatalf("smtp_route Update failed: %v", err)
	}
	if arr, ok := lastPatch["smtp_route"]["allowed_senders"].([]any); !ok || len(arr) != 0 {
		t.Fatalf("expected PATCH allowed_senders=[], got %#v", lastPatch["smtp_route"]["allowed_senders"])
	}
}

func TestProviderContractAgainstOpenAPISpecs(t *testing.T) {
	specsDir := filepath.Join("..", "..", "..", "isomerica-sdks", "specs")
	if _, err := os.Stat(specsDir); os.IsNotExist(err) {
		t.Skip("sibling isomerica-sdks/specs directory not present")
	}
	paramRe := regexp.MustCompile(`\{[^}]+\}`)
	norm := func(p string) string { return paramRe.ReplaceAllString(p, "{}") }
	hasOp := func(svc, method, wantPath string) {
		t.Helper()
		raw, err := os.ReadFile(filepath.Join(specsDir, svc+".openapi.json"))
		if err != nil {
			t.Fatalf("read spec %s: %v", svc, err)
		}
		var doc struct {
			Paths map[string]map[string]any `json:"paths"`
		}
		if err := json.Unmarshal(raw, &doc); err != nil {
			t.Fatalf("parse spec %s: %v", svc, err)
		}
		wantNorm := norm(wantPath)
		for p, item := range doc.Paths {
			if norm(p) == wantNorm {
				if _, ok := item[strings.ToLower(method)]; ok {
					return
				}
			}
		}
		t.Errorf("contract mismatch: %s %s %s missing in %s.openapi.json", svc, method, wantPath, svc)
	}

	for _, svc := range []string{"sievehook", "maphook", "joinhook", "spoolhook"} {
		hasOp(svc, "GET", "/v1/suite/status")
		hasOp(svc, "GET", serviceUsageEndpoint(svc))
		wMethod, wPath, _ := spendCapWriteEndpoint(svc)
		hasOp(svc, wMethod, wPath)
		hasOp(svc, "GET", spendCapReadEndpoint(svc))
	}
	hasOp("zughook", "GET", serviceUsageEndpoint("zughook"))
	zwMethod, zwPath, _ := spendCapWriteEndpoint("zughook")
	hasOp("zughook", zwMethod, zwPath)
	hasOp("zughook", "GET", spendCapReadEndpoint("zughook"))

	for _, svc := range []string{"as2hook", "x12hook", "cargohook", "edifacthook", "gpshook", "ledeshook", "ocpphook", "cxmlhook", "xerhook", "record88", "epcishook", "railhook"} {
		hasOp(svc, "GET", serviceUsageEndpoint(svc))
		wMethod, wPath, _ := spendCapWriteEndpoint(svc)
		hasOp(svc, wMethod, wPath)
		hasOp(svc, "GET", spendCapReadEndpoint(svc))
	}
	for _, svc := range []string{"sievehook", "maphook", "cargohook", "edifacthook", "ledeshook", "xerhook", "cxmlhook", "gpshook", "ocpphook"} {
		hasOp(svc, "POST", "/v1/routes")
		hasOp(svc, "GET", "/v1/routes/{id}")
		hasOp(svc, "PATCH", "/v1/routes/{id}")
		hasOp(svc, "DELETE", "/v1/routes/{id}")
	}
	for _, m := range []string{"POST", "GET", "PATCH", "DELETE"} {
		p := "/v1/queues"
		if m != "POST" {
			p = "/v1/queues/{id}"
		}
		hasOp("spoolhook", m, p)
	}
	for _, m := range []string{"POST", "GET", "PATCH", "DELETE"} {
		p := "/v1/barriers"
		if m != "POST" {
			p = "/v1/barriers/{id}"
		}
		hasOp("joinhook", m, p)
	}
	for _, m := range []string{"PUT", "GET", "DELETE"} {
		hasOp("maphook", m, "/v1/dictionaries/{name}")
	}
	for _, svc := range []string{"maphook", "cargohook", "edifacthook", "x12hook", "ledeshook", "xerhook", "record88", "zughook"} {
		hasOp(svc, "POST", "/v1/sftp/inboxes")
		hasOp(svc, "GET", "/v1/sftp/inboxes/{id}")
		hasOp(svc, "PATCH", "/v1/sftp/inboxes/{id}")
		hasOp(svc, "DELETE", "/v1/sftp/inboxes/{id}")
	}
}
