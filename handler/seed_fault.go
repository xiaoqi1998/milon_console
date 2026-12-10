// handler/seed_fault.go
package handler

import (
	"regexp"
	"errors"
	"strings"
	"time"
)

// ==================== 播种器容错内核:错误分级 + 安全重试 ====================
//
// 旧行为(2026-11-27 前):任何一步 error 都冒泡终止整个 job——领水第 3 个账户撞上
// 节点 "verify queue full"(status 4 Unavailable)就让整轮播种 failed。
// 新行为:错误分级 + 提交层安全重试 + 条目级隔离(见 seed_actions_runner.go)。
//
// 分级语义(「分级默认」策略):
//
//	fatal       根基级故障 → 立即中止整个任务(节点不可达 / chain id 未配 / 派生失败)
//	transient   节点瞬态背压且**确定未被受理** → 退避重试(status 4 / verify queue full / 429)
//	ambiguous   可能已上链的模糊错(超时 / EOF / 连接重置 / status 5) → **不自动重试**,
//	            记录后继续。自动重试会让 MintBatch 这类非幂等指令重复执行,污染测试数据;
//	            重跑时由各动作的余额对账 / 存在性预读补齐。
//	idempotent  链端幂等(已存在 / 冷却中 / 别名占用 / 已冻结已撤销) → 记 skipped,不算失败
//	deferred    当下做不了但重跑可继续(541 cliff 未到 / 513 出资方余额不足) → 不落幂等键
//	business    单条业务失败 → 记 failed,继续下一条

type seedErrClass string

const (
	seedErrFatal      seedErrClass = "fatal"
	seedErrTransient  seedErrClass = "transient"
	seedErrAmbiguous  seedErrClass = "ambiguous"
	seedErrIdempotent seedErrClass = "idempotent"
	seedErrDeferred   seedErrClass = "deferred"
	seedErrBusiness   seedErrClass = "business"
)

// seedFatalNeedles 根基级故障:整轮播种已无意义,继续只会刷一屏连带失败。
var seedFatalNeedles = []string{
	"chain id is not set",
	"no current network",
	"connection refused",
	"no such host",
	"dial tcp",
	"network is unreachable",
	"tls handshake",
	"derive accounts",
	"账户派生",
}

// seedTransientNeedles 确定「未被受理」的瞬态错:节点在入队前就拒绝了,重发不会重复执行。
// status 4 = lib.RpcResponseStatusUnavailable(gosdk lib/rpcResponse.go)。
// 网关 502:请求在网关层就被拒(body 是网关自己写的 error code),没进链 —— 可安全重发。
// 2026-12-09 部署实例实跑:一轮 759 步里 221 条失败大半是它,修前判 business 一次都不重试。
var seedTransientNeedles = []string{
	"verify queue full",
	"queue full",
	"error status 4",
	"too many requests",
	"rate limit",
	"service unavailable",
	"status 429",
	"status 502",
	"status 503",
	"node is busy",
	"mempool full",
}

// seedAmbiguousNeedles 可能已被受理:响应丢失 ≠ 交易没上链,一律不自动重试。
var seedAmbiguousNeedles = []string{
	"i/o timeout",
	"context deadline exceeded",
	"timeout",
	"unexpected eof",
	"eof",
	"connection reset",
	"broken pipe",
	"error status 5",
	// 交易已提交、查回执时才 502:可能已上链,绝不重发(优先级高于 transient 的 status 502)
	"wait tx",
	"waitfortransaction timeout",
	"failed to deserialize txhistory",
	"hit the end of buffer", // SDK 对新资源类型的回执解码失败,交易大概率已上链
}

// seedDeferredCodes 当下做不了、重跑可继续的链端码:541 无可领(cliff 未到)、
// 513 出资方余额不足。这两类不落幂等键,续跑自动重试。
var seedDeferredCodes = []int{541, 513}

// seedDeferredNeedles 无码可读时的「延后」文案兜底。
// 水龙头冷却:当下领不到、稍后可领,不落幂等键,下轮重试。
// 曾把 "cooldown" 放在 idempotent 列表里,导致 vc.issue 整步 skipped,
// 组织注册与凭证披露被掩盖(2026-12-03 合规链路 4 条连带失败)。
var seedDeferredNeedles = []string{
	"faucet cooldown",
	"cooldown active",
	// 注意:余额不足(simulate 文案无 513 码)保持 business failed——12-08 事故裁定
	// 可见性优先(seed_fault_context_test 钉死),tx.batch_transfer 的 gas 预留问题
	// 在动作层解决,不走全局分类器(2026-12-10 曾试改 deferred,与该裁定冲突,撤)。
}

// seedIdempotentCodes 链端幂等码:重复执行被拒但目标状态已达成。
// 1059/1064 identity 域已存在;1073/1074/1033 已冻结/已撤销;
// 1282/1283 SFT token 已烧/不存在;1290 已冻结;520 要求已存在。
var seedIdempotentCodes = []int{1059, 1064, 1073, 1074, 1033, 1282, 1283, 1290, 520}

// seedIdempotentPhrases 动作级幂等文案白名单(审查 K1):无码可读时的文案
// 兜底,但按「动作×文案」二维收口——全局宽词表(seedIdempotentNeedles,
// 已删)曾把目标名、包装文案误判成幂等命中并落键:2026-12-08 full 实跑
// 19 个「场景 key = frozen」的槽位余额不足被记成链端幂等、2026-12-10 创世
// 首轮「Organization already registered」吃掉 88 人 vc.issue。白名单外
// 的动作只认数值码与结构化判定器(seedTokenAlreadyExists 等域专属文案)。
var seedIdempotentPhrases = map[string][]string{
	"acct.did":   {"alias occupied", "did already exists"},
	"tok.create": {"already exists", "alreadyexist"},
	"sft.create": {"already exists", "alreadyexist"},
	"sft.slot":   {"already frozen"},
	"vc.issue":   {"organization already registered", "attestation already exists"},
	"ms.create":  {"multisig already exists"},
}

// seedActionIdempotentPhrase 动作白名单命中判定(大小写不敏感)。
func seedActionIdempotentPhrase(actionID, msg string) bool {
	low := strings.ToLower(msg)
	for _, p := range seedIdempotentPhrases[actionID] {
		if strings.Contains(low, p) {
			return true
		}
	}
	return false
}

// seedClassifyErrForAction 动作感知版分级:全局口径(seedClassifyErr:码表 +
// 域专属结构化判定器)之外,再按动作白名单兜底宽词。business 兜底前才查
// 白名单——fatal/deferred 等更强语义优先。
func seedClassifyErrForAction(actionID, msg string) seedErrClass {
	class := seedClassifyErr(msg)
	if class != seedErrBusiness {
		return class
	}
	if seedActionIdempotentPhrase(actionID, msg) {
		return seedErrIdempotent
	}
	return seedErrBusiness
}

// seedClassifyErr 错误文案 → 分级。判定顺序即优先级:fatal 最先(不可达时其余判定无意义),
// 其后 deferred / idempotent(链端语义明确)→ ambiguous → transient → business 兜底。
//
// ambiguous 先于 transient:两类可能同时命中(如「wait tx … HTTP status 502」既含 status 502
// 又含 wait tx),而 ambiguous 的语义是「可能已上链」—— 重发会重复铸币,必须优先保住。
func seedClassifyErr(msg string) seedErrClass {
	if msg == "" {
		return seedErrBusiness
	}
	if seedIsFatalErr(msg) {
		return seedErrFatal
	}
	if seedHasCode(msg, seedDeferredCodes...) {
		return seedErrDeferred
	}
	if seedMatchAny(strings.ToLower(msg), seedDeferredNeedles) {
		return seedErrDeferred
	}
	if seedIsIdempotentErr(msg) {
		return seedErrIdempotent
	}
	if seedIsAmbiguousErr(msg) {
		return seedErrAmbiguous
	}
	if seedIsTransientErr(msg) {
		return seedErrTransient
	}
	return seedErrBusiness
}

// seedStepErrClass 动作 handler 返回的错误 → 分级,并给出提取链端错误码应使用的文案。
//
// 与 seedClassifyErr(整条文案)的差别:
//   - Class 非空时直接采用:handler 自己的业务断言(x.failf)与 panic 不是链端语义,
//     文案里的目标名、期望错误码不参与分级;
//   - 整条判为 deferred / idempotent 时复核被包装的链端原始错误(errors.Unwrap 一层):
//     这两类是「看码看词」判出来的,而 handler 普遍用 fmt.Errorf("slot %s: %w", target, err)
//     把目标名、计数包进文案 —— 场景 key "frozen"、落在 5xx/10xx/12xx 的 token id / slot id
//     都曾单独构成判定依据(2026-12-08 full 实跑:19 个冻结槽位的余额不足被记成
//     「链端幂等命中」并落键,之后每次重跑都跳过)。原始错误不认,就按原始错误重判;
//   - 其余类别不复核:它们不落幂等键,且 fatal 的语义有时靠外层前缀承载
//     (如 "derive accounts: %w")。
// seedStepErrClassForAction 动作 handler 返回的错误 → 分级(动作感知,审查 K1),
// 并给出提取链端错误码应使用的文案。
//
// 与 seedClassifyErrForAction(整条文案)的差别:
//   - Class 非空时直接采用:handler 自己的业务断言(x.failf)与 panic 不是链端语义,
//     文案里的目标名、期望错误码不参与分级;
//   - 整条判为 deferred / idempotent 时复核被包装的链端原始错误(errors.Unwrap 一层):
//     这两类是「看码看词」判出来的,而 handler 普通用 fmt.Errorf("slot %s: %w", target, err)
//     把目标名、计数包进文案 —— 场景 key "frozen"、落在 5xx/10xx/12xx 的 token id / slot id
//     都曾单独构成判定依据(2026-12-08 full 实跑:19 个冻结槽位的余额不足被记成
//     「链端幂等命中」并落键,之后每次重跑都跳过)。原始错误不认,就按原始错误重判;
//   - 其余类别不复核:它们不落幂等键,且 fatal 的语义有时靠外层前缀承载
//     (如 "derive accounts: %w")。
func seedStepErrClassForAction(spec SeedActionSpec, o seedStepOutcome) (seedErrClass, string) {
	msg := o.Err.Error()
	if o.Class != "" {
		return o.Class, msg
	}
	class := seedClassifyErrForAction(spec.ID, msg)
	if class != seedErrDeferred && class != seedErrIdempotent {
		return class, msg
	}
	inner := errors.Unwrap(o.Err)
	if inner == nil {
		return class, msg
	}
	innerMsg := inner.Error()
	// 包装里的 token id / slot id 不是链端码:两边都认时也以原始错误为准取码
	return seedClassifyErrForAction(spec.ID, innerMsg), innerMsg
}

func seedMatchAny(msg string, needles []string) bool {
	for _, n := range needles {
		if strings.Contains(msg, n) {
			return true
		}
	}
	return false
}

// seedIsFatalErr 是否根基级故障(大小写不敏感)。
func seedIsFatalErr(msg string) bool {
	return seedMatchAny(strings.ToLower(msg), seedFatalNeedles)
}

// seedIsTransientErr 是否可安全重试的瞬态背压(大小写不敏感)。
func seedIsTransientErr(msg string) bool {
	return seedMatchAny(strings.ToLower(msg), seedTransientNeedles)
}

// seedIsAmbiguousErr 是否「可能已上链」的模糊错——禁止自动重试。
func seedIsAmbiguousErr(msg string) bool {
	lower := strings.ToLower(msg)
	// 先排除已判定为瞬态的文案(如 "503 service unavailable" 不含模糊词,顺序无冲突),
	// 但 "connection refused" 属 fatal、"connection reset" 属模糊,两者字面不同不会互串。
	return seedMatchAny(lower, seedAmbiguousNeedles)
}

// seedDomainAlreadyExistsRe 域实体已存在(批1 实跑校准 2026-12-10):链端对
// 已注册实体的 simulate 回执无数字码,只有 "pool already exists" 这类文本
// (IDL 错误名 XxxAlreadyExists 的小写化),曾判 business failed 级联下游。
// 域名词前置的组合不误伤——通用宽词 "already exists" 仍只归动作白名单
// (seedIdempotentPhrases,K1)。
var seedDomainAlreadyExistsRe = regexp.MustCompile(
	`(?i)\b(pool|market|amm pool|community|hongbao|order|provider|publisher|scheme|org|organization|signer|membership|audience|name)\b[^:.]{0,40}already (exists|registered)`)

func seedDomainAlreadyExists(msg string) bool {
	return seedDomainAlreadyExistsRe.MatchString(msg)
}

// seedIsIdempotentErr 是否链端幂等(目标状态已达成,视为 skipped)。
// 复用既有判定器,保证与旧路径同一套口径。宽词兜底已收进动作白名单
// (seedIdempotentPhrases,审查 K1),这里只认码与域专属结构化文案。
func seedIsIdempotentErr(msg string) bool {
	if seedTokenAlreadyExists(msg) || seedSftAlreadyExists(msg) ||
		seedVestingAlreadyExists(msg) || seedMultisigSigForbidden(msg) ||
		seedDomainAlreadyExists(msg) {
		return true
	}
	return seedHasCode(msg, seedIdempotentCodes...)
}

// ==================== 重试策略 ====================

// seedRetryPolicy 瞬态重试与节流旋钮。Throttle 用于给节点减压:每笔成功提交后固定间隔,
// 直接治 "verify queue full"(播种器旧实现是零间隔连发)。
type seedRetryPolicy struct {
	MaxAttempts int           // 含首次;1 = 不重试
	Base        time.Duration // 退避基数
	Max         time.Duration // 退避封顶
	Throttle    time.Duration // 每笔成功提交后的固定间隔(0 = 不节流)
	Sleep       func(time.Duration)
}

func seedDefaultRetryPolicy() seedRetryPolicy {
	return seedRetryPolicy{
		MaxAttempts: 4,
		Base:        800 * time.Millisecond,
		Max:         8 * time.Second,
	}
}

// backoff 第 attempt 次尝试前的等待:800ms → 1.6s → 3.2s …(封顶 Max)。
func (p seedRetryPolicy) backoff(attempt int) time.Duration {
	d := p.Base
	if d <= 0 {
		d = 800 * time.Millisecond
	}
	for i := 2; i < attempt; i++ {
		d *= 2
		if d > p.Max {
			return p.Max
		}
	}
	if p.Max > 0 && d > p.Max {
		return p.Max
	}
	return d
}

func (p seedRetryPolicy) sleep(d time.Duration) {
	if d <= 0 {
		return
	}
	if p.Sleep != nil {
		p.Sleep(d)
		return
	}
	time.Sleep(d)
}

// seedSubmitRetry 执行 submit 并对 transient 退避重试,返回尝试次数与最终错误。
//
// 契约:submit 每次调用都必须**重新构造并签名交易**(交易含 Stamp,重放旧签名不安全);
// 且只有 seedClassifyErr == transient 才重试——ambiguous(可能已上链)绝不重发。
func seedSubmitRetry(p seedRetryPolicy, logf func(format string, a ...any), submit func() error) (int, error) {
	if p.MaxAttempts < 1 {
		p.MaxAttempts = 1
	}
	var err error
	for attempt := 1; attempt <= p.MaxAttempts; attempt++ {
		if attempt > 1 {
			wait := p.backoff(attempt)
			if logf != nil {
				logf("    ⚠ 节点繁忙,退避 %s 后重试(%d/%d)", wait, attempt, p.MaxAttempts)
			}
			p.sleep(wait)
		}
		err = submit()
		if err == nil {
			p.sleep(p.Throttle)
			return attempt, nil
		}
		if seedClassifyErr(err.Error()) != seedErrTransient {
			return attempt, err
		}
	}
	return p.MaxAttempts, err
}
