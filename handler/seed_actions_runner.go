// handler/seed_actions_runner.go
package handler

import (
	"fmt"
	"strings"
	"time"
)

// ==================== 动作执行器:有序遍历 + 条目级容错 ====================
//
// 与旧实现的根本区别:
//   旧:任一 step 报错 → 模块 return err → run() 包成「模块 X: …」→ 整个 job failed
//   新:任一 step 报错 → 按分级落报告 → 继续下一个目标/下一个动作;
//      只有 fatal(节点不可达、chain id 未配)或动作被标记 critical 时才中止整轮
//
// 幂等键从「accounts/faucet 一整块」细化到「<actionID>:<target>」——
// 10 个账户里挂 1 个,重跑只补那 1 个,其余 9 个直接 skipped。

// seedActionsModule 动作级幂等键在 seed_state 里的模块名(命名空间仍是 <configHash>:actions)。
const seedActionsModule = "actions"

// seedStepOutcome 动作 handler 的返回:状态 + 产物 + 错误。
type seedStepOutcome struct {
	Status string         // 空 = ok
	TxHash string
	Detail string
	Data   map[string]any
	Err    error
	// Class 非空 = 跳过文案分级(failf / panic 恒 business)
	Class seedErrClass
}

// seedActCtx 传给 handler 的执行上下文。
type seedActCtx struct {
	r      *seedRunner
	spec   SeedActionSpec
	params seedParams
	target string // 当前目标名(账户名/代币符号/SFT key/vesting key/tx 描述);非 perTarget 动作为空
	acct   *SeedPlanAccount

	txs []map[string]any // 本动作内已发生的交易明细(每步新建 ctx,无需清理)
}

type seedActionFn func(x *seedActCtx) seedStepOutcome

func (x *seedActCtx) ok(detail string, data map[string]any) seedStepOutcome {
	return seedStepOutcome{Status: seedStepOK, Detail: detail, Data: data}
}
func (x *seedActCtx) txOk(txHash, detail string, data map[string]any) seedStepOutcome {
	return seedStepOutcome{Status: seedStepOK, TxHash: txHash, Detail: detail, Data: data}
}

// pushTx 记录动作内一笔中间交易的哈希(审查 C5/D2/D3:staking 系动作曾把
// 中间 txOk 的返回值整块丢弃,报告/幂等键里无任何 txHash,重跑命中后无法
// 反查 gas)。收尾用 x.txData() 带回。
func (x *seedActCtx) pushTx(txHash, op string) {
	if txHash == "" {
		return
	}
	x.txs = append(x.txs, map[string]any{"op": op, "txHash": txHash})
}

// txData 把收集到的交易明细并入 Data:txHashes 全列表 + 顶层 txHash 取
// 最后一笔(兼容既有读取方与 seedStaleIdempotentData 的必带字段判据)。
func (x *seedActCtx) txData(extra map[string]any) map[string]any {
	out := extra
	if out == nil {
		out = map[string]any{}
	}
	if len(x.txs) > 0 {
		out["txHashes"] = append([]map[string]any(nil), x.txs...)
		out["txHash"] = x.txs[len(x.txs)-1]["txHash"]
	}
	return out
}
func (x *seedActCtx) skip(reason string) seedStepOutcome {
	return seedStepOutcome{Status: seedStepSkipped, Detail: reason}
}
func (x *seedActCtx) expected(detail string, data map[string]any) seedStepOutcome {
	return seedStepOutcome{Status: seedStepExpected, Detail: detail, Data: data}
}

// failf handler 自己的断言失败:恒 business,文案里的目标名不参与分级。
func (x *seedActCtx) failf(format string, a ...any) seedStepOutcome {
	return seedStepOutcome{Err: fmt.Errorf(format, a...), Class: seedErrBusiness}
}

// account 取运行期账户(不存在返回 nil)。
func (x *seedActCtx) account(name string) *SeedPlanAccount { return x.r.acct(name) }

// ==================== 执行主循环 ====================

// runActions 按目录顺序执行已解析动作清单。
func (r *seedRunner) runActions(ap seedActionPlan) error {
	restore := flowSetSubmitPolicy(&seedRetryPolicy{
		MaxAttempts: ap.RunOpts.TransientRetries + 1,
		Base:        msDur(ap.RunOpts.BackoffBaseMs),
		Max:         msDur(ap.RunOpts.BackoffMaxMs),
		Throttle:    msDur(ap.RunOpts.ThrottleMs),
	})
	defer restore()

	r.rep = newSeedReportCollector(r.jobID, ap.ConfigHash)
	r.actPlan = ap
	r.stopOnFail = ap.RunOpts.OnError == "stop"

	if err := r.ensureAccounts(); err != nil {
		// 派生失败 = 根基级故障:整轮无法进行
		r.recordFatal("acct.derive", "", err)
		rep := r.rep.finish(err.Error())
		r.saveReports(rep)
		r.report = rep
		return err
	}
	r.recordDerivedAccounts()

	if err := r.preflight(); err != nil {
		rep := r.rep.finish(err.Error())
		r.saveReports(rep)
		r.report = rep
		return err
	}

	// 进度总步数:perTarget 动作按目标数计,整块动作按 1 计(与 resolveTargets 同源)
	r.progStart = time.Now()
	r.progTotal, r.progDone = 0, 0
	for _, ra := range ap.Actions {
		if ra.Spec.PerTarget {
			r.progTotal += len(r.resolveTargets(ra))
		} else {
			r.progTotal++
		}
	}
	if r.checkpoint != nil {
		r.checkpoint()
	}

	for _, ra := range ap.Actions {
		if r.fatal != nil {
			break
		}
		spec := ra.Spec
		r.logf("───── %s (%s) ─────", spec.Label, spec.ID)
		targets := r.resolveTargets(ra)
		if !spec.PerTarget {
			targets = []string{""}
		}
		if len(targets) == 0 {
			r.logf("  无匹配目标,跳过")
			continue
		}
		for _, t := range targets {
			if r.fatal != nil {
				break
			}
			r.execStep(ra, t)
			r.progDone++
			r.progAction, r.progLabel = spec.ID, spec.Label
			// 逐步更新内存进度(不落盘):长动作内页面也能看到 done 在涨
			if r.progress != nil {
				r.progress(r.progDone, r.progTotal, r.progAction, r.progLabel)
			}
		}
		r.state.SaveMerged() // 合并式保存:尊重其他写者的删除与新增(审查 D-02)
		if r.checkpoint != nil {
			r.checkpoint()
		}
	}

	rep := r.rep.finish(r.fatalErrMsg())
	r.saveReports(rep)
	r.report = rep

	if r.fatal != nil {
		return r.fatal
	}
	// 有失败但不中止:收尾打印摘要,返回 nil 让 job 落 completed_with_errors
	if fails := r.rep.failures(); len(fails) > 0 {
		r.logf("⚠ %d 条失败(未中止,详见 %s):", len(fails), ap.RunOpts.ReportPath)
		for i, f := range fails {
			if i >= 10 {
				r.logf("  … 其余 %d 条见报告", len(fails)-10)
				break
			}
			r.logf("  ✗ %s[%s]: %s", f.Action, f.Target, truncateErr(fmt.Errorf("%s", f.Error)))
		}
	}
	if rep.Counts.Deferred > 0 {
		r.logf("ℹ %d 条延后(541 cliff 未到 / 513 出资不足),重跑自动重试", rep.Counts.Deferred)
	}
	if rep.Status == seedRunFailed {
		return fmt.Errorf("播种中止: %s", rep.Fatal)
	}
	return nil
}

// preflight 根基级预检:节点可达 + chain id 已配 + admin 账户就绪。
// 这三样任一不成立,后续所有动作必然连带失败,直接中止比刷一屏错误有用。
func (r *seedRunner) preflight() error {
	if r.mc == nil {
		return fmt.Errorf("no current network: 未选择网络")
	}
	admin := r.acct("admin")
	if admin == nil || admin.ADR == nil {
		return fmt.Errorf("derive accounts: admin 账户未派生")
	}
	if _, err := r.mc.BalanceOf(admin.ADR); err != nil {
		msg := err.Error()
		// 账户未上链(全新创世)属正常,不是不可达
		if !isAccountNotFoundErr(msg) && seedClassifyErr(msg) == seedErrFatal {
			r.recordFatal("preflight", "admin", err)
			return fmt.Errorf("节点不可达: %w", err)
		}
	}
	r.logf("预检通过: 网络可达,admin=%s", shortAddr(admin.Address))
	return nil
}

// resolveTargets 目标域 → 具体目标名列表(去重、保持目录声明顺序)。
func (r *seedRunner) resolveTargets(ra seedResolvedAction) []string {
	spec := ra.Spec
	out := []string{}
	seen := map[string]bool{}
	push := func(name string) {
		if name == "" || seen[name] {
			return
		}
		seen[name] = true
		out = append(out, name)
	}
	// 具体实体 key(非 targetKind 域名):直接作为目标名,后续按 kind 展开的结果
	// 再做一次交集过滤,实现「只给 set01 加 slot」这类收窄。
	// 只含具体 key 时以它们为准;kind 与 key 混写时取并集。
	explicit := []string{}
	for _, t := range ra.Targets {
		if !seedIsTargetKind(t) {
			explicit = append(explicit, t)
		}
	}
	hasKind := len(explicit) < len(ra.Targets)

	for _, kind := range ra.Targets {
		if !seedIsTargetKind(kind) {
			continue // 具体 key 在下面统一处理
		}
		switch kind {
		case seedTargetAdmin:
			push(r.plan.Admin.Name)
		case seedTargetIssuers:
			for _, s := range r.plan.Issuers {
				push(s.Name)
			}
		case seedTargetUsers:
			for _, s := range r.plan.Users {
				push(s.Name)
			}
		case seedTargetMultisig:
			for _, m := range r.plan.Multisig {
				push(m.Name)
			}
		case seedTargetTokens:
			for _, t := range r.plan.Tokens {
				push(t.Symbol)
			}
		case seedTargetSfts:
			// sft.create 按集合;槽位与后置动作按「集合|场景#序号」细分——
			// 场景级幂等键才能让单条失败不拖累同集合其他场景。
			sceneLevel := spec.ID != "sft.create"
			wantOp, isPost := seedSftPostOpOf[spec.ID]
			for _, s := range r.plan.Sfts {
				if !sceneLevel {
					push(s.Key)
					continue
				}
				for _, sc := range s.Scenarios {
					// 后置归位(F5):只产出「该场景 PostOps 含此操作」的槽,
					// 避免烧卡/冻结/拦截跑到不该跑的场景上(拦截实测曾假阳性)。
					if isPost && !seedScenarioHasPostOp(sc, wantOp) {
						continue
					}
					push(seedSlotTarget(s.Key, sc))
				}
			}
		case seedTargetVestings:
			for _, v := range r.plan.Vestings {
				if spec.ID != "vest.claim" {
					push(v.Key)
					continue
				}
				if !v.Claim {
					continue
				}
				// 领取按人细分:部分领取成功后重跑只补没领到的
				for _, rr := range v.Recipients {
					push(v.Key + "|" + rr.Name)
				}
			}
		case seedTargetCompliance:
			for _, c := range r.plan.Compliance {
				push(c.Symbol)
			}
		case seedTargetCreds:
			// 凭证生命周期目标 = issuer|user 对,按动作类型筛选
			want := ""
			switch ra.Spec.ID {
			case "vc.freeze":
				want = "freeze"
			case "vc.revoke":
				want = "revoke"
			}
			for _, op := range r.plan.VcLifecycle {
				if want == "" || op.Kind == want {
					push(op.IssuerName + "|" + op.User)
				}
			}
		case seedTargetTxs:
			switch ra.Spec.ID {
			case "tx.mil_transfer":
				for _, tr := range r.plan.Txs.MilTransfers {
					push(tr.From + ">" + tr.To)
				}
			case "tx.batch_transfer":
				if r.plan.Txs.BatchFrom != "" {
					push("batch")
				}
			case "tx.expect_fail":
				for i, f := range r.plan.Txs.Failures {
					push(fmt.Sprintf("%s:%d", f.Kind, i))
				}
			}
		case seedTargetStakings:
			for _, sp := range r.plan.Stakings {
				if spec.ID == "stk.stake" || spec.ID == "stk.unstake" {
					// 按「池|质押人」细分:单人失败不拖累同池其他人
					for _, who := range sp.Stakers {
						push(sp.Key + "|" + who)
					}
					continue
				}
				push(sp.Key)
			}
		}
	}

	// 具体实体 key 收窄:纯 key 时只保留命中项;与 kind 混写时并上显式 key。
	if len(explicit) > 0 {
		matched := r.matchExplicitTargets(spec, explicit)
		if hasKind {
			// kind 已展开出全量,显式 key 只补未覆盖的(并集)
			for _, m := range matched {
				push(m)
			}
		} else {
			out = matched
		}
	}
	return out
}

// matchExplicitTargets 把具体实体 key 映射为该动作的实际目标名。
// 例:sft.slot + "set01" → "set01|transferable"(该集合的每个场景);
// 直接给场景级 key("set01|transferable")时原样保留(若场景存在)。
func (r *seedRunner) matchExplicitTargets(spec SeedActionSpec, keys []string) []string {
	out := []string{}
	seen := map[string]bool{}
	push := func(name string) {
		if name == "" || seen[name] {
			return
		}
		seen[name] = true
		out = append(out, name)
	}
	for _, key := range keys {
		base, scene := key, ""
		if i := strings.Index(key, "|"); i >= 0 {
			base, scene = key[:i], key[i+1:]
		}
		// SFT:按动作粒度展开
		matchedSft := false
		for _, sft := range r.plan.Sfts {
			if sft.Key != base {
				continue
			}
			matchedSft = true
			if spec.ID == "sft.create" {
				push(sft.Key)
				continue
			}
			if scene != "" {
				// 不带 # = 该场景全部槽;带 #n = 只那一个槽;非法 #n 展开为空交校验报错
				key, idx := seedParseSlotScene(scene)
				exact := strings.Contains(scene, "#")
				for _, sc := range sft.Scenarios {
					if sc.Key != key {
						continue
					}
					if exact && !seedScenarioMatches(sc, key, idx) {
						continue
					}
					push(seedSlotTarget(sft.Key, sc))
				}
				continue
			}
			for _, sc := range sft.Scenarios {
				push(seedSlotTarget(sft.Key, sc))
			}
		}
		if matchedSft {
			continue
		}
		// Vesting:领取按人细分
		matchedVest := false
		for _, v := range r.plan.Vestings {
			if v.Key != base {
				continue
			}
			matchedVest = true
			if spec.ID != "vest.claim" {
				push(v.Key)
				continue
			}
			if scene != "" {
				push(v.Key + "|" + scene)
				continue
			}
			for _, rr := range v.Recipients {
				push(v.Key + "|" + rr.Name)
			}
		}
		if matchedVest {
			continue
		}
		// 其余实体(账户/代币/合规/多签):key 即目标名
		push(key)
	}
	return out
}

// execStep 执行单个(动作 × 目标),负责幂等、dry-run、分级、记录与落盘。
func (r *seedRunner) execStep(ra seedResolvedAction, target string) {
	spec := ra.Spec
	stageKey := spec.ID
	if target != "" {
		stageKey = spec.ID + ":" + target
	}
	start := time.Now()

	// 幂等命中:直接记 skipped 并复用已落盘产物(资产清单靠它汇总)。
	// 声明 SkipIdempotentKey 的动作不查键:它按实时状态重算(归集),
	// 旧键会让「上次没补上的缺口」永远补不上。
	if !spec.SkipIdempotentKey && r.state.IsDone(seedActionsModule, stageKey) {
		data, _ := r.state.Get(seedActionsModule, stageKey).(map[string]any)
		if seedStaleIdempotentData(spec, data) {
			// 坏键作废重做:不删的话那一步永远被「幂等命中」挡住
			r.state.DeleteStage(seedActionsModule, stageKey)
			r.state.SaveMerged() // 合并式保存:尊重其他写者的删除与新增(审查 D-02)
			r.logf("  ↻ %s 幂等键里没有完成产物,作废重做", seedStepLabel(spec, target))
		} else {
			r.rep.add(SeedStepResult{
				Action: spec.ID, Label: spec.Label, Module: spec.Module, Target: target,
				Status: seedStepSkipped, Detail: "幂等命中(已完成)", Data: data,
				// 回填产物里的 txHash:否则幂等命中的步骤在报告里查不到交易,
				// 事后无法反查 gas(2026-12-08 实跑核对发现)
				TxHash: seedIdempotentTxHash(data),
				Ms:     time.Since(start).Milliseconds(),
			})
			r.logf("  = %s 已完成,跳过", seedStepLabel(spec, target))
			return
		}
	}

	if r.actPlan.RunOpts.DryRun {
		r.rep.add(SeedStepResult{
			Action: spec.ID, Label: spec.Label, Module: spec.Module, Target: target,
			Status: seedStepSkipped, Detail: "dry-run(未上链)",
			Ms: time.Since(start).Milliseconds(),
		})
		r.logf("  ○ %s dry-run", seedStepLabel(spec, target))
		return
	}

	fn, ok := seedActionHandlers[spec.ID]
	if !ok {
		r.recordFailure(ra, target, seedStepFailed, seedErrBusiness, 0,
			fmt.Errorf("动作 %s 尚未接入执行器", spec.ID), "", nil, start)
		return
	}

	x := &seedActCtx{r: r, spec: spec, params: ra.Params, target: target}
	if target != "" {
		x.acct = r.acct(target)
	}
	var out seedStepOutcome
	func() {
		// 单个动作 panic 不得拖崩整轮播种
		defer func() {
			if rec := recover(); rec != nil {
				out = seedStepOutcome{Class: seedErrBusiness, Err: fmt.Errorf("panic: %v", rec)}
			}
		}()
		out = fn(x)
	}()

	if out.Err != nil {
		class, codeSrc := seedStepErrClassTolerant(spec, out)
		code := 0
		if codes := seedCodesIn(codeSrc); len(codes) > 0 {
			code = codes[0]
		}
		switch class {
		case seedErrFatal:
			r.recordFailure(ra, target, seedStepFatal, class, code, out.Err, out.TxHash, out.Data, start)
			return
		case seedErrIdempotent:
			// 链端幂等:目标状态已达成,落幂等键,记 skipped。
			// 明细必须带原始错误摘录:2026-12-10 创世首轮 88 条假幂等(vc.issue 撞
			// 「Organization already registered」被误判)只有一句「链端幂等命中」,
			// 原始错误全被吞,事故溯源只能重放。
			detail := seedOr(out.Detail, "")
			if detail == "" {
				detail = "链端幂等命中: " + truncateErr(out.Err)
			}
			r.recordSuccess(ra, target, seedStepSkipped, out.TxHash, detail, out.Data, true, start)
			return
		case seedErrDeferred:
			// 当下做不了(cliff 未到 / 出资不足):不落幂等键,重跑自动重试
			r.recordFailure(ra, target, seedStepDeferred, class, code, out.Err, out.TxHash, out.Data, start)
			return
		default:
			// 断言型动作的显式断言不符(handler failf,business)→ 记 observed 观察项:
			// 它的作用是探测环境行为,不是校验环境(2026-12-10 失败语义,规格书第零节铁律 3)。
			// 环境错误(裸错走分类器)仍按分级落 failed,不误记 observed。
			if spec.Assertion && out.Class == seedErrBusiness {
				r.recordFailure(ra, target, seedStepObserved, class, code, out.Err, out.TxHash, out.Data, start)
				return
			}
			r.recordFailure(ra, target, seedStepFailed, class, code, out.Err, out.TxHash, out.Data, start)
			return
		}
	}

	status := out.Status
	if status == "" {
		status = seedStepOK
	}
	r.recordSuccess(ra, target, status, out.TxHash, out.Detail, out.Data, status != seedStepSkipped, start)
}

// seedStaleIdempotentData 幂等键的载荷是否「不像这个动作的完成产物」。
// 声明式(审查 K3):目录里 .requires(key) 声明的动作,完成产物必带该键;
// 分类器假跳过落的键只有 {"status":...} 没有它——2026-12-08 full 实跑 19 个
// 槽位、2026-12-10 创世首轮 88 条 vc.issue 假键都是这个形态。判为陈旧后由
// execStep 作废重做,坏键在下次重跑时自愈。未声明的动作不参与判定。
func seedStaleIdempotentData(spec SeedActionSpec, data map[string]any) bool {
	if spec.RequiredArtifact == "" {
		return false
	}
	_, ok := data[spec.RequiredArtifact]
	return !ok
}

// seedShouldMarkIdempotent 是否该为该动作落幂等键。
// 声明了 SkipIdempotentKey 的动作不落:它们按实时状态重算(如归集),
// 落了键会被永久挡住,缺口再也补不上。
func seedShouldMarkIdempotent(spec SeedActionSpec) bool {
	return !spec.SkipIdempotentKey
}

// recordSuccess 成功/跳过/断言命中:落幂等键 + 记报告。
// markKey:是否落幂等键。两类 skip 必须区分——链端幂等命中(execStep 分级出
// idempotent)=状态已达成,落键避免重复探测;动作内 x.skip(handler 自己的前置
// 条件不满足:poolId 未知/无收款人/未选档位)不落键——重跑时前置可能已满足,
// 落键会把「待补」永久挡死(批1 实跑校准 2026-12-10:第一轮 create_pool 失败,
// stk.stake 因 poolId 未知 skip 落键,第二轮 create_pool 成功后被旧 skip 键挡住,
// 全线待补永远补不上)。
func (r *seedRunner) recordSuccess(ra seedResolvedAction, target, status, txHash, detail string,
	data map[string]any, markKey bool, start time.Time) {
	spec := ra.Spec
	stageKey := spec.ID
	if target != "" {
		stageKey = spec.ID + ":" + target
	}
	store := map[string]any{"status": status}
	if txHash != "" {
		store["txHash"] = txHash
	}
	if detail != "" {
		store["detail"] = detail
	}
	for k, v := range data {
		store[k] = v
	}
	// skipped 不落幂等键(批1 实跑校准 2026-12-10):「前置条件不满足」的跳过
	// (poolId 未知/无收款人/未选档位)落键后会永久挡住该步——重跑时前置可能
	// 已满足(如 create_pool 成功后 poolId 就位),必须重新评估。幂等命中的
	// skip 每次重跑多一次动作内预读(view 调用零 gas),换条件成熟后自动补跑。
	if markKey && seedShouldMarkIdempotent(spec) {
		r.state.Mark(seedActionsModule, stageKey, store)
	}
	// sft.slot 主键完成 → 清掉断点键,避免状态文件残留一堆 progress
	if spec.ID == "sft.slot" && target != "" {
		r.state.DeleteStage(seedActionsModule, seedSlotProgressKey(target))
	}
	r.state.SaveMerged() // 合并式保存:尊重其他写者的删除与新增(审查 D-02)
	r.rep.add(SeedStepResult{
		Action: spec.ID, Label: spec.Label, Module: spec.Module, Target: target,
		Status: status, TxHash: txHash, Detail: detail, Data: data,
		Ms: time.Since(start).Milliseconds(), At: time.Now().UnixMilli(),
	})
	r.logf("  %s %s%s", seedStatusIcon(status), seedStepLabel(spec, target),
		seedDetailSuffix(detail, txHash))
}

// recordFailure 失败/延后:记报告;critical 或 onError=stop 时置 fatal 中止整轮。
func (r *seedRunner) recordFailure(ra seedResolvedAction, target, status string, class seedErrClass,
	code int, err error, txHash string, data map[string]any, start time.Time) {
	spec := ra.Spec
	msg := ""
	if err != nil {
		msg = err.Error()
	}
	r.rep.add(SeedStepResult{
		Action: spec.ID, Label: spec.Label, Module: spec.Module, Target: target,
		Status: status, Class: string(class), Code: code, Error: msg, TxHash: txHash, Data: data,
		Ms: time.Since(start).Milliseconds(), At: time.Now().UnixMilli(),
	})
	icon := "✗"
	if status == seedStepDeferred {
		icon = "⏸"
	}
	r.logf("  %s %s: %s", icon, seedStepLabel(spec, target), truncateErr(err))

	// 延后不算失败,不触发中止
	if status == seedStepDeferred {
		return
	}
	if status == seedStepFatal || ra.Critical || r.stopOnFail {
		r.fatal = err
		if r.fatal == nil {
			r.fatal = fmt.Errorf("%s[%s] 失败(critical)", spec.ID, target)
		}
	}
}

// recordFatal 预检级致命错误。
func (r *seedRunner) recordFatal(action, target string, err error) {
	r.rep.add(SeedStepResult{
		Action: action, Target: target, Status: seedStepFatal, Class: string(seedErrFatal),
		Error: err.Error(), At: time.Now().UnixMilli(),
	})
	r.fatal = err
}

func (r *seedRunner) fatalErrMsg() string {
	if r.fatal == nil {
		return ""
	}
	return r.fatal.Error()
}

// saveReports 落 report.json 与 assets.json(失败只记日志,不影响任务结果)。
func (r *seedRunner) saveReports(rep SeedReport) {
	opts := r.actPlan.RunOpts
	if err := seedWriteJSON(opts.ReportPath, rep); err != nil {
		r.logf("⚠ 报告写入失败(%s): %v", opts.ReportPath, err)
	} else {
		r.logf("报告已写入 %s(ok=%d skipped=%d deferred=%d expected=%d failed=%d)",
			opts.ReportPath, rep.Counts.Ok, rep.Counts.Skipped, rep.Counts.Deferred,
			rep.Counts.Expected, rep.Counts.Failed)
	}
	assets := seedBuildAssets(rep.ConfigHash, rep.Steps)
	r.assets = &assets
	if err := seedWriteJSON(opts.AssetsPath, assets); err != nil {
		r.logf("⚠ 资产清单写入失败(%s): %v", opts.AssetsPath, err)
	} else {
		r.logf("链上资产清单已写入 %s(账户 %d / 代币 %d / SFT %d / 计划 %d / 凭证 %d)",
			opts.AssetsPath, len(assets.Accounts), len(assets.Tokens), len(assets.Sfts),
			len(assets.Vestings), len(assets.Creds))
	}
}

// ==================== 小工具 ====================

func seedStepLabel(spec SeedActionSpec, target string) string {
	if target == "" {
		return spec.Label
	}
	return fmt.Sprintf("%s[%s]", spec.Label, target)
}

func seedStatusIcon(status string) string {
	switch status {
	case seedStepOK:
		return "✓"
	case seedStepSkipped:
		return "="
	case seedStepExpected:
		return "☑"
	case seedStepDeferred:
		return "⏸"
	default:
		return "✗"
	}
}

func seedDetailSuffix(detail, txHash string) string {
	parts := []string{}
	if d := strings.TrimSpace(detail); d != "" {
		parts = append(parts, d)
	}
	if txHash != "" {
		parts = append(parts, "tx="+shortHash(txHash))
	}
	if len(parts) == 0 {
		return ""
	}
	return " " + strings.Join(parts, " ")
}

func seedOr(s, def string) string {
	if strings.TrimSpace(s) == "" {
		return def
	}
	return s
}

// containsFaucetRejected 判断领水结果是否属于「被链端拒绝但余额足够」。
func containsFaucetRejected(detail string) bool {
	return strings.Contains(detail, "faucet rejected")
}

// seedStepErrClassTolerant 在全局分级之上叠加动作级容忍码(审查 C4/K4:
// spec.Tolerable 曾是装饰品——seedClassifyWithTolerable 实现了却零调用,
// 目录 24 处声明在执行路径上从不被读取,新增声明会静默失效)。
//   - handler 显式分类(Class 非空,failf/panic)不被覆盖:那不是链端语义;
//   - 断言动作不走短路:裸 err 是断言素材,判 idempotent 会静默吞掉断言失败
//     (期望「被拦截」却遇到别错时必须照常暴露);
//   - 513 余额不足永不短路:维持全局 deferred(12-08 裁定,判幂等会落键
//     永久跳过、掩盖 gas 缺口——12-08 full「归集被幂等键锁死」同类教训);
//   - 其余按 codeSrc(链端原始错误文案)匹配,命中判 idempotent(状态已达成)。
func seedStepErrClassTolerant(spec SeedActionSpec, o seedStepOutcome) (seedErrClass, string) {
	class, codeSrc := seedStepErrClassForAction(spec, o)
	if o.Class != "" || spec.Assertion || len(spec.Tolerable) == 0 {
		return class, codeSrc
	}
	for _, code := range spec.Tolerable {
		if code == 513 {
			continue
		}
		if seedHasCode(codeSrc, code) {
			return seedErrIdempotent, codeSrc
		}
	}
	return class, codeSrc
}
