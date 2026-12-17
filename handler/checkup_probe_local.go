package handler

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"strings"
	"time"
)

// ==================== 体检中心:L1 本地端点与 MCP 冒烟 ====================
// 只选无副作用的只读本地端点(不选会触发链重置清理或写状态的端点)。
// 基址 CHECKUP_LOCAL_BASE 可覆盖(测试用 httptest 注入);否则默认
// http://127.0.0.1:<SERVER_PORT|PORT|8080>。

var checkupLocalHTTPClient = &http.Client{Timeout: 6 * time.Second}

// checkupLocalProbePaths 本地只读冒烟端点。
var checkupLocalProbePaths = []string{
	"/api/health",
	"/api/version",
	"/api/chain-head",
	"/api/network/current",
	"/api/idl/apps",
}

// checkupExpectMCPTools 期望的 MCP 工具数量(与 mcpserver wantToolCount 同步;T19 后为 60)。
var checkupExpectMCPTools = 59

func checkupLocalBase() string {
	if v := strings.TrimSpace(os.Getenv("CHECKUP_LOCAL_BASE")); v != "" {
		return strings.TrimRight(v, "/")
	}
	port := strings.TrimSpace(os.Getenv("SERVER_PORT"))
	if port == "" {
		port = strings.TrimSpace(os.Getenv("PORT"))
	}
	if port == "" {
		port = "8080"
	}
	return "http://127.0.0.1:" + port
}

// probeLocalEndpoints 探测本地只读端点:HTTP 200 且响应是合法 JSON → pass。
func probeLocalEndpoints(ctx context.Context) []CheckupItem {
	base := checkupLocalBase()
	items := make([]CheckupItem, 0, len(checkupLocalProbePaths))
	for _, p := range checkupLocalProbePaths {
		it := CheckupItem{
			ID:    "L1.local." + p,
			Layer: "L1",
			Group: "local",
			Title: "本地 " + p,
		}
		pctx, cancel := context.WithTimeout(ctx, 6*time.Second)
		start := time.Now()
		req, err := http.NewRequestWithContext(pctx, http.MethodGet, base+p, nil)
		if err != nil {
			cancel()
			it.Status = CheckupStatusFail
			it.Category = CheckupCatAPIError
			it.Conclusion = "构造请求失败: " + err.Error()
			items = append(items, it)
			continue
		}
		resp, derr := checkupLocalHTTPClient.Do(req)
		latency := time.Since(start).Milliseconds()
		if derr != nil {
			cancel()
			it.Status = CheckupStatusFail
			it.Category = CheckupCatAPIError
			it.Conclusion = "请求失败: " + derr.Error()
			it.Evidence = map[string]any{"path": p, "base": base, "latencyMs": latency}
			items = append(items, it)
			continue
		}
		body, rerr := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
		resp.Body.Close()
		cancel()
		it.Evidence = map[string]any{"path": p, "base": base, "httpStatus": resp.StatusCode, "latencyMs": latency}
		switch {
		case rerr != nil:
			it.Status = CheckupStatusFail
			it.Category = CheckupCatAPIError
			it.Conclusion = "读取响应失败: " + rerr.Error()
		case resp.StatusCode != http.StatusOK:
			it.Status = CheckupStatusFail
			it.Category = CheckupCatAPIError
			it.Conclusion = "HTTP " + itoaInt(resp.StatusCode)
		case !json.Valid(body):
			it.Status = CheckupStatusWarn
			it.Category = CheckupCatAPIError
			it.Conclusion = "响应不是合法 JSON"
		default:
			it.Status = CheckupStatusPass
			it.Conclusion = "正常"
		}
		items = append(items, it)
	}
	return items
}

func itoaInt(v int) string {
	if v == 0 {
		return "0"
	}
	neg := v < 0
	if neg {
		v = -v
	}
	var buf [20]byte
	i := len(buf)
	for v > 0 {
		i--
		buf[i] = byte('0' + v%10)
		v /= 10
	}
	if neg {
		i--
		buf[i] = '-'
	}
	return string(buf[i:])
}

// parseMCPToolList 解析 /api/mcp/tools 的响应(统一信封 {success,data:[ToolInfo]})。
func parseMCPToolList(body []byte) (names []string, missingDesc []string, err error) {
	var env struct {
		Success bool `json:"success"`
		Data    []struct {
			Name        string `json:"name"`
			Description string `json:"description"`
			Group       string `json:"group"`
		} `json:"data"`
	}
	if jerr := json.Unmarshal(body, &env); jerr != nil {
		return nil, nil, jerr
	}
	if !env.Success {
		return nil, nil, errCheckupMCPNotSuccess
	}
	for _, t := range env.Data {
		names = append(names, t.Name)
		if strings.TrimSpace(t.Description) == "" {
			missingDesc = append(missingDesc, t.Name)
		}
	}
	return names, missingDesc, nil
}

var errCheckupMCPNotSuccess = &checkupSimpleError{"mcp tools 响应 success=false"}

type checkupSimpleError struct{ msg string }

func (e *checkupSimpleError) Error() string { return e.msg }

// probeMCPTools MCP 工具清单冒烟:数量与期望一致、每个工具都有 description。
func probeMCPTools(ctx context.Context) []CheckupItem {
	base := checkupLocalBase()
	listItem := CheckupItem{ID: "L1.mcp.list", Layer: "L1", Group: "mcp", Title: "MCP 工具清单"}
	schemaItem := CheckupItem{ID: "L1.mcp.schema", Layer: "L1", Group: "mcp", Title: "MCP 工具描述完整性"}

	pctx, cancel := context.WithTimeout(ctx, 6*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(pctx, http.MethodGet, base+"/api/mcp/tools", nil)
	if err != nil {
		listItem.Status, listItem.Category, listItem.Conclusion = CheckupStatusFail, CheckupCatAPIError, "构造请求失败: "+err.Error()
		schemaItem.Status, schemaItem.Category, schemaItem.Conclusion = CheckupStatusSkip, "", "清单不可用"
		return []CheckupItem{listItem, schemaItem}
	}
	start := time.Now()
	resp, derr := checkupLocalHTTPClient.Do(req)
	latency := time.Since(start).Milliseconds()
	if derr != nil {
		listItem.Status, listItem.Category, listItem.Conclusion = CheckupStatusFail, CheckupCatAPIError, "请求失败: "+derr.Error()
		schemaItem.Status, schemaItem.Category, schemaItem.Conclusion = CheckupStatusSkip, "", "清单不可用"
		return []CheckupItem{listItem, schemaItem}
	}
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	resp.Body.Close()
	names, missingDesc, perr := parseMCPToolList(body)
	if resp.StatusCode != http.StatusOK || perr != nil {
		msg := perr
		if msg == nil {
			msg = &checkupSimpleError{"HTTP " + itoaInt(resp.StatusCode)}
		}
		listItem.Status, listItem.Category, listItem.Conclusion = CheckupStatusFail, CheckupCatAPIError, "读取 MCP 清单失败: "+msg.Error()
		listItem.Evidence = map[string]any{"httpStatus": resp.StatusCode, "latencyMs": latency}
		schemaItem.Status, schemaItem.Category, schemaItem.Conclusion = CheckupStatusSkip, "", "清单不可用"
		return []CheckupItem{listItem, schemaItem}
	}

	listItem.Evidence = map[string]any{"count": len(names), "expect": checkupExpectMCPTools, "latencyMs": latency}
	if checkupExpectMCPTools > 0 && len(names) != checkupExpectMCPTools {
		listItem.Status = CheckupStatusWarn
		listItem.Category = CheckupCatConfig
		listItem.Conclusion = "工具数 " + itoaInt(len(names)) + ",期望 " + itoaInt(checkupExpectMCPTools) + "(可能增删了工具)"
	} else {
		listItem.Status = CheckupStatusPass
		listItem.Conclusion = "共 " + itoaInt(len(names)) + " 个工具"
	}

	schemaItem.Evidence = map[string]any{"count": len(names), "missingDescription": missingDesc}
	if len(missingDesc) > 0 {
		schemaItem.Status = CheckupStatusWarn
		schemaItem.Category = CheckupCatConfig
		schemaItem.Conclusion = itoaInt(len(missingDesc)) + " 个工具缺少 description: " + strings.Join(missingDesc, ",")
	} else {
		schemaItem.Status = CheckupStatusPass
		schemaItem.Conclusion = "全部工具带 description"
	}
	return []CheckupItem{listItem, schemaItem}
}
