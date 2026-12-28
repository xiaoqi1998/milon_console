package handler

import (
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	milon "github.com/milon-labs/milon-go-sdk"
	"github.com/milon-labs/milon-go-sdk/api"
	"github.com/milon-labs/milon-go-sdk/crypto"
	"github.com/milon-labs/milon-go-sdk/lib"
	"github.com/milon-labs/milon-go-sdk/provider"
)

// ==================== 播种器:六模块执行器 ====================
// 语义与 tools/seeder/seedlib 对齐:确定性派生、断点续跑、链端幂等
// (516/1291 skip)、领水冷却守卫、余额对账补铸、预期失败断言。

const (
	// 2026-11-25 水龙头降为单次 1 MIL:2 MIL 即视为充足(100 MIL 旧值在新规则下永不达标,
	// 每次跑都刷一屏"冷却中")。
	seedMinBalance = uint64(2 * 1_000_000)
	// seedAdminGasReserve admin 自保 gas:补差只动超出该预留的部分(后续模块仍需 admin 付费)。
	seedAdminGasReserve = uint64(2 * 1_000_000)
	seedTokenApp        = "token"
	seedMintRetryMax    = 3
)

// 285 PubkeyModeForbidden(多签激活后拒绝单公钥签名)与 5xx/10xx/12xx 同为链端码
var seedCodeRe = regexp.MustCompile(`\b(285|5\d\d|10\d\d|12\d\d)\b`)

// seedCodesIn 从错误文本提取链端错误码。
func seedCodesIn(msg string) []int {
	out := []int{}
	for _, m := range seedCodeRe.FindAllString(msg, -1) {
		if n, err := strconv.Atoi(m); err == nil {
			out = append(out, n)
		}
	}
	return out
}

func seedHasCode(msg string, codes ...int) bool {
	got := seedCodesIn(msg)
	for _, want := range codes {
		for _, c := range got {
			if c == want {
				return true
			}
		}
	}
	return false
}

// seedVcRejected 判定无证收款被合规拦截(521 VcRequired / 522 VcPolicyRequired;
// 包装层码语义可能漂移,两者皆视为拦截)。
// 2026-12-08 实跑回归:新版 SDK 的 simulate 错误只回文案
// 「VC policy required for token recipient」,没有数字码 —— 必须按文案兜底,
// 否则断言型动作 cmp.reject_uncertified 永远判失败。
func seedVcRejected(msg string) bool {
	if seedHasCode(msg, 521, 522) {
		return true
	}
	for _, needle := range []string{
		"vcpolicyrequired",
		"vcrequired",
		"vc policy required",
		"vc required",
	} {
		if containsFold(msg, needle) {
			return true
		}
	}
	return false
}

// seedTokenAlreadyExists token 已存在:516 数值码、TokenAlreadyExists 错误名,
// 或链端文本 "token already exists (token: ...)"——2026-11 新版 SDK 的 simulate
// 错误只回 Message 文本(Code 字段是 Go 指针),seedCodesIn 提取不到 516,
// 必须按文案兜底,否则「重跑已有代币」会误判成失败中止。
func seedTokenAlreadyExists(msg string) bool {
	return seedHasCode(msg, 516) || containsFold(msg, "TokenAlreadyExists") ||
		containsFold(msg, "token already exists")
}

// seedSftAlreadyExists sft 集合已存在:516 / SftAlreadyExists / 文本兜底(同上)。
func seedSftAlreadyExists(msg string) bool {
	return seedHasCode(msg, 516) || containsFold(msg, "SftAlreadyExists") ||
		containsFold(msg, "sft already exists")
}

// seedMintDiffs 对账:计划铸造量 vs 链上余额,返回需补铸的地址与差额(顺序稳定)。
func seedMintDiffs(want map[string]uint64, have map[string]uint64) ([]string, []uint64) {
	keys := make([]string, 0, len(want))
	for k := range want {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	addrs, amounts := []string{}, []uint64{}
	for _, k := range keys {
		if have[k] < want[k] {
			addrs = append(addrs, k)
			amounts = append(amounts, want[k]-have[k])
		}
	}
	return addrs, amounts
}

// seedFreezeAmount 冻结演示量 = 持有量的 1/3;持有量过小(不足 3)返回 0 = 跳过。
func seedFreezeAmount(balance uint64) uint64 {
	return balance / 3
}

// seedViewU64 数值视图;链端 512(账户无记录)视为 0,其他链端错误返回 error。
func seedViewU64(mc *milon.Client, app, method string, args provider.Args) (uint64, error) {
	value, err := flowCallView(mc, app, method, args)
	if err != nil {
		return 0, err
	}
	if f, ok := value.(*api.ApiFailure); ok {
		if f.Code != nil && *f.Code == 512 {
			return 0, nil
		}
		return 0, fmt.Errorf("view %s.%s: %s", app, method, f.Message)
	}
	switch v := value.(type) {
	case uint64:
		return v, nil
	case int:
		return uint64(v), nil
	case int64:
		return uint64(v), nil
	case float64:
		return uint64(v), nil
	default:
		return 0, fmt.Errorf("view %s.%s: unexpected type %T", app, method, value)
	}
}

// seedSendSingle 单签写:signer 同时是指令签名者与 gas payer。
func seedSendSingle(mc *milon.Client, app, method string, args provider.Args, signer *SeedPlanAccount) (string, error) {
	pd, ok := mc.GetAllPd()[app]
	if !ok {
		return "", fmt.Errorf("IDL app %q not found", app)
	}
	wire, err := encodeWithCoercion(pd, method, args)
	if err != nil {
		return "", fmt.Errorf("encode %s.%s: %w", app, method, err)
	}
	mode, err := normalizeSignatureModeForAccount(mc, *signer.ADR,
		lib.PubKeySignatureMode{PublicKey: *signer.PUB})
	if err != nil {
		return "", fmt.Errorf("signature mode: %w", err)
	}
	tx, err := lib.NewTransactionBuilder([]api.PackedInstruction{wire}).
		WithPayer(signer.ADR).
		AddIxAndPayerSig(*signer.ADR, signer.SK, 0, mode).
		Build()
	if err != nil {
		return "", fmt.Errorf("build %s.%s tx: %w", app, method, err)
	}
	return flowSendTx(mc, tx)
}

// seedSendCoSigned 两个账户按 IDL 顺序签署同一指令，第一个账户付费。
func seedSendCoSigned(mc *milon.Client, app, method string, args provider.Args, subject, key *SeedPlanAccount) (string, error) {
	pd, ok := mc.GetAllPd()[app]
	if !ok {
		return "", fmt.Errorf("IDL app %q not found", app)
	}
	wire, err := encodeWithCoercion(pd, method, args)
	if err != nil {
		return "", err
	}
	subjectMode, err := normalizeSignatureModeForAccount(mc, *subject.ADR, lib.PubKeySignatureMode{PublicKey: *subject.PUB})
	if err != nil {
		return "", err
	}
	keyMode, err := normalizeSignatureModeForAccount(mc, *key.ADR, lib.PubKeySignatureMode{PublicKey: *key.PUB})
	if err != nil {
		return "", err
	}
	tx, err := lib.NewTransactionBuilder([]api.PackedInstruction{wire}).
		WithPayer(subject.ADR).
		AddIxAndPayerSig(*subject.ADR, subject.SK, 0, subjectMode).
		AddIxesSig(*key.ADR, key.SK, []uint8{0}, false, keyMode).
		Build()
	if err != nil {
		return "", err
	}
	return flowSendTx(mc, tx)
}

// seedSendDual 双签写:资源账户签指令,owner 付 gas(token.Create 同款)。
func seedSendDual(mc *milon.Client, app, method string, args provider.Args,
	ix *SeedPlanAccount, payer *SeedPlanAccount) (string, error) {
	pd, ok := mc.GetAllPd()[app]
	if !ok {
		return "", fmt.Errorf("IDL app %q not found", app)
	}
	wire, err := encodeWithCoercion(pd, method, args)
	if err != nil {
		return "", fmt.Errorf("encode %s.%s: %w", app, method, err)
	}
	ixMode, err := normalizeSignatureModeForAccount(mc, *ix.ADR,
		lib.PubKeySignatureMode{PublicKey: *ix.PUB})
	if err != nil {
		return "", fmt.Errorf("ix signature mode: %w", err)
	}
	payerMode, err := normalizeSignatureModeForAccount(mc, *payer.ADR,
		lib.PubKeySignatureMode{PublicKey: *payer.PUB})
	if err != nil {
		return "", fmt.Errorf("payer signature mode: %w", err)
	}
	tx, err := lib.NewTransactionBuilder([]api.PackedInstruction{wire}).
		WithPayer(payer.ADR).
		AddIxesSig(*ix.ADR, ix.SK, []uint8{0}, false, ixMode).
		AddPayerSig(*payer.ADR, payer.SK, payerMode).
		Build()
	if err != nil {
		return "", fmt.Errorf("build %s.%s tx: %w", app, method, err)
	}
	return flowSendTx(mc, tx)
}

// seedSendPayerOnly 无指令签名者写:仅 gas payer 签名。commission 的
// RunCollectionTask/SettleOrder/ClaimMerchant/ClaimPromoter 等指令没有
// Signer 槽位,只有 gas_address 付费。
func seedSendPayerOnly(mc *milon.Client, app, method string, args provider.Args, payer *SeedPlanAccount) (string, error) {
	pd, ok := mc.GetAllPd()[app]
	if !ok {
		return "", fmt.Errorf("IDL app %q not found", app)
	}
	wire, err := encodeWithCoercion(pd, method, args)
	if err != nil {
		return "", fmt.Errorf("encode %s.%s: %w", app, method, err)
	}
	payerMode, err := normalizeSignatureModeForAccount(mc, *payer.ADR,
		lib.PubKeySignatureMode{PublicKey: *payer.PUB})
	if err != nil {
		return "", fmt.Errorf("signature mode: %w", err)
	}
	tx, err := lib.NewTransactionBuilder([]api.PackedInstruction{wire}).
		WithPayer(payer.ADR).
		AddPayerSig(*payer.ADR, payer.SK, payerMode).
		Build()
	if err != nil {
		return "", fmt.Errorf("build %s.%s tx: %w", app, method, err)
	}
	return flowSendTx(mc, tx)
}

// seedRunner 执行器上下文。
type seedRunner struct {
	mc    *milon.Client
	plan  SeedPlan
	state *SeedState
	accts map[string]*SeedPlanAccount
	logf  func(format string, a ...any)

	// ---- 动作目录执行期状态(2026-11-27 容错内核)----
	jobID      string               // 报告关联的 job id
	actPlan    seedActionPlan       // 已解析动作清单 + 执行旋钮
	rep        *seedReportCollector // 步骤结果收集器
	report     SeedReport           // 收尾后的报告(状态回显用)
	assets     *SeedAssets          // 链上资产清单(收尾后生成)
	stopOnFail bool                 // runOptions.onError == "stop" → 任一失败即中止
	fatal      error                // 非 nil = 中止整轮(fatal 级或 critical 动作失败)

	// ---- 进度与落盘(2026-12-08)----
	progTotal  int
	progDone   int
	progAction string
	progLabel  string
	progStart  time.Time
	// progress 每个目标执行完后调用:只更新内存进度,不落盘。
	// 回归:原先只有 checkpoint(每个动作结束)更新进度,而领水是 1 个动作 ×
	// 100 个目标,整个动作期间 progress.done 恒为 0 —— 50 分钟的任务看起来像卡死。
	progress func(done, total int, action, label string)
	// checkpoint 每个动作结束后调用:把 running 态快照落盘,供中断续跑判定。
	checkpoint func()
}

// ensureAccounts 派生运行期账户(幂等)。派生失败属根基级故障:没有账户任何动作都做不了。
func (r *seedRunner) ensureAccounts() error {
	if r.accts != nil {
		return nil
	}
	accts, err := SeedBuildAccounts(r.plan)
	if err != nil {
		return fmt.Errorf("derive accounts: %w", err)
	}
	r.accts = accts
	r.logf("派生确定性账户 %d 个(seed=%q)", len(accts), r.plan.SeedPhrase)
	return nil
}

// recordDerivedAccounts 把派生结果作为 acct.derive 步骤记入报告,
// 链上资产清单(accounts 段)据此汇总——只出地址/公钥/别名,私钥永不入报告。
func (r *seedRunner) recordDerivedAccounts() {
	names := make([]string, 0, len(r.accts))
	for name := range r.accts {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		a := r.accts[name]
		r.rep.add(SeedStepResult{
			Action: "acct.derive", Label: "派生账户", Module: "accounts", Target: name,
			Status: seedStepOK, Detail: "确定性派生(未上链)",
			Data: map[string]any{
				"address": a.Address, "role": a.Role,
				"alias": a.Alias, "publicKey": a.PublicKey,
			},
			At: time.Now().UnixMilli(),
		})
	}
}

func (r *seedRunner) acct(name string) *SeedPlanAccount {
	if name == "owner" {
		name = "admin"
	}
	return r.accts[name]
}

// run 按顺序执行选中模块;每模块完成后落盘。
//
// Deprecated: 2026-11-27 起播种统一走动作目录执行器(runActions)——分级容错、
// 条目级幂等、report/assets 产物。本方法与下列 runXxx 模块函数保留为各动作
// 链上语义的参照实现(新执行器的动作 handler 由此移植),验证稳定后整体删除。
const seedVestingCreatedTag = 15060776178379885906

// seedVestingAlreadyExists 539 = 该代币已有计划(同 token 第二笔恒 539,2026-11-20 实测)。
func seedVestingAlreadyExists(msg string) bool {
	return seedHasCode(msg, 539) || strings.Contains(msg, "vesting id already used")
}

// seedVestingRecipientsArgs 计划 → 链端 recipients 参数 + 托管出资总额(Σ total)。
func seedVestingRecipientsArgs(v SeedVestingSpec, addrOf func(string) string) ([]map[string]any, uint64) {
	recs := make([]map[string]any, len(v.Recipients))
	var need uint64
	for i, r := range v.Recipients {
		recs[i] = map[string]any{
			"recipient":              addrOf(r.Name),
			"name":                   r.Name,
			"total_amount":           r.Total,
			"initial_amount":         r.Initial,
			"initial_period_seconds": r.InitialPeriodSeconds,
			"period_seconds":         r.PeriodSeconds,
			"periods":                r.Periods,
		}
		need += r.Total
	}
	return recs, need
}

// seedVestingIdFromEventEntries 事件列表 → VestingCreated 事件的 vesting_id
// (value 前 20 字节为地址原始字节);无匹配返回空。
func seedVestingIdFromEventEntries(events []api.EventEntry) string {
	for _, ev := range events {
		if ev.Data.TypeTag == seedVestingCreatedTag && len(ev.Data.Value) >= 20 {
			if addr, err := crypto.NewAddressFromBytes(ev.Data.Value[:20]); err == nil {
				return addr.ToBase58()
			}
		}
	}
	return ""
}

// runVesting 分配计划模块:每计划一笔 CreateVesting(admin 托管出资)。
// 幂等:计划 stage=vesting:<key>(vid 落盘供 claim 复用);重跑遇 539 视为已存在;
// claim stage=claim:<key>:<name>,541(无可领,cliff 未到)容忍跳过。
func seedTierTargetMIL(tier string) uint64 { return seedBalanceTiers[tier] }

// seedTierSplit 尽力而为分配:按序把 adminAvail 分给各户差额,不够的户记 0。
// 返回切片与 gaps 等长,元素为该户实补额;调用方对 gap>0 但补额 0 的户记警告跳过。
func seedTierSplit(adminAvail uint64, gaps []uint64) []uint64 {
	out := make([]uint64, 0, len(gaps))
	for _, g := range gaps {
		if g == 0 || adminAvail < g {
			out = append(out, 0)
			continue
		}
		out = append(out, g)
		adminAvail -= g
	}
	return out
}

// seedComplianceStageKey 合规阶段键:带代币符号,多合规代币互不串位。
func seedComplianceStageKey(stage, symbol string) string { return stage + ":" + symbol }

func shortAddr(addr string) string {
	if len(addr) > 10 {
		return addr[:10] + "…"
	}
	return addr
}

func shortHash(h string) string {
	if len(h) > 14 {
		return h[:14] + "…"
	}
	return h
}

func truncateErr(err error) string {
	s := err.Error()
	if len(s) > 200 {
		return s[:200]
	}
	return s
}

func sumU64(vs []uint64) uint64 {
	var total uint64
	for _, v := range vs {
		total += v
	}
	return total
}

// seedHasValidVc 查 subject 是否持有指定 issuer+schema 的有效凭证。
// 2026-12-23 SDK 同步：HasValidVcFromIssuer 已下线 → CredentialId(issuer, schema) + HasValidCredential(subject, credential_id)。
func seedHasValidVc(mc *milon.Client, subject, issuer, schema string) (bool, error) {
	idv, err := flowCallView(mc, vcFlowIdentityApp, "CredentialId", provider.Args{
		"issuer": issuer, "credential_schema": schema,
	})
	if err != nil {
		return false, err
	}
	if f, ok := idv.(*api.ApiFailure); ok {
		return false, fmt.Errorf("%s", f.Message)
	}
	credID := credentialIDViewText(idv)
	if credID == "" {
		return false, nil
	}
	v, err := flowCallView(mc, vcFlowIdentityApp, "HasValidCredential", provider.Args{
		"subject": subject, "credential_id": credID,
	})
	if err != nil {
		return false, err
	}
	if f, ok := v.(*api.ApiFailure); ok {
		return false, fmt.Errorf("%s", f.Message)
	}
	b, _ := v.(bool)
	return b, nil
}

// seedEnsureGas 确保账户有足够 MIL 付 gas(批3 full 实跑校准 2026-12-11)。
// full 规模下用户 2 MIL 被 SFT 后置动作耗尽,单笔 4-5k 也要付不起时整链失败;
// 而 admin 本身也会枯竭——所以按「从任一有余额的账户借」的策略补足:
// 候选顺序 admin → 其余用户(余额充足者),单次转账 ≤ 需要的 3 倍。
func seedEnsureGas(r *seedRunner, who *SeedPlanAccount, need uint64) {
	if r == nil || who == nil || need == 0 {
		return
	}
	have, err := seedViewU64(r.mc, seedTokenApp, "BalanceOf", provider.Args{
		"token": api.MILToken.ToBase58(), "account": who.Address})
	if err != nil || have >= need {
		return
	}
	gap := need - have
	// 候选出资方:admin 优先,其次余额最多的用户
	var funder *SeedPlanAccount
	best := uint64(0)
	check := func(a *SeedPlanAccount) {
		if a == nil || a.Address == who.Address {
			return
		}
		bal, berr := seedViewU64(r.mc, seedTokenApp, "BalanceOf", provider.Args{
			"token": api.MILToken.ToBase58(), "account": a.Address})
		if berr != nil || bal <= gap+seedMil {
			return
		}
		if funder == nil || bal > best {
			funder, best = a, bal
		}
	}
	check(r.acct("admin"))
	for _, u := range r.plan.Users {
		check(r.acct(u.Name))
	}
	if funder == nil {
		r.logf("    ⚠ gas 自备无可用出资方(%s 需 %d,现有 %d)", who.Name, need, have)
		return
	}
	if tx, terr := seedSendSingle(r.mc, seedTokenApp, "Transfer", provider.Args{
		"from": funder.Address, "token": api.MILToken.ToBase58(),
		"to": who.Address, "amount": gap,
	}, funder); terr != nil {
		r.logf("    ⚠ gas 自备失败(%s ← %s 需 %d): %v", who.Name, funder.Name, need, terr)
	} else {
		r.logf("    + gas 自备 %s ← %s × %d tx=%s", who.Name, funder.Name, gap, shortHash(tx))
	}
}
