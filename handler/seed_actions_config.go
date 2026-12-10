// handler/seed_actions_config.go
package handler

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"
)

// ==================== 动作清单:配置模型、preset 转译、校验归一 ====================
//
// 唯一入口是动作清单 {actions:[{id,enabled,params,targets}]}(2026-11-30):
// 归一化(补前置/校验/排序)后交给执行器,同时由 seedPlanSpecFromActions
// 单向派生计划规格。不再有「config 转译」与「参数回写」两个方向。

// SeedActionConfig 用户侧单个动作的配置。
type SeedActionConfig struct {
	ID       string         `json:"id"`
	Enabled  bool           `json:"enabled"`
	Params   map[string]any `json:"params,omitempty"`
	Targets  []string       `json:"targets,omitempty"`  // 目标域覆盖(留空 = 目录默认)
	Critical *bool          `json:"critical,omitempty"` // 失败是否中止整轮(留空 = 目录默认)
}

// SeedRunOptions 全局执行旋钮(不属于任何单个动作)。
type SeedRunOptions struct {
	OnError          string   `json:"onError"`           // continue(默认) | stop
	TransientRetries int      `json:"transientRetries"`  // 瞬态重试次数(不含首次),默认 3
	BackoffBaseMs    int      `json:"backoffBaseMs"`     // 退避基数,默认 800
	BackoffMaxMs     int      `json:"backoffMaxMs"`      // 退避封顶,默认 8000
	ThrottleMs       int      `json:"throttleMs"`        // 每笔提交后固定间隔,默认 0;治 verify queue full
	DryRun           bool     `json:"dryRun"`            // 只解析与校验,不上链
	Reset            bool     `json:"reset"`             // 清空本命名空间幂等状态后重跑
	Modules          []string `json:"modules,omitempty"` // 兼容旧 modules 过滤
	ReportPath       string   `json:"reportPath"`
	AssetsPath       string   `json:"assetsPath"`
}

const (
	seedDefaultReportPath = "data/seed_report.json"
	seedDefaultAssetsPath = "data/seed_assets.json"
)

func seedDefaultRunOptions() SeedRunOptions {
	return SeedRunOptions{
		OnError: "continue", TransientRetries: 3,
		BackoffBaseMs: 800, BackoffMaxMs: 8000, ThrottleMs: 0,
		ReportPath: seedDefaultReportPath, AssetsPath: seedDefaultAssetsPath,
	}
}

// normalize 填默认值并夹住越界输入(0/空 = 用默认,负数 = 关掉)。
func (o SeedRunOptions) normalize() SeedRunOptions {
	d := seedDefaultRunOptions()
	if o.OnError == "" {
		o.OnError = d.OnError
	}
	if o.OnError != "continue" && o.OnError != "stop" {
		o.OnError = d.OnError
	}
	if o.TransientRetries == 0 {
		o.TransientRetries = d.TransientRetries
	}
	if o.TransientRetries < 0 {
		o.TransientRetries = 0
	}
	if o.TransientRetries > 10 {
		o.TransientRetries = 10
	}
	if o.BackoffBaseMs <= 0 {
		o.BackoffBaseMs = d.BackoffBaseMs
	}
	if o.BackoffMaxMs <= 0 {
		o.BackoffMaxMs = d.BackoffMaxMs
	}
	if o.ThrottleMs < 0 {
		o.ThrottleMs = 0
	}
	if o.ThrottleMs > 60000 {
		o.ThrottleMs = 60000
	}
	if o.ReportPath == "" {
		o.ReportPath = d.ReportPath
	}
	if o.AssetsPath == "" {
		o.AssetsPath = d.AssetsPath
	}
	return o
}

// retryPolicy 旋钮 → 重试策略。
func (o SeedRunOptions) retryPolicy() seedRetryPolicy {
	return seedRetryPolicy{
		MaxAttempts: o.TransientRetries + 1,
		Base:        msDur(o.BackoffBaseMs),
		Max:         msDur(o.BackoffMaxMs),
		Throttle:    msDur(o.ThrottleMs),
	}
}

func msDur(ms int) time.Duration {
	if ms <= 0 {
		return 0
	}
	return time.Duration(ms) * time.Millisecond
}

// ==================== 已解析动作 ====================

// seedParams 合并默认值后的参数表(带类型安全取值)。
type seedParams map[string]any

func (p seedParams) Int(key string, def int64) int64 {
	if v, ok := p[key]; ok {
		if n, ok := seedCoerceInt(v); ok {
			return n
		}
	}
	return def
}

func (p seedParams) Uint(key string, def uint64) uint64 {
	n := p.Int(key, -1)
	if n < 0 {
		return def
	}
	return uint64(n)
}

// Str 取字符串参数。空串/纯空白视为「未设置」,回落 def——
// 否则目录里 pStr(..., "") 的声明会把 "" 写进 params,让调用方的
// 「留空 = 用计划里的值」逻辑永远失效(2026-12-03 合规链路 14 条失败的根因)。
func (p seedParams) Str(key, def string) string {
	if v, ok := p[key]; ok {
		if s, ok := v.(string); ok {
			if s = strings.TrimSpace(s); s != "" {
				return s
			}
			return def
		}
		if s := strings.TrimSpace(fmt.Sprint(v)); s != "" {
			return s
		}
	}
	return def
}

func (p seedParams) Bool(key string, def bool) bool {
	if v, ok := p[key]; ok {
		switch b := v.(type) {
		case bool:
			return b
		case string:
			if s, err := strconv.ParseBool(strings.TrimSpace(b)); err == nil {
				return s
			}
		case float64:
			return b != 0
		case int:
			return b != 0
		}
	}
	return def
}

// StrList 取字符串列表。空列表视为「未设置」,回落 def(与 Str 同语义)。
func (p seedParams) StrList(key string, def []string) []string {
	v, ok := p[key]
	if !ok || v == nil {
		return def
	}
	switch list := v.(type) {
	case []string:
		if len(list) == 0 {
			return def
		}
		return list
	case []any:
		out := make([]string, 0, len(list))
		for _, it := range list {
			if s, ok := it.(string); ok && strings.TrimSpace(s) != "" {
				out = append(out, s)
			} else if it != nil {
				out = append(out, fmt.Sprint(it))
			}
		}
		if len(out) == 0 {
			return def
		}
		return out
	case string:
		// 容错:逗号分隔字符串
		parts := strings.Split(list, ",")
		out := make([]string, 0, len(parts))
		for _, s := range parts {
			if s = strings.TrimSpace(s); s != "" {
				out = append(out, s)
			}
		}
		if len(out) == 0 {
			return def
		}
		return out
	}
	return def
}

func (p seedParams) IntList(key string, def []int64) []int64 {
	v, ok := p[key]
	if !ok || v == nil {
		return def
	}
	switch list := v.(type) {
	case []int64:
		return list
	case []any:
		out := make([]int64, 0, len(list))
		for _, it := range list {
			if n, ok := seedCoerceInt(it); ok {
				out = append(out, n)
			}
		}
		if len(out) == 0 {
			return def
		}
		return out
	case []uint8:
		out := make([]int64, 0, len(list))
		for _, b := range list {
			out = append(out, int64(b))
		}
		return out
	}
	return def
}

// seedCoerceInt JSON 解码出来的数字是 float64;字符串数字也接受(手填 JSON 常见)。
func seedCoerceInt(v any) (int64, bool) {
	switch n := v.(type) {
	case int:
		return int64(n), true
	case int64:
		return n, true
	case uint64:
		return int64(n), true
	case uint32:
		return int64(n), true
	case uint8:
		return int64(n), true
	case float64:
		return int64(n), true
	case float32:
		return int64(n), true
	case json.Number:
		i, err := n.Int64()
		return i, err == nil
	case string:
		s := strings.TrimSpace(n)
		if s == "" {
			return 0, false
		}
		i, err := strconv.ParseFloat(s, 64)
		if err != nil {
			return 0, false
		}
		return int64(i), true
	}
	return 0, false
}

// seedResolvedAction 交给执行器的最终形态。
type seedResolvedAction struct {
	Spec     SeedActionSpec `json:"spec"`
	Params   seedParams     `json:"params"`
	Targets  []string       `json:"targets"`
	Critical bool           `json:"critical"`
}

// seedActionPlan 已解析、已排序、只含启用项的动作清单。
type seedActionPlan struct {
	Actions    []seedResolvedAction `json:"actions"`
	RunOpts    SeedRunOptions       `json:"runOptions"`
	ConfigHash string               `json:"configHash"` // 动作清单指纹(报告追溯用)
	DatasetID  string               `json:"datasetId"`  // 命名空间(仅由 seedPhrase 决定)
}

// ==================== 校验 + 归一 ====================

// seedNormalizeActions 校验动作清单并归一:
//   - 丢弃未知 id(记错误)、去重(后者覆盖前者)
//   - 自动补前置(勾 tok.mint 自动勾 tok.create;ms.create 会带出 ms.did,顺序错了链端 285)
//   - targets 必须属于目录声明的 targetKinds
//   - params 未知键记错误;类型/枚举/范围校验
//   - 补全缺省参数值
//   - 按目录 order 排序
//   - runOptions.modules 非空时按模块过滤(兼容旧口径)
func seedNormalizeActions(list []SeedActionConfig, opts SeedRunOptions) ([]seedResolvedAction, []string) {
	var errs []string
	addf := func(format string, a ...any) { errs = append(errs, fmt.Sprintf(format, a...)) }

	catalog := seedActionCatalog()
	byID := map[string]SeedActionSpec{}
	orderByID := map[string]int{}
	for i, spec := range catalog {
		byID[spec.ID] = spec
		orderByID[spec.ID] = i
	}

	// 去重:同 id 后者覆盖前者
	merged := map[string]SeedActionConfig{}
	order := []string{}
	for _, a := range list {
		if a.ID == "" {
			addf("actions: 存在缺 id 的条目")
			continue
		}
		if _, ok := byID[a.ID]; !ok {
			addf("actions[%s]: 未知动作 id(用 GET /api/tool/seed/actions 查目录)", a.ID)
			continue
		}
		if _, seen := merged[a.ID]; !seen {
			order = append(order, a.ID)
		}
		merged[a.ID] = a
	}

	// 自动补前置(传递闭包):被依赖的动作即使没勾也要开,否则链端必失败
	enabled := map[string]bool{}
	for _, id := range order {
		if merged[id].Enabled {
			enabled[id] = true
		}
	}
	// acct.faucet 是账户规划动作:账户是任何播种的地基(签名者/接收人/签发对象都从它取),
	// 无论是否勾领水都必须派生账户。旧实现里它恒 enabled,新口径保持该语义。
	// 是否真的领水由 targets 决定(去掉 users 即不给普通户领水)。
	if _, seen := merged["acct.faucet"]; seen {
		m := merged["acct.faucet"]
		m.Enabled = true
		merged["acct.faucet"] = m
	} else {
		merged["acct.faucet"] = SeedActionConfig{ID: "acct.faucet", Enabled: true}
		order = append(order, "acct.faucet")
	}
	enabled["acct.faucet"] = true
	var pull func(id string)
	pull = func(id string) {
		spec, ok := byID[id]
		if !ok {
			return
		}
		for _, req := range spec.Requires {
			if enabled[req] {
				continue
			}
			enabled[req] = true
			if m, seen := merged[req]; seen {
				m.Enabled = true
				merged[req] = m
			} else {
				// 被补出的前置动作可能已由调用方带上了 params(只是没 enabled):
				// 此时必须保留,否则用户设的 count/decimals 会被默认值覆盖。
				merged[req] = SeedActionConfig{ID: req, Enabled: true}
				order = append(order, req)
			}
			pull(req)
		}
	}
	for _, id := range append([]string{}, order...) {
		if enabled[id] {
			pull(id)
		}
	}

	// modules 过滤(兼容旧口径):只保留指定模块的动作,连带其前置
	// (前置即使不在选中模块也必须跑,否则链端必失败——如 vesting 依赖 tokens)
	if len(opts.Modules) > 0 {
		keep := map[string]bool{}
		for _, m := range opts.Modules {
			if m = strings.TrimSpace(m); m != "" {
				keep[m] = true
			}
		}
		filtered := map[string]bool{}
		var mark func(id string)
		mark = func(id string) {
			spec, ok := byID[id]
			if !ok || filtered[id] || !enabled[id] {
				return
			}
			filtered[id] = true
			for _, req := range spec.Requires {
				mark(req)
			}
		}
		for _, id := range order {
			if enabled[id] && keep[byID[id].Module] {
				mark(id)
			}
		}
		enabled = filtered
	}

	// 参数校验 + 默认值补全 + 排序
	out := make([]seedResolvedAction, 0, len(enabled))
	ids := make([]string, 0, len(enabled))
	for id := range enabled {
		ids = append(ids, id)
	}
	sort.Slice(ids, func(i, j int) bool { return orderByID[ids[i]] < orderByID[ids[j]] })

	for _, id := range ids {
		spec := byID[id]
		cfg := merged[id]
		params := seedParams{}
		for _, p := range spec.Params {
			if p.Default != nil {
				params[p.Key] = p.Default
			}
		}
		for k, v := range cfg.Params {
			if _, ok := seedActionParam(spec, k); !ok {
				addf("actions[%s].params.%s: 未知参数(该动作无此旋钮)", id, k)
				continue
			}
			params[k] = v
		}
		if verrs := seedValidateParams(spec, params); len(verrs) > 0 {
			errs = append(errs, verrs...)
		}
		targets := cfg.Targets
		if len(targets) == 0 {
			targets = spec.Targets
		}
		for _, t := range targets {
			if !seedTargetAllowed(spec, t) {
				addf("actions[%s].targets[%s]: 该动作不作用于此目标域(可选 %v)", id, t, spec.Targets)
			}
		}
		critical := spec.Critical
		if cfg.Critical != nil {
			critical = *cfg.Critical
		}
		if opts.OnError == "stop" {
			critical = true
		}
		out = append(out, seedResolvedAction{
			Spec: spec, Params: params, Targets: targets, Critical: critical,
		})
	}
	return out, errs
}

// seedTargetAllowed 归一阶段校验:targetKind 域名须在动作声明的域内;
// 具体实体 key(非域名)放行,存在性留到计划构建后由
// seedValidateTargetsAgainstPlan 校验(归一阶段拿不到计划)。
func seedTargetAllowed(spec SeedActionSpec, target string) bool {
	if !seedIsTargetKind(target) {
		return true
	}
	for _, t := range spec.Targets {
		if t == target {
			return true
		}
	}
	return false
}

// seedValidateParams 按 schema 校验类型、枚举与范围。
func seedValidateParams(spec SeedActionSpec, p seedParams) []string {
	var errs []string
	addf := func(format string, a ...any) { errs = append(errs, fmt.Sprintf(format, a...)) }
	for _, ps := range spec.Params {
		v, ok := p[ps.Key]
		if !ok || v == nil {
			continue
		}
		switch ps.Type {
		case "int", "uint":
			n, conv := seedCoerceInt(v)
			if !conv {
				addf("actions[%s].params.%s: 需为整数, got %v", spec.ID, ps.Key, v)
				continue
			}
			if ps.Type == "uint" && n < 0 {
				addf("actions[%s].params.%s: 不能为负, got %d", spec.ID, ps.Key, n)
			}
			if ps.Min != nil && n < *ps.Min {
				addf("actions[%s].params.%s: 须 ≥ %d, got %d", spec.ID, ps.Key, *ps.Min, n)
			}
			if ps.Max != nil && n > *ps.Max {
				addf("actions[%s].params.%s: 须 ≤ %d, got %d", spec.ID, ps.Key, *ps.Max, n)
			}
		case "bool":
			switch v.(type) {
			case bool, string, float64, int:
			default:
				addf("actions[%s].params.%s: 需为布尔, got %T", spec.ID, ps.Key, v)
			}
		case "string":
			if _, isStr := v.(string); !isStr {
				addf("actions[%s].params.%s: 需为字符串, got %T", spec.ID, ps.Key, v)
			}
		case "enum":
			s, isStr := v.(string)
			if !isStr {
				addf("actions[%s].params.%s: 需为字符串枚举, got %T", spec.ID, ps.Key, v)
				continue
			}
			found := false
			for _, opt := range ps.Enum {
				if opt == s {
					found = true
					break
				}
			}
			if !found {
				addf("actions[%s].params.%s: 非法取值 %q(可选 %v)", spec.ID, ps.Key, s, ps.Enum)
			}
		case "stringList", "intList":
			switch v.(type) {
			case []any, []string, []int64, []uint8, string:
			default:
				addf("actions[%s].params.%s: 需为数组, got %T", spec.ID, ps.Key, v)
			}
		}
	}
	return errs
}

// seedResolveActions 全链路:归一校验 → 计算 configHash 与 datasetId。
// 2026-11-30 起不再有「回写配置」这一步:动作清单是唯一真相源,计划由
// seedPlanSpecFromActions 单向派生,冲突根除。
// 2026-12-03:命名空间改为仅由 seedPhrase 决定(seedDatasetID),ConfigHash 降级为
// 动作清单指纹(报告追溯用)——否则改任一参数就换命名空间,旧数据成孤儿。
func seedResolveActions(list []SeedActionConfig, opts SeedRunOptions, seedPhrase string) (seedActionPlan, []string) {
	opts = opts.normalize()
	resolved, errs := seedNormalizeActions(list, opts)
	if len(errs) > 0 {
		return seedActionPlan{RunOpts: opts}, errs
	}
	hash := seedActionPlanHash(resolved)
	return seedActionPlan{
		Actions: resolved, RunOpts: opts,
		ConfigHash: hash, DatasetID: seedDatasetID(seedPhrase),
	}, nil
}

// seedDatasetID 数据集命名空间:仅由 seed 短语决定。
// 同短语 → 同命名空间(加实体/改参数不换空间,旧数据始终可见);
// 不同短语 → 不同空间(天然隔离)。
// 与 seedActionPlanHash 的区别:后者是动作清单指纹,仅供报告追溯,不再是命名空间。
func seedDatasetID(seedPhrase string) string {
	sum := sha256.Sum256([]byte("dataset\x00" + seedPhrase))
	return hex.EncodeToString(sum[:])[:16]
}

// seedActionPlanHash 动作清单指纹:sha256(规范 JSON) 前 16 hex。
// 2026-12-03 起不再作为命名空间(命名空间见 seedDatasetID),仅用于报告追溯。
func seedActionPlanHash(actions []seedResolvedAction) string {
	type row struct {
		ID       string         `json:"id"`
		Params   map[string]any `json:"params"`
		Targets  []string       `json:"targets"`
		Critical bool           `json:"critical"`
	}
	rows := make([]row, 0, len(actions))
	for _, a := range actions {
		rows = append(rows, row{
			ID: a.Spec.ID, Params: a.Params, Targets: a.Targets, Critical: a.Critical,
		})
	}
	raw, _ := json.Marshal(rows)
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])[:16]
}

// seedActionsSummary 动作清单摘要(状态回显用)。
func seedActionsSummary(actions []seedResolvedAction) []map[string]any {
	out := make([]map[string]any, 0, len(actions))
	for _, a := range actions {
		out = append(out, map[string]any{
			"id": a.Spec.ID, "label": a.Spec.Label, "module": a.Spec.Module,
			"targets": a.Targets, "critical": a.Critical, "params": a.Params,
		})
	}
	return out
}

// ==================== targets:targetKind 域名 + 具体实体 key ====================
// 2026-12-03:Targets 除域名(如 sfts)外还接受计划内实体 key(如 set01 / set01|transferable),
// 用于「只给某一个已有 SFT 加 slot」。归一阶段拿不到计划,故具体 key 的存在性
// 在 BuildSeedPlanFromActions 之后由 seedValidateTargetsAgainstPlan 校验。

// seedIsTargetKind 判断是否为已定义的 targetKind 域名。
func seedIsTargetKind(s string) bool {
	switch s {
	case seedTargetAdmin, seedTargetIssuers, seedTargetUsers, seedTargetMultisig,
		seedTargetTokens, seedTargetSfts, seedTargetVestings, seedTargetCompliance,
		seedTargetCreds, seedTargetTxs, seedTargetStakings, seedTargetDexes,
		seedTargetCollections:
		return true
	}
	return false
}

// seedValidateTargetsAgainstPlan 校验具体实体 key 在计划内存在。
// targetKind 域名跳过(由 seedTargetAllowed 在归一阶段校验)。
func seedValidateTargetsAgainstPlan(actionID string, targets []string, plan SeedPlan) error {
	for _, tgt := range targets {
		if seedIsTargetKind(tgt) {
			continue
		}
		if !seedEntityKeyInPlan(tgt, plan) {
			return fmt.Errorf("actions[%s].targets[%s]: 计划内不存在该实体(检查 sft.create/tok.create 等上游动作的 count)", actionID, tgt)
		}
	}
	return nil
}

// seedEntityKeyInPlan 实体 key 是否存在于计划(支持 "set01" 与 "set01|transferable" 两种粒度)。
func seedEntityKeyInPlan(key string, plan SeedPlan) bool {
	base, scene := key, ""
	if i := strings.Index(key, "|"); i >= 0 {
		base, scene = key[:i], key[i+1:]
	}
	for _, s := range plan.Sfts {
		if s.Key != base {
			continue
		}
		if scene == "" {
			return true
		}
		// 场景段不带 # = 该场景任意序号;带 #n = 精确序号
		key, idx := seedParseSlotScene(scene)
		exact := strings.Contains(scene, "#")
		for _, sc := range s.Scenarios {
			if sc.Key != key {
				continue
			}
			if !exact || seedScenarioMatches(sc, key, idx) {
				return true
			}
		}
		return false
	}
	for _, v := range plan.Vestings {
		if v.Key == base {
			if scene == "" {
				return true
			}
			for _, rr := range v.Recipients {
				if rr.Name == scene {
					return true
				}
			}
			return false
		}
	}
	for _, tk := range plan.Tokens {
		if tk.Symbol == base && scene == "" {
			return true
		}
	}
	for _, c := range plan.Compliance {
		if c.Symbol == base && scene == "" {
			return true
		}
	}
	for _, m := range plan.Multisig {
		if m.Name == base && scene == "" {
			return true
		}
	}
	if plan.Admin.Name == base && scene == "" {
		return true
	}
	for _, u := range plan.Users {
		if u.Name == base && scene == "" {
			return true
		}
	}
	for _, is := range plan.Issuers {
		if is.Name == base && scene == "" {
			return true
		}
	}
	for _, sp := range plan.Stakings {
		if sp.Key == base && scene == "" {
			return true
		}
	}
	for _, dm := range plan.Dexes {
		if dm.Key == base && scene == "" {
			return true
		}
	}
	for _, col := range plan.Collections {
		if col.Key == base && scene == "" {
			return true
		}
	}
	return false
}
