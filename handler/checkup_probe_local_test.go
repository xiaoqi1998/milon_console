package handler

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestProbeLocalEndpointsInjected(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/chain-head":
			http.Error(w, "down", http.StatusInternalServerError)
		case "/api/version":
			_, _ = w.Write([]byte(`not-json`))
		default:
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"success":true,"data":{}}`))
		}
	}))
	defer srv.Close()
	t.Setenv("CHECKUP_LOCAL_BASE", srv.URL)

	items := probeLocalEndpoints(context.Background())
	if len(items) != len(checkupLocalProbePaths) {
		t.Fatalf("items = %d, want %d", len(items), len(checkupLocalProbePaths))
	}
	byID := map[string]CheckupItem{}
	for _, it := range items {
		byID[it.ID] = it
	}
	if it := byID["L1.local./api/chain-head"]; it.Status != CheckupStatusFail || it.Category != CheckupCatAPIError {
		t.Errorf("chain-head 500 应 fail/api_error: %+v", it)
	}
	if it := byID["L1.local./api/version"]; it.Status != CheckupStatusWarn {
		t.Errorf("非 JSON 响应应 warn: %+v", it)
	}
	if it := byID["L1.local./api/health"]; it.Status != CheckupStatusPass {
		t.Errorf("health 应 pass: %+v", it)
	}
	if it := byID["L1.local./api/idl/apps"]; it.Status != CheckupStatusPass {
		t.Errorf("idl/apps 应 pass: %+v", it)
	}
}

func TestProbeMCPToolsInjected(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"success":true,"data":[` +
			`{"name":"a","description":"desc a","group":"g"},` +
			`{"name":"b","description":"","group":"g"}]}`))
	}))
	defer srv.Close()
	t.Setenv("CHECKUP_LOCAL_BASE", srv.URL)
	old := checkupExpectMCPTools
	defer func() { checkupExpectMCPTools = old }()

	checkupExpectMCPTools = 2
	items := probeMCPTools(context.Background())
	if len(items) != 2 {
		t.Fatalf("items = %d, want 2", len(items))
	}
	if items[0].Status != CheckupStatusPass {
		t.Errorf("清单数量一致应 pass: %+v", items[0])
	}
	if items[1].Status != CheckupStatusWarn || !strings.Contains(items[1].Conclusion, "b") {
		t.Errorf("缺 description 的工具应 warn 并点名 b: %+v", items[1])
	}

	checkupExpectMCPTools = 3
	items = probeMCPTools(context.Background())
	if items[0].Status != CheckupStatusWarn {
		t.Errorf("数量不一致应 warn: %+v", items[0])
	}
}

func TestProbeMCPToolsBadEnvelope(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"success":false,"data":[]}`))
	}))
	defer srv.Close()
	t.Setenv("CHECKUP_LOCAL_BASE", srv.URL)
	items := probeMCPTools(context.Background())
	if items[0].Status != CheckupStatusFail || items[0].Category != CheckupCatAPIError {
		t.Errorf("success=false 应 fail/api_error: %+v", items[0])
	}
	if items[1].Status != CheckupStatusSkip {
		t.Errorf("清单不可用时描述检查应 skip: %+v", items[1])
	}
}
