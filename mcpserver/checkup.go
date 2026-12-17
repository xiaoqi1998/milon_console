package mcpserver

// checkup.go —— Milon MCP 的「体检中心」路由工具（1 个，2026-12-17）。
//
// 工具名 checkup，单个入口按 action 路由到本服务 REST /api/checkup/*：
//   run        触发一次体检（POST /api/checkup/run；mode 缺省 readonly，layers 可选）
//   status     查某次运行状态/汇总（GET /api/checkup/status/:id）
//   report     取某次运行完整报告（GET /api/checkup/run/:id；id 缺省取最新 /latest）
//   matrix     字段级对账矩阵 + 盲区声明（GET /api/checkup/matrix）
//   acceptance 一键验收报告（POST /api/checkup/acceptance；datasetId 可选）
//   diff       任选两份快照 diff（GET /api/checkup/diff?from&to）
//   cases      列出场景用例（GET /api/checkup/cases）；带 id 则运行该用例（POST /cases/:id/run）
//   trend      历史趋势（GET /api/checkup/trend）

import (
	"fmt"
	"strings"
)

// checkupArgs 镜像 REST 路由参数；未用到的字段保持零值。
type checkupArgs struct {
	Action    string   `json:"action" jsonschema:"必填：run 触发体检 / status 查运行状态(需 id) / report 取完整报告(id 缺省取最新) / matrix 字段级对账矩阵与盲区声明 / acceptance 一键验收报告 / diff 两份快照对比 / cases 列出或运行用例(带 id 运行) / trend 历史趋势"`
	ID        string   `json:"id,omitempty" jsonschema:"可选：体力 runId（status/report 用）或用例 id（cases 带 id 则运行该用例）"`
	Layer     string   `json:"layer,omitempty" jsonschema:"可选：只跑指定层（L0-L5，等价于 layers 单元素）"`
	Status    string   `json:"status,omitempty" jsonschema:"可选：按状态过滤（预留）"`
	DatasetID string   `json:"datasetId,omitempty" jsonschema:"可选：验收报告目标数据集 id（缺省取最新已登记数据集）"`
	Mode      string   `json:"mode,omitempty" jsonschema:"可选：readonly（缺省）或 write（写检查/写用例须显式传 write）"`
	From      string   `json:"from,omitempty" jsonschema:"可选：diff 旧快照 runId（缺省取最新两份中较早者）"`
	To        string   `json:"to,omitempty" jsonschema:"可选：diff 新快照 runId（缺省取最新一份）"`
	Layers    []string `json:"layers,omitempty" jsonschema:"可选：体检层列表，如 [\"L0\",\"L1\",\"L2\"]；缺省全部已注册层"`
}

func checkupRoute(a checkupArgs) (RESTMapping, map[string]any, error) {
	action := strings.ToLower(strings.TrimSpace(a.Action))
	id := strings.TrimSpace(a.ID)
	body := map[string]any{}
	switch action {
	case "run":
		if strings.TrimSpace(a.Mode) != "" {
			body["mode"] = strings.TrimSpace(a.Mode)
		}
		if len(a.Layers) > 0 {
			body["layers"] = a.Layers
		} else if strings.TrimSpace(a.Layer) != "" {
			body["layers"] = []string{strings.TrimSpace(a.Layer)}
		}
		return RESTMapping{Method: "POST", PathTemplate: "/api/checkup/run"}, body, nil
	case "status":
		if id == "" {
			return RESTMapping{}, nil, fmt.Errorf("status 需要 id（体检 runId）")
		}
		return RESTMapping{Method: "GET", PathTemplate: "/api/checkup/status/{id}", PathParams: []string{"id"}}, map[string]any{"id": id}, nil
	case "report":
		if id == "" {
			return RESTMapping{Method: "GET", PathTemplate: "/api/checkup/latest"}, body, nil
		}
		return RESTMapping{Method: "GET", PathTemplate: "/api/checkup/run/{id}", PathParams: []string{"id"}}, map[string]any{"id": id}, nil
	case "matrix":
		return RESTMapping{Method: "GET", PathTemplate: "/api/checkup/matrix"}, body, nil
	case "acceptance":
		if strings.TrimSpace(a.DatasetID) != "" {
			body["datasetId"] = strings.TrimSpace(a.DatasetID)
		}
		return RESTMapping{Method: "POST", PathTemplate: "/api/checkup/acceptance"}, body, nil
	case "diff":
		if strings.TrimSpace(a.From) != "" {
			body["from"] = strings.TrimSpace(a.From)
		}
		if strings.TrimSpace(a.To) != "" {
			body["to"] = strings.TrimSpace(a.To)
		}
		return RESTMapping{Method: "GET", PathTemplate: "/api/checkup/diff", QueryParams: []string{"from", "to"}}, body, nil
	case "cases":
		if id != "" {
			body["id"] = id
			if strings.TrimSpace(a.Mode) != "" {
				body["mode"] = strings.TrimSpace(a.Mode)
			}
			return RESTMapping{Method: "POST", PathTemplate: "/api/checkup/cases/{id}/run", PathParams: []string{"id"}}, body, nil
		}
		return RESTMapping{Method: "GET", PathTemplate: "/api/checkup/cases"}, body, nil
	case "trend":
		return RESTMapping{Method: "GET", PathTemplate: "/api/checkup/trend", QueryParams: []string{"limit"}}, map[string]any{"limit": "30"}, nil
	}
	return RESTMapping{}, nil, fmt.Errorf("未知 action %q；可用：run / status / report / matrix / acceptance / diff / cases / trend", a.Action)
}
