package handler

// ==================== 体检中心:L4 时间维回归 ====================
// 快照(每次 run 结束落 snapshots/<runId>.json)、diff、趋势、基线、覆盖漂移。
// 快照只保留「可比事实」:
//   - Items: 每个检查项一条(id 稳定, Value 取链上真值优先: onchain > value > left > index)
//   - Facts: 链头高度 / chainId / 网络等标量
//   - Coverage: layers / checks(layer.group 去重) / blind / pending(skip 且非盲区)
// diff 比较两个快照: 状态变化 / 值变化(带数值幅度) / 新增 / 移除;同值不列出。
// 基线存 data/checkup/baseline.json;run 结束时对比基线并附在 run.BaselineDiff。

import (
	"encoding/json"
	"fmt"
	"math/big"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"milon-api-server/types"

	"github.com/gin-gonic/gin"
)

type CheckupSnapshotItem struct {
	ID         string `json:"id"`
	Layer      string `json:"layer,omitempty"`
	Group      string `json:"group,omitempty"`
	Title      string `json:"title,omitempty"`
	Status     string `json:"status"`
	Category   string `json:"category,omitempty"`
	Conclusion string `json:"conclusion,omitempty"`
	Value      string `json:"value,omitempty"`
}

type CheckupSnapshot struct {
	RunID      string                `json:"runId"`
	StartedAt  int64                 `json:"startedAt"`
	FinishedAt int64                 `json:"finishedAt,omitempty"`
	Mode       string                `json:"mode,omitempty"`
	Network    string                `json:"network,omitempty"`
	Summary    CheckupSummary        `json:"summary"`
	Coverage   map[string]any        `json:"coverage,omitempty"`
	Facts      map[string]string     `json:"facts,omitempty"`
	Items      []CheckupSnapshotItem `json:"items"`
}

type CheckupSnapshotMeta struct {
	RunID      string         `json:"runId"`
	StartedAt  int64          `json:"startedAt"`
	FinishedAt int64          `json:"finishedAt,omitempty"`
	Mode       string         `json:"mode,omitempty"`
	Network    string         `json:"network,omitempty"`
	Summary    CheckupSummary `json:"summary"`
	ItemCount  int            `json:"itemCount"`
	FactsCount int            `json:"factsCount,omitempty"`
}

type CheckupDiffRow struct {
	ID        string `json:"id"`
	Layer     string `json:"layer,omitempty"`
	Group     string `json:"group,omitempty"`
	Title     string `json:"title,omitempty"`
	Change    string `json:"change"` // status_changed | value_changed | added | removed
	OldStatus string `json:"oldStatus,omitempty"`
	NewStatus string `json:"newStatus,omitempty"`
	OldValue  string `json:"oldValue,omitempty"`
	NewValue  string `json:"newValue,omitempty"`
	Delta     string `json:"delta,omitempty"` // 数值幅度 new-old(仅当两侧均为整数)
	Expected  bool   `json:"expected,omitempty"`
}

func checkupSnapshotMeta(s *CheckupSnapshot) CheckupSnapshotMeta {
	if s == nil {
		return CheckupSnapshotMeta{}
	}
	return CheckupSnapshotMeta{
		RunID: s.RunID, StartedAt: s.StartedAt, FinishedAt: s.FinishedAt,
		Mode: s.Mode, Network: s.Network, Summary: s.Summary,
		ItemCount: len(s.Items), FactsCount: len(s.Facts),
	}
}

// checkupSnapshotValue 从 evidence 中取该检查项的主比较值(链上真值优先)。
func checkupSnapshotValue(it CheckupItem) string {
	ev := it.Evidence
	if ev == nil {
		return ""
	}
	for _, k := range []string{"onchain", "value", "left", "index"} {
		if v, ok := ev[k]; ok {
			s := checkupScalarText(v)
			if s != "" {
				return s
			}
		}
	}
	return ""
}

// buildCheckupCoverage 从 run 归纳覆盖摘要(供覆盖漂移比较)。
func buildCheckupCoverage(layers []CheckupLayer) map[string]any {
	layerSet := map[string]bool{}
	checkSet := map[string]bool{}
	blindSet := map[string]bool{}
	pending := 0
	counts := map[string]int{"pass": 0, "warn": 0, "fail": 0, "skip": 0, "blind": 0}
	for _, l := range layers {
		layerItems := 0
		for _, it := range l.Items {
			if it.ID == "L4.coverage.drift" {
				continue // 漂移项本身不计入覆盖(pending/checks),否则自我扰动
			}
			layerItems++
			if it.Category == CheckupCatBlind {
				blindSet[it.Group+"."+checkupBlindFieldName(it)] = true
				counts["blind"]++
				continue
			}
			g := it.Group
			if g == "" {
				g = l.Layer
			}
			checkSet[l.Layer+"."+g] = true
			switch it.Status {
			case CheckupStatusPass:
				counts["pass"]++
			case CheckupStatusWarn:
				counts["warn"]++
			case CheckupStatusFail:
				counts["fail"]++
			default:
				counts["skip"]++
				pending++
			}
		}
		if layerItems > 0 {
			layerSet[l.Layer] = true
		}
	}
	out := map[string]any{
		"layers":  sortedStringKeys(layerSet),
		"checks":  sortedStringKeys(checkSet),
		"blind":   sortedStringKeys(blindSet),
		"pending": pending,
		"counts":  counts,
	}
	return out
}

// checkupBlindFieldName 从 L2.blind.<obj>.<field> 或 title obj.field 提取字段名。
func checkupBlindFieldName(it CheckupItem) string {
	t := strings.TrimSpace(it.Title)
	if t != "" {
		return t
	}
	id := it.ID
	if strings.HasPrefix(id, "L2.blind.") {
		return strings.TrimPrefix(id, "L2.blind.")
	}
	return id
}

func sortedStringKeys(m map[string]bool) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// checkupSnapshotFromRun 把一次 run 压成快照。
func checkupSnapshotFromRun(run *CheckupRun) *CheckupSnapshot {
	if run == nil {
		return nil
	}
	s := &CheckupSnapshot{
		RunID: run.ID, StartedAt: run.StartedAt, FinishedAt: run.FinishedAt,
		Mode: run.Mode, Network: run.Network, Summary: run.Summary,
		Coverage: buildCheckupCoverage(run.LayersData),
		Facts:    map[string]string{},
		Items:    []CheckupSnapshotItem{},
	}
	for k, v := range run.ChainHead {
		if sv := checkupScalarText(v); sv != "" {
			s.Facts["chainHead."+k] = sv
		}
	}
	if run.Network != "" {
		s.Facts["network"] = run.Network
	}
	for _, l := range run.LayersData {
		for _, it := range l.Items {
			s.Items = append(s.Items, CheckupSnapshotItem{
				ID: it.ID, Layer: it.Layer, Group: it.Group, Title: it.Title,
				Status: it.Status, Category: it.Category, Conclusion: it.Conclusion,
				Value: checkupSnapshotValue(it),
			})
		}
	}
	sort.SliceStable(s.Items, func(i, j int) bool { return s.Items[i].ID < s.Items[j].ID })
	return s
}

// saveCheckupSnapshot 写 snapshots/<runId>.json。
func saveCheckupSnapshot(dir string, run *CheckupRun) error {
	if run == nil || !checkupValidRunID(run.ID) {
		return os.ErrInvalid
	}
	snap := checkupSnapshotFromRun(run)
	return checkupWriteJSONAtomic(filepath.Join(checkupSnapshotsDir(dir), run.ID+".json"), snap)
}

func loadCheckupSnapshot(dir, id string) (*CheckupSnapshot, bool) {
	if !checkupValidRunID(id) {
		return nil, false
	}
	raw, err := os.ReadFile(filepath.Join(checkupSnapshotsDir(dir), id+".json"))
	if err != nil || len(raw) == 0 {
		return nil, false
	}
	var s CheckupSnapshot
	if json.Unmarshal(raw, &s) != nil {
		return nil, false
	}
	return &s, true
}

// listCheckupSnapshots 按 StartedAt 倒序返回快照元信息。
func listCheckupSnapshots(dir string) []CheckupSnapshotMeta {
	out := []CheckupSnapshotMeta{}
	ents, err := os.ReadDir(checkupSnapshotsDir(dir))
	if err != nil {
		return out
	}
	for _, e := range ents {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".json") {
			continue
		}
		raw, rerr := os.ReadFile(filepath.Join(checkupSnapshotsDir(dir), e.Name()))
		if rerr != nil || len(raw) == 0 {
			continue
		}
		var s CheckupSnapshot
		if json.Unmarshal(raw, &s) != nil || s.RunID == "" {
			continue
		}
		if s.StartedAt == 0 {
			if info, serr := e.Info(); serr == nil {
				s.StartedAt = info.ModTime().UnixMilli()
			}
		}
		out = append(out, checkupSnapshotMeta(&s))
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].StartedAt != out[j].StartedAt {
			return out[i].StartedAt > out[j].StartedAt
		}
		return out[i].RunID > out[j].RunID
	})
	return out
}

func checkupIntDelta(newV, oldV string) (string, bool) {
	a, oka := checkupNormNumber(strings.TrimSpace(oldV))
	b, okb := checkupNormNumber(strings.TrimSpace(newV))
	if !oka || !okb {
		return "", false
	}
	d := new(big.Int).Sub(b, a)
	return d.String(), true
}

// diffCheckupSnapshots 对比新旧两个快照,输出变化行;同值(status 与 value 均相同)不列出。
func diffCheckupSnapshots(a, b CheckupSnapshot) []CheckupDiffRow {
	rows := []CheckupDiffRow{}
	oldByID := make(map[string]CheckupSnapshotItem, len(a.Items))
	for _, it := range a.Items {
		oldByID[it.ID] = it
	}
	newByID := make(map[string]CheckupSnapshotItem, len(b.Items))
	for _, it := range b.Items {
		newByID[it.ID] = it
	}
	ids := make([]string, 0, len(oldByID)+len(newByID))
	for id := range oldByID {
		ids = append(ids, id)
	}
	for id := range newByID {
		if _, ok := oldByID[id]; !ok {
			ids = append(ids, id)
		}
	}
	sort.Strings(ids)
	for _, id := range ids {
		o, hasOld := oldByID[id]
		n, hasNew := newByID[id]
		switch {
		case hasOld && !hasNew:
			rows = append(rows, CheckupDiffRow{ID: id, Layer: o.Layer, Group: o.Group, Title: o.Title,
				Change: "removed", OldStatus: o.Status, OldValue: o.Value})
		case !hasOld && hasNew:
			rows = append(rows, CheckupDiffRow{ID: id, Layer: n.Layer, Group: n.Group, Title: n.Title,
				Change: "added", NewStatus: n.Status, NewValue: n.Value})
		default:
			if o.Status != n.Status {
				rows = append(rows, CheckupDiffRow{ID: id, Layer: n.Layer, Group: n.Group, Title: n.Title,
					Change: "status_changed", OldStatus: o.Status, NewStatus: n.Status,
					OldValue: o.Value, NewValue: n.Value})
				continue
			}
			if o.Value != n.Value {
				row := CheckupDiffRow{ID: id, Layer: n.Layer, Group: n.Group, Title: n.Title,
					Change: "value_changed", OldStatus: o.Status, NewStatus: n.Status,
					OldValue: o.Value, NewValue: n.Value,
					// 状态未变且都是 pass 的数值变化视为预期内(如供应量/余额随区块推进)
					Expected: o.Status == CheckupStatusPass && n.Status == CheckupStatusPass}
				if d, ok := checkupIntDelta(n.Value, o.Value); ok {
					row.Delta = d
				}
				rows = append(rows, row)
			}
		}
	}
	// Facts 变化同样列入(value_changed, expected=true)
	factIDs := make([]string, 0, len(a.Facts)+len(b.Facts))
	seen := map[string]bool{}
	for k := range a.Facts {
		if !seen[k] {
			seen[k] = true
			factIDs = append(factIDs, k)
		}
	}
	for k := range b.Facts {
		if !seen[k] {
			seen[k] = true
			factIDs = append(factIDs, k)
		}
	}
	sort.Strings(factIDs)
	for _, k := range factIDs {
		ov, nv := a.Facts[k], b.Facts[k]
		if ov == nv {
			continue
		}
		change := "value_changed"
		if ov == "" {
			change = "added"
		} else if nv == "" {
			change = "removed"
		}
		row := CheckupDiffRow{ID: "fact." + k, Group: "fact", Title: k, Change: change, OldValue: ov, NewValue: nv, Expected: true}
		if d, ok := checkupIntDelta(nv, ov); ok {
			row.Delta = d
		}
		rows = append(rows, row)
	}
	return rows
}

// ---------- 覆盖漂移 ----------

func checkupCoverageStringSet(v any) map[string]bool {
	out := map[string]bool{}
	switch x := v.(type) {
	case []string:
		for _, s := range x {
			if s = strings.TrimSpace(s); s != "" {
				out[s] = true
			}
		}
	case []any:
		for _, e := range x {
			if s := strings.TrimSpace(checkupScalarText(e)); s != "" {
				out[s] = true
			}
		}
	}
	return out
}

func checkupCoverageInt(v any) (int, bool) {
	switch x := v.(type) {
	case float64:
		return int(x), true
	case int:
		return x, true
	case int64:
		return int(x), true
	case json.Number:
		n, err := x.Int64()
		return int(n), err == nil
	}
	return 0, false
}

func checkupSetDiff(a, b map[string]bool) []string {
	out := []string{}
	for k := range a {
		if !b[k] {
			out = append(out, k)
		}
	}
	sort.Strings(out)
	return out
}

// checkCoverageDrift 比较相邻两次 run 的覆盖摘要;覆盖收缩 / 新增盲区 / pending 抬头 → warn 项 L4.coverage.drift。
func checkCoverageDrift(prev, cur map[string]any) []CheckupItem {
	it := CheckupItem{
		ID: "L4.coverage.drift", Layer: "L4", Group: "coverage", Title: "coverage.drift",
		Category: CheckupCatConfig,
	}
	if len(prev) == 0 {
		it.Status = CheckupStatusSkip
		it.Conclusion = "首次快照,无上一轮覆盖可对比"
		it.Evidence = map[string]any{"prev": nil, "cur": cur}
		return []CheckupItem{it}
	}
	prevChecks := checkupCoverageStringSet(prev["checks"])
	curChecks := checkupCoverageStringSet(cur["checks"])
	prevBlind := checkupCoverageStringSet(prev["blind"])
	curBlind := checkupCoverageStringSet(cur["blind"])
	prevLayers := checkupCoverageStringSet(prev["layers"])
	curLayers := checkupCoverageStringSet(cur["layers"])
	removedChecks := checkupSetDiff(prevChecks, curChecks)
	addedChecks := checkupSetDiff(curChecks, prevChecks)
	removedBlind := checkupSetDiff(prevBlind, curBlind)
	addedBlind := checkupSetDiff(curBlind, prevBlind)
	removedLayers := checkupSetDiff(prevLayers, curLayers)
	prevPending, _ := checkupCoverageInt(prev["pending"])
	curPending, _ := checkupCoverageInt(cur["pending"])
	pendingDelta := curPending - prevPending

	issues := []string{}
	if len(removedLayers) > 0 {
		issues = append(issues, "层减少 "+strings.Join(removedLayers, ","))
	}
	if len(removedChecks) > 0 {
		issues = append(issues, fmt.Sprintf("检查项减少 %d 项(%s)", len(removedChecks), checkupJoinLimit(removedChecks, 5)))
	}
	if pendingDelta > 0 {
		issues = append(issues, fmt.Sprintf("pending 抬头 %d→%d(+%d)", prevPending, curPending, pendingDelta))
	}
	if len(addedBlind) > 0 {
		issues = append(issues, fmt.Sprintf("新增盲区 %d 项(%s)", len(addedBlind), checkupJoinLimit(addedBlind, 5)))
	}
	it.Evidence = map[string]any{
		"prev":          prev,
		"cur":           cur,
		"removedLayers": removedLayers,
		"removedChecks": removedChecks,
		"addedChecks":   addedChecks,
		"removedBlind":  removedBlind,
		"addedBlind":    addedBlind,
		"pendingBefore": prevPending,
		"pendingAfter":  curPending,
		"pendingDelta":  pendingDelta,
		"checkedAt":     checkupNow(),
	}
	if len(issues) == 0 {
		it.Status = CheckupStatusPass
		it.Conclusion = "覆盖无漂移"
	} else {
		it.Status = CheckupStatusWarn
		it.Conclusion = "覆盖漂移: " + strings.Join(issues, "; ")
	}
	return []CheckupItem{it}
}

func checkupJoinLimit(items []string, max int) string {
	if len(items) <= max {
		return strings.Join(items, ",")
	}
	return strings.Join(items[:max], ",") + fmt.Sprintf(" 等 %d 项", len(items))
}

// ---------- 基线 ----------

type checkupBaseline struct {
	RunID string `json:"runId"`
	SetAt int64  `json:"setAt"`
}

func checkupBaselinePath(dir string) string { return filepath.Join(dir, "baseline.json") }

func loadCheckupBaseline(dir string) (checkupBaseline, bool) {
	var b checkupBaseline
	raw, err := os.ReadFile(checkupBaselinePath(dir))
	if err != nil || len(raw) == 0 {
		return b, false
	}
	if json.Unmarshal(raw, &b) != nil || !checkupValidRunID(b.RunID) {
		return checkupBaseline{}, false
	}
	return b, true
}

func saveCheckupBaseline(dir, runID string) error {
	if !checkupValidRunID(runID) {
		return os.ErrInvalid
	}
	return checkupWriteJSONAtomic(checkupBaselinePath(dir), checkupBaseline{RunID: runID, SetAt: checkupNow()})
}

// compareCheckupBaseline 当前快照 vs 基线快照:新增失败 / 修复 / 新增警告 / 状态变化 + 计数差。
func compareCheckupBaseline(base, cur *CheckupSnapshot) map[string]any {
	out := map[string]any{
		"baselineRunId": base.RunID, "baselineStartedAt": base.StartedAt,
		"newFails": []string{}, "fixed": []string{}, "newWarns": []string{},
		"failDelta":  cur.Summary.Fail - base.Summary.Fail,
		"warnDelta":  cur.Summary.Warn - base.Summary.Warn,
		"passDelta":  cur.Summary.Pass - base.Summary.Pass,
		"totalDelta": cur.Summary.Total - base.Summary.Total,
	}
	oldByID := make(map[string]CheckupSnapshotItem, len(base.Items))
	for _, it := range base.Items {
		oldByID[it.ID] = it
	}
	newByID := make(map[string]CheckupSnapshotItem, len(cur.Items))
	for _, it := range cur.Items {
		newByID[it.ID] = it
	}
	newFails, fixed, newWarns := []string{}, []string{}, []string{}
	for id, n := range newByID {
		o, ok := oldByID[id]
		if !ok {
			if n.Status == CheckupStatusFail {
				newFails = append(newFails, id)
			} else if n.Status == CheckupStatusWarn {
				newWarns = append(newWarns, id)
			}
			continue
		}
		if n.Status == CheckupStatusFail && o.Status != CheckupStatusFail {
			newFails = append(newFails, id)
		}
		if o.Status == CheckupStatusFail && n.Status == CheckupStatusPass {
			fixed = append(fixed, id)
		}
		if n.Status == CheckupStatusWarn && o.Status == CheckupStatusPass {
			newWarns = append(newWarns, id)
		}
	}
	sort.Strings(newFails)
	sort.Strings(fixed)
	sort.Strings(newWarns)
	out["newFails"] = newFails
	out["fixed"] = fixed
	out["newWarns"] = newWarns
	return out
}

// checkupHistoryAfterRun executeRun 结束钩子:
//  1. 用上一份快照做覆盖漂移,把 L4.coverage.drift 项并入本次 L4 层(并重算 summary);
//  2. 落快照;
//  3. 若有基线且不是本次 run,算 baselineDiff 附在 run.BaselineDiff。
func checkupHistoryAfterRun(run *CheckupRun) {
	if run == nil || run.Status != CheckupRunDone {
		return
	}
	dir := checkupDir
	// 找上一份快照(排除本次 run 自己,兼容同一 runId 重算)
	var prevSnap *CheckupSnapshot
	for _, m := range listCheckupSnapshots(dir) {
		if m.RunID == run.ID {
			continue
		}
		if s, ok := loadCheckupSnapshot(dir, m.RunID); ok {
			prevSnap = s
			break
		}
	}
	curSnap := checkupSnapshotFromRun(run)
	var prevCov map[string]any
	if prevSnap != nil {
		prevCov = prevSnap.Coverage
	}
	drift := checkCoverageDrift(prevCov, curSnap.Coverage)
	// 并入 L4 层:删旧 L4.coverage.drift,再追加(避免重复运行叠加)
	l4Title := "时间维回归"
	if def := getCheckupLayer("L4"); def != nil && def.Title != "" {
		l4Title = def.Title
	}
	foundL4 := false
	for i := range run.LayersData {
		if run.LayersData[i].Layer != "L4" {
			continue
		}
		foundL4 = true
		kept := make([]CheckupItem, 0, len(run.LayersData[i].Items)+len(drift))
		for _, it := range run.LayersData[i].Items {
			if it.ID == "L4.coverage.drift" {
				continue
			}
			kept = append(kept, it)
		}
		run.LayersData[i].Items = append(kept, drift...)
		break
	}
	if !foundL4 {
		run.LayersData = append(run.LayersData, CheckupLayer{Layer: "L4", Title: l4Title, Items: drift})
	}
	run.Summary = summarizeCheckup(run.LayersData)
	if run.DurationMs > 0 {
		run.Summary.DurationMs = run.DurationMs
	}
	// 基线对比(在落快照前算好;基线是旧 run,不受影响)
	if b, ok := loadCheckupBaseline(dir); ok && b.RunID != run.ID {
		if baseSnap, ok2 := loadCheckupSnapshot(dir, b.RunID); ok2 {
			run.BaselineDiff = compareCheckupBaseline(baseSnap, curSnap)
		}
	}
	_ = saveCheckupSnapshot(dir, run)
}

func init() {
	checkupAfterRunHooks = checkupHistoryAfterRun
}

// ---------- L4 层注册 ----------
// L4 本身不主动跑耗时检查;核心产物 coverage drift 在 run 结束钩子中并入。
func runCheckupL4(cc *checkupCtx) []CheckupItem {
	// 返回占位 pass 项,真正的 diff/漂移由 checkupHistoryAfterRun 计算并覆盖。
	return []CheckupItem{{
		ID: "L4.placeholder", Layer: "L4", Group: "coverage", Title: "coverage.drift",
		Status: CheckupStatusSkip, Conclusion: "L4 结果在 run 结束时由快照/基线/覆盖漂移钩子生成",
	}}
}

func init() {
	registerCheckupLayer(checkupLayerDef{
		Layer: "L4", Title: "时间维回归", DefaultScheduled: true,
		Fn: runCheckupL4,
	})
}

// ---------- REST 端点 ----------

// CheckupTrend GET /api/checkup/trend?limit=30
func (h *CheckupHandler) CheckupTrend(c *gin.Context) {
	limit := 30
	if v := strings.TrimSpace(c.Query("limit")); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 {
			limit = n
		}
	}
	if limit > 200 {
		limit = 200
	}
	all := listCheckupRuns(checkupDir, 0) // 倒序
	if len(all) > limit {
		all = all[:limit]
	}
	points := make([]map[string]any, 0, len(all))
	for i := len(all) - 1; i >= 0; i-- { // 转成时间升序,方便画 sparkline
		e := all[i]
		s := e.Summary
		denom := s.Pass + s.Warn + s.Fail
		if denom < 1 {
			denom = 1
		}
		health := int((100.0*(float64(s.Pass)+0.5*float64(s.Warn)))/float64(denom) + 0.5)
		points = append(points, map[string]any{
			"runId": e.ID, "startedAt": e.StartedAt, "mode": e.Mode, "trigger": e.Trigger,
			"status": e.Status, "durationMs": e.DurationMs,
			"pass": s.Pass, "warn": s.Warn, "fail": s.Fail, "skip": s.Skip, "blind": s.Blind, "total": s.Total,
			"health": health,
		})
	}
	baselineRunID := ""
	if b, ok := loadCheckupBaseline(checkupDir); ok {
		baselineRunID = b.RunID
	}
	c.JSON(200, types.SuccessResponse(gin.H{"points": points, "count": len(points), "baselineRunId": baselineRunID}, "ok"))
}

// CheckupBaseline POST /api/checkup/baseline {runId}
func (h *CheckupHandler) CheckupBaseline(c *gin.Context) {
	var req struct {
		RunID string `json:"runId"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(400, types.ErrorResponse(types.ERR_INVALID_PARAMETER, "invalid request body", err.Error()))
		return
	}
	runID := strings.TrimSpace(req.RunID)
	if !checkupValidRunID(runID) {
		c.JSON(400, types.ErrorResponse(types.ERR_INVALID_PARAMETER, "runId 非法", nil))
		return
	}
	if _, ok := loadCheckupRun(checkupDir, runID); !ok {
		c.JSON(404, types.ErrorResponse(types.ERR_NOT_FOUND, "体检结果不存在", nil))
		return
	}
	if _, ok := loadCheckupSnapshot(checkupDir, runID); !ok {
		// 历史 run 可能早于快照功能上线:按 run 补写快照
		run, _ := loadCheckupRun(checkupDir, runID)
		_ = saveCheckupSnapshot(checkupDir, run)
	}
	if err := saveCheckupBaseline(checkupDir, runID); err != nil {
		c.JSON(500, types.ErrorResponse(500, "基线保存失败: "+err.Error(), nil))
		return
	}
	c.JSON(200, types.SuccessResponse(gin.H{"runId": runID}, "已设为基线"))
}

// CheckupSnapshots GET /api/checkup/snapshots?limit=50
func (h *CheckupHandler) CheckupSnapshots(c *gin.Context) {
	limit := 50
	if v := strings.TrimSpace(c.Query("limit")); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 {
			limit = n
		}
	}
	if limit > 200 {
		limit = 200
	}
	list := listCheckupSnapshots(checkupDir)
	if len(list) > limit {
		list = list[:limit]
	}
	baselineRunID := ""
	if b, ok := loadCheckupBaseline(checkupDir); ok {
		baselineRunID = b.RunID
	}
	c.JSON(200, types.SuccessResponse(gin.H{"snapshots": list, "count": len(list), "baselineRunId": baselineRunID}, "ok"))
}

// CheckupDiff GET /api/checkup/diff?from=&to=(缺省对比最新两份快照)
func (h *CheckupHandler) CheckupDiff(c *gin.Context) {
	fromID := strings.TrimSpace(c.Query("from"))
	toID := strings.TrimSpace(c.Query("to"))
	if fromID == "" && toID == "" {
		list := listCheckupSnapshots(checkupDir)
		if len(list) < 2 {
			c.JSON(200, types.SuccessResponse(gin.H{"from": nil, "to": nil, "changes": []CheckupDiffRow{}, "count": 0}, "快照不足两份,暂无可对比"))
			return
		}
		toID, fromID = list[0].RunID, list[1].RunID
	} else if fromID == "" || toID == "" {
		c.JSON(400, types.ErrorResponse(types.ERR_INVALID_PARAMETER, "from 与 to 需同时提供", nil))
		return
	}
	a, okA := loadCheckupSnapshot(checkupDir, fromID)
	b, okB := loadCheckupSnapshot(checkupDir, toID)
	if !okA || !okB {
		c.JSON(404, types.ErrorResponse(types.ERR_NOT_FOUND, "快照不存在", gin.H{"from": okA, "to": okB}))
		return
	}
	changes := diffCheckupSnapshots(*a, *b)
	c.JSON(200, types.SuccessResponse(gin.H{
		"from": checkupSnapshotMeta(a), "to": checkupSnapshotMeta(b),
		"changes": changes, "count": len(changes),
	}, "ok"))
}

var _ = http.StatusOK
