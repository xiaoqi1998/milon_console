package handler

import (
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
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

// ==================== 播种器:异步任务 + HTTP 端点 ====================
// GET  /api/tool/seed/templates   内置模板清单(minimal/standard/full)
// POST /api/tool/seed/plan       计划预览 v2(config 直传 / preset+overrides / scale 兼容,不上链)
// POST /api/tool/seed            启动(同刻仅允许一个,重复返回 409)
// GET  /api/tool/seed/status/:id 进度快照(模块阶段/日志 tail/地址表)
// GET  /api/tool/seed/plan       旧 scale 口径预览(兼容保留)

const (
	seedStatePath   = "data/seed_state.json"
	seedLogRingSize = 500
	seedLogTailSize = 120
)

// SeedJobHandler 播种任务管理。
type SeedJobHandler struct {
	nm        *client.NetworkManager
	statePath string

	jobsMu    sync.Mutex
	jobs      map[string]*seedJob
	runningID string
}

// NewSeedJobHandler 创建绑定 NetworkManager 的播种任务处理器。
func NewSeedJobHandler(nm *client.NetworkManager) *SeedJobHandler {
	// 启动时清理超过保留期的执行记录(7 天);运行中的不删
	pruneSeedJobs(seedJobRetention)
	return &SeedJobHandler{
		nm:        nm,
		statePath: seedStatePath,
		jobs:      map[string]*seedJob{},
	}
}

// seedStartRequest 播种启动/预览请求体(2026-11-30 契约:只认动作清单)。
// config / overrides / scale 已移除——旧字段会显式报 400,避免静默忽略。
type seedStartRequest struct {
	Preset     string            `json:"preset"`    // minimal|standard|full(动作预设键)
	SeedPhrase string            `json:"seedPhrase"`
	Reset      bool              `json:"reset"`

	// 动作清单:唯一真相源。决定造什么数据(plan 参数)+ 怎么执行(run 参数)。
	Actions []SeedActionConfig `json:"actions,omitempty"`
	Run     *SeedRunOptions    `json:"runOptions,omitempty"`

	// 已废弃字段:仅用于识别并报错,不参与任何计算。
	LegacyConfig    json.RawMessage `json:"config,omitempty"`
	LegacyOverrides json.RawMessage `json:"overrides,omitempty"`
	LegacyScale     string          `json:"scale,omitempty"`
	LegacyModules   []string        `json:"modules,omitempty"`
}

// seedLegacyFieldError 检测已移除字段并给出替代写法。
func seedLegacyFieldError(req seedStartRequest) error {
	if len(req.LegacyConfig) > 0 {
		return fmt.Errorf("config 入参已移除(2026-11-30):请改用 actions 表达规模与开关," +
			"如 {\"actions\":[{\"id\":\"acct.faucet\",\"enabled\":true,\"params\":{\"count\":8}}]}");
	}
	if len(req.LegacyOverrides) > 0 {
		return fmt.Errorf("overrides 入参已移除(2026-11-30):请把覆盖值直接写进对应动作的 params")
	}
	if req.LegacyScale != "" {
		return fmt.Errorf("scale 入参已移除(2026-11-30):请改用 preset(minimal/standard/full)或直接传 actions")
	}
	if len(req.LegacyModules) > 0 {
		return fmt.Errorf("modules 入参已移除(2026-11-30):请用 actions 的 enabled 开关选择要跑的动作")
	}
	return nil
}

// seedBuildRunOptions 请求 → 执行旋钮(兼容旧 reset 字段)。
func seedBuildRunOptions(req seedStartRequest) SeedRunOptions {
	opts := seedDefaultRunOptions()
	if req.Run != nil {
		opts = *req.Run
	}
	if req.Reset {
		opts.Reset = true
	}
	return opts
}

// seedResolveSeedPhrase 生效 seed 短语:请求 > 默认。
func seedResolveSeedPhrase(req seedStartRequest) string {
	if req.SeedPhrase != "" {
		return req.SeedPhrase
	}
	return SeedDefaultPhrase
}

// seedResolveActionList 请求 → 待归一动作清单。
// 显式 actions 优先;否则按 preset 取动作预设;两者都没有则报错
// (不再静默落 standard 模板——那会让「空请求」跑出整套数据)。
func seedResolveActionList(req seedStartRequest) ([]SeedActionConfig, error) {
	if len(req.Actions) > 0 {
		return req.Actions, nil
	}
	if req.Preset != "" {
		return SeedActionsForPreset(req.Preset)
	}
	return nil, fmt.Errorf("须指定 actions 或 preset(minimal/standard/full);" +
		"config/overrides/scale 已移除")
}

type seedJob struct {
	ID         string   `json:"id"`
	Scale      string   `json:"scale"`
	Modules    []string `json:"modules"`
	SeedPhrase string   `json:"seedPhrase"`
	Status     string   `json:"status"` // running | completed | failed
	Error      string   `json:"error,omitempty"`
	StartedAt  int64    `json:"startedAt"`
	FinishedAt int64    `json:"finishedAt"`
	Preset     string   `json:"preset,omitempty"`
	ConfigHash string   `json:"configHash,omitempty"`
	DatasetID  string   `json:"datasetId,omitempty"`

	// plan 启动时已构建,发布后只读:状态回显(config/summary/地址表)直接读,不再重建计划
	plan *SeedPlan

	// 动作清单与执行产物(2026-11-27)
	actionPlan *seedActionPlan
	report     *SeedReport
	assets     *SeedAssets

	// 进度(2026-12-08):由执行器每步更新,快照与落盘共用
	progress *seedProgress

	mu   sync.Mutex
	logs []string
}

func (j *seedJob) addLog(format string, a ...any) {
	j.mu.Lock()
	defer j.mu.Unlock()
	j.addLogLocked(format, a...)
}

// addLogLocked 无锁版:调用方必须已持有 j.mu。收尾段需在同一个临界区里
// 同时改 Status/Error 与补日志时用它——addLog 会二次取锁导致自死锁。
func (j *seedJob) addLogLocked(format string, a ...any) {
	j.logs = append(j.logs, time.Now().Format("15:04:05")+" "+fmt.Sprintf(format, a...))
	if len(j.logs) > seedLogRingSize {
		j.logs = j.logs[len(j.logs)-seedLogRingSize:]
	}
}

// finish 收尾:写入报告/资产清单并落定状态与日志。
// 全部在同一个临界区内完成,内部只用 addLogLocked(非 addLog)——addLog 会二次
// 取 j.mu,在已持锁时永久自锁(2026-11-30 修复:此前任务收尾必死锁、status 卡死)。
// hasReport 表示执行器产出过报告(用于区分「没跑」与「跑了但空」)。
func (j *seedJob) finish(hasReport bool, report SeedReport, assets *SeedAssets, err error) {
	j.mu.Lock()
	defer j.mu.Unlock()

	if hasReport {
		j.report = &report
	}
	if assets != nil {
		as := *assets
		j.assets = &as
	}
	j.FinishedAt = time.Now().UnixMilli()

	if err != nil {
		j.addLogLocked("✗ 失败: %v", err)
		j.Status = "failed"
		j.Error = err.Error()
		return
	}
	// 2026-12-10 失败语义重定义:任务级只有 failed(root)/completed 两态。
	// 步骤级失败留在 report.counts/health,前端按 counts 显示「完成·N 项未达成」。
	j.Status = "completed"
	j.addLogLocked("============ 播种完成 ============")
}

func (j *seedJob) logTail() []string {
	j.mu.Lock()
	defer j.mu.Unlock()
	if len(j.logs) > seedLogTailSize {
		return append([]string{}, j.logs[len(j.logs)-seedLogTailSize:]...)
	}
	return append([]string{}, j.logs...)
}

// setProgress 由执行器 checkpoint 调用:更新进度(落盘由调用方随后做)。
func (j *seedJob) setProgress(p seedProgress) {
	j.mu.Lock()
	j.progress = &p
	j.mu.Unlock()
}

type seedJobSnapshot struct {
	ID         string   `json:"id"`
	Scale      string   `json:"scale"`
	Modules    []string `json:"modules"`
	Status     string   `json:"status"`
	Error      string   `json:"error,omitempty"`
	StartedAt  int64    `json:"startedAt"`
	FinishedAt int64    `json:"finishedAt"`
	Preset     string       `json:"preset,omitempty"`
	ConfigHash string       `json:"configHash,omitempty"`
	DatasetID  string       `json:"datasetId,omitempty"`
	Config     *SeedConfig  `json:"config,omitempty"`
	Summary    *SeedSummary `json:"summary,omitempty"`
	Stages     map[string][]string `json:"stages,omitempty"` // 模块 → 已完成阶段
	Logs       []string `json:"logs"`
	Accounts   map[string]string `json:"accounts,omitempty"` // 完成后关键地址

	// 动作目录执行视图(2026-11-27):动作清单 + 逐条结果 + 链上资产
	Actions  []map[string]any `json:"actions,omitempty"`
	Report   *SeedReport      `json:"report,omitempty"`
	Assets   *SeedAssets      `json:"assets,omitempty"`
	Progress *seedProgress    `json:"progress,omitempty"`
}

// Seed 启动播种任务(异步,立即返回 jobId)。
func (h *SeedJobHandler) Seed(c *gin.Context) {
	var req seedStartRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		logParamError(c, "Seed", err)
		c.PureJSON(http.StatusBadRequest, types.ErrorResponse(types.ERR_INVALID_PARAMETER, "invalid request body: "+err.Error(), nil))
		return
	}
	// 已移除字段显式报错(不静默忽略)
	if err := seedLegacyFieldError(req); err != nil {
		logParamError(c, "Seed", err)
		c.PureJSON(http.StatusBadRequest, types.ErrorResponse(types.ERR_INVALID_PARAMETER, err.Error(), nil))
		return
	}
	list, err := seedResolveActionList(req)
	if err != nil {
		logParamError(c, "Seed", err)
		c.PureJSON(http.StatusBadRequest, types.ErrorResponse(types.ERR_INVALID_PARAMETER, err.Error(), nil))
		return
	}
	// 动作清单归一(自动补前置 + 参数校验 + 排序)
	opts := seedBuildRunOptions(req)
	seedPhrase := seedResolveSeedPhrase(req)
	ap, errs := seedResolveActions(list, opts, seedPhrase)
	if len(errs) > 0 {
		logParamError(c, "Seed", fmt.Errorf("%v", errs))
		c.PureJSON(http.StatusBadRequest, types.ErrorResponse(types.ERR_INVALID_PARAMETER, "动作清单校验失败", errs))
		return
	}
	plan, err := BuildSeedPlanFromActions(seedPhrase, ap.Actions)
	if err != nil {
		c.PureJSON(http.StatusBadRequest, types.ErrorResponse(types.ERR_INVALID_PARAMETER, err.Error(), nil))
		return
	}

	mc := middleware.ClientFrom(c)
	if mc == nil {
		c.PureJSON(http.StatusInternalServerError, types.ErrorResponse(types.ERR_SDK_ERROR, "no current network", nil))
		return
	}

	jobID, modules, err := h.launchJob(mc, ap, plan, req)
	if err != nil {
		if _, isConflict := err.(*seedJobConflict); isConflict {
			c.PureJSON(http.StatusConflict, types.ErrorResponse(types.ERR_INVALID_PARAMETER, err.Error(), nil))
			return
		}
		c.PureJSON(http.StatusInternalServerError, types.ErrorResponse(types.ERR_SDK_ERROR, err.Error(), nil))
		return
	}

	// 手动造数已起 → 清掉 pending:否则 watcher 下一轮会因 pending 未消费再起一个
	// 全量任务,造成重复造数。写盘失败只记日志(任务本身已启动,不受影响)。
	if cerr := clearChainPendingAll(seedChainSeenPath); cerr != nil {
		slog.Warn("clear pending failed", "requestId", requestID(c), "endpoint", "Seed", "error", cerr.Error())
	}

	c.PureJSON(http.StatusAccepted, types.SuccessResponse(gin.H{
		"jobId": jobID, "status": "running", "preset": req.Preset,
		"modules": modules,
		"actions": seedActionsSummary(ap.Actions), "configHash": ap.ConfigHash,
		"datasetId": ap.DatasetID,
	}, "seed started"))
}

// seedModulesOf 动作清单涉及的模块(去重,保持目录顺序)。
func seedModulesOf(ap seedActionPlan) []string {
	out := []string{}
	seen := map[string]bool{}
	for _, a := range ap.Actions {
		if seen[a.Spec.Module] {
			continue
		}
		seen[a.Spec.Module] = true
		out = append(out, a.Spec.Module)
	}
	return out
}

// SeedLatest 返回最近一次任务(GET /api/tool/seed/latest)。
// 用途:前端把 jobId 只存内存,刷新页面就丢,而服务端任务仍在跑。
// 本端点让前端在无 jobId 时问「最近有任务吗」,据此恢复轮询或展示报告。
// 无任务时返回 success + 空 jobId(空是正常状态,不是 404)。
func (h *SeedJobHandler) SeedLatest(c *gin.Context) {
	h.jobsMu.Lock()
	id, status, startedAt, finishedAt := h.readSeedJobBasics()
	h.jobsMu.Unlock()

	// 内存无记录(服务重启):回落磁盘最新的落盘快照
	if id == "" {
		if list := listSeedJobSnapshots(1); len(list) > 0 {
			s := list[0]
			row := gin.H{
				"jobId": s.ID, "status": s.Status, "datasetId": s.DatasetID,
				"startedAt": s.StartedAt, "finishedAt": s.FinishedAt,
			}
			if s.Report != nil {
				row["counts"] = s.Report.Counts
			}
			c.PureJSON(http.StatusOK, types.SuccessResponse(row, "ok"))
			return
		}
	}

	row := gin.H{
		"jobId": id, "status": status, "startedAt": startedAt, "finishedAt": finishedAt,
	}
	if id != "" {
		if snap, ok := h.snapshotOf(id); ok && snap.Report != nil {
			row["counts"] = snap.Report.Counts
		}
	}
	c.PureJSON(http.StatusOK, types.SuccessResponse(row, "ok"))
}

// readSeedJobBasics 取最新任务的四元组。调用方须已持 h.jobsMu;
// job 内字段(Status/StartedAt/FinishedAt 由 finish/panic 段在 job.mu 下写)
// 的读取同样要在 job.mu 下进行——审查 D-03:第一分支曾无锁读 Status。
// 前提:h.jobsMu 已锁(本函数不再加)。
func (h *SeedJobHandler) readSeedJobBasics() (id, status string, startedAt, finishedAt int64) {
	// 优先运行中的任务
	if h.runningID != "" {
		if job := h.jobs[h.runningID]; job != nil {
			job.mu.Lock()
			id, status, startedAt, finishedAt = job.ID, job.Status, job.StartedAt, job.FinishedAt
			job.mu.Unlock()
		}
	}
	// 没有运行中的:取任务表里 StartedAt 最大的一条
	if id == "" {
		var newest *seedJob
		for _, job := range h.jobs {
			if newest == nil || job.StartedAt > newest.StartedAt {
				newest = job
			}
		}
		if newest != nil {
			newest.mu.Lock()
			id, startedAt = newest.ID, newest.StartedAt
			status, finishedAt = newest.Status, newest.FinishedAt
			newest.mu.Unlock()
		}
	}
	return id, status, startedAt, finishedAt
}

// buildSnapshot 由 job 构建快照(内存态)。SeedStatus 与落盘共用。
func (h *SeedJobHandler) buildSnapshot(job *seedJob) seedJobSnapshot {
	logs := job.logTail() // 先取日志再进临界区:mutex 非重入,嵌套取锁会死锁
	job.mu.Lock()
	snap := seedJobSnapshot{
		ID: job.ID, Scale: job.Scale, Modules: job.Modules, Status: job.Status,
		Error: job.Error, StartedAt: job.StartedAt, FinishedAt: job.FinishedAt,
		Logs: logs,
		Preset: job.Preset, ConfigHash: job.ConfigHash, DatasetID: job.DatasetID,
		Progress: job.progress,
	}
	if job.plan != nil {
		// plan 发布后只读,读取无需额外同步
		snap.Config = job.plan.Config
		s := SeedPlanSummary(*job.plan)
		snap.Summary = &s
	}
	if job.actionPlan != nil {
		snap.Actions = seedActionsSummary(job.actionPlan.Actions)
	}
	if job.report != nil {
		rep := *job.report
		snap.Report = &rep
	}
	if job.assets != nil {
		as := *job.assets
		snap.Assets = &as
	}
	// 2026-12-03:命名空间前缀改为 datasetId(不再用 configHash)
	datasetID := job.DatasetID
	plan := job.plan
	job.mu.Unlock()
	snap.Stages = map[string][]string{}
	st := LoadSeedState(h.statePath)
	for module, stages := range st.Data() {
		// 模块键为 "<datasetId>:<module>":只回显本任务命名空间,显示时剥掉前缀;
		// 无前缀键属 v1 遗留数据,归 datasetId 为空的旧任务所有。
		display := module
		if i := strings.Index(module, ":"); i >= 0 {
			if module[:i] != datasetID {
				continue
			}
			display = module[i+1:]
		} else if datasetID != "" {
			continue
		}
		names := make([]string, 0, len(stages))
		for name := range stages {
			names = append(names, name)
		}
		snap.Stages[display] = names
	}
	if snap.Status == "completed" && plan != nil {
		// 地址表仅展示,私钥永不返回
		if accts, err := SeedBuildAccounts(*plan); err == nil {
			snap.Accounts = map[string]string{}
			snap.Accounts["admin"] = accts["admin"].Address
			for _, u := range plan.Users {
				snap.Accounts[u.Name] = accts[u.Name].Address
			}
			for _, tk := range plan.Tokens {
				snap.Accounts[tk.Symbol] = accts[tk.Symbol].Address
			}
			for _, s := range plan.Sfts {
				snap.Accounts["SFT:"+s.Symbol] = accts[s.Key].Address
			}
		}
	}
	return snap
}

// snapshotOf 构建任务快照(内存未命中时返回 false)。
func (h *SeedJobHandler) snapshotOf(id string) (seedJobSnapshot, bool) {
	h.jobsMu.Lock()
	job, ok := h.jobs[id]
	h.jobsMu.Unlock()
	if !ok {
		return seedJobSnapshot{}, false
	}
	return h.buildSnapshot(job), true
}

// SeedStatus 返回任务进度快照。内存未命中回落磁盘(进程重启后仍可查)。
func (h *SeedJobHandler) SeedStatus(c *gin.Context) {
	id := c.Param("id")
	if snap, ok := h.snapshotOf(id); ok {
		c.PureJSON(http.StatusOK, types.SuccessResponse(snap, "ok"))
		return
	}
	// jobID 只能是纯数字:堵 Windows 反斜杠目录穿越(审查 D14)
	if !seedValidJobID(id) {
		c.PureJSON(http.StatusNotFound, types.ErrorResponse(types.ERR_INVALID_PARAMETER, "job not found: "+id, nil))
		return
	}
	if snap, ok := loadSeedJobSnapshot(id); ok {
		c.PureJSON(http.StatusOK, types.SuccessResponse(snap, "ok"))
		return
	}
	c.PureJSON(http.StatusNotFound, types.ErrorResponse(types.ERR_INVALID_PARAMETER, "job not found: "+id, nil))
}

// SeedRuns 执行记录列表(GET /api/tool/seed/runs?limit=20)。
// 数据来自落盘快照,进程重启后仍可查;保留 7 天(启动时清理)。
func (h *SeedJobHandler) SeedRuns(c *gin.Context) {
	limit := 20
	if v := c.Query("limit"); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 && n <= 200 {
			limit = n
		}
	}
	list := listSeedJobSnapshots(limit)
	out := make([]gin.H, 0, len(list))
	for _, s := range list {
		row := gin.H{
			"jobId": s.ID, "status": s.Status, "datasetId": s.DatasetID,
			"startedAt": s.StartedAt, "finishedAt": s.FinishedAt,
			"preset": s.Preset, "error": s.Error,
		}
		if s.Report != nil {
			row["counts"] = s.Report.Counts
		}
		out = append(out, row)
	}
	c.PureJSON(http.StatusOK, types.SuccessResponse(out, "ok"))
}

// SeedTemplatesList 列出内置动作预设。
func (h *SeedJobHandler) SeedTemplatesList(c *gin.Context) {
	c.PureJSON(http.StatusOK, types.SuccessResponse(seedActionPresets(), "ok"))
}

// SeedPlanV2 计划预览(不上链)。body: {preset} | {actions} | 两者混合。
func (h *SeedJobHandler) SeedPlanV2(c *gin.Context) {
	var req seedStartRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		logParamError(c, "SeedPlanV2", err)
		c.PureJSON(http.StatusBadRequest, types.ErrorResponse(types.ERR_INVALID_PARAMETER, "invalid request body: "+err.Error(), nil))
		return
	}
	if err := seedLegacyFieldError(req); err != nil {
		logParamError(c, "SeedPlanV2", err)
		c.PureJSON(http.StatusBadRequest, types.ErrorResponse(types.ERR_INVALID_PARAMETER, err.Error(), nil))
		return
	}
	list, err := seedResolveActionList(req)
	if err != nil {
		logParamError(c, "SeedPlanV2", err)
		c.PureJSON(http.StatusBadRequest, types.ErrorResponse(types.ERR_INVALID_PARAMETER, err.Error(), nil))
		return
	}
	// 动作清单归一(与 /tool/seed 同一套口径),预览同时下发生效动作,前端据此回显勾选态
	ap, actErrs := seedResolveActions(list, seedBuildRunOptions(req), seedResolveSeedPhrase(req))
	if len(actErrs) > 0 {
		logParamError(c, "SeedPlanV2", fmt.Errorf("%v", actErrs))
		c.PureJSON(http.StatusBadRequest, types.ErrorResponse(types.ERR_INVALID_PARAMETER,
			"动作清单校验失败", actErrs))
		return
	}
	plan, err := BuildSeedPlanFromActions(seedResolveSeedPhrase(req), ap.Actions)
	if err != nil {
		c.PureJSON(http.StatusBadRequest, types.ErrorResponse(types.ERR_INVALID_PARAMETER, err.Error(), nil))
		return
	}
	c.PureJSON(http.StatusOK, types.SuccessResponse(gin.H{
		"plan": plan, "summary": SeedPlanSummary(plan),
		"configHash": ap.ConfigHash,
		"actions": seedActionsSummary(ap.Actions),
		"runOptions": ap.RunOpts,
		"estimate": seedEstimateRun(ap, plan),
	}, "ok"))
}

// SeedActionsList 下发动作目录(GET /api/tool/seed/actions)。
// 前端只需按 order 渲染有序列表 + 开关 + 通用参数表单,不为任何动作写专属 UI;
// 以后新增动作 = 后端目录注册一条,页面自动长出该项。
func (h *SeedJobHandler) SeedActionsList(c *gin.Context) {
	standard, _ := SeedActionsForPreset("standard")
	c.PureJSON(http.StatusOK, types.SuccessResponse(gin.H{
		"actions": SeedActionCatalog(),
		// 旧 config(standard 模板)转译出的默认清单:前端「一键恢复默认」用
		"defaults":    standard,
		"presets":     seedActionPresets(),
		"runOptions":  seedDefaultRunOptions(),
		"modules":     SeedModuleOrder,
		"targetKinds": []string{
			seedTargetAdmin, seedTargetIssuers, seedTargetUsers, seedTargetMultisig,
			seedTargetTokens, seedTargetSfts, seedTargetVestings, seedTargetCompliance,
			seedTargetCreds, seedTargetTxs,
		},
	}, "ok"))
}

// SeedPlanPreview 返回计划预览(不上链)。旧 GET 接口,scale=full|small 映射到动作预设。
func (h *SeedJobHandler) SeedPlanPreview(c *gin.Context) {
	scale := c.DefaultQuery("scale", "full")
	if scale != "full" && scale != "small" {
		c.PureJSON(http.StatusBadRequest, types.ErrorResponse(types.ERR_INVALID_PARAMETER, "scale must be full or small", nil))
		return
	}
	preset := scale
	if preset == "small" {
		preset = "minimal"
	}
	list, err := SeedActionsForPreset(preset)
	if err != nil {
		c.PureJSON(http.StatusBadRequest, types.ErrorResponse(types.ERR_INVALID_PARAMETER, err.Error(), nil))
		return
	}
	phrase := c.DefaultQuery("seedPhrase", SeedDefaultPhrase)
	ap, errs := seedResolveActions(list, seedDefaultRunOptions(), phrase)
	if len(errs) > 0 {
		c.PureJSON(http.StatusBadRequest, types.ErrorResponse(types.ERR_INVALID_PARAMETER, "动作清单校验失败", errs))
		return
	}
	plan, err := BuildSeedPlanFromActions(phrase, ap.Actions)
	if err != nil {
		c.PureJSON(http.StatusBadRequest, types.ErrorResponse(types.ERR_INVALID_PARAMETER, err.Error(), nil))
		return
	}
	plan.Scale = scale
	// 形状兼容:plan 字段仍在顶层,只追加 estimate(不破坏既有调用方)
	raw, mErr := json.Marshal(plan)
	var merged map[string]any
	if mErr == nil && json.Unmarshal(raw, &merged) == nil {
		merged["estimate"] = seedEstimateRun(ap, plan)
		c.PureJSON(http.StatusOK, types.SuccessResponse(merged, "ok"))
		return
	}
	c.PureJSON(http.StatusOK, types.SuccessResponse(plan, "ok"))
}

// seedNormalizeModules 校验并补齐模块依赖(compliance → vc)。
func seedNormalizeModules(modules []string) ([]string, error) {
	valid := map[string]bool{}
	for _, m := range SeedModuleOrder {
		valid[m] = true
	}
	if len(modules) == 0 {
		return append([]string{}, SeedModuleOrder...), nil
	}
	has := map[string]bool{}
	for _, m := range modules {
		if !valid[m] {
			return nil, fmt.Errorf("未知模块 %q", m)
		}
		has[m] = true
	}
	if has["compliance"] && !has["vc"] {
		has["vc"] = true
	}
	// vesting 复用 tokens 模块代币(复用/补建都在 tokens 模块落地),强制前置依赖
	if has["vesting"] && !has["tokens"] {
		has["tokens"] = true
	}
	out := []string{}
	for _, m := range SeedModuleOrder {
		if has[m] {
			out = append(out, m)
		}
	}
	return out, nil
}

var _ = milon.WithRequestID // 保留 SDK 引用


// ==================== 任务启动(HTTP 与自动生成共用) ====================

// seedJobConflict 已有任务在运行(调用方据此返回 409)。
type seedJobConflict struct{ msg string }

func (e *seedJobConflict) Error() string { return e.msg }

// launchJob 构造并启动任务,返回 jobID 与涉及模块。
// 被 Seed(HTTP) 与链重置自动生成(checkOnce)共用,避免两处逻辑漂移。
func (h *SeedJobHandler) launchJob(mc *milon.Client, ap seedActionPlan, plan SeedPlan, req seedStartRequest) (string, []string, error) {
	h.jobsMu.Lock()
	if h.runningID != "" {
		status := "running"
		if job := h.jobs[h.runningID]; job != nil {
			status = job.Status
		}
		id := h.runningID
		h.jobsMu.Unlock()
		return "", nil, &seedJobConflict{msg: fmt.Sprintf(
			"已有播种任务在运行(id=%s, status=%s);等待完成或重启后重试", id, status)}
	}
	jobID := fmt.Sprintf("%d", time.Now().UnixNano())
	modules := seedModulesOf(ap)
	job := &seedJob{
		ID: jobID, Modules: modules, SeedPhrase: plan.SeedPhrase,
		Status: "running", StartedAt: time.Now().UnixMilli(),
		Preset: req.Preset, ConfigHash: ap.ConfigHash, DatasetID: ap.DatasetID, plan: &plan,
		actionPlan: &ap,
	}
	h.jobs[jobID] = job
	h.runningID = jobID
	h.jobsMu.Unlock()

	// 登记 datasetId → seedPhrase:前端下拉框要显示可读短语,查不到会被标 legacy。
	_ = ensureSeedDatasetRegistered(seedDatasetRegistryPath, ap.DatasetID, plan.SeedPhrase)

	// 启动即落盘:进程若在跑的中途重启,轮询器靠这份 running 快照判定续跑(D7)
	if snap, ok := h.snapshotOf(jobID); ok {
		_ = saveSeedJobSnapshot(snap)
	}

	statePath := h.statePath
	go func() {
		defer func() {
			if rec := recover(); rec != nil {
				job.addLog("✗ panic: %v", rec)
				job.mu.Lock()
				job.Status = "failed"
				job.Error = fmt.Sprintf("panic: %v", rec)
				job.FinishedAt = time.Now().UnixMilli()
				job.mu.Unlock()
				h.jobsMu.Lock()
				if h.runningID == jobID {
					h.runningID = ""
				}
				h.jobsMu.Unlock()
			}
		}()
		r := &seedRunner{
			mc:    mc,
			plan:  plan,
			jobID: jobID,
			state: func() *SeedState {
				if ap.RunOpts.Reset {
					// 全清重跑:锁内清盘(审查 D-02),再 Load 与磁盘一致的实例
					_ = mutateSeedStateFile(statePath, func(disk *SeedState) { disk.Reset() })
				}
				st := LoadSeedState(statePath)
				st.UsePrefix(ap.DatasetID)
				return st
			}(),
			logf: job.addLog,
		}
		// progress:每个目标后更新内存进度(不落盘,避免 100 步 × 写整份快照)
		r.progress = func(done, total int, action, label string) {
			job.setProgress(seedProgress{
				Total: total, Done: done, Action: action, Label: label,
				ElapsedMs: time.Since(r.progStart).Milliseconds(),
			}.withElapsed(0))
		}
		// checkpoint 引用 r 自身,故在字面量之外挂上
		r.checkpoint = func() {
			job.setProgress(seedProgress{
				Total: r.progTotal, Done: r.progDone,
				Action: r.progAction, Label: r.progLabel,
				ElapsedMs: time.Since(r.progStart).Milliseconds(),
			}.withElapsed(0))
			if snap, ok := h.snapshotOf(jobID); ok {
				_ = saveSeedJobSnapshot(snap)
			}
		}
		err := r.runActions(ap)
		job.finish(r.rep != nil, r.report, r.assets, err)
		// 账号本快照:把本次全部派生账户(含私钥)写进该数据集,
		// 前端按数据集下拉联动读取。失败不影响任务结果。
		if serr := h.seedSaveAccountSnapshotFor(plan, ap.DatasetID); serr != nil {
			job.addLog("⚠ 账号本快照写入失败: %v", serr)
		} else {
			job.addLog("✓ 账号本快照已写入(data/account_book/%s.json)", ap.DatasetID)
		}
		h.jobsMu.Lock()
		if h.runningID == jobID {
			h.runningID = ""
		}
		h.jobsMu.Unlock()
		if snap, ok := h.snapshotOf(jobID); ok {
			_ = saveSeedJobSnapshot(snap)
		}
	}()

	return jobID, modules, nil
}

// launchJobByRequest 由请求体启动(自动生成用:只需 preset)。
func (h *SeedJobHandler) launchJobByRequest(mc *milon.Client, req seedStartRequest) (string, error) {
	list, err := seedResolveActionList(req)
	if err != nil {
		return "", err
	}
	opts := seedBuildRunOptions(req)
	seedPhrase := seedResolveSeedPhrase(req)
	ap, errs := seedResolveActions(list, opts, seedPhrase)
	if len(errs) > 0 {
		return "", fmt.Errorf("动作清单校验失败: %v", errs)
	}
	plan, err := BuildSeedPlanFromActions(seedPhrase, ap.Actions)
	if err != nil {
		return "", err
	}
	jobID, _, err := h.launchJob(mc, ap, plan, req)
	return jobID, err
}
