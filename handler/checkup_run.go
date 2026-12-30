package handler

import (
	"context"
	"errors"
	"fmt"
	"io"
	"math/rand"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"milon-api-server/client"
	"milon-api-server/middleware"
	"milon-api-server/types"

	"github.com/gin-gonic/gin"
	milon "github.com/milon-labs/milon-go-sdk"
)

// ==================== 体检中心:运行编排 ====================
// 各层检查函数通过 registerCheckupLayer 注册(分散在 checkup_probe_*.go /
// checkup_reconcile*.go / checkup_invariant.go / checkup_history.go /
// checkup_cases.go),运行时按层顺序依次执行。
// 层内并发与单项超时由各层自己控制;层之间顺序执行,单层 panic 不拖垮整轮。

const (
	checkupRunTimeout       = 5 * time.Minute
	checkupDefaultItemLimit = 5 * time.Second // 只读项默认超时
	checkupWriteTimeout     = 30 * time.Second
)

// errCheckupRunning 并发触发时返回(handler 转 409)。
var errCheckupRunning = errors.New("已有体检任务在运行")

// checkupCtx 一次体检的上下文,传给各层检查函数。
type checkupCtx struct {
	Ctx     context.Context
	MC      *milon.Client
	NM      *client.NetworkManager
	Network string
	Mode    string
	RunID   string

	targetsOnce sync.Once
	targets     checkupTargets

	reader checkupChainReader // 链上只读数据源;nil 时按 MC 懒建(测试可注入 fake)
}

// AllowWrite 只有显式 mode=write 才允许执行写操作;缺省/非法值均按只读。
func (cc *checkupCtx) AllowWrite() bool {
	return cc != nil && cc.Mode == CheckupModeWrite
}

// checkupCtxWithTimeout 派生带超时的子上下文(读项 5s / 写项 30s)。
func (cc *checkupCtx) withTimeout(write bool) (context.Context, context.CancelFunc) {
	d := checkupDefaultItemLimit
	if write {
		d = checkupWriteTimeout
	}
	if cc == nil || cc.Ctx == nil {
		return context.WithTimeout(context.Background(), d)
	}
	return context.WithTimeout(cc.Ctx, d)
}

// checkupLayerDef 一层体检的定义。
type checkupLayerDef struct {
	Layer            string
	Title            string
	Fn               func(*checkupCtx) []CheckupItem
	DefaultScheduled bool
}

var (
	checkupLayersMu sync.RWMutex
	checkupLayers   = map[string]*checkupLayerDef{}
)

// registerCheckupLayer 注册一层(各层文件 init() 调用;测试可注册临时层)。
func registerCheckupLayer(def checkupLayerDef) {
	if def.Layer == "" || def.Fn == nil {
		return
	}
	d := def
	checkupLayersMu.Lock()
	checkupLayers[strings.ToUpper(d.Layer)] = &d
	checkupLayersMu.Unlock()
}

func getCheckupLayer(code string) *checkupLayerDef {
	checkupLayersMu.RLock()
	defer checkupLayersMu.RUnlock()
	return checkupLayers[strings.ToUpper(strings.TrimSpace(code))]
}

// unregisterCheckupLayer 仅供测试清理临时层。
func unregisterCheckupLayer(code string) {
	checkupLayersMu.Lock()
	delete(checkupLayers, strings.ToUpper(code))
	checkupLayersMu.Unlock()
}

// checkupLayerOrder 规范层序: L0..L5 在前,其余字典序。
func checkupLayerOrder(code string) int {
	switch code {
	case "L0":
		return 0
	case "L1":
		return 1
	case "L2":
		return 2
	case "L3":
		return 3
	case "L4":
		return 4
	case "L5":
		return 5
	}
	return 100
}

func sortCheckupLayerCodes(codes []string) {
	sort.SliceStable(codes, func(i, j int) bool {
		oi, oj := checkupLayerOrder(codes[i]), checkupLayerOrder(codes[j])
		if oi != oj {
			return oi < oj
		}
		return codes[i] < codes[j]
	})
}

func registeredCheckupLayerCodes() []string {
	checkupLayersMu.RLock()
	defer checkupLayersMu.RUnlock()
	out := make([]string, 0, len(checkupLayers))
	for c := range checkupLayers {
		out = append(out, c)
	}
	sortCheckupLayerCodes(out)
	return out
}

// resolveCheckupLayers 把请求的 layers 解析为已注册的层列表。
// 空或含 "all" → 全部已注册层;未知层名返回错误。
func resolveCheckupLayers(requested []string) ([]string, error) {
	registered := registeredCheckupLayerCodes()
	if len(requested) == 0 {
		return registered, nil
	}
	want := map[string]bool{}
	for _, r := range requested {
		c := strings.ToUpper(strings.TrimSpace(r))
		if c == "" {
			continue
		}
		if c == "ALL" {
			return registered, nil
		}
		want[c] = true
	}
	var out, unknown []string
	for c := range want {
		if getCheckupLayer(c) == nil {
			unknown = append(unknown, c)
			continue
		}
		out = append(out, c)
	}
	if len(unknown) > 0 {
		sort.Strings(unknown)
		return nil, fmt.Errorf("未知的体检层: %s(可用: %s)", strings.Join(unknown, ","), strings.Join(registered, ","))
	}
	sortCheckupLayerCodes(out)
	if len(out) == 0 {
		return registered, nil
	}
	return out, nil
}

// normalizeCheckupMode 只认 "write",其余一律按只读处理。
func normalizeCheckupMode(m string) string {
	if strings.EqualFold(strings.TrimSpace(m), CheckupModeWrite) {
		return CheckupModeWrite
	}
	return CheckupModeReadonly
}

func normalizeCheckupTrigger(t string) string {
	switch strings.ToLower(strings.TrimSpace(t)) {
	case "schedule":
		return "schedule"
	default:
		return "manual"
	}
}

// checkupActiveRun 运行中的轻量元信息(避免与执行 goroutine 共享 run 结构体)。
type checkupActiveRun struct {
	ID        string   `json:"id"`
	Mode      string   `json:"mode"`
	Trigger   string   `json:"trigger"`
	Status    string   `json:"status"`
	Network   string   `json:"network,omitempty"`
	Layers    []string `json:"layers"`
	StartedAt int64    `json:"startedAt"`
}

// CheckupHandler 体检中心 REST 入口。
type CheckupHandler struct {
	nm      *client.NetworkManager
	mu      sync.Mutex
	running string
	active  *checkupActiveRun
}

// NewCheckupHandler 构造并清理上次进程中断残留的 running 记录。
func NewCheckupHandler(nm *client.NetworkManager) *CheckupHandler {
	h := &CheckupHandler{nm: nm}
	h.markInterruptedRuns(checkupDir)
	return h
}

// markInterruptedRuns 启动时把残留的 running 运行标记为 interrupted。
func (h *CheckupHandler) markInterruptedRuns(dir string) int {
	entries := loadCheckupIndex(dir)
	n := 0
	for _, e := range entries {
		if e.Status != CheckupRunRunning {
			continue
		}
		run, ok := loadCheckupRun(dir, e.ID)
		if !ok {
			continue
		}
		run.Status = CheckupRunInterrupted
		run.Error = "服务重启,运行中断"
		run.FinishedAt = checkupNow()
		run.DurationMs = run.FinishedAt - run.StartedAt
		if err := saveCheckupRun(dir, run); err == nil {
			n++
		}
	}
	return n
}

func newCheckupRunID() string {
	return fmt.Sprintf("%s-%04x", time.Now().Format("20060102-150405"), rand.Uint32()&0xffff)
}

// RunAsync 异步启动一次体检,返回 runId。同一时刻只允许一个 run,
// 并发触发返回 errCheckupRunning(附当前 runId)。
func (h *CheckupHandler) RunAsync(mc *milon.Client, netName, mode string, layers []string, trigger string) (string, error) {
	resolved, err := resolveCheckupLayers(layers)
	if err != nil {
		return "", err
	}
	run := &CheckupRun{
		ID:        newCheckupRunID(),
		Mode:      normalizeCheckupMode(mode),
		Trigger:   normalizeCheckupTrigger(trigger),
		Status:    CheckupRunRunning,
		Network:   netName,
		Layers:    resolved,
		StartedAt: checkupNow(),
	}
	h.mu.Lock()
	if h.running != "" {
		cur := h.running
		h.mu.Unlock()
		return cur, fmt.Errorf("%w:%s", errCheckupRunning, cur)
	}
	h.running = run.ID
	h.active = &checkupActiveRun{
		ID: run.ID, Mode: run.Mode, Trigger: run.Trigger, Status: CheckupRunRunning,
		Network: run.Network, Layers: run.Layers, StartedAt: run.StartedAt,
	}
	h.mu.Unlock()

	// 先落一份 running 快照,进程中途退出后下次启动可标 interrupted。
	_ = saveCheckupRun(checkupDir, run)
	go h.executeRun(mc, netName, run)
	return run.ID, nil
}

// checkupHeadBlockTimestamp 取链头高度对应区块的时间戳(毫秒);取不到返回 0。
func checkupHeadBlockTimestamp(mc *milon.Client, height uint64) int64 {
	if mc == nil || height == 0 {
		return 0
	}
	b, err := (&checkupMilonReader{mc: mc}).Block(height)
	if err != nil {
		return 0
	}
	return b.TimestampMs
}

// executeRun 依次执行各层并落盘。
func (h *CheckupHandler) executeRun(mc *milon.Client, netName string, run *CheckupRun) {
	defer func() {
		h.mu.Lock()
		if h.active != nil && h.active.ID == run.ID {
			h.active = nil
		}
		if h.running == run.ID {
			h.running = ""
		}
		h.mu.Unlock()
	}()

	ctx, cancel := context.WithTimeout(context.Background(), checkupRunTimeout)
	defer cancel()
	cc := &checkupCtx{
		Ctx: ctx, MC: mc, NM: h.nm, Network: netName, Mode: run.Mode, RunID: run.ID,
	}
	if mc != nil {
		if chainID, height, gHash, gTime, err := chainHeadInfo(mc); err == nil {
			run.ChainID = chainID
			head := map[string]any{
				"chainId": chainID, "height": height, "genesisHash": gHash,
				// gTime 是创世(block 0)时间,只能放 genesisTimeMs。
				// 之前误写进 timestamp,导致每轮 run 的「链头时间」永远停在创世时刻,
				// 看起来就像链头几天没动(2026-12-21 体检实锤)。
				"genesisTimeMs": gTime,
			}
			if ts := checkupHeadBlockTimestamp(mc, height); ts > 0 {
				head["timestamp"] = ts
			}
			run.ChainHead = head
		} else {
			run.ChainHead = map[string]any{"error": err.Error()}
		}
	}

	layersData := make([]CheckupLayer, 0, len(run.Layers))
	for _, code := range run.Layers {
		def := getCheckupLayer(code)
		if def == nil {
			continue
		}
		items := runCheckupLayerSafe(cc, def)
		if items == nil {
			items = []CheckupItem{}
		}
		layersData = append(layersData, CheckupLayer{Layer: def.Layer, Title: def.Title, Items: items})
	}

	run.LayersData = layersData
	run.FinishedAt = checkupNow()
	run.DurationMs = run.FinishedAt - run.StartedAt
	if run.DurationMs < 0 {
		run.DurationMs = 0
	}
	run.Summary = summarizeCheckup(layersData)
	run.Summary.DurationMs = run.DurationMs
	run.Status = CheckupRunDone
	// T13: 落盘后顺带保存快照 / 基线对比(由 checkup_history.go 提供钩子)
	checkupAfterRunHooks(run)
	_ = saveCheckupRun(checkupDir, run)
	// 保留 90 天:每次运行结束顺带清理过期历史(启动时另清一次,见检查 schedule)。
	pruneCheckupRuns(checkupDir, checkupNow()-checkupRetentionMs)
}

// runCheckupLayerSafe 执行一层并兜底 panic。
func runCheckupLayerSafe(cc *checkupCtx, def *checkupLayerDef) (items []CheckupItem) {
	defer func() {
		if r := recover(); r != nil {
			items = []CheckupItem{{
				ID:         def.Layer + ".layer.panic",
				Layer:      def.Layer,
				Group:      "layer",
				Title:      def.Title + " 执行异常",
				Status:     CheckupStatusFail,
				Category:   CheckupCatAPIError,
				Conclusion: fmt.Sprintf("panic: %v", r),
			}}
		}
	}()
	return def.Fn(cc)
}

// checkupAfterRunHooks 运行结束后的钩子(T13 在 checkup_history.go 中实现,默认空)。
var checkupAfterRunHooks = func(run *CheckupRun) {}

// ---------- REST handlers ----------

type checkupRunRequest struct {
	Mode         string   `json:"mode"`
	Layers       []string `json:"layers"`
	Trigger      string   `json:"trigger"`
	SaveSnapshot bool     `json:"saveSnapshot"`
}

// RunCheckup POST /api/checkup/run
func (h *CheckupHandler) RunCheckup(c *gin.Context) {
	var req checkupRunRequest
	if err := c.ShouldBindJSON(&req); err != nil && !errors.Is(err, io.EOF) {
		c.JSON(400, types.ErrorResponse(types.ERR_INVALID_PARAMETER, "invalid request body", err.Error()))
		return
	}
	// 触发方式只接受 manual;定时器内部直接调 RunAsync。
	id, err := h.RunAsync(middleware.ClientFrom(c), middleware.NetworkNameFrom(c), req.Mode, req.Layers, "manual")
	if err != nil {
		if errors.Is(err, errCheckupRunning) {
			c.JSON(409, types.ErrorResponse(409, "已有体检任务在运行", gin.H{"runId": id}))
			return
		}
		c.JSON(400, types.ErrorResponse(types.ERR_INVALID_PARAMETER, err.Error(), nil))
		return
	}
	c.JSON(200, types.SuccessResponse(gin.H{"runId": id, "status": CheckupRunRunning}, "体检已启动"))
}

// CheckupStatus GET /api/checkup/status/:id
func (h *CheckupHandler) CheckupStatus(c *gin.Context) {
	id := strings.TrimSpace(c.Param("id"))
	if !checkupValidRunID(id) {
		c.JSON(404, types.ErrorResponse(types.ERR_NOT_FOUND, "体检结果不存在", nil))
		return
	}
	h.mu.Lock()
	if h.active != nil && h.active.ID == id {
		active := *h.active
		h.mu.Unlock()
		c.JSON(200, types.SuccessResponse(active, "running"))
		return
	}
	h.mu.Unlock()
	run, ok := loadCheckupRun(checkupDir, id)
	if !ok {
		c.JSON(404, types.ErrorResponse(types.ERR_NOT_FOUND, "体检结果不存在", nil))
		return
	}
	c.JSON(200, types.SuccessResponse(run, "ok"))
}

// CheckupLatest GET /api/checkup/latest
func (h *CheckupHandler) CheckupLatest(c *gin.Context) {
	entries := listCheckupRuns(checkupDir, 1)
	if len(entries) == 0 {
		c.JSON(200, types.SuccessResponse(gin.H{"run": nil}, "尚无体检记录"))
		return
	}
	run, ok := loadCheckupRun(checkupDir, entries[0].ID)
	if !ok {
		c.JSON(200, types.SuccessResponse(gin.H{"run": nil}, "尚无体检记录"))
		return
	}
	c.JSON(200, types.SuccessResponse(gin.H{"run": run}, "ok"))
}

// CheckupRuns GET /api/checkup/runs?limit=20
func (h *CheckupHandler) CheckupRuns(c *gin.Context) {
	limit := 20
	if v := strings.TrimSpace(c.Query("limit")); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 {
			limit = n
		}
	}
	if limit > 200 {
		limit = 200
	}
	entries := listCheckupRuns(checkupDir, limit)
	c.JSON(200, types.SuccessResponse(gin.H{"runs": entries, "count": len(entries)}, "ok"))
}

// CheckupRunGet GET /api/checkup/run/:id
func (h *CheckupHandler) CheckupRunGet(c *gin.Context) {
	id := strings.TrimSpace(c.Param("id"))
	run, ok := loadCheckupRun(checkupDir, id)
	if !ok {
		c.JSON(404, types.ErrorResponse(types.ERR_NOT_FOUND, "体检结果不存在", nil))
		return
	}
	c.JSON(200, types.SuccessResponse(run, "ok"))
}

// CheckupRunsDelete DELETE /api/checkup/runs?before=<ms>
func (h *CheckupHandler) CheckupRunsDelete(c *gin.Context) {
	beforeStr := strings.TrimSpace(c.Query("before"))
	if beforeStr == "" {
		c.JSON(400, types.ErrorResponse(types.ERR_INVALID_PARAMETER, "缺少 before 参数(毫秒时间戳)", nil))
		return
	}
	before, err := strconv.ParseInt(beforeStr, 10, 64)
	if err != nil || before <= 0 {
		c.JSON(400, types.ErrorResponse(types.ERR_INVALID_PARAMETER, "before 必须是正整数毫秒时间戳", nil))
		return
	}
	n := pruneCheckupRuns(checkupDir, before)
	c.JSON(200, types.SuccessResponse(gin.H{"removed": n, "before": before}, "已清理"))
}

// RegisterCheckupRoutes 把所有体检中心端点挂到 /api 组。
func RegisterCheckupRoutes(api *gin.RouterGroup, h *CheckupHandler) {
	g := api.Group("/checkup")
	{
		g.POST("/run", h.RunCheckup)
		g.GET("/status/:id", h.CheckupStatus)
		g.GET("/latest", h.CheckupLatest)
		g.GET("/runs", h.CheckupRuns)
		g.GET("/run/:id", h.CheckupRunGet)
		g.DELETE("/runs", h.CheckupRunsDelete)
		g.GET("/schedule", h.CheckupScheduleGet)
		g.POST("/schedule", h.CheckupScheduleSet)
		g.GET("/matrix", h.CheckupMatrix)
		g.GET("/trend", h.CheckupTrend)
		g.POST("/baseline", h.CheckupBaseline)
		g.GET("/snapshots", h.CheckupSnapshots)
		g.GET("/diff", h.CheckupDiff)
		g.GET("/cases", h.CheckupCasesList)
		g.POST("/cases", h.CheckupCaseCreate)
		g.PUT("/cases/:id", h.CheckupCaseUpdate)
		g.DELETE("/cases/:id", h.CheckupCaseDelete)
		g.POST("/cases/:id/run", h.CheckupCaseRun)
		g.POST("/acceptance", h.CheckupAcceptance)
	}
}
