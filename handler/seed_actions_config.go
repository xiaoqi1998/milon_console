// handler/seed_actions_config.go
package handler

import (
	"encoding/json"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"
)

// ==================== 动作清单:配置模型、preset 转译、校验归一 ====================
//
// 三种入口最终都收敛成同一份「已解析动作清单」交给执行器:
//   1. 旧口径 {config | preset+overrides | scale}  → seedActionsFromConfig 转译(兼容保留)
//   2. 新口径 {actions:[{id,enabled,params,targets}]} → 直接归一
//   3. 混合   旧口径给阵容/计划,actions 只覆盖个别动作 → seedMergeActions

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
	OnError          string   `json:"onError"`          // continue(默认) | stop
	TransientRetries int      `json:"transientRetries"` // 瞬态重试次数(不含首次),默认 3
	BackoffBaseMs    int      `json:"backoffBaseMs"`    // 退避基数,默认 800
	BackoffMaxMs     int      `json:"backoffMaxMs"`     // 退避封顶,默认 8000
	ThrottleMs       int      `json:"throttleMs"`       // 每笔提交后固定间隔,默认 0;治 verify queue full
	DryRun           bool     `json:"dryRun"`           // 只解析与校验,不上链
	Reset            bool     `json:"reset"`            // 清空本命名空间幂等状态后重跑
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

func (p seedParams) Str(key, def string) string {
	if v, ok := p[key]; ok {
		if s, ok := v.(string); ok {
			return s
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
	ConfigHash string               `json:"configHash"`
}

// ==================== 旧 SeedConfig → 动作清单转译 ====================

// seedActionsFromConfig 把旧口径旋钮转译成动作清单(用户确认「旧 config 内部转译」)。
// 转译只决定 enabled / targets / 少量 plan 参数;其余参数走目录默认值,
// 因此 preset(minimal/standard/full)的行为与旧实现一致。
func seedActionsFromConfig(cfg SeedConfig) []SeedActionConfig {
	out := []SeedActionConfig{}
	add := func(id string, enabled bool, targets []string, params map[string]any) {
		out = append(out, SeedActionConfig{ID: id, Enabled: enabled, Targets: targets, Params: params})
	}
	people := func(extra bool) []string {
		base := []string{seedTargetAdmin, seedTargetIssuers}
		if extra {
			base = append(base, seedTargetUsers)
		}
		return base
	}

	// accounts:领水与 DID 对 admin/issuers 恒开(全局 gas 池与签发方),普通账号看开关
	add("acct.faucet", true, people(cfg.Accounts.Faucet), map[string]any{
		"minBalance": seedMinBalance / seedMil,
	})
	add("acct.did", true, people(cfg.Accounts.DID), map[string]any{})
	add("acct.balance_tiers", len(cfg.Accounts.BalanceTiers) > 0, []string{seedTargetUsers},
		map[string]any{"tiers": cfg.Accounts.BalanceTiers, "adminReserve": seedAdminGasReserve / seedMil})

	// multisig
	msOn := cfg.Multisig.Count > 0
	msTargets := []string{seedTargetMultisig}
	add("ms.pq_owner", msOn, msTargets, map[string]any{"curve": "fndsa512"})
	add("ms.faucet", msOn && cfg.Multisig.Faucet, msTargets, map[string]any{})
	add("ms.did", msOn && cfg.Multisig.DID, msTargets, map[string]any{})
	add("ms.create", msOn, msTargets, map[string]any{
		"signers": cfg.Multisig.Signers, "threshold": cfg.Multisig.Threshold,
	})

	// tokens
	tokOn := cfg.Tokens.Count > 0
	tokTargets := []string{seedTargetTokens}
	decimals := make([]any, 0, len(cfg.Tokens.Decimals))
	for _, d := range cfg.Tokens.Decimals {
		decimals = append(decimals, int64(d))
	}
	add("tok.create", tokOn, tokTargets, map[string]any{
		"count": cfg.Tokens.Count, "decimals": decimals,
	})
	add("tok.mint", tokOn, tokTargets, map[string]any{"mode": "matrix", "retryMax": seedMintRetryMax})
	add("tok.freeze_demo", tokOn && cfg.Tokens.FreezeDemo, tokTargets, map[string]any{})

	// sft:旧 postOps 一个 bool 管五件事 → 拆成五个独立动作,同开同关
	sftOn := cfg.SFT.Count > 0
	sftTargets := []string{seedTargetSfts}
	scenarios := make([]any, 0, len(cfg.SFT.Scenarios))
	for _, s := range cfg.SFT.Scenarios {
		scenarios = append(scenarios, s)
	}
	add("sft.create", sftOn, sftTargets, map[string]any{"count": cfg.SFT.Count})
	add("sft.slot", sftOn, sftTargets, map[string]any{
		"slotsPerSft": cfg.SFT.SlotsPerSft, "tokensPerSlot": cfg.SFT.TokensPerSlot,
		"scenarios": scenarios,
	})
	for _, id := range []string{"sft.post_burn", "sft.post_transfer", "sft.post_reject_transfer",
		"sft.post_freeze", "sft.post_merge"} {
		add(id, sftOn && cfg.SFT.PostOps, sftTargets, map[string]any{})
	}

	// vesting
	vestOn := cfg.Vesting.Plans > 0
	vestTargets := []string{seedTargetVestings}
	add("vest.mint_escrow", vestOn, vestTargets, map[string]any{})
	names := make([]any, 0, len(cfg.Vesting.Names))
	for _, n := range cfg.Vesting.Names {
		names = append(names, n)
	}
	add("vest.create", vestOn, vestTargets, map[string]any{
		"plans": cfg.Vesting.Plans, "recipients": cfg.Vesting.Recipients,
		"random": cfg.Vesting.Random, "names": names,
		"total": cfg.Vesting.Total, "initial": cfg.Vesting.Initial,
		"cliffSeconds": cfg.Vesting.CliffSeconds, "periodSeconds": cfg.Vesting.PeriodSeconds,
		"periods": cfg.Vesting.Periods, "startDelaySeconds": cfg.Vesting.StartDelaySeconds,
	})
	add("vest.claim", vestOn && cfg.Vesting.Claim, vestTargets, map[string]any{"who": "all"})

	// vc
	vcOn := cfg.Accounts.VcCert
	add("vc.issue", vcOn, []string{seedTargetUsers}, map[string]any{"certifies": "plan"})
	add("vc.freeze", vcOn, []string{seedTargetCreds}, map[string]any{})
	add("vc.revoke", vcOn, []string{seedTargetCreds}, map[string]any{})

	// compliance:八段全部按 complianceCount 同开同关(细粒度可在新口径里单独关)
	cmpOn := cfg.Tokens.ComplianceCount > 0
	cmpTargets := []string{seedTargetCompliance}
	for _, id := range []string{"cmp.credential_id", "cmp.create_token", "cmp.set_mode",
		"cmp.add_requirement", "cmp.mint_to_minter", "cmp.accept_transfer",
		"cmp.reject_uncertified", "cmp.verify_config"} {
		add(id, cmpOn, cmpTargets, map[string]any{})
	}

	// txs:旧实现恒跑,计划为空时 handler 自然 no-op
	add("tx.mil_transfer", true, []string{seedTargetTxs}, map[string]any{})
	add("tx.batch_transfer", true, []string{seedTargetTxs}, map[string]any{})
	add("tx.expect_fail", true, []string{seedTargetTxs}, map[string]any{})
	return out
}

// seedMergeActions base 之上按 id 覆盖(用户显式传的 wins)。
// 一旦显式传了动作清单,它即「唯一真相源」:base 里未被声明的动作一律关闭,
// 否则「只勾 tok.mint」会因 base 默认全开而顺手跑完整个模板,与直觉相反。
// base 只贡献参数默认值与目标域,不贡献启用态。
func seedMergeActions(base, overrides []SeedActionConfig) []SeedActionConfig {
	if len(overrides) == 0 {
		return base
	}
	idx := map[string]int{}
	out := make([]SeedActionConfig, 0, len(base))
	for _, a := range base {
		a.Enabled = false
		idx[a.ID] = len(out)
		out = append(out, a)
	}
	for _, o := range overrides {
		if o.ID == "" {
			continue
		}
		if i, ok := idx[o.ID]; ok {
			merged := out[i]
			merged.Enabled = o.Enabled
			if o.Targets != nil {
				merged.Targets = o.Targets
			}
			if o.Critical != nil {
				merged.Critical = o.Critical
			}
			if len(o.Params) > 0 {
				if merged.Params == nil {
					merged.Params = map[string]any{}
				}
				for k, v := range o.Params {
					merged.Params[k] = v
				}
			}
			out[i] = merged
			continue
		}
		idx[o.ID] = len(out)
		out = append(out, o)
	}
	return out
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

func seedTargetAllowed(spec SeedActionSpec, target string) bool {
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

// ==================== plan 级参数回写 ====================

// seedApplyPlanParams 把 scope=plan 的参数写回 SeedConfig,使 BuildSeedPlanV2 造出对应数据。
// 返回被改写过的配置(调用方据此重建计划与 configHash)。
func seedApplyPlanParams(cfg SeedConfig, actions []seedResolvedAction) SeedConfig {
	byID := map[string]seedResolvedAction{}
	for _, a := range actions {
		byID[a.Spec.ID] = a
	}
	get := func(id string) (seedParams, bool) {
		a, ok := byID[id]
		return a.Params, ok
	}

	if a, ok := byID["acct.faucet"]; ok {
		cfg.Accounts.Faucet = seedTargetsInclude(a.Targets, seedTargetUsers)
	}
	if a, ok := byID["acct.did"]; ok {
		cfg.Accounts.DID = seedTargetsInclude(a.Targets, seedTargetUsers)
	}
	if p, ok := get("acct.balance_tiers"); ok {
		cfg.Accounts.BalanceTiers = p.StrList("tiers", cfg.Accounts.BalanceTiers)
	}
	if p, ok := get("ms.create"); ok {
		cfg.Multisig.Signers = int(p.Int("signers", int64(cfg.Multisig.Signers)))
		cfg.Multisig.Threshold = int(p.Int("threshold", int64(cfg.Multisig.Threshold)))
	}
	if _, ok := byID["ms.faucet"]; ok {
		cfg.Multisig.Faucet = true
	}
	if _, ok := byID["ms.did"]; ok {
		cfg.Multisig.DID = true
	}
	if p, ok := get("tok.create"); ok {
		cfg.Tokens.Count = int(p.Int("count", int64(cfg.Tokens.Count)))
		ds := p.IntList("decimals", nil)
		if len(ds) > 0 {
			out := make([]uint8, 0, len(ds))
			for _, d := range ds {
				if d >= 0 && d <= 9 {
					out = append(out, uint8(d))
				}
			}
			if len(out) > 0 {
				cfg.Tokens.Decimals = out
			}
		}
	}
	if _, ok := byID["tok.freeze_demo"]; ok {
		cfg.Tokens.FreezeDemo = true
	}
	if p, ok := get("sft.create"); ok {
		cfg.SFT.Count = int(p.Int("count", int64(cfg.SFT.Count)))
	}
	if p, ok := get("sft.slot"); ok {
		cfg.SFT.SlotsPerSft = int(p.Int("slotsPerSft", int64(cfg.SFT.SlotsPerSft)))
		cfg.SFT.TokensPerSlot = int(p.Int("tokensPerSlot", int64(cfg.SFT.TokensPerSlot)))
		if sc := p.StrList("scenarios", nil); len(sc) > 0 {
			cfg.SFT.Scenarios = sc
		}
	}
	if _, ok := byID["sft.post_burn"]; ok {
		cfg.SFT.PostOps = true
	}
	if p, ok := get("vest.create"); ok {
		cfg.Vesting.Plans = int(p.Int("plans", int64(cfg.Vesting.Plans)))
		cfg.Vesting.Recipients = int(p.Int("recipients", int64(cfg.Vesting.Recipients)))
		cfg.Vesting.Random = p.Bool("random", cfg.Vesting.Random)
		if names := p.StrList("names", nil); len(names) > 0 {
			cfg.Vesting.Names = names
		}
		cfg.Vesting.Total = p.Uint("total", cfg.Vesting.Total)
		cfg.Vesting.Initial = p.Uint("initial", cfg.Vesting.Initial)
		cfg.Vesting.CliffSeconds = p.Uint("cliffSeconds", cfg.Vesting.CliffSeconds)
		cfg.Vesting.PeriodSeconds = p.Uint("periodSeconds", cfg.Vesting.PeriodSeconds)
		cfg.Vesting.Periods = p.Uint("periods", cfg.Vesting.Periods)
		cfg.Vesting.StartDelaySeconds = p.Uint("startDelaySeconds", cfg.Vesting.StartDelaySeconds)
	}
	if _, ok := byID["vest.claim"]; ok {
		cfg.Vesting.Claim = true
	}
	if _, ok := byID["vc.issue"]; ok {
		cfg.Accounts.VcCert = true
	}
	if len(byID) > 0 {
		if _, ok := byID["cmp.create_token"]; ok && cfg.Tokens.ComplianceCount == 0 {
			cfg.Tokens.ComplianceCount = 1
		}
	}
	return NormalizeSeedConfig(cfg)
}

func seedTargetsInclude(targets []string, want string) bool {
	for _, t := range targets {
		if t == want {
			return true
		}
	}
	return false
}

// seedResolveActions 全链路:旧 config 转译 → 合并用户覆盖 → 归一校验 → 回写 plan 参数。
// 返回(动作清单, 调整后的配置, 校验错误)。校验错误非空时不得执行。
func seedResolveActions(cfg SeedConfig, overrides []SeedActionConfig, opts SeedRunOptions) (seedActionPlan, SeedConfig, []string) {
	opts = opts.normalize()
	base := seedActionsFromConfig(cfg)
	list := seedMergeActions(base, overrides)
	resolved, errs := seedNormalizeActions(list, opts)
	if len(errs) > 0 {
		return seedActionPlan{RunOpts: opts}, cfg, errs
	}
	adjusted := seedApplyPlanParams(cfg, resolved)
	hash := SeedConfigHash(adjusted)
	return seedActionPlan{Actions: resolved, RunOpts: opts, ConfigHash: hash}, adjusted, nil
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
