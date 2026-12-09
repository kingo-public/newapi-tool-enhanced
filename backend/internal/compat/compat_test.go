package compat

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

// TestProbeUpstreamEnvelope 校验 new-api /api/status 的 {success,data} 包装解析。
func TestProbeUpstreamEnvelope(t *testing.T) {
	InvalidateUpstream()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/status" {
			t.Errorf("unexpected path: %s", r.URL.Path)
		}
		_ = json.NewEncoder(w).Encode(map[string]interface{}{
			"success": true,
			"data": map[string]interface{}{
				"version":     "v1.0.0-rc.52",
				"system_name": "New API",
				"start_time":  int64(1700000000),
			},
		})
	}))
	defer srv.Close()

	up := ProbeUpstream(srv.URL+"/", 3*time.Second)
	if !up.Configured || !up.Reachable {
		t.Fatalf("expected reachable, got %+v", up)
	}
	if up.Version != "v1.0.0-rc.52" {
		t.Errorf("version = %q, want v1.0.0-rc.52", up.Version)
	}
	if up.SystemName != "New API" {
		t.Errorf("system_name = %q", up.SystemName)
	}
	if up.StartTime != 1700000000 {
		t.Errorf("start_time = %d", up.StartTime)
	}
}

// TestProbeUpstreamFlatPayload 兼容部分反代直接返回 data 本身的情况。
func TestProbeUpstreamFlatPayload(t *testing.T) {
	InvalidateUpstream()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]interface{}{
			"version":     "v0.9.8",
			"system_name": "legacy",
		})
	}))
	defer srv.Close()

	up := ProbeUpstream(srv.URL, 3*time.Second)
	if !up.Reachable || up.Version != "v0.9.8" {
		t.Fatalf("unexpected: %+v", up)
	}
}

// TestProbeUpstreamUnreachable 不可达时返回错误而不是 panic。
func TestProbeUpstreamUnreachable(t *testing.T) {
	InvalidateUpstream()
	up := ProbeUpstream("http://127.0.0.1:1", 500*time.Millisecond)
	if !up.Configured {
		t.Fatal("expected configured")
	}
	if up.Reachable {
		t.Fatal("expected unreachable")
	}
	if up.Error == "" {
		t.Fatal("expected error message")
	}
}

// TestProbeUpstreamNotConfigured 未配置时不应发起请求。
func TestProbeUpstreamNotConfigured(t *testing.T) {
	InvalidateUpstream()
	up := ProbeUpstream("", time.Second)
	if up.Configured {
		t.Fatal("expected not configured")
	}
	if up.Reachable || up.Error != "" {
		t.Fatalf("unexpected: %+v", up)
	}
}

// TestSchemaHelpers 校验 HasTable/HasColumn/ColumnType/HasAll。
func TestSchemaHelpers(t *testing.T) {
	s := &Schema{
		Tables:  map[string]bool{"logs": true},
		Columns: map[string]map[string]bool{"logs": {"request_id": true}},
		ColumnTypes: map[string]map[string]string{
			"logs": {"request_id": "varchar"},
		},
	}
	if !s.HasTable("logs") || s.HasTable("users") {
		t.Error("HasTable wrong")
	}
	if !s.HasColumn("logs", "request_id") || s.HasColumn("logs", "channel_name") {
		t.Error("HasColumn wrong")
	}
	if s.ColumnType("logs", "request_id") != "varchar" {
		t.Error("ColumnType wrong")
	}
	if !s.HasAll("logs") || s.HasAll("logs", "users") {
		t.Error("HasAll wrong")
	}
	if !s.HasColumns([2]string{"logs", "request_id"}) {
		t.Error("HasColumns wrong")
	}
	var nilSchema *Schema
	if nilSchema.HasTable("logs") || nilSchema.HasColumn("logs", "request_id") {
		t.Error("nil schema should be empty")
	}
}
