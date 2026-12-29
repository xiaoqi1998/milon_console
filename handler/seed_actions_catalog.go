// handler/seed_actions_catalog.go
package handler

// ==================== 播种器动作目录(唯一真相源) ====================
//
// 旧实现里六大模块把「造什么数据」和「按什么顺序做」全写死在 Go 代码中:sft.postOps
// 一个 bool 管烧卡/转移/拒绝/冻结/合并五件事,compliance 八段链路藏在一个函数里。
// 本目录把这些动作全部拆成**有序、可开关、可配参数**的原子项:
//
//   - order    固定执行序(链上依赖决定,不允许乱序:ms.did 必须在 ms.create 前,否则链端 285)
//   - requires 前置动作,勾选后置动作时自动补前置(前端联动 + 后端 normalize 双保险)
//   - params   结构化参数 schema,前端一个通用渲染器即可画出所有动作的表单
//   - scope    plan = 决定造什么数据(写回 SeedConfig 后重建计划);run = 决定怎么执行
//   - tolerableCodes 链端幂等码,命中记 skipped 不算失败
//   - assertion 断言型动作:命中预期错误码才算通过
//
// 新增动作 = 在目录里注册一条 + 在 seed_actions_steps.go 里加一个 handler,
// 校验、preset 转译、前端表单、报告分节全部自动获得它。

// SeedParamSpec 单个参数的 schema(前端据此渲染控件)。
type SeedParamSpec struct {
	Key     string   `json:"key"`
	Type    string   `json:"type"` // int|uint|string|bool|enum|stringList|intList
	Label   string   `json:"label"`
	Desc    string   `json:"desc,omitempty"`
	Scope   string   `json:"scope"` // plan|run
	Default any      `json:"default,omitempty"`
	Enum    []string `json:"enum,omitempty"`
	Min     *int64   `json:"min,omitempty"`
	Max     *int64   `json:"max,omitempty"`
	Unit    string   `json:"unit,omitempty"`
}

// 参数作用域常量。
const (
	seedScopePlan = "plan" // 影响计划(造什么数据):改动会重建 SeedPlan
	seedScopeRun  = "run"  // 影响执行(怎么跑):执行期直接读
)

func (p SeedParamSpec) plan() SeedParamSpec         { p.Scope = seedScopePlan; return p }
func (p SeedParamSpec) desc(s string) SeedParamSpec { p.Desc = s; return p }
func (p SeedParamSpec) unit(s string) SeedParamSpec { p.Unit = s; return p }
func (p SeedParamSpec) bounds(min, max int64) SeedParamSpec {
	p.Min, p.Max = &min, &max
	return p
}

func pInt(key, label string, def int64) SeedParamSpec {
	return SeedParamSpec{Key: key, Type: "int", Label: label, Default: def, Scope: seedScopeRun}
}
func pUint(key, label string, def uint64) SeedParamSpec {
	return SeedParamSpec{Key: key, Type: "uint", Label: label, Default: def, Scope: seedScopeRun}
}
func pStr(key, label, def string) SeedParamSpec {
	return SeedParamSpec{Key: key, Type: "string", Label: label, Default: def, Scope: seedScopeRun}
}
func pBool(key, label string, def bool) SeedParamSpec {
	return SeedParamSpec{Key: key, Type: "bool", Label: label, Default: def, Scope: seedScopeRun}
}
func pEnum(key, label, def string, opts ...string) SeedParamSpec {
	return SeedParamSpec{Key: key, Type: "enum", Label: label, Default: def, Enum: opts, Scope: seedScopeRun}
}
func pStrList(key, label string, def ...string) SeedParamSpec {
	v := make([]any, 0, len(def))
	for _, s := range def {
		v = append(v, s)
	}
	return SeedParamSpec{Key: key, Type: "stringList", Label: label, Default: v, Scope: seedScopeRun}
}
func pIntList(key, label string, def ...int64) SeedParamSpec {
	v := make([]any, 0, len(def))
	for _, n := range def {
		v = append(v, n)
	}
	return SeedParamSpec{Key: key, Type: "intList", Label: label, Default: v, Scope: seedScopeRun}
}

// 目标域:动作作用在哪一类对象上。前端据此渲染「作用于」选择器。
const (
	seedTargetAdmin       = "admin"
	seedTargetIssuers     = "issuers"
	seedTargetUsers       = "users"
	seedTargetMultisig    = "multisig"
	seedTargetTokens      = "tokens"
	seedTargetSfts        = "sfts"
	seedTargetVestings    = "vestings"
	seedTargetCompliance  = "compliance"
	seedTargetCreds       = "credentials"
	seedTargetTxs         = "txs"
	seedTargetStakings    = "stakings"
	seedTargetDexes       = "dexes"
	seedTargetCollections = "collections"
	seedTargetNone        = "none"
)

// SeedActionSpec 目录条目。
type SeedActionSpec struct {
	ID         string          `json:"id"`
	Order      int             `json:"order"`
	Module     string          `json:"module"`
	Label      string          `json:"label"`
	Desc       string          `json:"desc,omitempty"`
	Requires   []string        `json:"requires,omitempty"`
	Targets    []string        `json:"targetKinds,omitempty"`
	PerTarget  bool            `json:"perTarget,omitempty"` // 逐目标执行(条目级容错)
	Assertion  bool            `json:"assertion,omitempty"` // 断言型:命中预期错误码才算过
	Critical   bool            `json:"critical,omitempty"`  // 默认失败即中止
	Params     []SeedParamSpec `json:"params,omitempty"`
	Defaults   map[string]any  `json:"defaults,omitempty"` // 由 Params 派生,便于前端一次取全
	Tolerable  []int           `json:"tolerableCodes,omitempty"`
	ExpectCode int             `json:"expectCode,omitempty"` // 断言型默认期望码
	// SkipIdempotentKey 为 true 时执行器不落幂等键:每次跑都重新执行。
	// 用于「按实时状态重算」的整块动作(如 acct.consolidate 归集管理员 gas):
	// 它的语义是「补足缺口」,余额变了就该重算;落了键会被永久挡住,
	// 缺口再也补不上(2026-12-08 实跑回归)。
	SkipIdempotentKey bool `json:"skipIdempotentKey,omitempty"`
	// RequiredArtifact 成功幂等键的必带产物键(审查 K3 声明式自愈):
	// 分类器假跳过落的键只有 {"status":...} 没有产物,执行器判陈旧作废重做。
	// 空串 = 未声明,不参与陈旧判定(保留硬编码两例的语义,全部迁到目录声明)。
	RequiredArtifact string `json:"requiredArtifact,omitempty"`
}

func (a SeedActionSpec) desc(s string) SeedActionSpec { a.Desc = s; return a }

// requires 声明成功幂等键的必带产物键(审查 K3)。
func (a SeedActionSpec) requires(key string) SeedActionSpec {
	a.RequiredArtifact = key
	return a
}
func (a SeedActionSpec) perTarget() SeedActionSpec { a.PerTarget = true; return a }
func (a SeedActionSpec) assertion() SeedActionSpec { a.Assertion = true; return a }
func (a SeedActionSpec) critical() SeedActionSpec  { a.Critical = true; return a }
func (a SeedActionSpec) tolerable(codes ...int) SeedActionSpec {
	a.Tolerable = codes
	return a
}
func (a SeedActionSpec) expect(code int) SeedActionSpec { a.ExpectCode = code; return a }

// skipIdem 声明「不落幂等键」:按实时状态重算的整块动作用。
func (a SeedActionSpec) skipIdem() SeedActionSpec { a.SkipIdempotentKey = true; return a }

// act 目录条目构造器:Defaults 自动从参数 schema 收集。
func act(order int, id, module, label string, requires, targets []string, params ...SeedParamSpec) SeedActionSpec {
	defaults := map[string]any{}
	for _, p := range params {
		if p.Default != nil {
			defaults[p.Key] = p.Default
		}
	}
	return SeedActionSpec{
		ID: id, Order: order, Module: module, Label: label,
		Requires: requires, Targets: targets, Params: params, Defaults: defaults,
	}
}

// seedAllPeople 账户类动作的默认目标域。
var seedAllPeople = []string{seedTargetAdmin, seedTargetIssuers, seedTargetUsers}

// seedActionCatalog 有序动作目录。order 分段留空档(10/20/30…),插新动作不用重排。
func seedActionCatalog() []SeedActionSpec {
	return []SeedActionSpec{
		// ---------- accounts ----------
		act(10, "acct.faucet", "accounts", "领水(gas)", nil,
			seedAllPeople,
			pInt("count", "账户总数", 8).plan().bounds(1, 200).
				desc("普通账号数量(admin/issuer 另计);账户曲线恒为抗量子 fndsa512"),
			pUint("minBalance", "充足阈值", 2).unit("MIL").
				desc("余额 ≥ 该值即跳过领水;2026-11-25 起水龙头单次仅 1 MIL"),
			pBool("skipCooldown", "容忍领水被拒", true).desc("true=链端拒绝但余额足够时记为跳过;false=视为失败(严格模式)"),
			pBool("adminMustSucceed", "admin 必须领到", true).
				desc("admin 领水失败且余额不足时中止整轮(后续所有动作都要 admin 付 gas)"),
		).perTarget().critical().tolerable(1059, 1064).skipIdem(),

		act(11, "acct.did", "accounts", "创建 DID", []string{"acct.faucet"}, seedAllPeople,
			pBool("aliasOptional", "别名被占则跳过", true).desc("别名是装饰性数据,占用不影响 DID 本体"),
			pEnum("subjectType", "主体类型", "", "", "Personal", "Organization").
				desc("留空 = 用计划里的角色推导值"),
		).perTarget().tolerable(1059, 1064).requires("alias"),

		act(12, "acct.balance_tiers", "accounts", "余额档位补差", []string{"acct.faucet"},
			[]string{seedTargetUsers},
			pStrList("tiers", "档位", "one").plan().desc("one/hundred/thousand/ten_k,按序轮转分配"),
			pEnum("strategy", "分配策略", "sequential", "sequential", "even").
				desc("sequential=按序尽力分(旧行为);even=均分 admin 可用额度"),
			pUint("adminReserve", "admin 自保 gas", 2).unit("MIL").desc("补差只动超出该预留的部分"),
			pEnum("onShortfall", "额度不足时", "warn_skip", "warn_skip", "fail"),
		).tolerable(513).desc("整块执行:先算 admin 可用额度,再按策略分配给各户"),

		act(13, "acct.consolidate", "accounts", "归集管理员 gas", []string{"acct.faucet"},
			[]string{seedTargetUsers},
			pUint("keepPerAccount", "每账号自留", 200000).unit("最小单位").
				desc("每个被归集的账号留下的余额(够它自己后续自付的操作)"),
			pInt("safetyPercent", "安全系数", 130).bounds(100, 300).unit("%").
				desc("按实测成本表估算管理员支出后乘该系数"),
			pInt("maxAccounts", "最多归集户数", 20).bounds(0, 200).
				desc("0 = 不限;按计划里的用户顺序逐个收"),
		).desc("整块执行:估算本轮管理员 gas 缺口,从用户归集补足(按实时余额计算,天然幂等)").skipIdem(),

		// ---------- multisig ----------
		act(20, "ms.pq_owner", "multisig", "多签账户 PQ 密钥准备", nil, []string{seedTargetMultisig}).
			desc("链端 2026-11-12 起多签授权全 PQ 化,曲线固定 fndsa512").perTarget().skipIdem(),

		act(21, "ms.faucet", "multisig", "多签账户领水", []string{"ms.pq_owner"}, []string{seedTargetMultisig},
			pUint("minBalance", "充足阈值", 2).unit("MIL"),
		).perTarget().tolerable(285).skipIdem(),

		act(22, "ms.did", "multisig", "多签账户 DID", []string{"ms.pq_owner"}, []string{seedTargetMultisig},
			pBool("aliasOptional", "别名被占则跳过", true),
		).perTarget().tolerable(285).
			desc("必须在 ms.create 之前:注册后账户转多签签名模式,链端拒绝单公钥签名(285)"),

		act(23, "ms.create", "multisig", "注册多签", []string{"ms.did"}, []string{seedTargetMultisig},
			pInt("count", "多签组数", 1).plan().bounds(0, 20).desc("0 = 不建多签组"),
			pInt("signers", "签名者数", 5).plan().bounds(2, 20),
			pInt("threshold", "门槛", 3).plan().bounds(1, 20),
			pIntList("weightsCustom", "自定义权重").desc("留空 = 等权;填了按序取用,长度须等于签名者数"),
		).perTarget().tolerable(1059, 1064),

		// ---------- tokens ----------
		act(30, "tok.create", "tokens", "创建代币", []string{"acct.faucet"}, []string{seedTargetTokens},
			pInt("count", "代币数", 3).plan().bounds(1, 20),
			pIntList("decimals", "精度", 0, 6, 9).plan().desc("按序轮转;链端上限 9(519)"),
		).perTarget().tolerable(516).requires("address"),

		act(31, "tok.mint", "tokens", "铸造分发", []string{"tok.create"}, []string{seedTargetTokens},
			pEnum("mode", "分配方式", "matrix", "matrix", "equal", "total").
				desc("matrix=按精度递增矩阵(旧行为);equal=每人等额;total=按总量均分"),
			pUint("amountPerHolder", "每人额度", 0).unit("最小单位").desc("mode=equal 时生效"),
			pUint("totalSupply", "总量", 0).unit("最小单位").desc("mode=total 时生效"),
			pInt("retryMax", "重试次数", 3).bounds(0, 10),
			pInt("retryWaitSec", "重试间隔", 5).unit("s").bounds(0, 60),
		).perTarget(),

		act(32, "tok.freeze_demo", "tokens", "冻结演示", []string{"tok.mint"}, []string{seedTargetTokens},
			pStr("holder", "被冻结人", "").desc("留空 = 用计划里的 freezeDemoUser"),
			pInt("ratioPercent", "冻结比例", 33).bounds(1, 100).desc("默认持有量的 1/3(旧行为)"),
			pUint("minBalance", "最小持有量", 3).desc("持有量不足该值跳过(避免冻结 0)"),
		).perTarget(),

		// ---------- sft ----------
		act(40, "sft.create", "sft", "创建 SFT 集合", []string{"acct.faucet"}, []string{seedTargetSfts},
			pInt("count", "集合数", 2).plan().bounds(0, 10),
		).perTarget().tolerable(516).requires("address"),

		act(41, "sft.slot", "sft", "建槽位并分发", []string{"sft.create"}, []string{seedTargetSfts},
			pInt("slotsPerSft", "每集合槽位数", 2).plan().bounds(1, 20),
			pInt("tokensPerSlot", "每槽位代币数", 3).plan().bounds(1, 100),
			pStrList("scenarios", "场景", "transferable", "frozen", "merge", "burn", "reject_transfer").plan().
				desc("transferable/frozen/merge/burn/reject_transfer"),
			pEnum("holderMode", "持有人分配", "rotate", "rotate", "first").plan().
				desc("rotate=100 个槽在账号间轮流(每槽代币全给同一人);first=全给第一个账号"),
			pBool("batchMint", "打包铸造", true).
				desc("一槽的代币打包进尽量少的交易(每笔 ≤ maxPerTx 条指令);关掉回到逐笔"),
			pInt("maxPerTx", "每笔指令上限", 60).bounds(1, 62).
				desc("链端单笔最多 62 条指令"),
		).perTarget().requires("slotId"),

		act(42, "sft.post_burn", "sft", "后置:烧卡", []string{"sft.slot"}, []string{seedTargetSfts},
			pInt("tokenIndex", "tokenId 下标", -1).desc("负数从尾数(-1 = 最后一个)"),
			pUint("amount", "数量", 1),
		).perTarget().tolerable(1282, 1283),

		act(43, "sft.post_transfer", "sft", "后置:转移", []string{"sft.slot"}, []string{seedTargetSfts},
			pInt("tokenIndex", "tokenId 下标", 0),
			pStr("to", "接收人", "").desc("留空 = 用计划里 postOps 指定的对象"),
			pUint("amount", "数量", 1),
		).perTarget().tolerable(1282, 1283),

		act(44, "sft.post_reject_transfer", "sft", "后置:不可转移拦截实测", []string{"sft.slot"},
			[]string{seedTargetSfts},
			pBool("requireBlocked", "必须被链端拦截", true).desc("竟然转移成功 → 记环境异常失败"),
			pIntList("expectCodes", "期望拦截码", 1287, 1290).desc("1287 非转移 / 1290 冻结;其他码视为瞬态重试"),
		).perTarget().assertion(),

		act(45, "sft.post_freeze", "sft", "后置:冻结", []string{"sft.slot"}, []string{seedTargetSfts},
			pInt("tokenIndex", "tokenId 下标", 0),
		).perTarget().tolerable(1290, 1283),

		act(46, "sft.post_merge", "sft", "后置:合并", []string{"sft.slot"}, []string{seedTargetSfts},
			pInt("fromIndex", "源下标", 0),
			pInt("toIndex", "目标下标", 1),
		).perTarget().tolerable(1282, 1283),

		// ---------- vesting ----------
		act(50, "vest.mint_escrow", "vesting", "托管出资补铸", []string{"tok.create"}, []string{seedTargetVestings},
			pBool("topUpAdmin", "给 admin 补足托管额", true).desc("按 Σ recipients.total 计算差额并补铸"),
		).perTarget(),

		act(51, "vest.create", "vesting", "创建分配计划", []string{"vest.mint_escrow"}, []string{seedTargetVestings},
			pInt("plans", "计划数", 0).plan().bounds(0, 20).desc("0 = 整块关闭"),
			pInt("recipients", "每计划领取人", 2).plan().bounds(1, 20),
			pBool("random", "随机构造", false).plan().desc("挑人 + 金额/周期走服务端安全范围"),
			pStrList("names", "指定名单").plan().desc("覆盖 users 轮转;random 模式下忽略"),
			pUint("total", "每人总额", 1000000).plan(),
			pUint("initial", "首释量", 100000).plan(),
			pUint("cliffSeconds", "cliff", 60).plan().unit("s"),
			pUint("periodSeconds", "每期秒数", 60).plan().unit("s"),
			pUint("periods", "期数", 10).plan(),
			pUint("startDelaySeconds", "起始延迟", 120).plan().unit("s").
				desc("start = 执行时 now + 延迟;不能在过去(链端 537)"),
		).perTarget().tolerable(539),

		act(52, "vest.claim", "vesting", "领取释放", []string{"vest.create"}, []string{seedTargetVestings},
			pBool("tolerateNoClaimable", "无可领时跳过", true).desc("541 = cliff 未到,不落幂等键,重跑再试"),
			pInt("maxWaitSec", "最多等待", 240).bounds(0, 900).unit("s").
				desc("距可领时刻不超过该值就等待后再领;超出照旧延后(重跑再试)"),
		).perTarget().tolerable(541),

		// ---------- vc ----------
		act(60, "vc.issue", "vc", "签发凭证(含建 schema 七步)", []string{"acct.did"}, []string{seedTargetUsers},
			pStr("schemaPrefix", "schema 前缀", "").desc("留空 = 用计划里的 schemaPrefix(如 SeedKyc)"),
			pInt("schemaCount", "schema 数", 0).bounds(0, 1).desc("留空/0 = 用计划里的 schemaCount;恒 ≤1——链端 RegisterOrganization 不支持追加 schema(多 schema 曾致 88 条假幂等,2026-12-10 创世首轮)"),
			pInt("leaveUncertified", "留作无证的用户数", 0).plan().bounds(0, 5).
				desc("从签发名单末尾留出 N 个无证用户,供合规拦截实测"),
		).perTarget().requires("count"),

		act(61, "vc.freeze", "vc", "冻结凭证", []string{"vc.issue"}, []string{seedTargetCreds},
			pStr("user", "被冻结人", "").desc("留空 = 用计划里 vcLifecycle 的配置"),
			pStr("schema", "schema", "").desc("留空 = 用 issuer 的主 schema"),
		).perTarget().tolerable(1073, 1074, 1033),

		act(62, "vc.revoke", "vc", "撤销凭证", []string{"vc.issue"}, []string{seedTargetCreds},
			pStr("user", "被撤销人", ""),
			pStr("schema", "schema", ""),
		).perTarget().tolerable(1033),

		// ---------- compliance(旧实现 1 个函数 8 段写死 → 拆 8 个可开关动作) ----------
		act(70, "cmp.credential_id", "compliance", "取合规凭证 ID", []string{"vc.issue"},
			[]string{seedTargetCompliance},
			pStr("issuer", "签发方", "").desc("留空 = 用计划里的 issuerName"),
			pStr("schema", "schema", "").desc("留空 = 用计划里的 schema"),
		).perTarget(),

		act(71, "cmp.create_token", "compliance", "创建合规代币", []string{"cmp.credential_id"},
			[]string{seedTargetCompliance},
			pInt("count", "合规代币数", 1).plan().bounds(0, 20).desc("0 = 不建合规代币"),
		).perTarget().tolerable(516),

		act(72, "cmp.set_mode", "compliance", "设置合规模式", []string{"cmp.create_token"},
			[]string{seedTargetCompliance},
			pStr("mode", "模式", "").desc("留空 = 用计划里的 mode"),
		).perTarget(),

		act(73, "cmp.add_requirement", "compliance", "添加凭证要求", []string{"cmp.set_mode"},
			[]string{seedTargetCompliance},
			pStrList("credentialIds", "凭证 ID 列表").desc("留空 = 用 cmp.credential_id 的结果"),
		).perTarget().tolerable(1059, 1064, 520),

		act(74, "cmp.mint_to_minter", "compliance", "铸给 minter", []string{"cmp.add_requirement"},
			[]string{seedTargetCompliance},
			pUint("amountHuman", "数量(人类可读)", 1000).desc("执行期乘 10^decimals"),
		).perTarget(),

		act(75, "cmp.accept_transfer", "compliance", "持证用户转账(应成功)", []string{"cmp.mint_to_minter"},
			[]string{seedTargetCompliance},
			pUint("amountHuman", "数量(人类可读)", 100),
			pStr("receiver", "持证收款人", "").desc("留空 = 用计划里的 certifiedReceiver"),
		).perTarget(),

		act(76, "cmp.reject_uncertified", "compliance", "无证用户拦截实测", []string{"cmp.mint_to_minter"},
			[]string{seedTargetCompliance},
			pUint("amount", "转账量(最小单位)", 10),
			pBool("autoSwapVictim", "victim 已持证时自动换人", true),
			pIntList("expectCodes", "期望拦截码", 521, 522).desc("521 VcRequired / 522 VcPolicyRequired"),
		).perTarget().assertion().expect(521),

		act(77, "cmp.verify_config", "compliance", "回读链上合规配置", []string{"cmp.set_mode"},
			[]string{seedTargetCompliance}).perTarget(),

		// ---------- txs ----------
		// (新域目录条目按 order 严格递增约束排在 txs 段之后:staking 90~96 已由
		//   Task 2 注册;dex/commission/funds 由 Task 3/4 续接。targetKind 常量
		//   seedTargetStakings/Dexes/Collections 已在 Task 1 就位)
		act(80, "tx.mil_transfer", "txs", "MIL 互转", []string{"acct.faucet"}, []string{seedTargetTxs},
			pInt("ratioPercent", "转账比例", 98).bounds(1, 100).unit("%").
				desc("按出资方余额的百分比转,留余量作 gas(devNet 水龙头额度有限,固定金额会恒失败)"),
		).perTarget().tolerable(513),

		act(81, "tx.batch_transfer", "txs", "MIL 批量转账", []string{"acct.faucet"}, []string{seedTargetTxs},
			pStr("from", "出资方", "").desc("留空 = 用计划里的 batchFrom(默认 admin 会把管理员余额转走)"),
			pInt("toCount", "收款人数", 0).bounds(0, 200).desc("0 = 用计划里的 batchTo"),
			pInt("ratioPercent", "转账比例", 98).bounds(1, 100).unit("%").
				desc("按出资方余额的百分比均分给各收款人,留余量作 gas"),
		).tolerable(513),

		act(82, "tx.expect_fail", "txs", "预期失败实测", []string{"acct.faucet"}, []string{seedTargetTxs},
			pStr("by", "发起方", "").desc("留空 = 用计划里 failures 的 by"),
			pUint("amountMIL", "金额", 0).unit("MIL"),
			pInt("expectCode", "期望错误码", 513).desc("命中才算通过;竟然成功 → 记环境异常"),
		).perTarget().assertion().expect(513).tolerable(513),

		// ---------- staking(2026-12-10 方法覆盖批1) ----------
		act(90, "stk.create_pool", "staking", "创建质押池", []string{"tok.mint"},
			[]string{seedTargetStakings},
			pInt("pools", "池数", 1).plan().bounds(0, 20).desc("0 = 整块关闭"),
			pStr("stakeToken", "质押资产", "").plan().desc("留空 = 用计划里的第一个普通代币"),
			pStr("rewardToken", "奖励资产", "").plan().desc("留空 = 第二个普通代币,不足补建 SD01"),
			pInt("stakers", "质押人数", 2).plan().bounds(1, 50),
			pStr("poolId", "池 ID 注入", "").desc("批1 校准:链端不回 poolId(无创建事件/回执无返回值),人工从官方工具取到后注入,下游动作即可跑"),
			pUint("stakeAmount", "每人质押量", 100).plan(),
			pUint("rewardAmount", "admin 注资额", 1000).plan(),
			pUint("stakeDelaySec", "质押激活延迟", 5).plan().unit("s"),
			pUint("unstakeDelaySec", "解押激活延迟", 10).plan().unit("s"),
			pUint("commissionBps", "池佣金", 500).plan().desc("万分比;佣金 recipient = admin"),
		).perTarget().tolerable(1059, 1064),

		act(92, "stk.stake", "staking", "质押与撤单实测", []string{"stk.create_pool"},
			[]string{seedTargetStakings},
			pBool("cancelPending", "实测取消待生效质押", true).
				desc("先质押一笔立即取消(覆盖 CancelPendingStake),再质押正式份额"),
		).perTarget().tolerable(513),

		act(93, "stk.unstake", "staking", "解押与取本", []string{"stk.stake"},
			[]string{seedTargetStakings},
			pBool("cancelFirst", "先取消再重新申请", true).desc("覆盖 CancelUnstake"),
			pInt("maxWaitSec", "最多等待", 120).bounds(0, 900).unit("s").
				desc("解押激活延迟不超过该值就等待后取本;超出延后(重跑再试)"),
		).perTarget(),

		act(94, "stk.rewards", "staking", "注资与领奖", []string{"stk.stake"},
			[]string{seedTargetStakings},
			pBool("claimAsset", "按资产领奖", true).desc("覆盖 ClaimAssetRewards(reward 资产)"),
		).perTarget().tolerable(513),

		act(95, "stk.commission", "staking", "池佣金实测", []string{"stk.create_pool"},
			[]string{seedTargetStakings},
			pUint("newCommissionBps", "改后的佣金", 400).desc("万分比;RequestPoolRewardConfig 变更演示"),
		).perTarget(),

		act(96, "stk.readback", "staking", "质押域全量回读", []string{"stk.create_pool"},
			[]string{seedTargetStakings},
		).perTarget(),

		// 生命周期收尾放最后(order 97):closeLast 会把名单最后一个池 Close+Sweep,
		// 排在 stake/unstake/rewards 之前会让它们对已关闭池操作必然链端报错。
		act(97, "stk.lifecycle", "staking", "池生命周期演示", []string{"stk.create_pool"},
			[]string{seedTargetStakings},
			pBool("closeLast", "关闭最后一个池", true).
				desc("true = 名单最后一个池 Pause→Resume→Close→Sweep;其余池只 Pause→Resume 保持可用"),
		).perTarget(),

		// ---------- token 补全(批2):approve/burn/metadata/owner ----------
		act(140, "tok.approve", "tokens", "授权动用实测", []string{"tok.mint"}, []string{seedTargetTokens},
			pStr("from", "授权人", "").desc("留空 = 名单第一个用户"),
			pStr("spender", "被授权人", "").desc("留空 = 名单第二个用户"),
			pUint("amount", "授权额度", 0).unit("最小单位").desc("0 = 按授权人余额自适应(扣 gas 底线)"),
		).perTarget().tolerable(514),

		act(141, "tok.burn", "tokens", "销毁实测", []string{"tok.mint"}, []string{seedTargetTokens},
			pStr("holder", "销毁人", "").desc("留空 = 名单第一个用户"),
			pUint("amount", "数量", 1).unit("最小单位").desc("冻结部分不可销毁,自动避开"),
		).perTarget().tolerable(513),

		act(142, "tok.metadata", "tokens", "元数据更新", []string{"tok.create"}, []string{seedTargetTokens},
			pStr("icon", "图标 URL", "https://picsum.photos/seed/milon-token/64"),
			pStr("uri", "元数据 URI", "https://meta.milon.dev/token/milon.json"),
		).perTarget(),

		act(143, "tok.owner_transfer", "tokens", "owner/freezer 移交实测", []string{"tok.create"}, []string{seedTargetTokens},
			pStr("victim", "牺牲代币", "").desc("留空 = 代币清单最后一个;Transfer/Abandon Owner 与 Freezer 均不可逆,只对牺牲代币执行"),
			pStr("newOwner", "接盘人", "").desc("留空 = 名单最后一个用户"),
			pBool("abandon", "实测永久放弃", true).desc("移交后 AbandonOwner/AbandonFreezer(不可逆,该代币管理权作废)"),
		).perTarget(),

		act(144, "tok.compliance_admin", "tokens", "合规配置管理实测", []string{"cmp.add_requirement"}, []string{seedTargetCompliance},
			pStr("victim", "牺牲合规代币", "SCUSD2").desc("RemoveRequirement→Clear 不可自动复原,只对牺牲代币执行;Disclose 需发行方签名材料,缺失容忍跳过"),
		).perTarget(),

		act(145, "tok.hongbao_create", "tokens", "红包创建实测", []string{"tok.mint"}, []string{seedTargetTokens},
			pStr("token", "红包代币", "").desc("留空 = 第一个普通代币;其余代币路过 skip"),
			pUint("expiresInSec", "过期秒数", 30).bounds(1, 3600).desc("给 hongbao_life 的 claim→过期→清算链路留时间(链端对过近的过期会拒)"),
		).perTarget(),

		act(146, "tok.hongbao_life", "tokens", "红包领取清算实测", []string{"tok.hongbao_create"}, []string{seedTargetUsers},
			pStr("claimant", "领取人", "").desc("留空 = 名单第一个用户"),
		).perTarget(),

		act(147, "tok.readback_rest", "tokens", "token 域剩余视图回读", []string{"tok.create"}, []string{seedTargetTokens}).perTarget(),
		act(148, "tok.schedule_cancel", "tokens", "定时转账与取消", []string{"tok.mint"}, []string{seedTargetTokens},
			pStr("token", "测试代币", "").desc("留空使用首个普通代币。创建 1 个最小单位的定时转账，回读后立即取消"),
		).perTarget(),

		act(149, "dex.market", "tokens", "DEX 市场与限价单", []string{"tok.mint"}, []string{seedTargetTokens}).
			desc("使用首个普通测试代币和 MIL 创建市场，挂出卖单并撤销。市场会保留在链上").perTarget(),

		// ---------- sftoken 补全(批2) ----------
		act(150, "sft.split", "sft", "拆份额实测", []string{"sft.slot"}, []string{seedTargetSfts}).perTarget().tolerable(1282, 1287, 1288),

		act(151, "sft.approve", "sft", "份额授权实测", []string{"sft.slot"}, []string{seedTargetSfts},
			pStr("spender", "被授权人", "").desc("留空 = 名单第二个用户"),
		).perTarget().tolerable(1282, 1283),

		act(152, "sft.attributes", "sft", "槽位属性更新", []string{"sft.slot"}, []string{seedTargetSfts},
			pStr("attribute", "属性串", "batch2=true&updated=seed").desc("键=值,& 连接(SFT attribute 书写约定)"),
		).perTarget(),

		act(153, "sft.meta", "sft", "集合元数据更新", []string{"sft.create"}, []string{seedTargetSfts}).perTarget(),

		act(154, "sft.authority_transfer", "sft", "权限移交实测", []string{"sft.create"}, []string{seedTargetSfts},
			pStr("victim", "牺牲 SFT", "").desc("留空 = SFT 清单最后一个;五项权限移交不可逆,只对牺牲 SFT 执行"),
			pStr("newOwner", "接盘人", "").desc("留空 = 名单最后一个用户"),
		).perTarget(),

		act(155, "sft.backfill", "sft", "记账索引回填", []string{"sft.slot"}, []string{seedTargetSfts}).perTarget(),

		act(156, "sft.readback_slot", "sft", "槽位维度视图回读", []string{"sft.slot"}, []string{seedTargetSfts}).perTarget(),

		act(157, "sft.readback_rest", "sft", "集合/总量维度视图回读", []string{"sft.create"}, []string{seedTargetSfts}).perTarget(),

		// ---------- social 补全(批2):全局实体(社区/源应用)自增 ID 用 view 空位探测 ----------
		act(160, "soc.follow", "social", "关注取关实测", []string{"acct.did"}, []string{seedTargetUsers},
			pStr("follower", "关注人", "").desc("留空 = 名单第一个用户(仅首个目标真正执行,其余路过)"),
			pStr("target", "被关注人", "").desc("留空 = 名单第二个用户"),
		).perTarget().tolerable(2601),

		act(161, "soc.sponsor", "social", "关注赞助池实测", []string{"acct.did"}, []string{seedTargetUsers},
			pStr("follower", "赞助关注人", "").desc("留空 = 名单第二个用户"),
			pUint("amount", "注资", 100).unit("最小单位").desc("按 admin 余额自适应"),
		).perTarget(),

		act(162, "soc.profile", "social", "社交档案写入", []string{"acct.did"}, []string{seedTargetUsers},
			pStr("user", "用户", "").desc("留空 = 名单第一个用户"),
			pStr("uri", "档案 URI", "https://social.milon.dev/u/{name}.json"),
		).perTarget(),

		act(163, "soc.source_app", "social", "源应用全链实测", []string{"acct.did"}, []string{seedTargetUsers},
			pStr("publisher", "发布者", "").desc("留空 = 名单第一个用户"),
		).perTarget(),

		act(164, "soc.community", "social", "社区创建加入实测", []string{"acct.did"}, []string{seedTargetUsers},
			pStr("joiner", "加入人", "").desc("留空 = 名单第一个用户"),
		).perTarget(),

		act(165, "soc.community_admin", "social", "社区管理实测", []string{"soc.community"}, []string{seedTargetUsers},
			pStr("adminUser", "候选管理员", "").desc("留空 = 名单第三个用户;Grant→Revoke"),
			pStr("communityDid", "社区 DID", "").desc("留空 = 用 soc.community 落盘的最新社区(2026-12-11 协议:社区 ID 已 DID 化)"),
		).perTarget(),

		act(166, "soc.hongbao", "social", "社区红包实测", []string{"soc.community"}, []string{seedTargetUsers},
			pStr("claimant", "领取人", "").desc("留空 = 名单第一个用户"),
			pStr("token", "红包代币", "").desc("留空 = 第一个普通代币"),
			pUint("expiresInSec", "过期秒数", 60).bounds(1, 86400),
			pStr("communityDid", "社区 DID", "").desc("留空 = 用 soc.community 落盘的最新社区(2026-12-11 协议:社区 ID 已 DID 化)"),
		).perTarget(),

		act(167, "soc.request_join", "social", "审批制加入实测", []string{"soc.community"}, []string{seedTargetUsers},
			pStr("applicant", "申请人", "").desc("留空 = 名单第三个用户"),
			pStr("communityDid", "社区 DID", "").desc("留空 = 用 soc.community 落盘的最新社区(2026-12-11 协议:社区 ID 已 DID 化)"),
		).perTarget(),

		act(168, "soc.readback", "social", "social 域视图回读", []string{"acct.did"}, []string{seedTargetUsers},
			pStr("communityDid", "社区 DID", "").desc("留空 = 用 soc.community 落盘的最新社区"),
		).perTarget(),

		// ---------- identity 补全(批3):不可逆操作全部牺牲实体语义 ----------
		act(170, "idn.keys", "identity", "DID 密钥增删改", []string{"acct.did"}, []string{seedTargetUsers},
			pStr("user", "目标用户", "").desc("留空 = 名单第一个;仅首个目标真正执行"),
		).perTarget().tolerable(1040),

		act(171, "idn.services", "identity", "DID 服务端点增改删", []string{"acct.did"}, []string{seedTargetUsers},
			pStr("user", "目标用户", "").desc("留空 = 名单第一个"),
		).perTarget().tolerable(1045),

		act(172, "idn.deactivate", "identity", "DID 停用实测", []string{"acct.did"}, []string{seedTargetUsers},
			pStr("user", "牺牲用户", "").desc("留空 = 名单最后一个;不可逆,该用户后续 identity 写操作全拒"),
		).perTarget(),

		act(173, "idn.org_admin", "identity", "组织管理实测", []string{"vc.issue"}, []string{seedTargetIssuers},
			pStr("org", "牺牲组织", "").desc("留空 = 第二个 issuer;DeactivateOrganization 不可逆"),
			pBool("deactivate", "实测永久停用", true),
		).perTarget(),

		act(174, "idn.vc_admin", "identity", "凭证管理实测", []string{"vc.freeze"}, []string{seedTargetCreds},
			pStr("user", "撤披露用户", "").desc("留空 = 名单第一个持证用户"),
		).perTarget().tolerable(1032, 1074),

		act(175, "idn.readback_rest", "identity", "identity 域视图回读", []string{"acct.did"}, []string{seedTargetUsers},
			pStr("user", "目标用户", "").desc("留空 = 名单第一个"),
		).perTarget(),

		// ---------- account 补全(批3):管理类只对牺牲多签组 ----------
		act(180, "acct.ms_admin", "accounts", "多签管理实测", []string{"ms.create"}, []string{seedTargetMultisig},
			pStr("ms", "牺牲多签", "").desc("留空 = 清单最后一个;AddSigner→SetWeight→RemoveSigner→SetThreshold 恢复原状"),
		).perTarget().tolerable(258, 263),

		act(181, "acct.vote_init", "accounts", "MIP-25 投票意图实测", []string{"ms.create"}, []string{seedTargetMultisig},
			pStr("ms", "牺牲多签", "").desc("留空 = 清单最后一个;VoteInit(Noop 提案)→Vote→GetVote→Sweep"),
		).perTarget().tolerable(265, 268, 279, 282),

		act(182, "acct.readback_rest", "accounts", "account 域视图回读", []string{"acct.did"}, []string{seedTargetUsers},
			pStr("user", "目标用户", "").desc("留空 = 名单第一个"),
			pStr("ms", "回读多签", "").desc("留空 = 清单最后一个"),
		).perTarget(),

		// ---------- validator 补全(批3) ----------
		act(185, "val.register", "validator", "验证人注册实测", []string{"acct.faucet"}, []string{seedTargetUsers},
			pStr("consensus", "共识账户", "").desc("留空 = 名单第一个;须与 owner 不同(双签)"),
			pUint("selfStake", "自押", 1000).unit("最小单位").desc("按 admin MIL 余额自适应"),
		).perTarget().tolerable(1792, 1794, 1795),

		act(186, "val.lifecycle", "validator", "验证人生命周期实测", []string{"val.register"}, []string{seedTargetUsers},
			pUint("topUp", "追加自押", 100).unit("最小单位"),
			pBool("exit", "收尾退出", true),
		).perTarget().tolerable(1792, 1794),

		act(187, "val.readback", "validator", "validator 域视图回读", []string{"val.register"}, []string{seedTargetUsers},
			pStr("user", "目标用户", "").desc("留空 = 名单第一个;仅首个目标真正执行"),
		).perTarget(),

		// ---------- system 补全(批3):Bootstrap*/Propose*/Vote/Cancel/CloseVote/CommitBlockSeed 需引导或验证人角色,不建动作(见报告 Blocker) ----------
		act(190, "sys.readback", "system", "system/keyless 视图回读", nil, []string{seedTargetUsers},
			pStr("user", "目标用户", "").desc("留空 = 名单第一个;仅首个目标真正执行"),
		).perTarget(),

		act(191, "sys.noop", "system", "system.Noop 写验证", []string{"acct.faucet"}, []string{seedTargetUsers},
			pStr("user", "签名账户", "").desc("留空 = admin;仅首个目标真正执行"),
		).perTarget().tolerable(513),

		act(192, "commission.scheme", "tokens", "支付方案、付款与退款", []string{"tok.mint"}, []string{seedTargetTokens},
			pStr("orderKey", "订单键", "").desc("B96，24 位十六进制，需包含有效付款期限。留空使用方案编号"),
		).
			desc("首个普通测试代币创建支付方案，验证暂停、恢复、付款和全额退款，最后停止方案").perTarget(),
	}
}

// seedCatalogOnce 目录只构造一次(纯静态数据)。
var seedCatalogCache []SeedActionSpec

// SeedActionCatalog 返回有序动作目录(副本,调用方可安全修改)。
func SeedActionCatalog() []SeedActionSpec {
	if seedCatalogCache == nil {
		seedCatalogCache = seedActionCatalog()
	}
	out := make([]SeedActionSpec, len(seedCatalogCache))
	copy(out, seedCatalogCache)
	return out
}

// seedActionIndex id → 目录条目。
func seedActionIndex() map[string]SeedActionSpec {
	idx := map[string]SeedActionSpec{}
	for _, a := range seedActionCatalog() {
		idx[a.ID] = a
	}
	return idx
}

// seedActionParam 取动作的某个参数 schema。
func seedActionParam(a SeedActionSpec, key string) (SeedParamSpec, bool) {
	for _, p := range a.Params {
		if p.Key == key {
			return p, true
		}
	}
	return SeedParamSpec{}, false
}
