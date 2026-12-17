package mcpserver

import (
	"sort"
	"strings"
	"testing"
)

func TestCheckupRouteActions(t *testing.T) {
	// run: 缺省 / 指定 mode+layers
	m, body, err := checkupRoute(checkupArgs{Action: "run"})
	if err != nil || m.Method != "POST" || m.PathTemplate != "/api/checkup/run" || len(body) != 0 {
		t.Fatalf("run 缺省路由不对: %+v %v %v", m, body, err)
	}
	m, body, err = checkupRoute(checkupArgs{Action: "RUN", Mode: "write", Layer: "L3"})
	if err != nil || body["mode"] != "write" || len(body["layers"].([]string)) != 1 || body["layers"].([]string)[0] != "L3" {
		t.Fatalf("run 带参路由不对: %+v %v %v", m, body, err)
	}
	// status 必填 id
	if _, _, err := checkupRoute(checkupArgs{Action: "status"}); err == nil || !strings.Contains(err.Error(), "需要 id") {
		t.Fatalf("status 缺 id 应报错: %v", err)
	}
	m, body, err = checkupRoute(checkupArgs{Action: "status", ID: "20261217-1"})
	if err != nil || m.PathTemplate != "/api/checkup/status/{id}" || len(m.PathParams) != 1 || body["id"] != "20261217-1" {
		t.Fatalf("status 路由不对: %+v %v %v", m, body, err)
	}
	// report 缺省 latest / 带 id 指定 run
	m, _, _ = checkupRoute(checkupArgs{Action: "report"})
	if m.PathTemplate != "/api/checkup/latest" {
		t.Fatalf("report 缺省应 latest: %+v", m)
	}
	m, _, _ = checkupRoute(checkupArgs{Action: "report", ID: "r1"})
	if m.PathTemplate != "/api/checkup/run/{id}" {
		t.Fatalf("report 带 id 应 run/:id: %+v", m)
	}
	// matrix
	m, _, _ = checkupRoute(checkupArgs{Action: "matrix"})
	if m.PathTemplate != "/api/checkup/matrix" {
		t.Fatalf("matrix 路由不对: %+v", m)
	}
	// acceptance
	m, body, _ = checkupRoute(checkupArgs{Action: "acceptance", DatasetID: "0123456789abcdef"})
	if m.PathTemplate != "/api/checkup/acceptance" || body["datasetId"] != "0123456789abcdef" {
		t.Fatalf("acceptance 路由不对: %+v %v", m, body)
	}
	// diff
	m, body, _ = checkupRoute(checkupArgs{Action: "diff", From: "a", To: "b"})
	if m.Method != "GET" || m.PathTemplate != "/api/checkup/diff" || body["from"] != "a" || body["to"] != "b" {
		t.Fatalf("diff 路由不对: %+v %v", m, body)
	}
	q := append([]string{}, m.QueryParams...)
	sort.Strings(q)
	if strings.Join(q, ",") != "from,to" {
		t.Fatalf("diff QueryParams=%v", m.QueryParams)
	}
	// cases 列表 / 带 id 运行
	m, _, _ = checkupRoute(checkupArgs{Action: "cases"})
	if m.PathTemplate != "/api/checkup/cases" {
		t.Fatalf("cases 列表路由不对: %+v", m)
	}
	m, body, _ = checkupRoute(checkupArgs{Action: "cases", ID: "case.idl.metadata", Mode: "readonly"})
	if m.Method != "POST" || m.PathTemplate != "/api/checkup/cases/{id}/run" || body["mode"] != "readonly" {
		t.Fatalf("cases 运行路由不对: %+v %v", m, body)
	}
	// trend
	m, _, _ = checkupRoute(checkupArgs{Action: "trend"})
	if m.PathTemplate != "/api/checkup/trend" {
		t.Fatalf("trend 路由不对: %+v", m)
	}
}

func TestCheckupRouteUnknownAction(t *testing.T) {
	_, _, err := checkupRoute(checkupArgs{Action: "alert"})
	if err == nil {
		t.Fatalf("未知 action 应报错")
	}
	for _, want := range []string{"run", "status", "report", "matrix", "acceptance", "diff", "cases", "trend"} {
		if !strings.Contains(err.Error(), want) {
			t.Fatalf("未知 action 错误应列出 %q: %v", want, err)
		}
	}
}
