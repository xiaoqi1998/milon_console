package handler

// ==================== 体检中心:一键验收报告 ====================
// POST /api/checkup/acceptance {datasetId?}
// 复用 L2 三方对账 + L3 业务不变量 + L1 接口抽样,输出 {summary,sections,markdown}。
// markdown 为可复制文本,含「数据集 / 链上 / 索引」三列对账表。

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"sort"
	"strings"

	"milon-api-server/middleware"
	"milon-api-server/types"

	"github.com/gin-gonic/gin"
)

type checkupAcceptanceReq struct {
	DatasetID string `json:"datasetId"`
}

// checkupAcceptanceRow 验收表格一行(对账/不变量/接口)。
type checkupAcceptanceRow struct {
	Object     string `json:"object"`
	Dataset    string `json:"dataset"`
	Onchain    string `json:"onchain"`
	Index      string `json:"index"`
	Status     string `json:"status"`
	Category   string `json:"category,omitempty"`
	Conclusion string `json:"conclusion,omitempty"`
}

type checkupAcceptanceSection struct {
	Key    string                 `json:"key"`
	Title  string                 `json:"title"`
	Rows   []checkupAcceptanceRow `json:"rows"`
	Counts map[string]int         `json:"counts"`
}

// pickCheckupAcceptanceDataset 解析目标数据集:显式 id 须已登记或存在账号本快照;
// 缺省取登记表中最新的一个;完全没有数据集时返回带提示的错误。
func pickCheckupAcceptanceDataset(explicit string) (string, string, error) {
	reg := loadSeedDatasetRegistry(seedDatasetRegistryPath)
	explicit = strings.TrimSpace(explicit)
	if explicit != "" {
		if !seedValidDatasetID(explicit) {
			return "", "", fmt.Errorf("datasetId 非法(须为 16 位小写 hex)")
		}
		meta, ok := reg[explicit]
		if !ok {
			if snap := loadAccountSnapshot(seedAccountBookDir, explicit); len(snap) > 0 {
				return explicit, explicit, nil
			}
			return "", "", fmt.Errorf("数据集 %s 不存在: 请先用该数据集播种,或从列表中选择已登记的数据集", explicit)
		}
		label := explicit
		if meta.SeedPhrase != "" {
			label = explicit + " (" + checkupTruncateText(meta.SeedPhrase, 16) + ")"
		}
		return explicit, label, nil
	}
	if len(reg) == 0 {
		// 没有登记表时兜底看是否有账号本快照目录
		return "", "", fmt.Errorf("尚无可用数据集: 请先运行播种任务,或在请求中传入 datasetId")
	}
	ids := make([]string, 0, len(reg))
	for id := range reg {
		ids = append(ids, id)
	}
	sort.Slice(ids, func(i, j int) bool {
		ci, cj := reg[ids[i]].CreatedAt, reg[ids[j]].CreatedAt
		if ci != cj {
			return ci > cj
		}
		return ids[i] > ids[j]
	})
	id := ids[0]
	label := id
	if reg[id].SeedPhrase != "" {
		label = id + " (" + checkupTruncateText(reg[id].SeedPhrase, 16) + ")"
	}
	return id, label, nil
}

func checkupTruncateText(s string, max int) string {
	r := []rune(s)
	if max <= 0 || len(r) <= max {
		return s
	}
	return string(r[:max]) + "…"
}

func checkupAcceptanceCell(v any) string {
	if v == nil {
		return "—"
	}
	s := strings.TrimSpace(checkupScalarText(v))
	if s == "" {
		if raw, err := json.Marshal(v); err == nil {
			s = string(raw)
		}
	}
	if s == "" {
		return "—"
	}
	s = strings.ReplaceAll(s, "|", "\\|")
	s = strings.ReplaceAll(s, "\n", " ")
	if len([]rune(s)) > 80 {
		s = string([]rune(s)[:80]) + "…"
	}
	return s
}

func checkupAcceptanceTargetLabel(it CheckupItem) string {
	if it.Target != nil {
		k, _ := it.Target["kind"].(string)
		a, _ := it.Target["address"].(string)
		if k != "" && a != "" {
			return k + ":" + a
		}
		if a != "" {
			return a
		}
		if k != "" {
			return k
		}
	}
	if it.Evidence != nil {
		if obj, _ := it.Evidence["object"].(string); obj != "" {
			if f, _ := it.Evidence["field"].(string); f != "" {
				return obj + "." + f
			}
			return obj
		}
	}
	return it.ID
}

func checkupAcceptanceCounts(rows []checkupAcceptanceRow) map[string]int {
	c := map[string]int{"total": len(rows), "pass": 0, "warn": 0, "fail": 0, "skip": 0}
	for _, r := range rows {
		switch r.Status {
		case CheckupStatusPass:
			c["pass"]++
		case CheckupStatusWarn:
			c["warn"]++
		case CheckupStatusFail:
			c["fail"]++
		default:
			c["skip"]++
		}
	}
	return c
}

// buildCheckupAcceptanceRows 把检查项转成验收表格行(L2 行带 数据集 / 链上 / 索引 三列)。
func buildCheckupAcceptanceRows(items []CheckupItem, knownAccounts map[string]bool) []checkupAcceptanceRow {
	rows := make([]checkupAcceptanceRow, 0, len(items))
	for _, it := range items {
		row := checkupAcceptanceRow{
			Object:     checkupAcceptanceTargetLabel(it),
			Status:     it.Status,
			Category:   it.Category,
			Conclusion: it.Conclusion,
		}
		if it.Evidence != nil {
			row.Onchain = checkupAcceptanceCell(it.Evidence["onchain"])
			row.Index = checkupAcceptanceCell(it.Evidence["index"])
			local := it.Evidence["local"]
			if local == nil {
				// 账号类对象:数据集侧以「账号本是否登记该地址」体现
				if it.Target != nil && it.Target["kind"] == "account" {
					if addr, _ := it.Target["address"].(string); addr != "" && knownAccounts[strings.ToLower(addr)] {
						local = "账号本已登记"
					}
				}
			}
			row.Dataset = checkupAcceptanceCell(local)
		}
		rows = append(rows, row)
	}
	return rows
}

// buildCheckupAcceptanceMarkdown 生成可复制验收报告(含「数据集 / 链上 / 索引」三列)。
func buildCheckupAcceptanceMarkdown(datasetLabel, datasetID string, summary map[string]any, sections []checkupAcceptanceSection) string {
	var b strings.Builder
	b.WriteString("# Milon 体检验收报告\n\n")
	fmt.Fprintf(&b, "- 数据集: `%s`\n", datasetID)
	if datasetLabel != "" && datasetLabel != datasetID {
		fmt.Fprintf(&b, "- 数据集名称: %s\n", datasetLabel)
	}
	fmt.Fprintf(&b, "- 生成时间: %d\n", checkupNow())
	fmt.Fprintf(&b, "- 汇总: 通过 %v / 警告 %v / 失败 %v / 跳过 %v / 盲区 %v / 总计 %v / 健康度 %v\n\n",
		summary["pass"], summary["warn"], summary["fail"], summary["skip"], summary["blind"], summary["total"], summary["health"])
	for _, sec := range sections {
		fmt.Fprintf(&b, "## %s(%d)\n\n", sec.Title, sec.Counts["total"])
		if len(sec.Rows) == 0 {
			b.WriteString("_(无检查项)_\n\n")
			continue
		}
		if sec.Key == "reconcile" {
			b.WriteString("| 对象 | 数据集 | 链上 | 索引 | 结果 | 结论 |\n")
			b.WriteString("| --- | --- | --- | --- | --- | --- |\n")
			for _, r := range sec.Rows {
				fmt.Fprintf(&b, "| %s | %s | %s | %s | %s | %s |\n",
					r.Object, r.Dataset, r.Onchain, r.Index, r.Status, r.Conclusion)
			}
		} else {
			b.WriteString("| 对象 | 结果 | 分类 | 结论 |\n")
			b.WriteString("| --- | --- | --- | --- |\n")
			for _, r := range sec.Rows {
				fmt.Fprintf(&b, "| %s | %s | %s | %s |\n", r.Object, r.Status, r.Category, r.Conclusion)
			}
		}
		b.WriteString("\n")
	}
	return b.String()
}

// checkupAcceptanceRunLayer 安全执行一个已注册层(测试可替换)。
var checkupAcceptanceRunLayer = func(cc *checkupCtx, code string) []CheckupItem {
	def := getCheckupLayer(code)
	if def == nil {
		return nil
	}
	return runCheckupLayerSafe(cc, def)
}

// CheckupAcceptance POST /api/checkup/acceptance
func (h *CheckupHandler) CheckupAcceptance(c *gin.Context) {
	var req checkupAcceptanceReq
	if err := c.ShouldBindJSON(&req); err != nil && !errors.Is(err, io.EOF) {
		c.JSON(400, types.ErrorResponse(types.ERR_INVALID_PARAMETER, "invalid request body", err.Error()))
		return
	}
	datasetID, datasetLabel, err := pickCheckupAcceptanceDataset(req.DatasetID)
	if err != nil {
		c.JSON(400, types.ErrorResponse(types.ERR_INVALID_PARAMETER, err.Error(), gin.H{"hint": "先运行播种任务生成数据集,或传入有效 datasetId"}))
		return
	}
	accounts := loadAccountSnapshot(seedAccountBookDir, datasetID)
	known := map[string]bool{}
	for _, a := range accounts {
		if a.Address != "" {
			known[strings.ToLower(a.Address)] = true
		}
	}
	cc := &checkupCtx{
		Ctx: context.Background(), MC: middleware.ClientFrom(c), NM: h.nm,
		Network: middleware.NetworkNameFrom(c), Mode: CheckupModeReadonly,
		RunID: "acceptance-" + datasetID,
	}

	reconcileItems := checkupAcceptanceRunLayer(cc, "L2")
	invariantItems := checkupAcceptanceRunLayer(cc, "L3")
	probeItems := checkupAcceptanceRunLayer(cc, "L1")
	// L1 抽样:最多取 10 项,优先展示 fail/warn
	sampled := make([]CheckupItem, 0, 10)
	for _, want := range []string{CheckupStatusFail, CheckupStatusWarn} {
		for _, it := range probeItems {
			if it.Status == want && len(sampled) < 10 {
				sampled = append(sampled, it)
			}
		}
	}
	for _, it := range probeItems {
		if len(sampled) >= 10 {
			break
		}
		if it.Status != CheckupStatusFail && it.Status != CheckupStatusWarn {
			sampled = append(sampled, it)
		}
	}

	sections := []checkupAcceptanceSection{
		{Key: "reconcile", Title: "三方对账(数据集 / 链上 / 索引)", Rows: buildCheckupAcceptanceRows(reconcileItems, known)},
		{Key: "invariant", Title: "业务不变量", Rows: buildCheckupAcceptanceRows(invariantItems, known)},
		{Key: "probe", Title: "接口抽样(L1)", Rows: buildCheckupAcceptanceRows(sampled, known)},
	}
	allRows := []checkupAcceptanceRow{}
	for i := range sections {
		sections[i].Counts = checkupAcceptanceCounts(sections[i].Rows)
		allRows = append(allRows, sections[i].Rows...)
	}
	sumCounts := checkupAcceptanceCounts(allRows)
	blind := 0
	for _, it := range append(append([]CheckupItem{}, reconcileItems...), invariantItems...) {
		if it.Category == CheckupCatBlind {
			blind++
		}
	}
	denom := sumCounts["pass"] + sumCounts["warn"] + sumCounts["fail"]
	health := 0
	if denom > 0 {
		health = int(float64(100*(sumCounts["pass"]*100+sumCounts["warn"]*50)/denom/100) + 0.5)
	}
	summary := map[string]any{
		"datasetId":   datasetID,
		"dataset":     datasetLabel,
		"total":       sumCounts["total"],
		"pass":        sumCounts["pass"],
		"warn":        sumCounts["warn"],
		"fail":        sumCounts["fail"],
		"skip":        sumCounts["skip"],
		"blind":       blind,
		"health":      health,
		"generatedAt": checkupNow(),
	}
	md := buildCheckupAcceptanceMarkdown(datasetLabel, datasetID, summary, sections)
	c.JSON(200, types.SuccessResponse(gin.H{
		"datasetId": datasetID,
		"summary":   summary,
		"sections":  sections,
		"markdown":  md,
	}, "验收报告已生成"))
}
