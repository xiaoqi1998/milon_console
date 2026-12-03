package handler

// IDL 方法中文文档映射。键为 "app.Method"，值为多行说明（【功能】/【限制】/【返回】分段，\n 换行）。
// 内容依据各 app IDL JSON（args/types/errors/constants）、gosdk 示例与 ORG_KYC_GUIDE.md 交叉整理；
// 限制条目括注的错误码均来自对应 IDL 的 errors 段。
// 覆盖率由 idl_docs_test.go 保证：IDL 增删方法时测试会指出需要增删的条目。
var idlMethodDocs = map[string]string{
	// ==================== system 模块（协议/共识引导 + 升级治理，11 entry + 4 view）====================

	"system.Noop":                 "【功能】空操作指令，无参数、无任何链上效果，常用于测试交易链路或触发账户资源的懒创建。\n【限制】无。",
	"system.BootstrapChainParams": "【功能】引导阶段直接写入链参数键值对（键为 u16 编号、值为 opaque bytes），不经过提案投票流程。\n【限制】仅链引导（genesis）阶段调用。",

	"system.Propose": "【功能】发起特性升级提案（投票通过后于后续高度激活，Urgent 走快速阈值）。\n【限制】交易须验证人签名授权（无显式 signer 参数，2026-11-20 起升级提案经验证人集合通道提交）；feature_id 未激活（UpgradeFeatureActive 105）；同 feature_id 提案不存在（UpgradeProposalExists 106）；该 kind 的提案槽空闲（UpgradeKindBusy 107）；须系统交易通道（UpgradeSystemTxOnly 114）。",

	"system.ProposeParams": "【功能】发起链参数修改提案（params 键值对经投票通过后生效）。\n【限制】同 system.Propose；参数非法报 UpgradeInvalidParams（109）。",

	"system.Vote": "【功能】验证人对指定提案投赞成票（交易须验证人签名授权）。\n【限制】提案不存在报 UpgradeProposalNotFound（110）；投票期已结束报 UpgradeVotingClosed（111）；重复投票报 UpgradeAlreadyVoted（112）。",

	"system.Cancel": "【功能】提案发起人撤销提案。\n【限制】仅提案发起人可撤销（UpgradeNotProposer 113）；提案不存在报 UpgradeProposalNotFound（110）。",

	"system.CloseVote": "【功能】关闭投票期并结算提案：达标进入激活队列，未达标标记过期。\n【限制】提案不存在报 UpgradeProposalNotFound（110）。",

	"system.UpgradeStatus": "【功能】查询升级治理全量状态：已激活特性、进行中提案（票数/合格人数/阈值）、当前链参数与提案历史。\n【返回】UpgradeStatus：{active:[{feature_id, activated_height}], proposals:[{proposal, votes, eligible, fast_threshold, pass_threshold}], params, history_len, history}。",

	"system.ProposalHistory": "【功能】分页查询已结算提案的历史记录。\n【返回】vec<ProposalHistoryItem>：{seq, feature_id, proposed_height, outcome:{result: Passed|Expired|Cancelled, height}}。",

	"system.AvailableMethods": "【功能】查询全部 app 当前可调用的指令清单（名称/discriminator/是否 view），用于链端能力发现。\n【返回】vec<AppMethods>：{app_id, app, methods:[{name, discriminator, view}]}。",

	"system.ProposalOutcome": "【功能】查询某提案（feature_id + 发起高度）的结算结局。\n【返回】option<ProposalOutcome>：{result: Passed|Expired|Cancelled, height}，无记录返回 null。",

	"system.BootstrapEpochClock": "【功能】初始化协议 epoch 时钟（计时起点 + 最短纪元时长），是 staking 纪元结算与验证人 epoch 调度的前置条件。\n【限制】一次性初始化，重复调用会失败（EpochClockFailure）；仅在链引导阶段调用。",

	"system.BootstrapValidatorSetConfig": "【功能】初始化验证人集合配置：最大验证人数，以及分组/出块/批次委员会三类阈值比例，全局一次性配置。\n【限制】一次性初始化；比例以「分子/分母」分数表示。",

	"system.BootstrapRegisteredValidatorSet": "【功能】引导期一次性写入验证人集合：validators 为已完成 validator.RegisterValidator 注册的验证人 ID 列表（替代旧 RegisterValidatorIdentity/PrepareValidatorSet/CommitValidatorSet 三步流程）。\n【限制】仅链引导阶段调用；失败以 ValidatorSetFailure（99）包装。",

	"system.CommitBlockSeed": "【功能】提交/更新区块随机种子（链上随机数信标的数据源）。\n【限制】种子未初始化时不可提交（BlockSeedNotInitialized）；重复初始化报 BlockSeedAlreadyInitialized；底层失败以 RandomnessFailure 包装。",

	// ==================== account 模块（app_id=1，13 entry + 5 view）====================

	"account.Create": "【功能】为给定公钥显式创建链上账户资源（区别于首笔交易时的懒创建），账户默认单签模式。\n【限制】账户已存在报 AccountAlreadyExists（257）；公钥非法报 InvalidPublicKey（273）。",

	"account.EnsureAccount": "【功能】确保账户存在：不存在则创建、已存在则什么都不做（幂等建户）。\n【限制】幂等，已存在不报错（与 Create 的区别）。",

	"account.CreateMultisig": "【功能】将签名者账户配置为多签账户：登记 signer 公钥列表、每个 signer 的权重与生效阈值（权重和 ≥ 阈值才可通过）。\n【限制】signer 总权重 1..=255（WeightSumExceeded 263）；signers 与 weights 长度须一致（264）；signer 槽位 0..63（261）；权重不得为 0（262）；阈值非法报 ThresholdIncorrect（265）。链端 2026-11-12 起多签授权全 PQ 化：signers 仅接受 FN-DSA-512 公钥（经典 ed25519/secp256k1 公钥报 273 InvalidPublicKey），owner 经典签名会被授权校验拒（69 PqSignatureRequired），owner+signers 须全 FN-DSA-512；注册消耗链上费用，owner 账户须先有余额。",

	"account.AddSigner": "【功能】向多签账户添加一个 signer（按公钥），自动分配最低空闲槽位。\n【限制】账户必须已是多签账户（AccountNotMultisig 274）；公钥不可重复（258）；总权重不得超过 255（263）；槽位最多 64 个（261）。",

	"account.AddSigners":         "【功能】批量添加多个 signer 并同步设置新阈值（CreateMultisig 的增量版）。\n【限制】同 CreateMultisig：长度一致、权重 1..=255、总权重 ≤255、槽位 0..63、阈值合法。",
	"account.AddSignerByAddress": "【功能】向多签账户按地址添加一个 signer（区别于按公钥的 AddSigner），自动分配最低空闲槽位。\n【限制】账户必须已是多签账户（AccountNotMultisig 274）；地址不可重复（258）；权重 1..=255（262）；总权重 ≤255（263）；槽位最多 64 个（261）；地址与已登记公钥不匹配报 SignerAddressKeyMismatch（288）。",

	"account.AddSignersByAddress": "【功能】按地址批量添加多个 signer 并同步设置新阈值（CreateMultisig 的按地址增量版）。\n【限制】同 AddSigners：signers 与 weights 长度一致（264）、权重 1..=255、总权重 ≤255、槽位 0..63、阈值合法（265）；地址不可重复（258）。",

	"account.RemoveSigner": "【功能】从多签账户移除指定槽位的 signer 并设置移除后的新阈值。\n【限制】该槽位必须已有 signer（SignerNotFound 259）；须为多签账户（275）；新阈值须合法（265）。",

	"account.SetThreshold": "【功能】修改多签账户的生效阈值。\n【限制】阈值须合法且不超过当前总权重（ThresholdIncorrect 265）。",

	"account.SetSignerWeight": "【功能】修改指定槽位 signer 的权重。\n【限制】槽位须已有 signer（259）；权重 1..=255；总权重不得超过 255（263）。",

	"account.VoteInit": "【功能】登记一个投票意图（MIP-25 意图重放）：提交 intent_hash 与提案内容（待重放的编码指令 + 授权位图），设置过期时间，等待账户 signer 们投票。\n【限制】提案编码后 ≤1024 字节（VoteProposalTooLarge 282）；提案须与 intent_hash 匹配（281）；过期时间必须晚于当前时间（276）且 TTL ≤24 小时（VoteTtlExceeded 280）；活跃意图数量有上限（VoteIndexFull 279）。",

	"account.Vote": "【功能】对已登记的投票意图投出一票（按投票者权重累加），达到阈值后意图可被重放执行。\n【限制】意图须存在且未过期（VoteExpired 276）；未达阈值时重放会被拒（VoteNotReady 277）。",

	"account.GetAccount": "【功能】查询账户核心状态（多签位图、权重、阈值等）。\n【返回】Account：{bitmap（signer 位图）、weight（总权重）、threshold（阈值）、last_modified_block}。注意：账户首笔交易前资源不存在，报 AccountNotFound（256）。",

	"account.ListSigners": "【功能】查询账户状态及全部 signer 列表。\n【返回】[Account, [[PublicKey, 权重, 槽位号], ...]]（JSON 数组或 {\"0\":..,\"1\":..}）。",

	"account.ResolveSigners": "【功能】按 signer 槽位位图解析对应公钥列表，并校验权重/人数是否达标——交易提交前预检多签签名组合。\n【返回】签名者公钥数组（hex/base58）。\n【限制】位图为空报 SigBitEmpty（266）；位超 0..63 报 267；权重不足报 InsufficientSignerWeight（268）；人数不足报 SigBitTooFew（269）。",

	"account.GetVote": "【功能】查询某个投票意图的详情。\n【返回】[VoteMeta{intent_hash, expires_at_ms, source_tx_hash}, 已投票 signer 位图, 是否已达阈值]。",

	"account.ListActiveVotes":   "【功能】列出账户当前全部活跃投票意图。\n【返回】[[VoteMeta, 已投票位图, 是否达标], ...] 数组。",
	"account.SweepExpiredVotes": "【功能】一次性清理自己名下已过期的投票意向，腾出投票索引位。\n【限制】仅可清理已过期意向（VoteExpired 276）；清扫手续费不足报 VoteSweepFeeInsufficient 285；清扫唤醒被拒报 VoteWakeRejected 286。",

	// ==================== token 模块（app_id=2，35 entry + 13 view）====================

	"token.Create": "【功能】创建新代币资源：登记名称/符号/精度/图标等元数据并设定 owner（管理权限）。发币方调用；token 地址由专用密钥对派生，且该密钥必须参与交易签名。\n【限制】token 地址已被占用报 TokenAlreadyExists（516）；token 私钥必须签名，否则报 AddressNotSignatured（519）。",

	"token.AbandonOwner": "【功能】永久放弃代币 owner 权限，代币变为无主，此后所有管理操作（增发/冻结/合规配置等）失效。\n【限制】仅当前 owner 生效（链上校验）；不可逆。",

	"token.TransferOwner": "【功能】将代币 owner 权限转移给新地址。\n【限制】仅当前 owner 生效。",

	"token.AbandonFreezer": "【功能】永久放弃代币 freezer（冻结管理）权限。\n【限制】仅当前 freezer 生效；不可逆。",

	"token.TransferFreezer": "【功能】将代币 freezer 权限转移给新地址。\n【限制】仅当前 freezer 生效。",

	"token.Mint": "【功能】向指定地址增发代币（owner 操作）。\n【限制】仅 owner 生效；代币须已创建（TokenNotFound 515）；增发后总量不得溢出 u64（Overflow 517）。",

	"token.MintBatch": "【功能】一次性向多个地址增发代币。\n【限制】仅 owner；to 与 amount 数组长度必须一致；任一项溢出即整笔失败（517）。",

	"token.Burn": "【功能】销毁签名者自己持有的代币（减少总量）。\n【限制】holder 必须签名；可用余额不足报 InsufficientBalance（513）；冻结部分不可销毁。",

	"token.Transfer": "【功能】从签名者向目标地址转账代币（最常用的用户操作）。\n【限制】from 必须签名；余额不足报 InsufficientBalance（513）；合规代币的接收方不满足凭证要求会报 VcRequired（520）/VcPolicyRequired（521）。",

	"token.TransferBatch": "【功能】从签名者一次性向多个地址转账。\n【限制】from 必须签名；to 与 amount 等长；余额须覆盖转账总额（513）。",

	"token.Freeze": "【功能】冻结某持有人指定数量的代币，冻结部分不可转账/销毁（合规风控操作，freezer 调用）。\n【限制】仅 freezer 生效；冻结量不得超过持有量。",

	"token.Unfreeze": "【功能】解冻之前冻结的代币。\n【限制】仅 freezer 生效；解冻量不得超过冻结量（Underflow 518）。",

	"token.Approve": "【功能】授权 spender 可动用自己名下代币的额度（ERC20 approve 语义）。\n【限制】owner 必须签名。",

	"token.Revoke": "【功能】撤销 spender 的授权（额度清零）。\n【限制】owner 必须签名。",

	"token.TransferFrom": "【功能】spender 动用授权额度，把 from 名下代币转给指定地址（委托转账）。\n【限制】spender 必须签名；授权额度不足报 InsufficientApproval（514）；持有人余额不足报 513。",

	"token.SetIcon": "【功能】设置/更新代币图标 URL。\n【限制】仅 owner 生效；代币须已创建（515）。",

	"token.SetUri": "【功能】设置/更新代币元数据 URI。\n【限制】仅 owner 生效。",

	"token.CreateWithCompliance": "【功能】创建带合规要求的代币：创建同时登记必需凭证（VC）ID，接收方须持有满足合规策略的凭证才能收到币（受监管资产发行用）。\n【限制】同 token.Create（地址占用/签名）；后续转账会被合规校验拦截（521/522）。",

	"token.SetComplianceMode": "【功能】设置合规策略模式：All=接收方须持有全部已列凭证；Any=持有其中任意一个即可。\n【限制】仅 owner 生效。",

	"token.AddComplianceRequirement": "【功能】向合规要求列表批量添加必需凭证 ID（credential_ids 可一次加多个）。\n【限制】仅 owner 生效。",

	"token.RemoveComplianceRequirement": "【功能】从合规要求列表批量移除凭证 ID（credential_ids 可一次移除多个）。\n【限制】仅 owner 生效。",

	"token.ClearComplianceRequirements": "【功能】清空全部合规凭证要求，代币恢复为无合规限制。\n【限制】仅 owner 生效。",

	"token.ClaimFaucet": "【功能】从水龙头领取原生 MIL 代币（新账户获取 gas 费用）。本指令 gas 由链上赞助池代付（sponsor）。\n【限制】每次领取 10^6 最小单位（6 位精度下 1 token）；每地址 24 小时冷却，冷却期内任何尝试（含失败）都会触发/续期冷却（FaucetCooldownActive 523），脚本领水务必单次尝试；低链 ID 下水龙头禁用（FaucetDisabled 522）。",

	"token.BalanceOf": "【功能】查询某地址在某代币上的余额。\n【返回】u64，最小单位。",

	"token.FrozenOf": "【功能】查询某地址被冻结的代币数量。\n【返回】u64，最小单位。",

	"token.ApprovalOf": "【功能】查询 owner 授权给 spender 的剩余额度。\n【返回】u64，最小单位。",

	"token.TotalSupply": "【功能】查询代币总供应量。\n【返回】u64，最小单位。",

	"token.Metadata": "【功能】查询代币元数据。\n【返回】Metadata：{name, symbol, decimals, icon, uri}。",

	"token.Compliance": "【功能】查询代币合规策略配置。\n【返回】Compliance：{mode: \"All\"|\"Any\", requirements: [凭证 ID 数组]}。",

	"token.FaucetCooldownRemaining": "【功能】查询某地址水龙头冷却剩余时间。\n【返回】u64 毫秒数；0 表示可立即领取。",

	"token.CreateVesting": "【功能】创建分期释放（Vesting）：creator 锁定代币进托管，按名单分批释放给各领款人（每人独立配置总额/首释量/周期时长/期数/每期释放量，start_at_ms 为起算时间；name 仅作展示标签，每行可重复、不参与唯一性判定）。\n【限制】定义须自洽（InvalidVestingDefinition 537：periods>0、period_seconds>0、initial∈[0,total]、每期释放量 (total−initial)/periods 向下取整后须>0、start_at_ms 不能在过去、name 不能为空串；不整除时末期补足余数）。重复创建报 VestingAlreadyExists（539）——2026-11-11/11-20 链上实测：vesting_id 只由 token 派生，同 token 第二笔恒 539（start_at_ms/recipients/name 均不参与派生，每代币仅可挂一笔计划）；创建时 creator 须持有 Σ(每人 total) 余额（不足报 InsufficientBalance）。",

	"token.ClaimVesting": "【功能】领款人领取自己在某 Vesting 中当前累计可释放的代币（支持 sponsor 代付 gas）。\n【限制】Vesting 不存在报 VestingNotFound（538）；签名者不在领款名单报 VestingNotEligible（540）；当前无可领报 VestingNothingClaimable（541）；托管账实不一致报 543。",

	"token.VestingInfo": "【功能】查询 Vesting 全量状态。\n【返回】VestingState：{vesting_id, creator, token, start_at_ms, recipients（含各自 total/initial/periods/amount_per_period）, claimed_amounts, total_amount, remaining_amount, gas_budget}；不存在报 538。",

	"token.VestingClaimable":           "【功能】查询指定领款人在某 Vesting 中当前可领取的数量。\n【返回】u64（最小单位）；Vesting 不存在报 538。",
	"token.DiscloseTokenVcAttestation": "【功能】公开披露代币的 VC 认证材料：发行方对凭证（模式/哈希/有效期）的签名上链，供第三方核验代币合规背书。\n【限制】issuer_signature 须为发行方私钥对凭证内容的签名；issuer_key_id 为发行方密钥序号；valid_until_ms 可空表示长期有效。",

	"token.CreateEqualHongbao":      "【功能】创建均分红包：创建者托管 total_amount，供 claim_count 人均分领取；领取资格由 rules 约束（可选 VC 凭证要求 / 指定收款人名单 / 过期时间），可附言 message。hongbao_id 由链上派生，经交易事件或 HongbaoInfo 回读。\n【限制】红包定义不合法报 InvalidHongbaoDefinition 529（claim_count 须非零等）；hongbao_id 不可重复（HongbaoAlreadyExists 525）；托管转入失败报 token 层错误。",
	"token.CreateLuckyHongbao":      "【功能】创建拼手气红包：创建者托管 total_amount，claim_count 人随机份额领取（份额由链上安全随机源决定），可附言 message。\n【限制】同 CreateEqualHongbao；随机源不可用报 HongbaoRandomnessUnavailable 533。",
	"token.CreateCredentialHongbao": "【功能】创建凭证红包：创建者托管 total_amount，领取人须持有 credential_ids 列表中任一有效 VC 凭证方可领取，claim_count 人按 allocation（Equal/Lucky）分配，可设过期时间与附言。\n【限制】同 CreateEqualHongbao；资格校验走 identity VC 体系（未持凭证报 HongbaoNotEligible 530）。",
	"token.CreateSftHongbao":        "【功能】创建 SFT 红包：创建者托管 total_amount，领取人须持有不少于 min_amount 个指定 SFT（sft 地址）方可领取，claim_count 人按 allocation（Equal/Lucky）分配，可设过期时间与附言。\n【限制】同 CreateEqualHongbao；SFT 校验失败透传 sftoken 层错误（SftError 544）。",
	"token.ClaimHongbao":            "【功能】领取红包（claimant 签名）。\n【限制】红包须存在（HongbaoNotFound 524）；须在有效期内（HongbaoExpired 526）；资格不符报 HongbaoNotEligible 530（rules 名单 / VC / SFT 要求）；不可重复领取（HongbaoAlreadyClaimed 531）。",
	"token.RefundHongbao":           "【功能】红包过期后把剩余托管金额退回创建者。\n【限制】红包须存在（524）；须已过期（HongbaoNotExpired 527）；仍在进行中报 HongbaoStillActive 528。",
	"token.RunHongbaoCleanup":       "【功能】推进过期红包的清算（结算领取记录、回收托管），配合到期唤醒机制逐批执行。\n【限制】红包须已过期（HongbaoStillActive 528）；清扫唤醒被拒报 HongbaoCleanupWakeRejected 534。",
	"token.ScheduleHongbaoRefund":   "【功能】为已过期红包登记一笔定时退款任务（写入链上退款堆，到期后由 RunHongbaoRefund 执行），把剩余托管金额退回创建者。\n【限制】红包须存在（HongbaoNotFound 524）；须已过期（HongbaoNotExpired 527）；仍在进行中报 HongbaoStillActive 528；托管账实不一致报 HongbaoEscrowInvariantViolation 532。",
	"token.RunHongbaoRefund":        "【功能】执行到期的红包退款任务（gas 由链上赞助池代付，sponsor），退还剩余托管并发出 HongbaoRefunded 事件。\n【限制】须先 ScheduleHongbaoRefund 登记且任务已到期；红包须已过期（HongbaoNotExpired 527）；退款被拒报 DeliveryRejected 536。",
	"token.HongbaoInfo":             "【功能】查询红包实时状态。\n【返回】HongbaoState：{creator, hongbao_id, token, total_amount, remaining_amount, claim_count, claimed_count, expires_at_ms, allocation, eligibility, claimed_recipients}。",
	"token.HongbaoSettlement":       "【功能】查询红包清算进度。\n【返回】HongbaoSettlement：{creator, status, claim_records, cleanup_cursor}。",
	"token.HongbaoMessage":          "【功能】查询红包附言（创建时 message 参数）。\n【返回】String。",
	"token.CanClaimHongbao":         "【功能】判断某地址当前能否领取某红包。\n【返回】bool。",

	// ==================== staking 模块（app_id=3，16 entry + 6 view，Pool 模型）====================

	"staking.CreatePool": "【功能】创建质押池：指定质押/奖励代币、周期配置（质押激活/解冻/奖励发放/佣金变更四类延迟，周期基准支持 Epoch/块高/时间戳）与佣金配置（费率+收款地址），返回池 ID。池主对池拥有暂停/关闭/佣金收取等全权。\n【返回】PoolId（新建池 ID，base58 字符串）。\n【限制】佣金率 ≤10000 基点；nonce 用于池 ID 确定性派生，非法报 InvalidParameters（768）；周期配置须合法（768）。",

	"staking.StakeIntoPool": "【功能】向指定池质押代币，先记为待激活（deposits 挂账），过质押激活延迟后生效。\n【限制】池状态须为 Open（Paused/Closing 拒绝）；余额不足报 TokenError（771）；金额须大于 0（768）。",

	"staking.AccruePoolReward": "【功能】向指定池注入奖励资金（reward_asset），使全体质押人按份额分享。任何持币人可为池充奖。\n【限制】余额不足报 TokenError（771）；金额须大于 0（768）。",

	"staking.RequestPoolRewardConfig": "【功能】池主申请变更佣金配置（费率/收款地址）：新配置记为待生效，过佣金变更延迟后自动启用。\n【限制】须为池主（769）；配置须合法（768）；存在待生效配置时再次申请将覆盖。",

	"staking.ClaimPoolCommission": "【功能】佣金收款人领取累计佣金（按佣金费率从注入奖励中切分）。\n【返回】u64 实际领取佣金数量（最小单位）；无可领返回 0。\n【限制】仅佣金收款地址（recipient）可领（769）。",

	"staking.PausePool": "【功能】池主暂停池：暂停期间禁止新质押与解冻申请，已激活份额的奖励照常累计。\n【限制】须为池主（769）；仅 Open 状态可暂停。",

	"staking.ResumePool": "【功能】池主恢复已暂停的池至 Open 状态。\n【限制】须为池主（769）；仅 Paused 状态可恢复。",

	"staking.ClosePool": "【功能】池主发起关池：池进入 Closing，按调度周期逐步结算存量质押，结算完毕后池进入 Drained。\n【限制】须为池主（769）；Closing 后不再接受新质押；关池前通常先通过 RequestPoolRewardConfig 清零佣金。",

	"staking.SweepPoolResidual": "【功能】清理关池后的池内残留资金（残差/尾款），转入池主账户，池进入 Drained 终态。\n【返回】u64 实际清扫金额（最小单位）。\n【限制】须为池主（769）；池须已完成排水结算（769）；无可清扫返回 0。",

	"staking.Pool": "【功能】查询池的全量记账快照。\n【返回】Pool：{pool_id, owner, manager_app, app_permissions, stake_asset, reward_asset, cycle_config, commission 配置, 状态与记账字段}；不存在报 768。",

	"staking.PoolTreasuryBalance": "【功能】查询池奖励金库（reward_asset）当前托管余额。\n【返回】u64（最小单位）；池不存在报 768。",

	"staking.TotalStake": "【功能】查询池的总本金（principal_assets）。\n【返回】u64（最小单位）；池不存在报 769。",

	"staking.RequestUnstake":     "【功能】对某池持仓按代币数量（amount，非份额）申请解冻：记录解冻意向（exits 挂账），过解冻激活延迟后可领取本金。\n【限制】金额不得超过该池可解冻持仓（768）；池须处于可解冻状态。",
	"staking.CancelPendingStake": "【功能】撤销指定生效周期（effective_cycle）尚未激活的质押挂账，全额取回本金。\n【限制】须为持仓所有者；对应 pending 记录不存在报 768。",
	"staking.CancelUnstake":      "【功能】撤销指定生效周期尚未生效的解冻意向，本金继续留在池内计息。\n【限制】须为持仓所有者；对应解冻意向不存在报 768。",
	"staking.ClaimPrincipal":     "【功能】领取某池中已过解冻延迟的可取本金。\n【返回】u64 实际领取数量（最小单位）；无可领返回 0。\n【限制】须为持仓所有者。",
	"staking.ClaimRewards":       "【功能】领取某池累计的可领奖励（按池奖励进度线性累计）。\n【返回】u64 实际领取数量（最小单位）；无可领返回 0。\n【限制】须为持仓所有者。",
	"staking.ClaimCommission":    "【功能】佣金收款人领取某池累计佣金。\n【返回】u64 实际领取数量（最小单位）；无可领返回 0。\n【限制】仅佣金收款地址（recipient）可领。",
	"staking.Position":           "【功能】查询某地址在某池的聚合持仓视图：激活本金、奖励进度、可领奖励/本金与各周期挂账（staking 查询主入口，取代旧按 stake_id 的逐单查询）。\n【返回】Position：{owner, pool_id, active_principal, reward_checkpoint, reward_fraction, claimable_rewards, claimable_principal, deposits: [{cycle, amount}], exits: [{cycle, amount}], tracked}。",
	"staking.CommissionBalance":  "【功能】查询某池佣金收款人当前可领佣金余额。\n【返回】u64（最小单位）。",
	"staking.ClaimAssetRewards":  "【功能】领取某池中以「非奖励代币」资产（asset，如第三方代币/合规资产）累计的奖励——按 (pool_id, asset) 独立记账的资产奖励指数结算（2026-11-24 新增，与 reward_asset 主奖励并行）。\n【返回】u64 实际领取数量（最小单位）；无可领返回 0。\n【限制】owner 须签名；池不存在或记账不变量被破坏报 InvariantViolation（769）。",
	"staking.AssetRewards":       "【功能】查询某地址在某池、某资产下的资产奖励进度与可领余额。\n【返回】map<Address, AssetReward>：键为资产地址，值为 {checkpoint, fraction, claimable}。",

	// ==================== validator 模块（app_id=7，11 entry + 7 view，验证人生命周期；2026-11-24 奖励预算移交 funds 模块）====================

	"validator.RegisterValidator":       "【功能】注册验证人：owner 与 consensus_account 双签名，登记共识/BLS/ed25519 三把公钥并缴纳初始自押（self_stake），返回验证人 ID（直连模型入口，注册后即可被引导进验证人集合）。\n【返回】ValidatorId（B256，base58）。\n【限制】不可重复注册（AlreadyRegistered 1792）；签名者须为该验证人 owner（OwnerMismatch 1794）；共识身份未就绪报 ConsensusIdentityMissing（1795）；参数非法报 InvalidParameters（1796）；公钥长度按曲线校验（BLS 48 字节 / ed25519 32 字节）。",
	"validator.JoinValidator":           "【功能】验证人 owner 申请加入验证人集合（记录 Membership，join_epoch 为生效纪元，随 epoch 冻结进入集合）。\n【限制】ValidatorId 须已注册（NotRegistered 1793）；签名者须为 owner（OwnerMismatch 1794）。",
	"validator.ExitValidator":           "【功能】验证人 owner 申请退出验证人集合（Membership.exit_epoch 置位，随目标 epoch 结算退出）。\n【限制】ValidatorId 须已注册（1793）；签名者须为 owner（1794）；未在集合中报参数错误（1796）。",
	"validator.TopUpSelfStake":          "【功能】验证人 owner 为自己追加自押金额（满足/维持最低自押门槛 minimum_self_stake）。\n【限制】签名者须为 owner（OwnerMismatch 1794）；金额须大于 0（1796）。",
	"validator.FreezeValidatorEpoch":    "【功能】冻结当前 epoch：锁定验证人集合、最低自押与每验证人奖励额度等参数为 FrozenEpoch 快照（previous_set_hash/freeze_block/freeze_slot/start_slot），是 SettleValidatorEpoch 的前置。\n【限制】须验证人集合就绪（ValidatorSetUnavailable 1800）；重复冻结报参数错误。",
	"validator.SettleValidatorEpoch":    "【功能】结算当前 epoch：按冻结快照结算出块活动并发放验证人奖励（自押利息/奖励预算切分）。\n【限制】须先成功 FreezeValidatorEpoch；同一 epoch 不可重复结算；须验证人集合就绪（1800）。",
	"validator.RecordValidatorActivity": "【功能】记录当前验证人的出块活动（EpochActivity 的 blocks/signers/last_block 计数来源，通常由链内共识通道调用）。\n【限制】须验证人集合就绪（1801）。",
	"validator.BootstrapValidatorRules": "【功能】引导期一次性设置验证人规则：最低自押门槛（minimum_self_stake）。\n【限制】仅链引导阶段调用，重复引导失败。",
	"validator.RequestPoolRewardConfig": "【功能】验证人 owner 申请变更佣金配置（费率/收款地址，PoolRewardConfig）：新配置记为待生效，过佣金变更延迟后自动启用。\n【限制】签名者须为 owner（OwnerMismatch 1794）；配置须合法（InvalidParameters 1796）；存在待生效配置时再次申请将覆盖。",
	"validator.ClaimPoolCommission":     "【功能】验证人 owner 领取验证人池累计佣金（按佣金费率从注入奖励中切分）。\n【返回】u64 实际领取数量（最小单位）；无可领返回 0。\n【限制】签名者须为 owner（1794）；金库余额不足或记账异常透传 Token（1797）。",
	"validator.SweepPoolResidual":       "【功能】验证人 owner 清理退出/关停后池内残留资金，转入 owner 账户。\n【返回】u64 实际清扫金额（最小单位）；无可清扫返回 0。\n【限制】签名者须为 owner（1794）。",

	"validator.ValidatorMemberships":   "【功能】查询全体验证人集合成员关系。\n【返回】vec<Membership>：每项 {validator, join_epoch, exit_epoch（option，null 表示在任）, minimum_self_stake}。",
	"validator.CurrentValidatorPools":  "【功能】查询当前 epoch 全体验证人池总览。\n【返回】ValidatorPoolList：{epoch, validator_set_hash, validators: [{validator, consensus_account, pool_id, stake_asset, reward_asset, total_stake, commission_rate_bps, position_count}]}；集合未就绪报 1800。",
	"validator.ValidatorProposalActivity": "【功能】查询某 epoch 的验证人提案（出块）活动统计（取代旧 ValidatorEpochActivity/EpochActivity）。\n【返回】ProposalActivity：{set_hash（验证人集合哈希）, counts（各验证人提案数数组）, total（提案总数）, last_block（末块高度）, frozen（是否已冻结快照）, denied（被拒提案数）}。",
	"validator.ValidatorProfile":       "【功能】查询验证人档案。\n【返回】ValidatorProfile：{validator, owner, pool_id}；未注册报 1793。",
	"validator.ValidatorForOwner":      "【功能】按 owner 地址反查其绑定的 ValidatorId。\n【返回】ValidatorId（B256）；未绑定报 1793。",
	"validator.ValidatorSelfStake":     "【功能】查询某验证人在目标 epoch 的自押金额（快照值）。\n【返回】u64（最小单位）。",
	"validator.RegisteredValidators":   "【功能】查询全体验证人 ID 列表。\n【返回】vec<B256>（base58）。",

	// ==================== identity 模块（app_id=4，19 entry + 25 view）====================

	"identity.Create": "【功能】为地址创建 DID（去中心化身份）文档：主体类型（个人/组织）、密钥列表、服务端点、头像。identity 全部后续操作的前置。\n【限制】同一 subject 只能创建一次（DidAlreadyExists 1024）；后续要注册组织必须以 subject_type=\"Organization\" 创建（OrganizationDidRequired 1052）；密钥/服务数量与长度有上限校验（1040/1044/1046-1050）；avatar_uri 长度 1-512 字节（1045）。",

	"identity.CreateWithAlias": "【功能】创建 DID 并同时绑定全局唯一别名（等价 Create + SetAlias 一步完成）。\n【限制】同 Create；别名须为「alias-数字」格式（NameInvalidFormat 1035）、各段长度校验（1035/1037/1038）、不可与已绑定名冲突（NameAlreadyBound 1028）。",

	"identity.AddKey": "【功能】向 DID 文档添加一把新公钥。\n【返回】u8 新密钥 id。\n【限制】DID 须已创建且未停用（1025/1026）；密钥数量有上限（1040）；label 非空且不超长（1044）。",

	"identity.UpdateKey": "【功能】替换 DID 文档中指定 id 的密钥（换公钥/改标签）。\n【限制】密钥须存在（DidKeyNotFound 1040）。",

	"identity.RemoveKey": "【功能】从 DID 文档移除指定 id 的密钥。\n【限制】不能移除最后一把密钥（CannotRemoveLastKey 1041）；密钥须存在（1041）。",

	"identity.AddService": "【功能】为 DID 添加服务端点（官网/API 入口等）。\n【返回】u8 新服务 id。\n【限制】服务数量有上限（TooManyServices 1045）；endpoint 必须为合法绝对 URI 且 scheme 合法（1048-1050）。",

	"identity.UpdateService": "【功能】更新指定 id 的服务条目。\n【限制】服务须存在（ServiceNotFound 1050）；endpoint 校验同 AddService。",

	"identity.RemoveService": "【功能】移除指定 id 的服务条目。\n【限制】服务须存在（1051）。",

	"identity.SetAvatarUri": "【功能】设置/更新 DID 头像 URI。\n【限制】长度必须 1-512 字节（InvalidAvatarUri 1044）。",

	"identity.Deactivate": "【功能】停用该 DID（停用后 identity 的写操作均被拒绝）。\n【限制】DID 须已创建（1025）；已停用再操作报 DidDeactivated（1026）。",

	"identity.SetAlias": "【功能】为已有 DID 设置/更换全局唯一别名。\n【限制】别名不可被占用（NameAlreadyBound 1028）；格式与长度校验同 CreateWithAlias（1035-1039）。",

	"identity.RegisterOrganization": "【功能】为组织型 DID 注册能力声明：角色（VC 签发方 VcIssuer / KYC 服务方 KycProvider）与接受的凭证 schema 列表。组织 KYC 链路第二步（前置：subject_type=Organization 的 DID，见 ORG_KYC_GUIDE）。\n【限制】必须先创建组织型 DID（OrganizationDidRequired 1052）；不可重复注册（1032）；声明任一角色必须至少带一个 credential_schema（IssuerCredentialSchemaRequired 1059）；角色/schema 数量与重复校验（1055-1059）。",

	"identity.UpdateOrganizationCapabilities": "【功能】更新已注册组织的角色与凭证 schema 列表。\n【限制】组织须已注册（OrganizationNotFound 1030）；已停用不可更新（1054）；roles/schemas 校验同 RegisterOrganization。",

	"identity.DeactivateOrganization": "【功能】永久停用组织注册（不可恢复）。\n【限制】组织须已注册（1031）；已停用再操作报 OrganizationDeactivated（1053）。",

	"identity.DiscloseVcAttestation": "【功能】凭证持有人将 issuer 签发的可验证凭证（VC）披露上链：登记 issuer、schema、凭证哈希与 issuer 签名（issuer 只提供签名、不作为交易签名者）。组织 KYC 链路第三步。\n【限制】subject 须有 DID；issuer 的 DID 须存在且未停用（IssuerDidNotActive 1033）；issuer_signature 由链上验签（InvalidVcIssuerSignature 1069）；同一 (subject, issuer, schema) 不可重复披露不同内容（1072）；已撤销凭证不可再披露（1073）。",

	"identity.RemoveVcDisclosure": "【功能】subject 撤下一条自己已披露的 VC（不影响 issuer 侧凭证状态）。\n【限制】该披露须存在（VcAttestationNotFound 1032）。",

	"identity.RevokeVcAttestation": "【功能】issuer 永久撤销其签发给某 subject 的 VC（状态变为 Revoked，不可恢复）。\n【限制】仅原 issuer 可撤销（issuer 为签名者）；凭证须存在（1032）；撤销后再披露报 VcAttestationRevoked（1072）。",

	"identity.FreezeVcAttestation": "【功能】issuer 临时冻结其签发给某 subject 的 VC（状态变为 Frozen，可解冻恢复——与 Revoke 的永久不可恢复区别）。\n【限制】仅原 issuer（issuer 为签名者）；凭证须存在（1032）；已冻结再冻结报 VcAttestationAlreadyFrozen（1073）；已撤销的凭证不可冻结。",

	"identity.UnfreezeVcAttestation": "【功能】issuer 解除已冻结 VC 的冻结（状态恢复 Active）。\n【限制】仅原 issuer（issuer 为签名者）；凭证须存在（1032）；未处于冻结状态报 VcAttestationNotFrozen（1074）。",

	"identity.VcAttestationCore": "【功能】查询某 (subject, schema, issuer) 组合下 VC 凭证的不可变核心内容。\n【返回】VcAttestationCore：{credential_schema, credential_hash, valid_until_ms}；不存在报 1033。",

	"identity.VcAttestationLifecycle": "【功能】查询 VC 的生命周期状态（是否被撤销/冻结、最近变更时间）。\n【返回】VcAttestationLifecycle：{status: \"Active\"|\"Revoked\"|\"Frozen\", updated_at_ms}。",

	"identity.AcceptedVcIssuerIndexMeta": "【功能】查询 subject 某 schema 下「已接受 VC 签发方索引」的元信息。\n【返回】String；索引不存在报 VcAcceptanceIndexNotFound（1067）。",

	"identity.AcceptedVcIssuers": "【功能】列出 subject 某 schema 下已接受凭证的签发方及凭证哈希。\n【返回】[{issuer, credential_hash}]；数量有上限（TooManyAcceptedVcIssuers 1064）。",

	"identity.DisclosedVcSchemas": "【功能】列出 subject 已披露 VC 的全部 schema。\n【返回】字符串 JSON 数组；种类数有上限（TooManyDisclosedVcSchemas 1065）。",

	"identity.DisclosedVcs": "【功能】分页列出 subject 已披露 VC 的摘要。\n【返回】[{credential_schema, issuer, credential_hash, valid_until_ms, status, is_valid}]。",

	"identity.HasValidVcFromIssuer": "【功能】判断 subject 是否持有来自指定 issuer、指定 schema 且当前有效的 VC（合规校验常用，见 ORG_KYC_GUIDE 步骤 4）。\n【返回】bool。",

	"identity.Core": "【功能】查询 DID 核心状态（主体类型与 controller 地址）。\n【返回】DidCoreState：{subject: {subject_type, address}, controller}。",

	"identity.Document": "【功能】查询完整 DID 文档（DID 模型的主查询入口）。\n【返回】DidDocumentState：{subject, controller, keys, services, alias, avatar_uri, updated_at_ms, deactivated}；未创建报 DidNotFound（1025）。",

	"identity.KeyIndex": "【功能】查询 DID 密钥索引状态。\n【返回】DidKeyIndexState：{initialized, key_ids（hex 字节串）}。",

	"identity.Keys": "【功能】列出该 DID 的全部密钥。\n【返回】[{id, public_key, label}]。",

	"identity.Key": "【功能】查询指定 id 的单把密钥。\n【返回】DidKey；不存在报 1041。",

	"identity.ServiceIndex": "【功能】查询 DID 服务索引状态。\n【返回】DidServiceIndexState：{initialized, service_ids}。",

	"identity.Services": "【功能】列出该 DID 的全部服务条目。\n【返回】[{id, label, service_endpoint}]。",

	"identity.Service": "【功能】查询指定 id 的服务条目。\n【返回】DidService；不存在报 1051。",

	"identity.Alias": "【功能】查询 DID 别名状态。\n【返回】DidAliasState：{initialized, alias: {alias, suffix} 或 null}。",

	"identity.Avatar": "【功能】查询 DID 头像状态。\n【返回】DidAvatarState：{initialized, avatar_uri}。",

	"identity.UpdatedAt": "【功能】查询 DID 文档最近一次更新的毫秒时间戳。\n【返回】u64。",

	"identity.Deactivated": "【功能】查询 DID 是否已停用。\n【返回】bool。",

	"identity.NameBinding": "【功能】按别名反查其绑定的 DID 主体。\n【返回】DidNameBinding：{name, subject}；未绑定报 NameNotFound（1029）。",

	"identity.CredentialDefinition": "【功能】按凭证 ID 查询凭证定义（签发方与 schema）。\n【返回】CredentialDefinition：{issuer, credential_schema}；不存在报 1063。",

	"identity.OrganizationCapabilities": "【功能】查询组织已声明的角色与凭证 schema 列表。\n【返回】OrganizationCapabilities：{roles, credential_schemas}；未注册报 1031。",

	"identity.OrganizationStatus": "【功能】查询组织状态。\n【返回】\"Active\" 或 \"Deactivated\"。",

	"identity.OrganizationUpdatedAt": "【功能】查询组织注册信息最近一次更新的毫秒时间戳。\n【返回】u64。",

	"identity.CredentialId": "【功能】由 issuer 地址与 credential_schema 派生全局凭证 ID（用于 CredentialDefinition 等查询）。\n【返回】String。",

	// ==================== sftoken 模块（app_id=5，28 entry + 18 view）====================
	// 2026-09 模型重构：份额按 (token_id, owner) 记账，transfer 仅搬运份额不派生新 token；
	// mint/update/freeze 三个权限人提升为 SFT 集合级；元数据按 集合→槽位→token 逐级覆盖继承。

	"sftoken.CreateSft": "【功能】创建 SFT（半同质化代币）集合：登记元数据（name/symbol 必填，cover_url/metadata 为 URI，attribute 可选）、初始 owner 与版税比例。SFT 为「集合 + 槽位(slot) + token 份额」三层模型的最上层。\n【限制】由 sft 资源账户私钥签名（gas 由 owner 代付）；同一地址只能创建一次（SftAlreadyExists 1291）；name/symbol 等参数校验（InvalidParameters 1292）。",

	"sftoken.CreateSlot": "【功能】在 SFT 下创建槽位（slot）：登记槽位元数据覆盖项（SlotData.metadata，缺省继承集合）与份额可转移标志。slot_id 由链上递增分配。\n【返回】u64 新 slot_id（也从回执 SlotCreatedEvent.slot_id 获取）。\n【限制】仅 SFT owner 可创建（creator 签名）；SFT 须已存在（SftNotFound 1285）；id 耗尽报 SlotIdExhausted（1294）。",

	"sftoken.TransferOwner": "【功能】转让 SFT 集合 owner（集合管理权，也是 mint/update/freeze 三个权限的默认持有人；不含 token 份额）。\n【限制】仅现任 owner（Unauthorized 1280）；SFT 须存在（1285）。",

	"sftoken.SetCoverUrl": "【功能】设置/更新 SFT 集合的封面 URI。\n【限制】仅 SFT owner（1280）；SFT 须存在（1285）。",

	"sftoken.SetUri": "【功能】设置/更新 SFT 集合的元数据 URI。\n【限制】仅 SFT owner（1280）；SFT 须存在（1285）。",

	"sftoken.TransferMintAuthority": "【功能】转让 SFT 的铸造权限人（mint authority，初始为 SFT owner）。\n【限制】仅现任 mint authority（1280）；SFT 须存在（1285）。",

	"sftoken.TransferUpdateAuthor": "【功能】转让 SFT 的内容更新权限人（update author，可改 slot/token 的元数据）。\n【限制】仅现任 update author（1280）；SFT 须存在（1285）。",

	"sftoken.TransferFreezeAuthority": "【功能】转让 SFT 的冻结权限人（freeze authority，可冻结/解冻份额）。\n【限制】仅现任 freeze authority（1280）；SFT 须存在（1285）。",

	"sftoken.TransferRoyaltyRecipient": "【功能】修改 SFT 的版税接收人地址。\n【限制】仅现任版税接收人（1280）。",

	"sftoken.SetSlotTransferable": "【功能】设置槽位 transferable 标志（开/关该槽位下份额的转移能力）。\n【限制】仅 SFT owner（1280）；slot 须存在（SlotNotFound 1284）。",

	"sftoken.SetSlotAttribute": "【功能】更新槽位的 attribute 属性字符串（覆盖集合继承值）。\n【限制】仅 update author（1280）；slot 须存在（1284）。",

	"sftoken.SetSlotCoverUrl": "【功能】更新槽位的封面 URI。\n【限制】仅 update author（1280）；slot 须存在（1284）。",

	"sftoken.SetSlotUri": "【功能】更新槽位的元数据 URI。\n【限制】仅 update author（1280）；slot 须存在（1284）。",

	"sftoken.Mint": "【功能】向目标地址铸造 amount 数量的份额，记入指定槽位下的一个新 token（metadata 可传覆盖项，缺省继承槽位/集合元数据）。token_id 由链上递增分配。\n【返回】u64 新 token_id（也从回执 TokenMintedEvent.token_id 获取）。\n【限制】仅 mint authority 签名；SFT/slot 须存在（1285/1284）；amount 必须 >0（ZeroValueOperation 1286）；id 耗尽报 TokenIdExhausted（1293）；溢出报 Overflow（1295）。",

	"sftoken.Burn": "【功能】销毁持有人在指定 token 上的 amount 数量份额（价值随之消失）。\n【限制】由份额持有人签名；token 须存在（TokenNotFound 1283）；amount >0（1286）且不得超过持有量（InsufficientBalance 1282）。",

	"sftoken.Freeze": "【功能】冻结某地址在指定 token 上的份额（冻结后该份额的转移/合并类操作被拒）。\n【限制】仅 freeze authority；token 须存在（1283）；已冻结再冻结报 TokenFrozen（1290）。",

	"sftoken.Unfreeze": "【功能】解除地址在指定 token 上份额的冻结。\n【限制】仅 freeze authority；token 须存在（1283）；未处于冻结状态时操作失败。",

	"sftoken.SetTokenAttribute": "【功能】更新 token 的 attribute 属性字符串（覆盖槽位/集合继承值）。\n【限制】仅 update author（1280）；token 须存在（1283）。",

	"sftoken.SetTokenCoverUrl": "【功能】更新 token 的封面 URI。\n【限制】仅 update author（1280）；token 须存在（1283）。",

	"sftoken.SetTokenUri": "【功能】更新 token 的元数据 URI。\n【限制】仅 update author（1280）；token 须存在（1283）。",

	"sftoken.Approve": "【功能】份额持有人给 spender 授予其在指定 token 份额上的可花费额度（额度按 (token, owner, spender) 记账）。\n【限制】仅份额持有人；token 须存在（1283）；amount >0（1286）。",

	"sftoken.RevokeApproval": "【功能】撤销 spender 对持有人在指定 token 份额上的授权额度。\n【限制】仅份额持有人。",

	"sftoken.Split": "【功能】把源 token 的部分份额拆给接收者并派生一个新 token（同槽位、继承元数据）。仅当业务需要独立 token_id 时使用——同一 token_id 多人持有本就是链上原生状态，一般转移用 Transfer 即可。\n【返回】u64 新 token_id。\n【限制】由源份额持有人签名；amount >0（1286）、必须小于源余额（FullBalanceSplit 1288）且不超过持有量（InsufficientBalance 1282）；接收者不得为本人（SelfTransfer 1287）。",

	"sftoken.Merge": "【功能】把源 token 的全部份额并入目标 token 并删除源 token（同槽位份额合并）。\n【限制】由源份额持有人签名；两个 token 必须属于同一槽位（SlotMismatch 1281）；不可自我合并（SelfMerge 1289）；token/slot 须存在（1283/1284）；被冻结份额报 TokenFrozen（1290）。",

	"sftoken.Transfer": "【功能】转移份额：把持有人的 amount 数量记到接收方名下（token_id 不变，同一 token 可多人持有；全量转出后持有人余额记录清零）。\n【限制】由份额持有人签名；amount >0（1286）且不超过持有量（InsufficientBalance 1282）；要求槽位 transferable=true；接收者不得为本人（SelfTransfer 1287）；被冻结份额报 TokenFrozen（1290）。",

	"sftoken.TransferFrom": "【功能】被授权方（spender）动用 Approve 额度，把持有人 from 的份额转给接收者 to（额度按转移量扣减）。\n【限制】spender 须有足额授权（InsufficientApproval 1296）；amount >0（1286）；其余同 Transfer：槽位可转移、不可自转（1287）、冻结报 1290。",

	"sftoken.SftOwnerOf": "【功能】查询 SFT 集合的 owner 地址。\n【返回】Address。",

	"sftoken.SftMetadata": "【功能】查询 SFT 集合的元数据。\n【返回】Metadata：{name, symbol, cover_url, metadata, attribute}；未创建报 SftNotFound（1285）。",

	"sftoken.SlotInfo": "【功能】查询指定槽位的信息。\n【返回】SlotData：{metadata}（槽位元数据覆盖项）；不存在报 SlotNotFound（1284）。",

	"sftoken.SlotMetadata": "【功能】查询槽位生效的完整元数据（集合值 + 槽位覆盖项合成）。\n【返回】Metadata；不存在报 1284。",

	"sftoken.IsSlotTransferable": "【功能】查询槽位下份额是否允许转移。\n【返回】bool。",

	"sftoken.Token": "【功能】查询 token 生效的完整元数据（集合/槽位/token 覆盖项逐级合成）。\n【返回】Metadata；不存在报 TokenNotFound（1283）。",

	"sftoken.SlotOf": "【功能】查询指定 token 属于哪个槽位。\n【返回】u64 slot_id。",

	"sftoken.BalanceOf": "【功能】查询 owner 在指定 token 上的持有数量（份额按 (token, owner) 记账，第二参数是 token_id）。\n【返回】u64。",

	"sftoken.FrozenOf": "【功能】查询 owner 在指定 token 上的份额是否被冻结。\n【返回】bool。",

	"sftoken.ApprovalOf": "【功能】查询 spender 在 owner 的指定 token 份额上的剩余授权额度。\n【返回】u64（未授权为 0）。",

	"sftoken.RoyaltyInfo": "【功能】查询 SFT 的版税配置。\n【返回】Royalty：{recipient, bps}（bps 为万分比）。",

	"sftoken.MintAuthority": "【功能】查询 SFT 的铸造权限人地址。\n【返回】Address。",

	"sftoken.UpdateAuthor": "【功能】查询 SFT 的内容更新权限人地址。\n【返回】Address。",

	"sftoken.FreezeAuthority": "【功能】查询 SFT 的冻结权限人地址。\n【返回】Address。",

	"sftoken.BackfillTotalBalance": "【功能】为指定 owner 回填其名下该 SFT 全部 token 的余额聚合索引（供 TotalBalanceOf 查询），链升级/迁移后的一次性补偿操作。\n【限制】sft 须已创建（SftNotFound 1285）。",
	"sftoken.BackfillTotalSupply":  "【功能】回填该 SFT 全链发行总量聚合（供 TotalSupply 查询），链升级/迁移后的一次性补偿操作。\n【限制】sft 须已创建（1285）。",
	"sftoken.TotalBalanceOf":       "【功能】查询 owner 持有该 SFT 全部 token 的余额合计。\n【返回】u64（最小单位）；聚合尚未回填报 TotalBalanceNotReady（1297）。",
	"sftoken.TotalBalanceStatus":   "【功能】查询 owner 侧 SFT 余额聚合的就绪状态与进度。\n【返回】SftBalanceState：{amount, next_token_id, ready}；ready=false 表示聚合尚未回填完成。",
	"sftoken.TotalSupply":          "【功能】查询该 SFT 全链发行总量。\n【返回】u64（最小单位）；聚合尚未回填报 TotalSupplyNotReady（1298）。",
	"sftoken.TotalSupplyStatus":    "【功能】查询该 SFT 发行总量聚合的就绪状态与进度。\n【返回】SftBalanceState：{amount, next_token_id, ready}。",

	// ==================== dex 模块（app_id=6，14 entry + 9 view）====================

	"dex.CreateMarket": "【功能】创建订单簿交易市场（base/quote 代币对），调用者成为市场 authority（管理员）。maker/taker 费率由链上常量固定为 0.3%/0.5%。\n【返回】Address 新市场地址（由链上种子派生）。\n【限制】base≠quote（SameTokenPair 1536）；所有数值参数非 0（ZeroMarketParameter 1537）；同代币对不可重复建市场（MarketAlreadyExists 1541）。",

	"dex.InitializeMarketDid": "【功能】为市场初始化 DID 文档（市场身份/资质展示）。\n【限制】须市场 authority 签名（MarketAuthorityMismatch 1546）；市场须存在（MarketNotFound 1542）；subject_type 必须为 Organization（MarketDidMustBeOrganization 1558）。",

	"dex.DiscloseMarketVcAttestation": "【功能】为市场披露一条 VC 凭证：登记签发方、schema、凭证哈希与签发方签名，供合规展示。\n【限制】须市场 authority 签名；签发方身份须可解析（IdentityFailure 1557）。",

	"dex.PlaceLimitOrder": "【功能】下限价单：先尝试吃单成交，未成交部分按限价挂入订单簿并锁定资金。\n【返回】PlaceOrderResult：{order_id, status, filled_lots, remaining_lots, fill_count, rested（是否纯挂单）}。\n【限制】市场须为 Active 状态（MarketNotActive 1543）；price_tick 须在 [min_tick, max_tick] 内；资金不足报 TokenFailure（1555）。",

	"dex.CancelOrder": "【功能】按链上 order_id 撤单并释放锁定资金。\n【返回】OrderInfo：{order_id, owner, client_order_id, side, limit_tick, original_lots, remaining_lots, reserved_amount, status}。\n【限制】订单须存在（OrderNotFound 1547）；仅订单本人可撤。",

	"dex.CancelByClientOrderId": "【功能】按下单者自己的 client_order_id 撤单（无需记链上单号）。\n【返回】OrderInfo。\n【限制】该 owner 下须存在此 client 单号（ClientOrderNotFound 1548）。",

	"dex.BatchCancel": "【功能】批量撤单并释放锁定资金。\n【返回】OrderInfo JSON 数组。\n【限制】列表非空（EmptyBatchCancel 1549）且最多 32 个（BatchCancelLimitExceeded 1550）；不可重复（DuplicateBatchOrder 1551）。",

	"dex.SetMarketStatus": "【功能】切换市场状态：Active（正常交易）/ CancelOnly（只可撤单）/ Paused（暂停）。\n【限制】仅市场 authority 生效（1546）。",

	"dex.MarketInfo": "【功能】查询市场完整配置。\n【返回】Market：{base_token, quote_token, base_lot_atoms, quote_atoms_per_lot_tick, min_tick, max_tick, max_order_lots, max_fills_per_action, maker_fee_ppm, taker_fee_ppm, authority, status}。",

	"dex.OrderInfoView": "【功能】按 order_id 查询订单实时状态（含锁定量 reserved_amount）。\n【返回】OrderInfo。",

	"dex.BestBidAsk": "【功能】查询订单簿最优买价/卖价档。\n【返回】{bid: {tick, order_count, total_base_lots} 或 null, ask: 同}；空簿一侧为 null。",

	"dex.OrderbookDepth": "【功能】查询买卖各价位档的深度。\n【返回】{bids: [{tick, order_count, total_base_lots}], asks: [...]}。\n【限制】depth 上限 50（InvalidViewLimit 1552）。",

	"dex.OrdersAtLevel": "【功能】分页查询某一价格档上的订单列表。\n【返回】LevelOrderPage：{orders: [OrderInfo], next_order_id（翻页游标，0 表示没有更多）}。\n【限制】limit 1..=100（1552）；档位不存在报 PriceLevelNotFound（1553）；游标非法报 InvalidOrderCursor（1554）。",

	"dex.VaultLiability":    "【功能】查询市场金库对某代币的负债总额（所有用户托管资金之和）。\n【返回】u64。",
	"dex.CreateAmmPool":     "【功能】为已有市场创建 AMM 做市池并注入首笔流动性（恒定乘积池，与订单簿并行，供 SwapExactIn 混合路由）；authority 为市场管理员签名，provider 为流动性提供者签名。\n【返回】AmmPoolInfo：{market_id, vault, vault_seed, status, reserve_base, reserve_quote, total_lp_supply}。\n【限制】市场须存在（MarketNotFound 1542）；同市场不可重复建池（AmmPoolAlreadyExists 1559）；数量参数须非零（ZeroLiquidityParameter 1564）；资金转入失败报 TokenFailure 1555。",
	"dex.InitializeAmmPool": "【功能】初始化市场的 AMM 池并注入流动性（参数与 CreateAmmPool 一致的显式初始化路径）。\n【返回】AmmPoolInfo。\n【限制】池须存在（AmmPoolNotFound 1560）；数量参数须非零（ZeroLiquidityParameter 1564）；资金转入失败报 TokenFailure 1555。",
	"dex.SetAmmStatus":      "【功能】切换 AMM 池状态：Active（启用做市）/ Stopped（停止做市，停池后仍可撤流动性）。\n【限制】须市场 authority 签名（MarketAuthorityMismatch 1546）；池须存在（AmmPoolNotFound 1560）；状态机校验（AmmPoolNotActive 1561 / AmmPoolNotStopped 1562）。",
	"dex.AddLiquidity":      "【功能】向 AMM 池追加双边流动性：按当前池比例实际转入（不超过 base_max/quote_max），铸造 LP 份额。\n【返回】AddLiquidityResult：{base_amount, quote_amount, lp_shares}（实际转入量与铸得份额）。\n【限制】池须为 Active（AmmPoolNotActive 1561）；参数须非零（ZeroLiquidityParameter 1564）；铸得份额为零报 ZeroLpShares 1566、低于 min_lp_shares 报 MinLpSharesNotMet 1567；溢出报 AmmLiquidityOverflow 1565。",
	"dex.RemoveLiquidity":   "【功能】销毁 LP 份额，按池比例赎回 base/quote 双边资产。\n【返回】RemoveLiquidityResult：{base_amount, quote_amount, lp_shares}。\n【限制】LP 余额不足报 InsufficientLpShares 1568；实际赎回低于 min_base_out/min_quote_out 报 MinLiquidityOutputNotMet 1569。",
	"dex.AmmPoolInfo":       "【功能】查询 AMM 池当前状态。\n【返回】AmmPoolInfo：{market_id, vault, vault_seed, status, reserve_base, reserve_quote, total_lp_supply}。",
	"dex.AmmLpBalance":      "【功能】查询某地址在某 AMM 池的 LP 份额。\n【返回】u64。",
	"dex.SwapExactIn":       "【功能】混合换币（精确输入）：先吃订单簿（至多 max_book_makers 档成交），余量走 AMM 分段成交（至多 max_amm_segments 段），输入 input_token 的 amount_in，带 min_amount_out / worst_tick 保护。\n【返回】HybridSwapResult：{amount_in_used, amount_out, refund, clob_fills, amm_segments}。\n【限制】input_token 须属于该市场（InvalidSwapInputToken 1571）；保护/限额参数不合法报 InvalidSwapParameter 1570；输出低于 min_amount_out 报 MinSwapOutputNotMet 1573；算术溢出报 SwapOverflow 1572。",
	"dex.AmmSwapEnabled":    "【功能】查询市场 AMM 池是否处于可交易状态。\n【返回】bool。",

	// ==================== keyless 模块（app_id=8，11 entry + 10 view）====================

	"keyless.BootstrapKeyless": "【功能】初始化 keyless 注册表：注册内置 Google/Apple OIDC provider 与默认参数（无参数，args 传 {}）。\n【限制】仅 genesis 块 0 可调（GenesisOnly 2113）；只能初始化一次（AlreadyBootstrapped 2114）。",

	"keyless.Authenticate": "【功能】用 Groth16 ZK 证明完成无密钥认证，建立链上会话（后续以会话公钥签名操作，gas 可由赞助池代付）：auth={circuit_id, claim, proof}，claim 承载 JWT 语义承诺（provider_id/issuer/kid/jwk_thumbprint/audience_hash/address_seed/ephemeral_pk/iat/exp/session_expiry_ms 等），链上仅验证证明与 claim 一致性。\n【限制】ZK 认证未开放报 ZkAuthenticationDisabled（2125）；证明无效报 ZkProofInvalid（2126）；circuit_id 须已注册（ZkCircuitIdInvalid 2122）；会话公钥非法报 InvalidSessionPubkey（2089）；session_expiry 越界报 2087；公共赞助每会话仅一次（SessionSponsorshipAlreadyUsed 2091）。",

	"keyless.Bind": "【功能】把 keyless 身份（经 Authenticate 认证后派生的地址）绑定到链上账户的一个 signer 槽位，使账户可无私钥托管；auth 为 Groth16 认证材料（结构同 Authenticate）。\n【限制】该身份不可已被绑定（AlreadyBound 2099）；绑定有激活延迟（默认 1 天、下限 1 小时，active_at_ms = bound_at_ms + 延迟）；ZK 校验同 Authenticate；owner 须签名。",

	"keyless.Unbind": "【功能】解除 keyless 身份与账户的绑定。\n【限制】绑定须存在（BindingNotFound 2100）；仅绑定 owner 可解绑（BindingOwnerMismatch 2101）。",

	"keyless.RevokeSession": "【功能】撤销一个活跃会话（会话公钥立即失效）。\n【限制】会话须存在且属该 owner（SessionNotFound 2098）；已撤销报 SessionRevoked（2090）。",

	"keyless.RegisterAudience": "【功能】为 provider 注册允许的 audience（OIDC client ID），之后该 audience 的 JWT 才能通过校验。\n【限制】provider 须已注册（ProviderNotRegistered 2092）；audience 长度 1..=256 字节（AudienceInvalid 2118）；内置 provider 元数据不可修改（BuiltinProviderImmutable 2127）。",

	"keyless.CreateStaticProvider": "【功能】注册自定义「静态 JWK」验证 provider（自带公钥集，不依赖内置 OIDC）。provider_id 由 (issuer, salt) 派生。\n【限制】issuer 必须 https:// 开头（IssuerUrlInvalid 2095）；名称非空且 ≤64 字节（2096）；密钥 1..=8 把（StaticKeyCountInvalid 2129）；kid 唯一且 1..=128 字节（2130）；不可用保留命名空间（ReservedProviderId 2128）；重复注册报 ProviderAlreadyRegistered（2093）。",

	"keyless.UpdateStaticProviderKeys": "【功能】轮换自定义 provider 的验证密钥集；invalidate_sessions=true 可使全部旧会话立即失效。\n【限制】仅静态 provider 可改（BuiltinProviderImmutable 2127）；仅 provider owner（ProviderOwnerMismatch 2121）。",

	"keyless.GetSessions": "【功能】查询某账户的全部活跃会话。\n【返回】[{session_id, provider_id, audience_hash, session_version, session_pubkey, expires_at_ms, created_at_ms}]。",

	"keyless.GetBinding": "【功能】查询某 keyless 地址的绑定信息。\n【返回】null 或 {owner, slot_index, bound_at_ms, active_at_ms}。",

	"keyless.ListProviders": "【功能】列出全部 provider（内置 + 自定义，无参数）。\n【返回】[{provider_id, kind: \"BuiltinOidc\"|\"StaticJwk\", display_name, issuer, allowed_algs, max_id_token_age_ms, max_session_ttl_ms, owner, keys, key_revision}]。",

	"keyless.GetProvider": "【功能】按 ID 查询单个 provider。\n【返回】KeylessProvider 或 null。",

	"keyless.GetProviderStatus": "【功能】查询 provider 的启用状态与会话版本。\n【返回】{enabled, session_version} 或 null。",

	"keyless.GetAudience": "【功能】查询某 provider 下某 audience 的注册信息。\n【返回】{provider_id, audience, registered_at_ms} 或 null。",

	"keyless.GetParams": "【功能】查询 keyless 全局参数（无参数）。\n【返回】KeylessParams：{max_session_ttl_ms（默认 1 天）, bind_activation_delay_ms（默认 1 天）}。",

	"keyless.IsKeylessAccount": "【功能】判断某地址是否已绑定 keyless 身份。\n【返回】bool。",
	"keyless.InstallZkCircuit": "【功能】注册 Groth16 ZK 验证电路：验证密钥、约束哈希、公共输入数上限、支持的 JWT 算法集，并可同时开放 ZK 无密钥认证。\n【限制】电路 ID 非法报 ZkCircuitIdInvalid（2122）；重复注册报 ZkCircuitAlreadyRegistered（2123）；电路参数非法报 ZkCircuitInvalid（2124）。",

	"keyless.UpdateJwkReport": "【功能】验证人上报某 provider 的 JWKS 快照（动态 JWK 共识：多验证人报告一致后被选中；交易须验证人签名授权，2026-11-20 起不再携带 validator_account 参数）。\n【限制】验证人集合不可用报 ValidatorSetUnavailable（2131）；JWKS 格式非法报 DynamicJwkSetInvalid（2132）；thumbprint 非规范报 JwkThumbprintNonCanonical（2134）。",

	"keyless.UpdateVersionedJwkReport": "【功能】验证人上报带版本号的某 provider JWKS 快照（动态 JWK 共识的可控升级版：report_version 须与 provider 当前配置版本一致，多验证人报告一致且达到验证人绝对多数阈值后被选中）。\n【限制】交易须验证人签名授权；版本不匹配报 JwkReportVersionMismatch（2138）；投票未达绝对多数报 JwkVoteQuorumNotReached（2137）。",
	"keyless.GetVersionedJwkReport":    "【功能】查询某验证人对某 provider 的带版本 JWKS 报告。\n【返回】option<VersionedValidatorJwkReport>：{validator, issuer, report_version, keys:[JWK JSON]}，无报告返回 null。",

	"keyless.PruneInactiveJwkReports": "【功能】清理不再活跃的验证人留下的 JWK 报告（无参数维护指令）。\n【限制】仅系统/维护流程调用。",

	"keyless.GetJwkReport": "【功能】查询某验证人对某 provider 的 JWK 报告。\n【返回】option<ValidatorJwkReport>：{validator, keys:[JWK JSON]}，无报告返回 null。",

	"keyless.GetSelectedJwk": "【功能】查询共识当前选中的某 provider/issuer/kid/algorithm 的 JWK。\n【返回】option<String>（JWK JSON），未选中返回 null。",

	// ==================== lucky_box 模块（app_id=9，4 entry + 2 view）====================

	"lucky_box.CreateEqual": "【功能】创建「等概率」盲盒：total_amount 平分为 claim_count 份，每份金额相同；资金从创建者账户托管进盒子资产池。\n【返回】u64（每份金额）。\n【限制】box_id 不可重复（BoxAlreadyExists 2305）；金额/份数须非 0（InvalidDefinition 2310）；份数 ≤10000（TooManyItems 2311）；创建者须有足够代币托管；资格 bloom bits 32..=32768 字节；未设过期时间默认 24 小时（DEFAULT_EXPIRATION_MS）。",

	"lucky_box.CreateLucky": "【功能】创建「拼手气」盲盒：领取时按链上安全随机数分配不等金额；参数与资金托管同 CreateEqual。\n【返回】u64。\n【限制】同 CreateEqual；随机数不可用报 SecureRandomnessUnavailable（2314）。",

	"lucky_box.Claim": "【功能】领取盲盒一份：Equal 得等份金额、Lucky 得随机金额，代币从托管转入领取者。gas 由赞助池代付（sponsor）。\n【限制】盒子须存在且活跃（BoxNotFound 2304 / BoxNotActive 2306）、未过期（BoxExpired 2307）、尚有余量（BoxExhausted 2309）；须通过资格 bloom 校验（NotEligible 2312）；每人限领一次（QuotaExceeded 2313）。",

	"lucky_box.Refund": "【功能】盒子过期后回收剩余资产（未领完的资金退回创建者）。无需签名者，任何人可触发执行。\n【限制】盒子必须已过期（BoxNotExpired 2308）且存在（2304）。",

	"lucky_box.BoxView": "【功能】查询盒子状态。\n【返回】BoxState：{creator, box_id, status, claim_count, claimed_count, expires_at_ms, randomness_version}。",

	"lucky_box.AssetPool": "【功能】查询盒子资产池。\n【返回】AssetPoolState：{asset: {variant:\"Token\", value:{token}}, total_amount, remaining_amount, allocation: \"Equal\"|\"Lucky\"}。",

	// ==================== social 模块（app_id=10，32 entry + 14 view）====================

	"social.UpsertSocialProfile": "【功能】写入/更新自己的社交 profile URI（链上只存 URI，内容存链下）。\n【限制】须有有效未停用 DID（DidNotActive 2560）；URI 须合法（InvalidUri 2563）。",

	"social.RegisterSourceApp": "【功能】注册「源应用」（公共数据发布主体），链上分配自增 ID。\n【返回】u32 source_app_id。\n【限制】owner 须有有效 DID；ID 序列耗尽报 SourceAppIdExhausted（2572）。",

	"social.AddSourceAppPublisher": "【功能】为源应用添加发布者（允许其发布公共数据）。\n【限制】仅应用 owner（SourceAppOwnerRequired 2567）；应用须存在（SourceAppNotFound 2564）；已是发布者报 2569。",

	"social.RemoveSourceAppPublisher": "【功能】移除源应用的某个发布者。\n【限制】仅 owner；owner 自身的发布者身份不可移除（CannotRemoveOwnerPublisher 2571）；目标须是发布者（2570）。",

	"social.TransferSourceAppOwner": "【功能】转让源应用所有权。\n【限制】仅当前 owner（2567）。",

	"social.DeactivateSourceApp": "【功能】停用源应用（暂停其数据发布；停用后发布报 SourceAppPublishingDisabled 2566）。\n【限制】仅 owner。",

	"social.ReactivateSourceApp": "【功能】重新启用已停用的源应用。\n【限制】仅 owner。",

	"social.UpsertReference": "【功能】发布者为跨应用对象引用写入/更新记录：(source_app_id, object_type, object_id) 定位对象，绑定 subject 地址与内容哈希（B256）、数据 URI。取代旧 PublicDataUri 系列的数据锚点能力。\n【限制】调用者须是该应用发布者（SourceAppPublisherRequired 2568）；应用须存在且未停用发布（2564/2566）；object_id 须为合法稳定对象 ID（InvalidObjectId 2573）。",

	"social.RetireReference": "【功能】将对象引用记录下线（retired 标记，记录保留）。\n【限制】仅发布者；引用须存在（ReferenceNotFound 2574）；已下线再操作报 ReferenceRetired（2575）；修订号耗尽报 2577。",

	"social.CreateCommunity": "【功能】创建社区，链上分配自增 community_id。\n【返回】u32 community_id。\n【限制】每 creator 最多 8 个社区（CommunityCreationLimitReached 2592）；URI 须合法（2563）。",

	"social.UpdateCommunityUri": "【功能】社区 owner 更新社区元数据 URI。\n【限制】仅 owner（CommunityOwnerRequired 2581）；社区须存在（2578）且未停用（2580）。",

	"social.SetCommunityJoinMode": "【功能】owner 切换社区加入模式（Open/Approval）。\n【限制】仅 owner；社区须存在且未停用。",

	"social.TransferCommunityOwner": "【功能】转让社区所有权。\n【限制】仅当前 owner。",

	"social.DeactivateCommunity": "【功能】停用社区（成员与管理变更冻结）。\n【限制】仅 owner。",

	"social.GrantCommunityAdmin": "【功能】owner 授予某地址社区管理员权限。\n【限制】仅 owner；已是管理员报 CommunityAdminAlreadyExists（2584）。",

	"social.RevokeCommunityAdmin": "【功能】owner 撤销某地址的社区管理员权限。\n【限制】仅 owner；目标须是管理员（CommunityAdminNotFound 2585）。",

	"social.JoinCommunity": "【功能】直接加入社区（仅 Open 模式；Approval 模式须走申请审批）。\n【限制】模式须为 Open（InvalidJoinMode 2586）；成员数不超 10000（CommunityMemberLimitReached 2593）；不可重复加入（MembershipAlreadyActive 2587）。",

	"social.RequestJoinCommunity": "【功能】在 Approval 模式社区提交加入申请。\n【限制】模式须为 Approval（2586）；不可重复申请（JoinRequestAlreadyPending 2589）；不可已是成员（2587）。",

	"social.CancelJoinRequest": "【功能】撤回自己的加入申请。\n【限制】须有 pending 申请（JoinRequestNotPending 2590）。",

	"social.ApproveJoinRequest": "【功能】管理员批准某用户的加入申请（成员数 +1）。\n【限制】须管理员或 owner（CommunityAdminRequired 2582）；须有 pending 申请（2590）；成员数不超 10000（2594）。",

	"social.RejectJoinRequest": "【功能】管理员拒绝某用户的加入申请。\n【限制】同 ApproveJoinRequest：管理员权限 + pending 申请存在。",

	"social.LeaveCommunity": "【功能】成员主动退出社区。\n【限制】须是活跃成员（MembershipNotActive 2588）；owner 不能退出（CannotLeaveCommunityOwner 2597，须先转让）。",

	"social.RemoveCommunityMember": "【功能】管理员移除某成员。\n【限制】须管理员（2582）；目标须是成员（2588）；不能移除 owner（CannotRemoveCommunityOwner 2583）。",

	"social.SocialProfile": "【功能】查询某地址的 profile URI。\n【返回】String。",

	"social.SourceApp": "【功能】查询源应用信息。\n【返回】SourceApp：{owner, publishing_enabled}；不存在报 2564。",

	"social.IsSourceAppPublisher": "【功能】判断某地址是否为源应用的发布者。\n【返回】bool。",

	"social.GetReference": "【功能】查询对象引用记录。\n【返回】Reference：{subject, content_hash, uri, status(\"Active\"|\"Retired\")}；不存在报 ReferenceNotFound（2574）。",

	"social.Community": "【功能】查询社区控制信息。\n【返回】CommunityControl：{owner, join_mode, mutations_enabled, member_count, uri}。",

	"social.IsCommunityAdmin": "【功能】判断某地址是否为社区管理员（含 owner）。\n【返回】bool。",

	"social.JoinRequest": "【功能】查询某成员是否有 pending 的加入申请。\n【返回】bool。",

	"social.CommunityMembership": "【功能】查询某地址是否为社区成员。\n【返回】bool。",

	"social.Follow":                   "【功能】关注目标地址（建立 _Follow 社交关系记录）。\n【限制】不可自关注（CannotFollowSelf 2599）；已关注报 AlreadyFollowing（2600）。",
	"social.Unfollow":                 "【功能】取消对目标地址的关注。\n【限制】未关注报 NotFollowing（2601）。",
	"social.IsFollowing":              "【功能】查询 follower 是否正关注 target。\n【返回】bool。",
	"social.CreateFollowSponsor":      "【功能】创建关注赞助池：owner 注资 amount，为「关注 owner」的行为提供奖励；返回赞助池地址，他人经 FollowSponsored 关注 owner 时领取赞助。\n【返回】Address（赞助池地址）。\n【限制】amount 须大于 0（InvalidFollowSponsorAmount 2602）。",
	"social.CloseFollowSponsor":       "【功能】关闭关注赞助池并取回剩余资金。\n【返回】u64 取回金额（最小单位）。\n【限制】仅赞助池 owner（FollowSponsorOwnerRequired 2606）；赞助池须存在（FollowSponsorNotFound 2604）。",
	"social.FollowSponsored":          "【功能】经赞助池完成关注：follower 关注 target 并领取 sponsor 池的赞助奖励（同一 (follower,target) 对仅可领取一次）。\n【限制】赞助池须存在（2604）且处于开启状态（FollowSponsorClosed 2607）；不可自关注（2599）；已关注报 2600；该 pair 已领过赞助报 FollowSponsorshipAlreadyUsed（2605）。",
	"social.FollowSponsor":            "【功能】查询关注赞助池状态。\n【返回】FollowSponsor：{owner, target, active}。",
	"social.FollowSponsorAddress":     "【功能】按目标地址反查其关注赞助池地址。\n【返回】Address。",
	"social.CreateHongbao":            "【功能】创建社区红包：创建者向社区（community_id）发放 token 红包，total_amount 供 claim_count 人按 allocation（Equal 均分 / Lucky 拼手气）领取，可设过期时间与附言 message。\n【限制】创建者须有有效 DID（DidNotActive 2560）；社区须存在（CommunityNotFound 2578）；社区已解散报 CommunityDissolved（2598）；托管转入失败透传 token 层错误（TokenError 2595）。",
	"social.ClaimHongbao":             "【功能】领取社区红包（claimant 签名）。\n【限制】红包须存在（CommunityHongbaoNotFound 2596）；社区已解散报 2598；领取规则校验同 token 红包语义。",
	"social.CanClaimCommunityHongbao": "【功能】判断某地址当前能否领取某社区红包。\n【返回】bool。",
	"social.HongbaoCommunity":         "【功能】查询社区红包所属的社区 ID。\n【返回】u32。",
	"social.AddCommunityMember":       "【功能】管理员向社区添加成员。\n【限制】签名者须为社区管理员（CommunityAdminRequired 2582）；社区须存在（2578）且未解散（2598）；已是活跃成员报 MembershipAlreadyActive（2587）；成员数上限报 CommunityMemberLimitReached（2593）。",
	"social.DissolveCommunity":        "【功能】解散社区：解散后社区红包领取与成员变更被阻断（CommunityDissolved 2598）。\n【限制】签名者须为社区 owner（CommunityOwnerRequired 2581）；社区须存在（2578）。",
	"social.IsCommunityDissolved":     "【功能】查询社区是否已解散。\n【返回】bool。",

	// ==================== funds 模块（app_id=11，1 entry + 4 view，协议费拆分与奖励金库；2026-11-24 新增）====================

	"funds.ClaimOperatorReward": "【功能】领取某资产在本账本中累计给 operator/验证人 的可领奖励（费用按 FeePolicy 拆分后归集到 _Claimable）。\n【返回】u64 实际领取数量（最小单位）；无可领返回 0。\n【限制】owner 须签名；资产须存在对应可领余额，否则领取量为 0。",
	"funds.StandardFeeSplit": "【功能】按标准费率策略试算一笔手续费的拆分结果（纯计算，无状态写入）：给定 total 与 FeePolicy（foundation_bps/staking_bps/promotion_bps）及是否带 promoted，返回 application/foundation/staking/promotion 四份金额（余数留 application）。\n【返回】FeeSplit：{application, foundation, staking, promotion}（最小单位）。",
	"funds.ApplicationRewardBudget": "【功能】查询某 epoch 的应用（gas）奖励预算分布（取代旧 validator.ValidatorRewardBudget 的应用侧额度）。\n【返回】AppBudget：{assets（资产地址 → 可发放额度）, closed（该 epoch 预算是否已封账）}。",
	"funds.OperatorReward": "【功能】查询某地址在某资产上的累计可领 operator 奖励。\n【返回】u64（最小单位）。",
	"funds.RewardReserve": "【功能】查询某资产在奖励金库中的托管储备余额（尚未分配的协议费）。\n【返回】u64（最小单位）。",

	// ==================== commission 模块（app_id=12，9 entry + 8 view，订单收单/佣金结算；2026-11-24 新增）====================

	"commission.CreateCollection": "【功能】创建收单方案（CollectionScheme）：owner 签名登记不可变规则（收款资产、商户收款人、可选推广人、佣金基点、退款模式/窗口、结算延迟、退款权限地址、订单有效期上限、最小/固定金额），链上分配 scheme_id 并派生 collection_address（付款入口）与 gas_address（任务执行账户）。\n【限制】规则自洽校验（InvalidScheme 3093：佣金 0..=10000bps 且无推广人时必须为 0、退款模式须 0/1/2、退款窗口与订单有效期不溢出）；scheme_id 耗尽报 SchemeIdExhausted（3097）。",
	"commission.StopCollection": "【功能】停止收单方案的「新付款」入口（已有订单仍可结算/退款）。\n【限制】须方案 owner 签名（owner_signer）；方案须存在（SchemeNotFound 3092）；已停止再停报 SchemeStopped（3094）。",
	"commission.DestroyCollection": "【功能】销毁收单方案，回收其 gas 储备。\n【限制】须方案 owner 签名；方案须存在（3092）；仍有未结清订单报 SchemeOutstanding（3096）。",
	"commission.PayCollection": "【功能】按收单方案付款下单：payer 把 amount 转入案内托管，链上派生订单地址（OrderId）并登记付款条款（含 terms_hash 可选校验）。\n【返回】订单地址可从 OrderId/交易事件回读。\n【限制】方案须存在（3092）且未停止（3094）；金额须为正（InvalidAmount 3083）且满足最小/固定金额；资产不能为空（InvalidAsset 3084）；付款期限已到报 PaymentExpired（3091）。",
	"commission.RunCollectionTask": "【功能】推进收单方案定时的后台任务（链上唤醒执行半程，任何人可用指定 gas 账户触发），处理到期结算/退款任务分片。\n【限制】任务被拒报 CollectionTaskRejected（3100）；gas 储备不足报 InsufficientSettlementGas（3098）；订单/退款凭据容量超限报 CollectionCapacity（3101）。",
	"commission.RefundOrder": "【功能】退款权限人（authority）对已付款订单发起（增量）退款：把 target_refunded 作为累计退款目标，从托管退回付款人。\n【限制】订单须存在（NotFound 3073）；已付才可退（否则 3073）；退款窗口已关报 RefundClosed（3077）；权限不符报 UnauthorizedRefund（3076）；退款目标须递增且不超过已付额（InvalidRefundTarget 3080）；与历史退款结果冲突报 RefundConflict（3079）；托管不变量破坏报 CustodyInvariant（3081）。",
	"commission.SettleOrder": "【功能】结算已付款订单：把净额分给商户（与推广人佣金），商户/推广人可随后领取。\n【限制】订单须存在（3073）；未到结算时间报 NotDue（3078）；操作进行中报 Busy（3075）；托管不变量破坏报 3081。",
	"commission.ClaimMerchant": "【功能】商户领取某订单结算后的商户应收款。\n【限制】订单须存在（3073）；无可领或已领取报 NotFound（3073）/AlreadyPaid（3074）。",
	"commission.ClaimPromoter": "【功能】推广人领取某订单结算后的佣金。\n【限制】订单须存在（3073）；无推广人或无可领报 NotFound（3073）；已领取报 AlreadyPaid（3074）。",
	"commission.CollectionScheme": "【功能】按 scheme_id 查询收单方案全量配置。\n【返回】option<CollectionScheme>：{id, owner, collection_address, gas_address, stopped, outstanding_orders, reserved_gas, rules}；不存在返回 null。",
	"commission.CollectionOrderId": "【功能】由（收单地址, 订单键 B96）派生出该笔收单订单的链上地址。\n【返回】Address。",
	"commission.CollectionOrder": "【功能】查询收单侧订单附加状态（所属方案、预留 gas、已登记退款键）。\n【返回】option<CollectionOrder>：{scheme_id, reserved_gas, refund_keys}；不存在返回 null。",
	"commission.Order": "【功能】按订单地址查询订单全量状态。\n【返回】option<OrderState>：{source, payer, terms, paid_at_ms, refund_deadline_ms, settle_at_ms, refunded, remaining, settled, merchant_amount, commission_amount, merchant_claimed, promoter_claimed, busy}；不存在返回 null。",
	"commission.OrderId": "【功能】由（订单来源 OrderSource, 订单键 B96）派生出订单地址（非收单场景的通用下单入口）。\n【返回】Address。",
	"commission.RefundReceipt": "【功能】查询某订单某笔退款的凭据。\n【返回】option<RefundReceipt>：{target, amount}；不存在返回 null。",
	"commission.OrderOverview": "【功能】查询订单的对账总览（商户/推广人可领、可退金额与状态机终态判定）。\n【返回】option<OrderOverview>：{order_id, asset, as_of_ms, status(Holding|ReadyToSettle|AwaitingClaims|Refunded|Closed), refund_deadline_ms, settle_at_ms, paid_amount, refunded_amount, remaining_principal, net_amount, merchant_amount, commission_amount, merchant_claimable, promoter_claimable, refundable_amount}；不存在返回 null。",
	"commission.QuoteCommission": "【功能】佣金试算（纯计算）：给定 amount 与 bps，返回佣金金额。\n【返回】u64（最小单位）。",

	// ==================== demo 模块（app_id=254，19 entry + 13 view）====================

	"demo.OpenOrder": "【功能】演示订单支付流第一步：operator 开一个演示订单（收款托管户头）。\n【限制】order_id 不可重复（OrderAlreadyExists 65029）。",

	"demo.PayOrder": "【功能】演示订单支付流第二步：付款人向订单打入指定代币与数量（进订单托管）。\n【限制】订单须存在（OrderNotFound 65028）；付款人余额须充足。",

	"demo.SettleOrder": "【功能】演示订单支付流第三步：operator 把订单托管余额结算转出给指定收款地址。\n【限制】须与开单相同的 operator（OrderOperatorMismatch 65030）；订单须存在（65028）；结算额不得超过托管余额。",

	"demo.OrderBalance": "【功能】查询演示订单在某代币上的托管余额。\n【返回】u64。",

	"demo.OpenGasSponsorPool": "【功能】注册 gas 赞助池，使 sponsor 标记的指令（keyless.Authenticate、lucky_box.Claim、demo.ClaimSponsoredScore 等）可由该池代付 gas。\n【返回】u16 sponsor_seed（池编号，供赞助类指令引用）。\n【限制】pool 地址的管理员（signer_lookup 从 pool 参数解析 admin）必须与交易付款人一致。",

	"demo.ClaimSponsoredScore": "【功能】演示从赞助池领取 gas 赞助并给领取者记积分。gas 由赞助池代付（sponsor）。\n【限制】池须已注册（SponsorPoolNotFound 65031）。",

	"demo.SponsorPoolOf": "【功能】按池编号查询赞助池地址。\n【返回】Address。",

	"demo.InitPool": "【功能】初始化一个演示池（标签/积分载体），由 pool 资源账户签名。\n【限制】不可重复初始化（PoolAlreadyExists 65025）。",

	"demo.InitDex": "【功能】同 InitPool，以 dex 为主题的演示初始化。\n【限制】不可重复初始化（65281）。",

	"demo.SetLabel": "【功能】修改池的标签。\n【限制】池须存在（PoolNotFound 65024）。",

	"demo.BatchCredit": "【功能】给一批接收者在池内加积分（触发 EventCreditApplied 事件）。\n【限制】池须存在（65280）；接收者须已在池内登记（RecipientNotFound 65026）。",

	"demo.LabelOf": "【功能】查询池标签。\n【返回】Label：{text}。",

	"demo.ScoreOf": "【功能】查询池内某账户的积分。\n【返回】u64。",

	"demo.SetTierCap": "【功能】设置某层级的积分上限（配合领用限速演示）。\n【限制】池须存在（65280）。",

	"demo.TierCapOf": "【功能】查询某层级的积分上限。\n【返回】u64。",

	"demo.EchoMode": "【功能】枚举编码回显演示：传入 DemoMode 原样返回（用于验证枚举编码）。\n【返回】DemoMode。",

	"demo.LabelTotal": "【功能】map 类型演示：对传入的标签-数值映射求和。\n【返回】u32。",

	"demo.SpecialTypes":        "【功能】复杂类型编码演示（enum/option/vec/map/tuple 全覆盖）。\n【返回】u32（各输入的汇总校验值）。",
	"demo.RejectOrderInbound":  "【功能】演示订单拒收入账：operator 主动拒绝订单托管户头收到的最新一笔入账转账。\n【限制】订单须存在（OrderNotFound 65028）；须开单 operator 本人（OrderOperatorMismatch 65030）；无可拒入账或状态不符报 InboundRejected 65032。",
	"demo.ForwardOrderInbound": "【功能】演示订单转发入账：operator 把订单最新一笔入账转发出去（转发目标由 forward_seed 参与派生）。\n【限制】订单须存在（65028）；须开单 operator 本人（65030）；转发被拒报 InboundRejected 65032。",
	"demo.SplitOrderInbound":   "【功能】演示订单拆分入账：operator 把订单最新一笔入账按 first_bps 基点拆给 first，剩余部分给 second。\n【限制】订单须存在（65028）；须开单 operator 本人（65030）；拆分被拒报 InboundRejected 65032。",
	"demo.DrawU64":             "【功能】演示安全随机数：从链上安全随机源抽取一个 u64。\n【返回】u64。\n【限制】随机源不可用报 RandomnessUnavailable 65034。",
	"demo.DrawBytes32":         "【功能】演示安全随机数：从链上安全随机源抽取 32 字节。\n【返回】B256。\n【限制】随机源不可用报 RandomnessUnavailable 65034。",
	"demo.DrawRange":           "【功能】演示安全随机数：从链上安全随机源抽取 [lo, hi] 区间内的一个 u64。\n【返回】u64。\n【限制】随机源不可用报 RandomnessUnavailable 65034。",
	"demo.ScheduleWake":        "【功能】演示定时唤醒：登记一个 due_ms 毫秒后到期的定时器，到期后由 RunScheduledWake 执行演示回调。\n【限制】登记被拒报 WakeRejected 65033。",
	"demo.RunScheduledWake":    "【功能】执行已到期的定时唤醒（演示链上定时回调的执行半步，任何人可触发）。\n【限制】无到期项或状态不符报 WakeRejected 65033。",
	"demo.OrderVault":          "【功能】查询演示订单托管户头地址。\n【返回】Address。",
	"demo.OrderLastInbound":    "【功能】查询演示订单最新一笔入账明细。\n【返回】LastInbound：{token, from, amount}。",
	"demo.ScheduledWakeCount":  "【功能】查询当前已登记待执行的定时唤醒数量。\n【返回】u64。",
	"demo.SetScore":            "【功能】由池管理侧直接设置某账户在池中的积分值（管理类指令，区别于 Draw 等玩法产出）。\n【限制】池须存在（PoolNotFound 65024）；参数非法报 InvalidParameters（65027）。",

	"demo.TierCapDetail": "【功能】查询池中某积分等级的上限与设置人。\n【返回】TierCap：{cap, set_by}。",

	"demo.LabelChangesOf": "【功能】查询池累计的标签变更次数。\n【返回】u64。",
}

// IDL 参数中文文档映射。键为 "app.Method:arg"，值为一行说明（含义 + 输入格式 + 约束）。
var idlArgDocs = map[string]string{
	// ==================== system ====================
	"system.BootstrapRegisteredValidatorSet:validators": "已注册验证人 ID 列表，base58 字符串数组（validator.RegisterValidator 返回值）",

	"system.BootstrapChainParams:params": "链参数键值对，JSON 数组，每项 [键编号(u16), hex 字节串]",

	"system.Propose:feature_id": "特性编号，十进制数字",
	"system.Propose:kind":       "提案种类：Normal（常规）或 Urgent（加急，走快速阈值）",

	"system.ProposeParams:params": "链参数键值对，格式同 BootstrapChainParams",
	"system.ProposeParams:kind":   "提案种类：Normal 或 Urgent",

	"system.Vote:feature_id": "要投票的特性编号，十进制数字",

	"system.Cancel:feature_id": "要撤销的特性编号，十进制数字",

	"system.CloseVote:feature_id": "要关闭投票的特性编号，十进制数字",

	"system.ProposalHistory:start": "起始序号（seq，含），十进制数字",
	"system.ProposalHistory:limit": "返回条数上限，十进制数字",

	"system.ProposalOutcome:feature_id":      "特性编号，十进制数字",
	"system.ProposalOutcome:proposed_height": "提案发起时的区块高度，十进制数字",

	"system.BootstrapEpochClock:start_timestamp_ms": "epoch 计时起点，Unix 毫秒时间戳（十进制数字）",
	"system.BootstrapEpochClock:min_duration_ms":    "epoch 最短时长，毫秒（十进制数字）",

	"system.BootstrapValidatorSetConfig:max_validator_set_size":    "验证人集合最大人数，十进制数字",
	"system.BootstrapValidatorSetConfig:group_threshold_ratio_num": "组阈值比例分子",
	"system.BootstrapValidatorSetConfig:group_threshold_ratio_den": "组阈值比例分母（分子 ≤ 分母）",
	"system.BootstrapValidatorSetConfig:block_threshold_ratio_num": "出块阈值比例分子",
	"system.BootstrapValidatorSetConfig:block_threshold_ratio_den": "出块阈值比例分母（分子 ≤ 分母）",
	"system.BootstrapValidatorSetConfig:batch_committee_ratio_num": "批次委员会比例分子",
	"system.BootstrapValidatorSetConfig:batch_committee_ratio_den": "批次委员会比例分母（分子 ≤ 分母）",

	"validator.RegisterValidator:owner":               "验证人 owner 地址，须其私钥参与交易签名",
	"validator.RegisterValidator:consensus_account":   "共识账户地址，须其私钥参与交易签名",
	"validator.RegisterValidator:consensus_pubkey":    "共识公钥，hex 字符串（可带 0x）",
	"validator.RegisterValidator:bls_pubkey":          "BLS 公钥，hex 字符串（48 字节）",
	"validator.RegisterValidator:bls_proof":           "BLS 所有权证明（proof of possession），hex 字符串",
	"validator.RegisterValidator:ed25519_pubkey":      "ed25519 公钥，hex 字符串（32 字节）",
	"validator.RegisterValidator:self_stake":          "初始自押金额，最小单位十进制数字",
	"validator.RegisterValidator:commission_rate_bps": "佣金费率，万分比（基点，≤10000）",

	// ==================== account ====================

	"account.Create:owner_pk":        "账户所有者公钥，0x 开头 66 位 hex（secp256k1 压缩）或 64 位 hex（ed25519），也接受 base58",
	"account.EnsureAccount:owner_pk": "账户所有者公钥，格式同 account.Create",

	"account.CreateMultisig:owner":     "多签账户地址，须其私钥参与交易签名",
	"account.CreateMultisig:signers":   "signer 公钥 JSON 数组（不含 owner 自身），每项为 hex 或 base58 公钥",
	"account.CreateMultisig:weights":   "与 signers 等长的权重数组，hex 字符串或数字数组，每项 1..=255",
	"account.CreateMultisig:threshold": "生效阈值（权重和达标线），十进制数字",

	"account.AddSigner:owner":     "多签账户地址，须其私钥参与交易签名",
	"account.AddSigner:signer_pk": "新 signer 公钥，hex 或 base58 字符串",
	"account.AddSigner:weight":    "该 signer 权重，十进制数字（1..=255）",

	"account.AddSigners:owner":     "多签账户地址，须其私钥参与交易签名",
	"account.AddSigners:signers":   "signer 公钥 JSON 数组，每项为 hex 或 base58 公钥",
	"account.AddSigners:weights":   "与 signers 等长的权重数组，hex 字符串或数字数组",
	"account.AddSigners:threshold": "添加后的新阈值，十进制数字",

	"account.RemoveSigner:owner":     "多签账户地址，须其私钥参与交易签名",
	"account.RemoveSigner:index":     "要移除的 signer 槽位号，十进制数字（0..63）",
	"account.RemoveSigner:threshold": "移除后的新阈值，十进制数字",

	"account.SetThreshold:owner":     "多签账户地址，须其私钥参与交易签名",
	"account.SetThreshold:threshold": "新阈值，十进制数字（不超过当前总权重）",

	"account.SetSignerWeight:owner":  "多签账户地址，须其私钥参与交易签名",
	"account.SetSignerWeight:index":  "signer 槽位号，十进制数字（0..63）",
	"account.SetSignerWeight:weight": "新权重，十进制数字（1..=255）",

	"account.VoteInit:owner":       "账户地址，任一有效 signer 签名即可（role=any_signer）",
	"account.VoteInit:intent_hash": "意图哈希，64 位 hex 字符串（32 字节），须与 proposal 内容匹配",
	"account.VoteInit:proposal":    "提案对象 JSON：{\"instructions\":[编码指令 bytes（hex）数组],\"auth_bit\":授权位图数字}，编码后 ≤1024 字节",
	"account.Vote:owner":           "账户地址，任一有效 signer 签名即可（role=any_signer）",
	"account.Vote:intent_hash":     "要投票的意图哈希，64 位 hex 字符串",

	"account.GetAccount:owner":       "账户地址，base58 字符串",
	"account.ListSigners:owner":      "账户地址，base58 字符串",
	"account.ResolveSigners:owner":   "账户地址，base58 字符串",
	"account.ResolveSigners:sig_bit": "signer 槽位位图，u64 十进制数字（bit i = 槽位 i，如 5 = 槽位 0 和 2）",
	"account.ResolveSigners:policy":  "校验策略 JSON：{\"min_signers\":最少人数（数字或 null）}",
	"account.GetVote:owner":          "账户地址，base58 字符串",
	"account.GetVote:intent_hash":    "要查询的意图哈希，64 位 hex 字符串",
	"account.ListActiveVotes:owner":  "账户地址，base58 字符串",

	"account.AddSignerByAddress:owner":  "多签账户地址，须其私钥参与交易签名",
	"account.AddSignerByAddress:signer": "新 signer 地址，base58 字符串",
	"account.AddSignerByAddress:weight": "该 signer 权重，十进制数字（1..=255）",

	"account.AddSignersByAddress:owner":     "多签账户地址，须其私钥参与交易签名",
	"account.AddSignersByAddress:signers":   "signer 地址 JSON 数组",
	"account.AddSignersByAddress:weights":   "权重字节数组，hex 字符串（与 signers 一一对应）",
	"account.AddSignersByAddress:threshold": "新签名阈值，十进制数字",

	// ==================== token ====================

	"token.Create:token":                               "新代币资源地址（由发币密钥对地址派生，base58），该私钥须参与交易签名",
	"token.Create:owner":                               "代币 owner 地址（管理权限人），base58 字符串",
	"token.Create:metadata":                            "元数据 JSON 对象：{\"name\":名称,\"symbol\":符号,\"decimals\":精度（常用 6）,\"icon\":图标 URL,\"uri\":URI}",
	"token.AbandonOwner:token":                         "代币资源地址，base58 字符串（原生 MIL 为 M11on 开头）",
	"token.TransferOwner:token":                        "代币资源地址，base58 字符串",
	"token.TransferOwner:to":                           "新 owner 地址，base58 字符串",
	"token.AbandonFreezer:token":                       "代币资源地址，base58 字符串",
	"token.TransferFreezer:token":                      "代币资源地址，base58 字符串",
	"token.TransferFreezer:to":                         "新 freezer 地址，base58 字符串",
	"token.Mint:token":                                 "代币资源地址，base58 字符串",
	"token.Mint:to":                                    "接收地址，base58 字符串",
	"token.Mint:amount":                                "增发数量，十进制数字，单位为最小单位（6 位精度时 1 token = 10^6）",
	"token.MintBatch:token":                            "代币资源地址，base58 字符串",
	"token.MintBatch:to":                               "接收地址 JSON 数组，与 amount 等长",
	"token.MintBatch:amount":                           "数量 JSON 数组（最小单位），与 to 等长",
	"token.Burn:holder":                                "持有人地址，须其私钥参与交易签名",
	"token.Burn:token":                                 "代币资源地址，base58 字符串",
	"token.Burn:amount":                                "销毁数量，十进制数字（最小单位）",
	"token.Transfer:from":                              "转出地址，须其私钥参与交易签名",
	"token.Transfer:token":                             "代币资源地址，base58 字符串",
	"token.Transfer:to":                                "转入地址，base58 字符串",
	"token.Transfer:amount":                            "转账数量，十进制数字（最小单位）",
	"token.TransferBatch:from":                         "转出地址，须其私钥参与交易签名",
	"token.TransferBatch:token":                        "代币资源地址，base58 字符串",
	"token.TransferBatch:to":                           "转入地址 JSON 数组，与 amount 等长",
	"token.TransferBatch:amount":                       "数量 JSON 数组（最小单位），与 to 等长",
	"token.Freeze:token":                               "代币资源地址，base58 字符串",
	"token.Freeze:holder":                              "被冻结地址，base58 字符串",
	"token.Freeze:amount":                              "冻结数量，十进制数字（最小单位）",
	"token.Unfreeze:token":                             "代币资源地址，base58 字符串",
	"token.Unfreeze:holder":                            "被解冻地址，base58 字符串",
	"token.Unfreeze:amount":                            "解冻数量，十进制数字（最小单位）",
	"token.Approve:owner":                              "代币持有人地址，须其私钥参与交易签名",
	"token.Approve:token":                              "代币资源地址，base58 字符串",
	"token.Approve:spender":                            "被授权地址，base58 字符串",
	"token.Approve:amount":                             "授权额度，十进制数字（最小单位）",
	"token.Revoke:owner":                               "代币持有人地址，须其私钥参与交易签名",
	"token.Revoke:token":                               "代币资源地址，base58 字符串",
	"token.Revoke:spender":                             "被撤销授权的地址，base58 字符串",
	"token.TransferFrom:spender":                       "被授权人地址，须其私钥参与交易签名",
	"token.TransferFrom:token":                         "代币资源地址，base58 字符串",
	"token.TransferFrom:from":                          "代币实际持有人地址，base58 字符串",
	"token.TransferFrom:amount":                        "划转数量，十进制数字（最小单位）",
	"token.SetIcon:token":                              "代币资源地址，base58 字符串",
	"token.SetIcon:icon_url":                           "图标 URL 字符串",
	"token.SetUri:token":                               "代币资源地址，base58 字符串",
	"token.SetUri:uri":                                 "元数据 URI 字符串",
	"token.CreateWithCompliance:token":                 "新代币资源地址（由发币密钥对地址派生，base58），该私钥须参与交易签名",
	"token.CreateWithCompliance:owner":                 "代币 owner 地址，base58 字符串",
	"token.CreateWithCompliance:metadata":              "元数据 JSON 对象（同 token.Create）",
	"token.CreateWithCompliance:credential_id":         "必需凭证 schema ID 字符串（与 identity 组织注册声明的 schema 对应）",
	"token.SetComplianceMode:token":                    "代币资源地址，base58 字符串",
	"token.SetComplianceMode:mode":                     "合规模式枚举字符串：\"All\"（须全部凭证）或 \"Any\"（任一即可）",
	"token.AddComplianceRequirement:token":             "代币资源地址，base58 字符串",
	"token.AddComplianceRequirement:credential_ids":    "要添加的凭证 schema ID 字符串 JSON 数组（可一次添加多个）",
	"token.RemoveComplianceRequirement:token":          "代币资源地址，base58 字符串",
	"token.RemoveComplianceRequirement:credential_ids": "要移除的凭证 schema ID 字符串 JSON 数组（可一次移除多个）",
	"token.ClearComplianceRequirements:token":          "代币资源地址，base58 字符串",
	"token.ClaimFaucet:claimer":                        "领取者地址，须其私钥参与交易签名（每地址 24h 冷却，勿重试）",
	"token.BalanceOf:token":                            "代币资源地址，base58 字符串",
	"token.BalanceOf:account":                          "查询地址，base58 字符串",
	"token.FrozenOf:token":                             "代币资源地址，base58 字符串",
	"token.FrozenOf:account":                           "查询地址，base58 字符串",
	"token.ApprovalOf:token":                           "代币资源地址，base58 字符串",
	"token.ApprovalOf:owner":                           "代币持有人地址，base58 字符串",
	"token.ApprovalOf:spender":                         "被授权地址，base58 字符串",
	"token.TotalSupply:token":                          "代币资源地址，base58 字符串",
	"token.Metadata:token":                             "代币资源地址，base58 字符串",
	"token.Compliance:token":                           "代币资源地址，base58 字符串",
	"token.FaucetCooldownRemaining:account":            "查询地址，base58 字符串",

	"token.CreateVesting:creator":     "创建人地址，须其私钥参与交易签名（托管出资方）",
	"token.CreateVesting:token":       "代币资源地址，base58 字符串",
	"token.CreateVesting:start_at_ms": "释放起算时间，13 位毫秒时间戳",
	"token.CreateVesting:recipients":  "领款人名单 JSON 数组：[{recipient, total_amount, initial_amount, period_seconds, periods, amount_per_period}]",

	"token.ClaimVesting:claimant":   "领款人地址，须其私钥参与交易签名",
	"token.ClaimVesting:vesting_id": "Vesting 地址，base58 字符串",

	"token.VestingInfo:vesting_id": "Vesting 地址，base58 字符串",

	"token.VestingClaimable:vesting_id": "Vesting 地址，base58 字符串",
	"token.VestingClaimable:recipient":  "领款人地址，base58 字符串",

	"token.DiscloseTokenVcAttestation:token":             "代币地址，base58 字符串",
	"token.DiscloseTokenVcAttestation:issuer":            "VC 发行方地址，base58 字符串",
	"token.DiscloseTokenVcAttestation:issuer_key_id":     "发行方密钥序号，十进制数字（0..=255）",
	"token.DiscloseTokenVcAttestation:credential_schema": "凭证模式描述，UTF-8 字符串",
	"token.DiscloseTokenVcAttestation:credential_hash":   "凭证哈希，64 位 hex 字符串（可带 0x）",
	"token.DiscloseTokenVcAttestation:valid_until_ms":    "凭证有效期截止，Unix 毫秒时间戳（十进制数字）；缺省表示长期有效",
	"token.DiscloseTokenVcAttestation:issuer_signature":  "发行方签名，hex 字符串（可带 0x）",
	"token.CreateEqualHongbao:creator":                   "创建者地址，须其私钥参与交易签名",
	"token.CreateEqualHongbao:token":                     "红包代币地址，base58 字符串",
	"token.CreateEqualHongbao:total_amount":              "托管总额，最小单位十进制数字",
	"token.CreateEqualHongbao:claim_count":               "可领取人数，十进制数字（须非零）",
	"token.CreateEqualHongbao:rules":                     "领取规则对象 {credential_id?, recipients?, expires_at_ms?}：可选 VC 凭证要求 / 指定收款人名单 / 过期时间（Unix 毫秒）",
	"token.CreateEqualHongbao:message":                   "红包附言，字符串；null 表示无附言",
	"token.CreateLuckyHongbao:creator":                   "创建者地址，须其私钥参与交易签名",
	"token.CreateLuckyHongbao:token":                     "红包代币地址，base58 字符串",
	"token.CreateLuckyHongbao:total_amount":              "托管总额，最小单位十进制数字",
	"token.CreateLuckyHongbao:claim_count":               "可领取人数，十进制数字（须非零）",
	"token.CreateLuckyHongbao:rules":                     "领取规则对象，同 token.CreateEqualHongbao:rules",
	"token.CreateLuckyHongbao:message":                   "红包附言，字符串；null 表示无附言",
	"token.CreateCredentialHongbao:creator":              "创建者地址，须其私钥参与交易签名",
	"token.CreateCredentialHongbao:token":                "红包代币地址，base58 字符串",
	"token.CreateCredentialHongbao:total_amount":         "托管总额，最小单位十进制数字",
	"token.CreateCredentialHongbao:claim_count":          "可领取人数，十进制数字（须非零）",
	"token.CreateCredentialHongbao:allocation":           "分配方式枚举：Equal（均分）/ Lucky（拼手气）",
	"token.CreateCredentialHongbao:credential_ids":       "准入 VC 凭证 ID 列表（字符串数组）；领取人须持有其中任一有效凭证",
	"token.CreateCredentialHongbao:expires_at_ms":        "过期时间，Unix 毫秒时间戳；null 表示永不过期",
	"token.CreateCredentialHongbao:message":              "红包附言，字符串；null 表示无附言",
	"token.CreateSftHongbao:creator":                     "创建者地址，须其私钥参与交易签名",
	"token.CreateSftHongbao:token":                       "红包代币地址，base58 字符串",
	"token.CreateSftHongbao:total_amount":                "托管总额，最小单位十进制数字",
	"token.CreateSftHongbao:claim_count":                 "可领取人数，十进制数字（须非零）",
	"token.CreateSftHongbao:allocation":                  "分配方式枚举：Equal（均分）/ Lucky（拼手气）",
	"token.CreateSftHongbao:sft":                         "准入 SFT 定义地址，base58 字符串",
	"token.CreateSftHongbao:min_amount":                  "领取门槛：持有人须持有的该 SFT 最少数量，最小单位十进制数字",
	"token.CreateSftHongbao:expires_at_ms":               "过期时间，Unix 毫秒时间戳；null 表示永不过期",
	"token.CreateSftHongbao:message":                     "红包附言，字符串；null 表示无附言",
	"token.ClaimHongbao:claimant":                        "领取者地址，须其私钥参与交易签名",
	"token.ClaimHongbao:hongbao_id":                      "红包地址，base58 字符串",
	"token.RefundHongbao:hongbao_id":                     "红包地址，base58 字符串",
	"token.RunHongbaoCleanup:hongbao_id":                 "红包地址，base58 字符串",
	"token.HongbaoInfo:hongbao_id":                       "红包地址，base58 字符串",
	"token.ScheduleHongbaoRefund:hongbao_id":             "已过期红包地址，base58 字符串",
	"token.RunHongbaoRefund:hongbao_id":                  "已登记退款任务的红包地址，base58 字符串",
	"token.HongbaoSettlement:hongbao_id":                 "红包地址，base58 字符串",
	"token.HongbaoMessage:hongbao_id":                    "红包地址，base58 字符串",
	"token.CanClaimHongbao:hongbao_id":                   "红包地址，base58 字符串",
	"token.CanClaimHongbao:claimant":                     "待检查的领取者地址，base58 字符串",
	// ==================== staking ====================

	"staking.CreatePool:owner":                "池主地址，须其私钥参与交易签名",
	"staking.CreatePool:nonce":                "创建序号，用于池 ID 确定性派生",
	"staking.CreatePool:stake_asset":          "质押代币资源地址，base58 字符串",
	"staking.CreatePool:reward_asset":         "奖励代币资源地址，base58 字符串",
	"staking.CreatePool:cycle_config":         "周期配置 JSON：{basis: Epoch|Block|Timestamp, stake_activation_delay, unstake_activation_delay, reward_distribution_delay, commission_change_delay}（延迟按 basis 单位）",
	"staking.CreatePool:reward_config":        "佣金配置 JSON：{commission_rate_bps（万分比）, commission_recipient}",
	"staking.StakeIntoPool:owner":             "质押人地址，须其私钥参与交易签名",
	"staking.StakeIntoPool:pool_id":           "池 ID，base58 字符串（CreatePool 返回值）",
	"staking.StakeIntoPool:amount":            "质押数量，最小单位",
	"staking.AccruePoolReward:funder":         "注资人地址，须其私钥参与交易签名",
	"staking.AccruePoolReward:pool_id":        "池 ID，base58 字符串",
	"staking.AccruePoolReward:amount":         "注入奖励数量，最小单位（reward_asset）",
	"staking.RequestPoolRewardConfig:owner":   "池主地址，须其私钥参与交易签名",
	"staking.RequestPoolRewardConfig:pool_id": "池 ID，base58 字符串",
	"staking.RequestPoolRewardConfig:config":  "新佣金配置 JSON：{commission_rate_bps, commission_recipient}",
	"staking.ClaimPoolCommission:owner":       "池主地址，须其私钥参与交易签名",
	"staking.ClaimPoolCommission:pool_id":     "池 ID，base58 字符串",
	"staking.PausePool:owner":                 "池主地址，须其私钥参与交易签名",
	"staking.PausePool:pool_id":               "池 ID，base58 字符串",
	"staking.ResumePool:owner":                "池主地址，须其私钥参与交易签名",
	"staking.ResumePool:pool_id":              "池 ID，base58 字符串",
	"staking.ClosePool:owner":                 "池主地址，须其私钥参与交易签名",
	"staking.ClosePool:pool_id":               "池 ID，base58 字符串",
	"staking.SweepPoolResidual:owner":         "池主地址，须其私钥参与交易签名",
	"staking.SweepPoolResidual:pool_id":       "池 ID，base58 字符串",
	"staking.Pool:pool_id":                    "池 ID，base58 字符串",
	"staking.PoolTreasuryBalance:pool_id":     "池 ID，base58 字符串",
	"staking.TotalStake:pool_id":              "池 ID，base58 字符串",

	"staking.RequestUnstake:owner":                         "质押人地址，须其私钥参与交易签名",
	"staking.RequestUnstake:pool_id":                       "池 ID，base58 字符串",
	"staking.RequestUnstake:amount":                        "申请解冻的代币数量，最小单位十进制数字",
	"staking.CancelPendingStake:owner":                     "质押人地址，须其私钥参与交易签名",
	"staking.CancelPendingStake:pool_id":                   "池 ID，base58 字符串",
	"staking.CancelPendingStake:effective_cycle":           "待激活挂账的生效周期号，十进制数字",
	"staking.CancelUnstake:owner":                          "质押人地址，须其私钥参与交易签名",
	"staking.CancelUnstake:pool_id":                        "池 ID，base58 字符串",
	"staking.CancelUnstake:effective_cycle":                "解冻意向的生效周期号，十进制数字",
	"staking.ClaimPrincipal:owner":                         "质押人地址，须其私钥参与交易签名",
	"staking.ClaimPrincipal:pool_id":                       "池 ID，base58 字符串",
	"staking.ClaimRewards:owner":                           "质押人地址，须其私钥参与交易签名",
	"staking.ClaimRewards:pool_id":                         "池 ID，base58 字符串",
	"staking.ClaimAssetRewards:owner":                      "质押人地址，须其私钥参与交易签名",
	"staking.ClaimAssetRewards:pool_id":                    "池 ID，base58 字符串",
	"staking.ClaimAssetRewards:asset":                      "资产地址，base58 字符串（该池记账的奖励资产）",
	"staking.AssetRewards:owner":                           "持仓地址，base58 字符串",
	"staking.AssetRewards:pool_id":                         "池 ID，base58 字符串",
	"staking.ClaimCommission:recipient":                    "佣金收款地址，须其私钥参与交易签名",
	"staking.ClaimCommission:pool_id":                      "池 ID，base58 字符串",
	"staking.Position:owner":                               "质押人地址，base58 字符串",
	"staking.Position:pool_id":                             "池 ID，base58 字符串",
	"staking.CommissionBalance:pool_id":                    "池 ID，base58 字符串",
	"staking.CommissionBalance:recipient":                  "佣金收款地址，base58 字符串",
	"validator.BootstrapValidatorRules:minimum_self_stake": "最低自押门槛，最小单位十进制数字",
	"validator.FreezeValidatorEpoch:start_slot":            "冻结快照的起始 slot 高度，十进制数字",
	"validator.JoinValidator:owner":                        "验证人 owner 地址，须其私钥参与交易签名",
	"validator.JoinValidator:validator":                    "ValidatorId 验证人标识（RegisterValidator 返回值），base58 字符串",
	"validator.ExitValidator:owner":                        "验证人 owner 地址，须其私钥参与交易签名",
	"validator.ExitValidator:validator":                    "ValidatorId 验证人标识，base58 字符串",
	"validator.TopUpSelfStake:owner":                       "验证人 owner 地址，须其私钥参与交易签名",
	"validator.TopUpSelfStake:validator":                   "ValidatorId 验证人标识，base58 字符串",
	"validator.TopUpSelfStake:amount":                      "追加自押金额，最小单位十进制数字",
	"validator.RequestPoolRewardConfig:owner":              "验证人 owner 地址，须其私钥参与交易签名",
	"validator.RequestPoolRewardConfig:validator":          "ValidatorId，base58 字符串",
	"validator.RequestPoolRewardConfig:config":             "佣金配置 JSON：{commission_rate_bps（万分比）, commission_recipient}",
	"validator.ClaimPoolCommission:owner":                  "验证人 owner 地址，须其私钥参与交易签名",
	"validator.ClaimPoolCommission:validator":              "ValidatorId，base58 字符串",
	"validator.SweepPoolResidual:owner":                    "验证人 owner 地址，须其私钥参与交易签名",
	"validator.SweepPoolResidual:validator":                "ValidatorId，base58 字符串",
	// ==================== validator ====================

	"validator.ValidatorProposalActivity:epoch": "epoch 序号，十进制数字",
	"validator.ValidatorProfile:validator":      "ValidatorId 验证人标识，base58 字符串",
	"validator.ValidatorForOwner:owner":         "验证人 owner 地址，base58 字符串",
	"validator.ValidatorSelfStake:validator":    "ValidatorId 验证人标识，base58 字符串",
	"validator.ValidatorSelfStake:target_epoch": "目标 epoch 序号，十进制数字",
	// ==================== identity ====================

	"identity.Create:subject":                                    "DID 主体地址，须其私钥参与交易签名",
	"identity.Create:doc":                                        "DID 文档 JSON：{\"subject_type\":\"Personal\"|\"Organization\",\"keys\":[{\"public_key\":公钥,\"label\":字符串或 null}],\"services\":[{\"label\":名称,\"service_endpoint\":URL}],\"avatar_uri\":字符串}",
	"identity.CreateWithAlias:subject":                           "DID 主体地址，须其私钥参与交易签名",
	"identity.CreateWithAlias:doc":                               "DID 文档 JSON（同 identity.Create）",
	"identity.CreateWithAlias:name":                              "名称对象 JSON：{\"alias\":别名字符串,\"suffix\":数字后缀}，全局唯一",
	"identity.AddKey:subject":                                    "DID 主体地址，须其私钥参与交易签名",
	"identity.AddKey:input":                                      "密钥对象 JSON：{\"public_key\":公钥 hex/base58,\"label\":字符串或 null}",
	"identity.UpdateKey:subject":                                 "DID 主体地址，须其私钥参与交易签名",
	"identity.UpdateKey:id":                                      "要更新的密钥 id，十进制数字",
	"identity.UpdateKey:input":                                   "新密钥对象 JSON（同 AddKey）",
	"identity.RemoveKey:subject":                                 "DID 主体地址，须其私钥参与交易签名",
	"identity.RemoveKey:id":                                      "要移除的密钥 id，十进制数字（不可移除最后一把）",
	"identity.AddService:subject":                                "DID 主体地址，须其私钥参与交易签名",
	"identity.AddService:input":                                  "服务对象 JSON：{\"label\":名称,\"service_endpoint\":URL 字符串（须绝对 URI）}",
	"identity.UpdateService:subject":                             "DID 主体地址，须其私钥参与交易签名",
	"identity.UpdateService:id":                                  "要更新的服务 id，十进制数字",
	"identity.UpdateService:input":                               "新服务对象 JSON（同 AddService）",
	"identity.RemoveService:subject":                             "DID 主体地址，须其私钥参与交易签名",
	"identity.RemoveService:id":                                  "要移除的服务 id，十进制数字",
	"identity.SetAvatarUri:subject":                              "DID 主体地址，须其私钥参与交易签名",
	"identity.SetAvatarUri:avatar_uri":                           "头像 URI 字符串，长度 1-512 字节",
	"identity.Deactivate:subject":                                "DID 主体地址，须其私钥参与交易签名",
	"identity.SetAlias:subject":                                  "DID 主体地址，须其私钥参与交易签名",
	"identity.SetAlias:name":                                     "名称对象 JSON：{\"alias\":别名字符串,\"suffix\":数字后缀}，全局唯一",
	"identity.RegisterOrganization:subject":                      "组织地址（须为 Organization 类型 DID），须其私钥参与交易签名",
	"identity.RegisterOrganization:roles":                        "角色字符串 JSON 数组：\"VcIssuer\"（VC 签发方）和/或 \"KycProvider\"（KYC 服务方）",
	"identity.RegisterOrganization:credential_schemas":           "凭证 schema 字符串 JSON 数组，如 [\"kyc_basic_v1\"]；声明任一角色时至少 1 个",
	"identity.UpdateOrganizationCapabilities:subject":            "组织地址，须其私钥参与交易签名",
	"identity.UpdateOrganizationCapabilities:roles":              "角色字符串 JSON 数组（同 RegisterOrganization）",
	"identity.UpdateOrganizationCapabilities:credential_schemas": "凭证 schema 字符串 JSON 数组（同 RegisterOrganization）",
	"identity.DeactivateOrganization:subject":                    "组织地址，须其私钥参与交易签名",
	"identity.DiscloseVcAttestation:subject":                     "凭证持有人地址，须其私钥参与交易签名",
	"identity.DiscloseVcAttestation:issuer":                      "凭证签发方地址，base58 字符串（其 DID 须存在且未停用）",
	"identity.DiscloseVcAttestation:issuer_key_id":               "签发方用于签名的密钥序号，十进制数字",
	"identity.DiscloseVcAttestation:credential_schema":           "凭证 schema 字符串（须与签发方注册声明一致）",
	"identity.DiscloseVcAttestation:credential_hash":             "凭证内容哈希，64 位 hex 字符串（32 字节，可带 0x）",
	"identity.DiscloseVcAttestation:valid_until_ms":              "失效时间，Unix 毫秒时间戳数字；永久有效传 null",
	"identity.DiscloseVcAttestation:issuer_signature":            "签发方对凭证内容的签名，hex 或 base58 字符串（链上验签）",
	"identity.RemoveVcDisclosure:subject":                        "凭证持有人地址，须其私钥参与交易签名",
	"identity.RemoveVcDisclosure:issuer":                         "凭证签发方地址，base58 字符串",
	"identity.RemoveVcDisclosure:credential_schema":              "要撤下的凭证 schema 字符串",
	"identity.RevokeVcAttestation:issuer":                        "凭证签发方地址，须其私钥参与交易签名（仅原签发方可撤销）",
	"identity.RevokeVcAttestation:subject":                       "凭证持有人地址，base58 字符串",
	"identity.RevokeVcAttestation:credential_schema":             "要撤销的凭证 schema 字符串",

	"identity.FreezeVcAttestation:issuer":          "凭证签发方地址，须其私钥参与交易签名（仅原签发方可冻结）",
	"identity.FreezeVcAttestation:subject":         "凭证持有人地址，base58 字符串",
	"identity.FreezeVcAttestation:credential_id":   "要冻结的凭证 ID 字符串",
	"identity.UnfreezeVcAttestation:issuer":        "凭证签发方地址，须其私钥参与交易签名（仅原签发可解冻）",
	"identity.UnfreezeVcAttestation:subject":       "凭证持有人地址，base58 字符串",
	"identity.UnfreezeVcAttestation:credential_id": "要解冻的凭证 ID 字符串",

	"identity.VcAttestationCore:subject":                   "凭证持有人地址，base58 字符串",
	"identity.VcAttestationCore:credential_schema":         "凭证 schema 字符串",
	"identity.VcAttestationCore:issuer":                    "凭证签发方地址，base58 字符串",
	"identity.VcAttestationLifecycle:subject":              "凭证持有人地址，base58 字符串",
	"identity.VcAttestationLifecycle:credential_schema":    "凭证 schema 字符串",
	"identity.VcAttestationLifecycle:issuer":               "凭证签发方地址，base58 字符串",
	"identity.AcceptedVcIssuerIndexMeta:subject":           "DID 主体地址，base58 字符串",
	"identity.AcceptedVcIssuerIndexMeta:credential_schema": "凭证 schema 字符串",
	"identity.AcceptedVcIssuers:subject":                   "DID 主体地址，base58 字符串",
	"identity.AcceptedVcIssuers:credential_schema":         "凭证 schema 字符串",
	"identity.DisclosedVcSchemas:subject":                  "DID 主体地址，base58 字符串",
	"identity.DisclosedVcs:subject":                        "DID 主体地址，base58 字符串",
	"identity.DisclosedVcs:offset":                         "分页起始偏移，十进制数字",
	"identity.DisclosedVcs:limit":                          "单页条数，十进制数字",
	"identity.HasValidVcFromIssuer:subject":                "DID 主体地址，base58 字符串",
	"identity.HasValidVcFromIssuer:issuer":                 "凭证签发方地址，base58 字符串",
	"identity.HasValidVcFromIssuer:credential_schema":      "凭证 schema 字符串",
	"identity.Core:subject":                                "DID 主体地址，base58 字符串",
	"identity.Document:subject":                            "DID 主体地址，base58 字符串",
	"identity.KeyIndex:subject":                            "DID 主体地址，base58 字符串",
	"identity.Keys:subject":                                "DID 主体地址，base58 字符串",
	"identity.Key:subject":                                 "DID 主体地址，base58 字符串",
	"identity.Key:id":                                      "密钥 id，十进制数字",
	"identity.ServiceIndex:subject":                        "DID 主体地址，base58 字符串",
	"identity.Services:subject":                            "DID 主体地址，base58 字符串",
	"identity.Service:subject":                             "DID 主体地址，base58 字符串",
	"identity.Service:id":                                  "服务 id，十进制数字",
	"identity.Alias:subject":                               "DID 主体地址，base58 字符串",
	"identity.Avatar:subject":                              "DID 主体地址，base58 字符串",
	"identity.UpdatedAt:subject":                           "DID 主体地址，base58 字符串",
	"identity.Deactivated:subject":                         "DID 主体地址，base58 字符串",
	"identity.NameBinding:name":                            "名称对象 JSON：{\"alias\":别名字符串,\"suffix\":数字后缀}",
	"identity.CredentialDefinition:credential_id":          "全局凭证 ID 字符串",
	"identity.OrganizationCapabilities:subject":            "组织地址，base58 字符串",
	"identity.OrganizationStatus:subject":                  "组织地址，base58 字符串",
	"identity.OrganizationUpdatedAt:subject":               "组织地址，base58 字符串",
	"identity.CredentialId:issuer":                         "凭证签发方地址，base58 字符串",
	"identity.CredentialId:credential_schema":              "凭证 schema 字符串",

	"sftoken.BackfillTotalBalance:sft":   "SFT 定义地址，base58 字符串",
	"sftoken.BackfillTotalBalance:owner": "回填目标的持有人地址，base58 字符串",
	"sftoken.BackfillTotalSupply:sft":    "SFT 定义地址，base58 字符串",
	"sftoken.TotalBalanceOf:sft":         "SFT 定义地址，base58 字符串",
	"sftoken.TotalBalanceOf:owner":       "持有人地址，base58 字符串",
	"sftoken.TotalBalanceStatus:sft":     "SFT 定义地址，base58 字符串",
	"sftoken.TotalBalanceStatus:owner":   "持有人地址，base58 字符串",
	"sftoken.TotalSupply:sft":            "SFT 定义地址，base58 字符串",
	"sftoken.TotalSupplyStatus:sft":      "SFT 定义地址，base58 字符串",
	// ==================== sftoken ====================

	"sftoken.CreateSft:sft":                          "SFT 资源账户地址，须其私钥参与交易签名",
	"sftoken.CreateSft:owner":                        "SFT 初始 owner 地址，base58 字符串（也是 mint/update/freeze 权限的默认持有人）",
	"sftoken.CreateSft:metadata":                     "集合元数据 JSON 对象：{\"name\":名称, \"symbol\":符号, \"cover_url\":封面 URI, \"metadata\":元数据 URI, \"attribute\":属性}，name/symbol 必填",
	"sftoken.CreateSft:royalty_bps":                  "版税基点（万分比），如 50 = 0.5%",
	"sftoken.CreateSlot:creator":                     "SFT owner 地址，须其私钥参与交易签名（仅 owner 可建槽位）",
	"sftoken.CreateSlot:sft":                         "SFT 资源地址，base58 字符串",
	"sftoken.CreateSlot:slot":                        "槽位数据 JSON 对象：{\"metadata\":覆盖项或 null}，覆盖项为 {\"name\"/\"symbol\"/\"cover_url\"/\"metadata\"/\"attribute\"}（均可选，缺省继承集合）",
	"sftoken.CreateSlot:is_transferable":             "true/false：槽位下份额是否允许转移（要流转必须为 true）",
	"sftoken.TransferOwner:current_owner":            "现任 SFT owner 地址，须其私钥参与交易签名",
	"sftoken.TransferOwner:sft":                      "SFT 资源地址，base58 字符串",
	"sftoken.TransferOwner:new_owner":                "新 owner 地址，base58 字符串",
	"sftoken.SetCoverUrl:owner":                      "SFT owner 地址，须其私钥参与交易签名",
	"sftoken.SetCoverUrl:sft":                        "SFT 资源地址，base58 字符串",
	"sftoken.SetCoverUrl:cover_url":                  "集合封面 URI 字符串",
	"sftoken.SetUri:owner":                           "SFT owner 地址，须其私钥参与交易签名",
	"sftoken.SetUri:sft":                             "SFT 资源地址，base58 字符串",
	"sftoken.SetUri:uri":                             "集合元数据 URI 字符串",
	"sftoken.TransferMintAuthority:current":          "现任铸造权限人地址，须其私钥参与交易签名",
	"sftoken.TransferMintAuthority:sft":              "SFT 资源地址，base58 字符串",
	"sftoken.TransferMintAuthority:new":              "新铸造权限人地址，base58 字符串",
	"sftoken.TransferUpdateAuthor:current":           "现任内容更新权限人地址，须其私钥参与交易签名",
	"sftoken.TransferUpdateAuthor:sft":               "SFT 资源地址，base58 字符串",
	"sftoken.TransferUpdateAuthor:new":               "新内容更新权限人地址，base58 字符串",
	"sftoken.TransferFreezeAuthority:current":        "现任冻结权限人地址，须其私钥参与交易签名",
	"sftoken.TransferFreezeAuthority:sft":            "SFT 资源地址，base58 字符串",
	"sftoken.TransferFreezeAuthority:new":            "新冻结权限人地址，base58 字符串",
	"sftoken.TransferRoyaltyRecipient:current":       "现任版税接收人地址，须其私钥参与交易签名",
	"sftoken.TransferRoyaltyRecipient:sft":           "SFT 资源地址，base58 字符串",
	"sftoken.TransferRoyaltyRecipient:new_recipient": "新版税接收人地址，base58 字符串",
	"sftoken.SetSlotTransferable:owner":              "SFT owner 地址，须其私钥参与交易签名",
	"sftoken.SetSlotTransferable:sft":                "SFT 资源地址，base58 字符串",
	"sftoken.SetSlotTransferable:slot_id":            "槽位编号，十进制数字",
	"sftoken.SetSlotTransferable:transferable":       "true/false：是否允许份额转移",
	"sftoken.SetSlotAttribute:author":                "内容更新权限人地址，须其私钥参与交易签名",
	"sftoken.SetSlotAttribute:sft":                   "SFT 资源地址，base58 字符串",
	"sftoken.SetSlotAttribute:slot_id":               "槽位编号，十进制数字",
	"sftoken.SetSlotAttribute:attribute":             "槽位属性字符串（约定：键=值，多个键用 & 连接），如 \"level=1&vip=true\"",
	"sftoken.SetSlotCoverUrl:author":                 "内容更新权限人地址，须其私钥参与交易签名",
	"sftoken.SetSlotCoverUrl:sft":                    "SFT 资源地址，base58 字符串",
	"sftoken.SetSlotCoverUrl:slot_id":                "槽位编号，十进制数字",
	"sftoken.SetSlotCoverUrl:cover_url":              "槽位封面 URI 字符串",
	"sftoken.SetSlotUri:author":                      "内容更新权限人地址，须其私钥参与交易签名",
	"sftoken.SetSlotUri:sft":                         "SFT 资源地址，base58 字符串",
	"sftoken.SetSlotUri:slot_id":                     "槽位编号，十进制数字",
	"sftoken.SetSlotUri:uri":                         "槽位元数据 URI 字符串",
	"sftoken.Mint:minter":                            "铸造权限人（mint authority）地址，须其私钥参与交易签名",
	"sftoken.Mint:sft":                               "SFT 资源地址，base58 字符串",
	"sftoken.Mint:slot_id":                           "目标槽位编号，十进制数字",
	"sftoken.Mint:to":                                "接收地址，base58 字符串",
	"sftoken.Mint:amount":                            "铸造数量，十进制数字，必须 >0",
	"sftoken.Mint:metadata":                          "token 元数据覆盖项 JSON 对象或 null：{\"name\"/\"symbol\"/\"cover_url\"/\"metadata\"/\"attribute\"}（均可选，缺省继承槽位/集合）",
	"sftoken.Burn:owner":                             "份额持有人地址，须其私钥参与交易签名",
	"sftoken.Burn:sft":                               "SFT 资源地址，base58 字符串",
	"sftoken.Burn:token_id":                          "token 编号，十进制数字",
	"sftoken.Burn:amount":                            "销毁数量，十进制数字（>0 且不超过持有量）",
	"sftoken.Freeze:freezer":                         "冻结权限人地址，须其私钥参与交易签名",
	"sftoken.Freeze:sft":                             "SFT 资源地址，base58 字符串",
	"sftoken.Freeze:token_id":                        "token 编号，十进制数字",
	"sftoken.Freeze:owner":                           "要冻结份额的持有人地址，base58 字符串",
	"sftoken.Unfreeze:freezer":                       "冻结权限人地址，须其私钥参与交易签名",
	"sftoken.Unfreeze:sft":                           "SFT 资源地址，base58 字符串",
	"sftoken.Unfreeze:token_id":                      "token 编号，十进制数字",
	"sftoken.Unfreeze:owner":                         "要解冻份额的持有人地址，base58 字符串",
	"sftoken.SetTokenAttribute:author":               "内容更新权限人地址，须其私钥参与交易签名",
	"sftoken.SetTokenAttribute:sft":                  "SFT 资源地址，base58 字符串",
	"sftoken.SetTokenAttribute:token_id":             "token 编号，十进制数字",
	"sftoken.SetTokenAttribute:attribute":            "token 属性字符串（约定：键=值，多个键用 & 连接），如 \"grade=A&batch=b1\"",
	"sftoken.SetTokenCoverUrl:author":                "内容更新权限人地址，须其私钥参与交易签名",
	"sftoken.SetTokenCoverUrl:sft":                   "SFT 资源地址，base58 字符串",
	"sftoken.SetTokenCoverUrl:token_id":              "token 编号，十进制数字",
	"sftoken.SetTokenCoverUrl:cover_url":             "token 封面 URI 字符串",
	"sftoken.SetTokenUri:author":                     "内容更新权限人地址，须其私钥参与交易签名",
	"sftoken.SetTokenUri:sft":                        "SFT 资源地址，base58 字符串",
	"sftoken.SetTokenUri:token_id":                   "token 编号，十进制数字",
	"sftoken.SetTokenUri:uri":                        "token 元数据 URI 字符串",
	"sftoken.Approve:owner":                          "份额持有人地址，须其私钥参与交易签名",
	"sftoken.Approve:sft":                            "SFT 资源地址，base58 字符串",
	"sftoken.Approve:token_id":                       "token 编号，十进制数字",
	"sftoken.Approve:spender":                        "被授权地址，base58 字符串",
	"sftoken.Approve:amount":                         "授权额度，十进制数字",
	"sftoken.RevokeApproval:owner":                   "份额持有人地址，须其私钥参与交易签名",
	"sftoken.RevokeApproval:sft":                     "SFT 资源地址，base58 字符串",
	"sftoken.RevokeApproval:token_id":                "token 编号，十进制数字",
	"sftoken.RevokeApproval:spender":                 "被撤销授权的地址，base58 字符串",
	"sftoken.Split:owner":                            "源份额持有人地址，须其私钥参与交易签名",
	"sftoken.Split:sft":                              "SFT 资源地址，base58 字符串",
	"sftoken.Split:from_token_id":                    "源 token 编号，十进制数字",
	"sftoken.Split:to":                               "接收者地址，base58 字符串（不得为本人）",
	"sftoken.Split:amount":                           "拆出数量，十进制数字（>0、<源余额 且不超过持有量）",
	"sftoken.Merge:owner":                            "源份额持有人地址，须其私钥参与交易签名",
	"sftoken.Merge:sft":                              "SFT 资源地址，base58 字符串",
	"sftoken.Merge:from_token_id":                    "被并入销毁的源 token 编号，十进制数字",
	"sftoken.Merge:to_token_id":                      "接收份额的目标 token 编号，十进制数字（须与源同槽位）",
	"sftoken.Transfer:owner":                         "份额持有人地址，须其私钥参与交易签名",
	"sftoken.Transfer:sft":                           "SFT 资源地址，base58 字符串",
	"sftoken.Transfer:token_id":                      "token 编号，十进制数字",
	"sftoken.Transfer:to":                            "接收者地址，base58 字符串（不得为本人）",
	"sftoken.Transfer:amount":                        "转移数量，十进制数字（>0 且不超过持有量；要求槽位可转移）",
	"sftoken.TransferFrom:spender":                   "被授权方地址，须其私钥参与交易签名",
	"sftoken.TransferFrom:sft":                       "SFT 资源地址，base58 字符串",
	"sftoken.TransferFrom:token_id":                  "token 编号，十进制数字",
	"sftoken.TransferFrom:from":                      "份额持有人地址，base58 字符串",
	"sftoken.TransferFrom:to":                        "接收者地址，base58 字符串",
	"sftoken.TransferFrom:amount":                    "转移数量，十进制数字（>0 且不超过授权额度）",
	"sftoken.SftOwnerOf:sft":                         "SFT 资源地址，base58 字符串",
	"sftoken.SftMetadata:sft":                        "SFT 资源地址，base58 字符串",
	"sftoken.SlotInfo:sft":                           "SFT 资源地址，base58 字符串",
	"sftoken.SlotInfo:slot_id":                       "槽位编号，十进制数字",
	"sftoken.SlotMetadata:sft":                       "SFT 资源地址，base58 字符串",
	"sftoken.SlotMetadata:slot_id":                   "槽位编号，十进制数字",
	"sftoken.IsSlotTransferable:sft":                 "SFT 资源地址，base58 字符串",
	"sftoken.IsSlotTransferable:slot_id":             "槽位编号，十进制数字",
	"sftoken.Token:sft":                              "SFT 资源地址，base58 字符串",
	"sftoken.Token:token_id":                         "token 编号，十进制数字",
	"sftoken.SlotOf:sft":                             "SFT 资源地址，base58 字符串",
	"sftoken.SlotOf:token_id":                        "token 编号，十进制数字",
	"sftoken.BalanceOf:sft":                          "SFT 资源地址，base58 字符串",
	"sftoken.BalanceOf:token_id":                     "token 编号，十进制数字",
	"sftoken.BalanceOf:owner":                        "查询的持有人地址，base58 字符串",
	"sftoken.FrozenOf:sft":                           "SFT 资源地址，base58 字符串",
	"sftoken.FrozenOf:token_id":                      "token 编号，十进制数字",
	"sftoken.FrozenOf:owner":                         "查询的持有人地址，base58 字符串",
	"sftoken.ApprovalOf:sft":                         "SFT 资源地址，base58 字符串",
	"sftoken.ApprovalOf:token_id":                    "token 编号，十进制数字",
	"sftoken.ApprovalOf:owner":                       "份额持有人地址，base58 字符串",
	"sftoken.ApprovalOf:spender":                     "被授权地址，base58 字符串",
	"sftoken.RoyaltyInfo:sft":                        "SFT 资源地址，base58 字符串",
	"sftoken.MintAuthority:sft":                      "SFT 资源地址，base58 字符串",
	"sftoken.UpdateAuthor:sft":                       "SFT 资源地址，base58 字符串",
	"sftoken.FreezeAuthority:sft":                    "SFT 资源地址，base58 字符串",

	// ==================== dex ====================

	"dex.CreateMarket:authority":                        "市场管理员地址，须其私钥参与交易签名",
	"dex.CreateMarket:base_token":                       "基础代币地址，base58 字符串（须与 quote 不同）",
	"dex.CreateMarket:quote_token":                      "计价代币地址，base58 字符串（须与 base 不同）",
	"dex.CreateMarket:base_lot_atoms":                   "每手（lot）对应的 base 代币原子数量，十进制数字，非 0",
	"dex.CreateMarket:quote_atoms_per_lot_tick":         "每个价格 tick 对应每手的 quote 原子数量（最小报价单位），非 0",
	"dex.CreateMarket:min_tick":                         "最小允许价格 tick，十进制数字，非 0",
	"dex.CreateMarket:max_tick":                         "最大允许价格 tick，十进制数字，非 0",
	"dex.CreateMarket:max_order_lots":                   "单笔订单最大手数，十进制数字，非 0",
	"dex.CreateMarket:max_fills_per_action":             "单笔动作最多撮合笔数，十进制数字，非 0",
	"dex.InitializeMarketDid:authority":                 "市场管理员地址，须其私钥参与交易签名",
	"dex.InitializeMarketDid:market_id":                 "市场地址，base58 字符串",
	"dex.InitializeMarketDid:doc":                       "DID 文档 JSON（同 identity.Create 的 doc），subject_type 须为 \"Organization\"",
	"dex.DiscloseMarketVcAttestation:authority":         "市场管理员地址，须其私钥参与交易签名",
	"dex.DiscloseMarketVcAttestation:market_id":         "市场地址，base58 字符串",
	"dex.DiscloseMarketVcAttestation:issuer":            "VC 签发方地址，base58 字符串",
	"dex.DiscloseMarketVcAttestation:issuer_key_id":     "签发方用于签名的密钥序号，十进制数字",
	"dex.DiscloseMarketVcAttestation:credential_schema": "凭证 schema 字符串",
	"dex.DiscloseMarketVcAttestation:credential_hash":   "凭证内容哈希，64 位 hex 字符串（32 字节）",
	"dex.DiscloseMarketVcAttestation:valid_until_ms":    "失效时间，Unix 毫秒时间戳数字；永久有效传 null",
	"dex.DiscloseMarketVcAttestation:issuer_signature":  "签发方签名，hex 或 base58 字符串",
	"dex.PlaceLimitOrder:owner":                         "下单者地址，须其私钥参与交易签名",
	"dex.PlaceLimitOrder:market_id":                     "市场地址，base58 字符串",
	"dex.PlaceLimitOrder:client_order_id":               "客户端自定义单号，十进制数字（幂等去重用）",
	"dex.PlaceLimitOrder:side":                          "方向枚举：\"Bid\"（买）或 \"Ask\"（卖）",
	"dex.PlaceLimitOrder:price_tick":                    "限价 tick，十进制数字，须在市场 [min_tick, max_tick] 内",
	"dex.PlaceLimitOrder:base_lots":                     "下单手数，十进制数字（≤ 市场 max_order_lots）",
	"dex.PlaceLimitOrder:time_in_force":                 "有效期枚举：\"GoodTilCancel\" | \"ImmediateOrCancel\"（立即成交否则取消）| \"AddLiquidityOnly\"（只挂单不吃单）",
	"dex.PlaceLimitOrder:self_trade_policy":             "自成交策略枚举：\"CancelTaker\" | \"CancelMaker\" | \"CancelBoth\"",
	"dex.PlaceLimitOrder:max_fills":                     "本笔最多成交次数，十进制数字",
	"dex.PlaceLimitOrder:promoter":                      "推广返佣地址，base58 字符串（无推广人可传零地址；2026-11-24 由 channel 改名，费率拆为 foundation/staking/promotion 三份）",
	"dex.CancelOrder:owner":                             "订单本人地址，须其私钥参与交易签名",
	"dex.CancelOrder:market_id":                         "市场地址，base58 字符串",
	"dex.CancelOrder:order_id":                          "链上订单编号，十进制数字",
	"dex.CancelByClientOrderId:owner":                   "订单本人地址，须其私钥参与交易签名",
	"dex.CancelByClientOrderId:market_id":               "市场地址，base58 字符串",
	"dex.CancelByClientOrderId:client_order_id":         "下单时的客户端自定义单号，十进制数字",
	"dex.BatchCancel:owner":                             "订单本人地址，须其私钥参与交易签名",
	"dex.BatchCancel:market_id":                         "市场地址，base58 字符串",
	"dex.BatchCancel:order_ids":                         "订单编号 JSON 数组（非空、≤32 个、不重复）",
	"dex.SetMarketStatus:authority":                     "市场管理员地址，须其私钥参与交易签名",
	"dex.SetMarketStatus:market_id":                     "市场地址，base58 字符串",
	"dex.SetMarketStatus:status":                        "市场状态枚举：\"Active\"（正常）| \"CancelOnly\"（只可撤单）| \"Paused\"（暂停）",
	"dex.MarketInfo:market_id":                          "市场地址，base58 字符串",
	"dex.OrderInfoView:market_id":                       "市场地址，base58 字符串",
	"dex.OrderInfoView:order_id":                        "链上订单编号，十进制数字",
	"dex.BestBidAsk:market_id":                          "市场地址，base58 字符串",
	"dex.OrderbookDepth:market_id":                      "市场地址，base58 字符串",
	"dex.OrderbookDepth:depth":                          "档位数，十进制数字（1..=50）",
	"dex.OrdersAtLevel:market_id":                       "市场地址，base58 字符串",
	"dex.OrdersAtLevel:side":                            "方向枚举：\"Bid\" 或 \"Ask\"",
	"dex.OrdersAtLevel:tick":                            "价格档，十进制数字",
	"dex.OrdersAtLevel:cursor_order_id":                 "翻页游标：首页传 0，之后传上一页返回的 next_order_id",
	"dex.OrdersAtLevel:limit":                           "每页条数，十进制数字（1..=100）",
	"dex.VaultLiability:market_id":                      "市场地址，base58 字符串",
	"dex.VaultLiability:token":                          "查询的代币地址，base58 字符串",
	"dex.CreateAmmPool:authority":                       "市场管理员地址，须其私钥参与交易签名",
	"dex.CreateAmmPool:provider":                        "流动性提供者地址，须其私钥参与交易签名",
	"dex.CreateAmmPool:market_id":                       "市场地址，base58 字符串",
	"dex.CreateAmmPool:base_amount":                     "注入 base 代币数量，最小单位十进制数字",
	"dex.CreateAmmPool:quote_amount":                    "注入 quote 代币数量，最小单位十进制数字",
	"dex.InitializeAmmPool:authority":                   "市场管理员地址，须其私钥参与交易签名",
	"dex.InitializeAmmPool:provider":                    "流动性提供者地址，须其私钥参与交易签名",
	"dex.InitializeAmmPool:market_id":                   "市场地址，base58 字符串",
	"dex.InitializeAmmPool:base_amount":                 "注入 base 代币数量，最小单位十进制数字",
	"dex.InitializeAmmPool:quote_amount":                "注入 quote 代币数量，最小单位十进制数字",
	"dex.SetAmmStatus:authority":                        "市场管理员地址，须其私钥参与交易签名",
	"dex.SetAmmStatus:market_id":                        "市场地址，base58 字符串",
	"dex.SetAmmStatus:status":                           "AMM 池状态枚举：Active（启用做市）/ Stopped（停止做市）",
	"dex.AddLiquidity:owner":                            "流动性提供者地址，须其私钥参与交易签名",
	"dex.AddLiquidity:market_id":                        "市场地址，base58 字符串",
	"dex.AddLiquidity:base_max":                         "最多注入 base 数量，最小单位十进制数字（实际按池比例可能少于该值）",
	"dex.AddLiquidity:quote_max":                        "最多注入 quote 数量，最小单位十进制数字",
	"dex.AddLiquidity:min_lp_shares":                    "最低铸得 LP 份额，实际铸得低于该值即整体回滚",
	"dex.RemoveLiquidity:owner":                         "LP 持有者地址，须其私钥参与交易签名",
	"dex.RemoveLiquidity:market_id":                     "市场地址，base58 字符串",
	"dex.RemoveLiquidity:lp_shares":                     "销毁的 LP 份额，十进制数字",
	"dex.RemoveLiquidity:min_base_out":                  "最低赎回 base 数量，实际低于该值即整体回滚",
	"dex.RemoveLiquidity:min_quote_out":                 "最低赎回 quote 数量，实际低于该值即整体回滚",
	"dex.AmmPoolInfo:market_id":                         "市场地址，base58 字符串",
	"dex.AmmLpBalance:market_id":                        "市场地址，base58 字符串",
	"dex.AmmLpBalance:owner":                            "LP 持有者地址，base58 字符串",
	"dex.SwapExactIn:owner":                             "换币人地址，须其私钥参与交易签名",
	"dex.SwapExactIn:market_id":                         "市场地址，base58 字符串",
	"dex.SwapExactIn:input_token":                       "输入代币地址，base58 字符串（须为该市场的 base 或 quote）",
	"dex.SwapExactIn:amount_in":                         "输入数量，最小单位十进制数字",
	"dex.SwapExactIn:min_amount_out":                    "最低换得数量，实际低于该值即整体回滚",
	"dex.SwapExactIn:worst_tick":                        "最差可成交价格档（u32 tick），超出即停止成交",
	"dex.SwapExactIn:max_book_makers":                   "订单簿最多吃单档数",
	"dex.SwapExactIn:max_amm_segments":                  "AMM 最多分段成交段数",
	"dex.SwapExactIn:promoter":                          "推广返佣地址，base58 字符串（无推广人可传零地址；2026-11-24 由 channel 改名，费率拆为 foundation/staking/promotion 三份）",
	"dex.AmmSwapEnabled:market_id":                      "市场地址，base58 字符串",

	// ==================== keyless ====================

	"keyless.Bind:owner":                                   "要绑定的链上账户地址，须其私钥参与交易签名",
	"keyless.Unbind:keyless_addr":                          "keyless 派生地址，base58 字符串",
	"keyless.Unbind:owner":                                 "绑定账户地址，须其私钥参与交易签名",
	"keyless.RevokeSession:session_id":                     "会话 ID，64 位 hex 字符串（可由 GetSessions 查询）",
	"keyless.RevokeSession:owner":                          "会话属主地址，须其私钥参与交易签名",
	"keyless.RegisterAudience:provider_id":                 "provider 标识，64 位 hex 字符串",
	"keyless.RegisterAudience:audience":                    "OIDC client ID 字符串，1..=256 字节",
	"keyless.RegisterAudience:registrant":                  "注册人地址，须其私钥参与交易签名",
	"keyless.CreateStaticProvider:display_name":            "provider 显示名，非空且 ≤64 字节",
	"keyless.CreateStaticProvider:issuer":                  "issuer URL 字符串，必须以 https:// 开头",
	"keyless.CreateStaticProvider:salt":                    "64 位 hex 随机盐（32 字节，与 issuer 共同派生 provider_id）",
	"keyless.CreateStaticProvider:keys":                    "验证公钥 JSON 数组（1..=8 项），每项 {\"kid\":字符串,\"algorithm\":\"Rs256\" 等,\"material\":{\"variant\":\"Rsa\",\"value\":{\"modulus\":hex,\"exponent\":hex}} 或 {\"variant\":\"P256\",\"value\":{\"x\":hex,\"y\":hex}}}",
	"keyless.CreateStaticProvider:owner":                   "provider 属主地址，须其私钥参与交易签名",
	"keyless.UpdateStaticProviderKeys:provider_id":         "provider 标识，64 位 hex 字符串",
	"keyless.UpdateStaticProviderKeys:keys":                "新验证公钥 JSON 数组（格式同 CreateStaticProvider）",
	"keyless.UpdateStaticProviderKeys:invalidate_sessions": "true/false：true 时旧会话全部立即失效",
	"keyless.UpdateStaticProviderKeys:owner":               "provider 属主地址，须其私钥参与交易签名",
	"keyless.GetSessions:owner":                            "账户地址，base58 字符串",
	"keyless.GetBinding:keyless_addr":                      "keyless 派生地址，base58 字符串",
	"keyless.GetProvider:provider_id":                      "provider 标识，64 位 hex 字符串",
	"keyless.GetProviderStatus:provider_id":                "provider 标识，64 位 hex 字符串",
	"keyless.GetAudience:provider_id":                      "provider 标识，64 位 hex 字符串",
	"keyless.GetAudience:audience":                         "要查询的 OIDC client ID 字符串",
	"keyless.IsKeylessAccount:owner":                       "账户地址，base58 字符串",

	"keyless.InstallZkCircuit:circuit_id":             "ZK 电路编号，十进制数字",
	"keyless.InstallZkCircuit:verifying_key":          "Groth16 验证密钥，hex 字符串（可带 0x）",
	"keyless.InstallZkCircuit:constraint_hash":        "电路约束哈希，64 位 hex 字符串（可带 0x）",
	"keyless.InstallZkCircuit:max_public_inputs":      "公共输入数上限，十进制数字（0..=65535）",
	"keyless.InstallZkCircuit:supported_algs":         "支持的 JWT 签名算法名 JSON 数组，如 [\"ES256\"]",
	"keyless.InstallZkCircuit:authentication_enabled": "是否同时开放 ZK 无密钥认证，bool",

	"keyless.UpdateJwkReport:provider_id":             "provider 标识，64 位 hex 字符串",
	"keyless.UpdateJwkReport:jwks":                    "JWK 集合，JSON 字符串数组（每项为一个 JWK JSON）",
	"keyless.UpdateVersionedJwkReport:provider_id":    "provider 标识，64 位 hex 字符串",
	"keyless.UpdateVersionedJwkReport:issuer":         "JWK 快照归属的 issuer URL 字符串",
	"keyless.UpdateVersionedJwkReport:report_version": "报告版本号，十进制数字（须与 provider 当前配置版本一致）",
	"keyless.UpdateVersionedJwkReport:jwks":           "JWK 集合，JSON 字符串数组（每项为一个 JWK JSON）",
	"keyless.GetVersionedJwkReport:validator":         "ValidatorId 验证人标识，base58 字符串",
	"keyless.GetVersionedJwkReport:provider_id":       "provider 标识，64 位 hex 字符串",

	"keyless.GetJwkReport:validator":   "验证人 ID（ValidatorId），32 字节 hex 或 base58 字符串",
	"keyless.GetJwkReport:provider_id": "provider 标识，64 位 hex 字符串",

	"keyless.GetSelectedJwk:provider_id": "provider 标识，64 位 hex 字符串",
	"keyless.GetSelectedJwk:issuer":      "JWT 签发方 URL",
	"keyless.GetSelectedJwk:kid":         "密钥 ID（JWK kid）",
	"keyless.GetSelectedJwk:algorithm":   "签名算法名，如 ES256",
	"keyless.Authenticate:auth":          "Groth16 认证材料对象 {circuit_id, claim, proof}；claim 为 ZkAuthClaim 结构（provider_id/issuer/kid/jwk_thumbprint/audience_hash/address_seed/ephemeral_pk/iat/exp/session_expiry_ms）",
	"keyless.Bind:auth":                  "Groth16 认证材料对象，结构同 keyless.Authenticate:auth",
	// ==================== lucky_box ====================

	"lucky_box.CreateEqual:creator":      "创建者地址，须其私钥参与交易签名（资金从其账户托管）",
	"lucky_box.CreateEqual:box_id":       "盒子编号，十进制数字（创建者维度不可重复）",
	"lucky_box.CreateEqual:token":        "代币地址，base58 字符串",
	"lucky_box.CreateEqual:total_amount": "总金额，十进制数字（代币最小单位）",
	"lucky_box.CreateEqual:claim_count":  "可领取份数，十进制数字（≤10000）",
	"lucky_box.CreateEqual:rules":        "领取规则 JSON 或 null：{\"eligibility_bloom\":{\"bits\":hex 字节串（32..=32768 字节）,\"item_count\":数字},\"expires_at_ms\":毫秒时间戳或 null（默认 24 小时）}",
	"lucky_box.CreateLucky:creator":      "创建者地址，须其私钥参与交易签名（资金从其账户托管）",
	"lucky_box.CreateLucky:box_id":       "盒子编号，十进制数字（创建者维度不可重复）",
	"lucky_box.CreateLucky:token":        "代币地址，base58 字符串",
	"lucky_box.CreateLucky:total_amount": "总金额，十进制数字（代币最小单位）",
	"lucky_box.CreateLucky:claim_count":  "可领取份数，十进制数字（≤10000）",
	"lucky_box.CreateLucky:rules":        "领取规则 JSON 或 null（同 CreateEqual）",
	"lucky_box.Claim:claimant":           "领取者地址，须其私钥参与交易签名（每人限领一次）",
	"lucky_box.Claim:box_id":             "盒子编号，十进制数字",
	"lucky_box.Refund:box_id":            "盒子编号，十进制数字（盒子必须已过期）",
	"lucky_box.BoxView:box_id":           "盒子编号，十进制数字",
	"lucky_box.AssetPool:box_id":         "盒子编号，十进制数字",

	"social.Follow:follower":                     "关注方地址，须其私钥参与交易签名",
	"social.Follow:target":                       "被关注方地址，base58 字符串",
	"social.Unfollow:follower":                   "关注方地址，须其私钥参与交易签名",
	"social.Unfollow:target":                     "被关注方地址，base58 字符串",
	"social.IsFollowing:follower":                "关注方地址，base58 字符串",
	"social.IsFollowing:target":                  "被关注方地址，base58 字符串",
	"social.CreateFollowSponsor:owner":           "赞助池创建者地址，须其私钥参与交易签名",
	"social.CreateFollowSponsor:amount":          "注资金额，最小单位十进制数字（须大于 0）",
	"social.CloseFollowSponsor:owner":            "赞助池 owner 地址，须其私钥参与交易签名",
	"social.CloseFollowSponsor:sponsor":          "赞助池地址，base58 字符串",
	"social.FollowSponsored:follower":            "关注方地址，须其私钥参与交易签名",
	"social.FollowSponsored:target":              "被关注方地址，base58 字符串",
	"social.FollowSponsored:sponsor":             "赞助池地址，base58 字符串",
	"social.FollowSponsor:sponsor":               "赞助池地址，base58 字符串",
	"social.FollowSponsorAddress:target":         "目标地址，base58 字符串",
	"social.CreateHongbao:creator":               "创建者地址，须其私钥参与交易签名",
	"social.CreateHongbao:community_id":          "社区 ID，十进制数字",
	"social.CreateHongbao:token":                 "红包代币地址，base58 字符串",
	"social.CreateHongbao:total_amount":          "托管总额，最小单位十进制数字",
	"social.CreateHongbao:claim_count":           "可领取人数，十进制数字（须非零）",
	"social.CreateHongbao:allocation":            "分配方式枚举：Equal（均分）/ Lucky（拼手气）",
	"social.CreateHongbao:expires_at_ms":         "过期时间，Unix 毫秒时间戳；null 表示永不过期",
	"social.CreateHongbao:message":               "红包附言，字符串；null 表示无附言",
	"social.ClaimHongbao:claimant":               "领取者地址，须其私钥参与交易签名",
	"social.ClaimHongbao:hongbao_id":             "社区红包地址，base58 字符串",
	"social.CanClaimCommunityHongbao:hongbao_id": "社区红包地址，base58 字符串",
	"social.CanClaimCommunityHongbao:claimant":   "待检查的领取者地址，base58 字符串",
	"social.HongbaoCommunity:hongbao_id":         "社区红包地址，base58 字符串",
	"social.AddCommunityMember:admin":            "社区管理员地址，须其私钥参与交易签名",
	"social.AddCommunityMember:community_id":     "社区 ID，十进制数字",
	"social.AddCommunityMember:member":           "待添加成员地址，base58 字符串",
	"social.DissolveCommunity:owner":             "社区 owner 地址，须其私钥参与交易签名",
	"social.DissolveCommunity:community_id":      "社区 ID，十进制数字",
	"social.IsCommunityDissolved:community_id":   "社区 ID，十进制数字",
	// ==================== social ====================

	"social.UpsertSocialProfile:subject":            "本人地址，须其私钥参与交易签名",
	"social.UpsertSocialProfile:uri":                "profile 数据 URI 字符串（内容存链下）",
	"social.RegisterSourceApp:owner":                "应用属主地址，须其私钥参与交易签名",
	"social.AddSourceAppPublisher:owner":            "应用属主地址，须其私钥参与交易签名",
	"social.AddSourceAppPublisher:source_app_id":    "源应用 ID，十进制数字（RegisterSourceApp 返回值）",
	"social.AddSourceAppPublisher:publisher":        "被授权为发布者的地址，base58 字符串",
	"social.RemoveSourceAppPublisher:owner":         "应用属主地址，须其私钥参与交易签名",
	"social.RemoveSourceAppPublisher:source_app_id": "源应用 ID，十进制数字",
	"social.RemoveSourceAppPublisher:publisher":     "要移除的发布者地址，base58 字符串",
	"social.TransferSourceAppOwner:owner":           "现任属主地址，须其私钥参与交易签名",
	"social.TransferSourceAppOwner:source_app_id":   "源应用 ID，十进制数字",
	"social.TransferSourceAppOwner:new_owner":       "新属主地址，base58 字符串",
	"social.DeactivateSourceApp:owner":              "应用属主地址，须其私钥参与交易签名",
	"social.DeactivateSourceApp:source_app_id":      "源应用 ID，十进制数字",
	"social.ReactivateSourceApp:owner":              "应用属主地址，须其私钥参与交易签名",
	"social.ReactivateSourceApp:source_app_id":      "源应用 ID，十进制数字",
	"social.UpsertReference:publisher":              "发布者地址，须其私钥参与交易签名",
	"social.UpsertReference:source_app_id":          "源应用 ID，十进制数字（RegisterSourceApp 返回值）",
	"social.UpsertReference:object_type":            "对象类别枚举（同旧 dataset_kind）：\"Profile\" | \"Tags\" | \"Content\" | \"Relationship\" | \"Other\"",
	"social.UpsertReference:object_id":              "稳定对象 ID 字符串（如外部系统内容唯一标识），须为合法稳定 ID",
	"social.UpsertReference:subject":                "引用指向的主体地址，base58 字符串",
	"social.UpsertReference:content_hash":           "对象内容哈希，64 位 hex 字符串（32 字节，可带 0x）",
	"social.UpsertReference:uri":                    "对象数据 URI 字符串",
	"social.RetireReference:publisher":              "发布者地址，须其私钥参与交易签名",
	"social.RetireReference:source_app_id":          "源应用 ID，十进制数字（RegisterSourceApp 返回值）",
	"social.RetireReference:object_type":            "对象类别枚举（同 UpsertReference）",
	"social.RetireReference:object_id":              "稳定对象 ID 字符串",
	"social.CreateCommunity:creator":                "创建者地址，须其私钥参与交易签名（每人最多创建 8 个社区）",
	"social.CreateCommunity:join_mode":              "加入模式枚举：\"Open\"（直接加入）| \"Approval\"（需审批）",
	"social.CreateCommunity:uri":                    "社区元数据 URI 字符串",
	"social.UpdateCommunityUri:owner":               "社区 owner 地址，须其私钥参与交易签名",
	"social.UpdateCommunityUri:community_id":        "社区 ID，十进制数字",
	"social.UpdateCommunityUri:uri":                 "新元数据 URI 字符串",
	"social.SetCommunityJoinMode:owner":             "社区 owner 地址，须其私钥参与交易签名",
	"social.SetCommunityJoinMode:community_id":      "社区 ID，十进制数字",
	"social.SetCommunityJoinMode:join_mode":         "加入模式枚举：\"Open\" | \"Approval\"",
	"social.TransferCommunityOwner:owner":           "社区 owner 地址，须其私钥参与交易签名",
	"social.TransferCommunityOwner:community_id":    "社区 ID，十进制数字",
	"social.TransferCommunityOwner:new_owner":       "新 owner 地址，base58 字符串",
	"social.DeactivateCommunity:owner":              "社区 owner 地址，须其私钥参与交易签名",
	"social.DeactivateCommunity:community_id":       "社区 ID，十进制数字",
	"social.GrantCommunityAdmin:owner":              "社区 owner 地址，须其私钥参与交易签名",
	"social.GrantCommunityAdmin:community_id":       "社区 ID，十进制数字",
	"social.GrantCommunityAdmin:admin":              "被授予管理员权限的地址，base58 字符串",
	"social.RevokeCommunityAdmin:owner":             "社区 owner 地址，须其私钥参与交易签名",
	"social.RevokeCommunityAdmin:community_id":      "社区 ID，十进制数字",
	"social.RevokeCommunityAdmin:admin":             "要撤销管理员的地址，base58 字符串",
	"social.JoinCommunity:member":                   "加入者地址，须其私钥参与交易签名",
	"social.JoinCommunity:community_id":             "社区 ID，十进制数字（仅 Open 模式）",
	"social.RequestJoinCommunity:member":            "申请人地址，须其私钥参与交易签名",
	"social.RequestJoinCommunity:community_id":      "社区 ID，十进制数字（仅 Approval 模式）",
	"social.CancelJoinRequest:member":               "申请人地址，须其私钥参与交易签名",
	"social.CancelJoinRequest:community_id":         "社区 ID，十进制数字",
	"social.ApproveJoinRequest:admin":               "管理员地址，须其私钥参与交易签名",
	"social.ApproveJoinRequest:community_id":        "社区 ID，十进制数字",
	"social.ApproveJoinRequest:member":              "申请人地址，base58 字符串",
	"social.RejectJoinRequest:admin":                "管理员地址，须其私钥参与交易签名",
	"social.RejectJoinRequest:community_id":         "社区 ID，十进制数字",
	"social.RejectJoinRequest:member":               "申请人地址，base58 字符串",
	"social.LeaveCommunity:member":                  "成员地址，须其私钥参与交易签名（owner 不能退出）",
	"social.LeaveCommunity:community_id":            "社区 ID，十进制数字",
	"social.RemoveCommunityMember:admin":            "管理员地址，须其私钥参与交易签名",
	"social.RemoveCommunityMember:community_id":     "社区 ID，十进制数字",
	"social.RemoveCommunityMember:member":           "要移除的成员地址，base58 字符串",
	"social.SocialProfile:subject":                  "查询地址，base58 字符串",
	"social.SourceApp:source_app_id":                "源应用 ID，十进制数字",
	"social.IsSourceAppPublisher:source_app_id":     "源应用 ID，十进制数字",
	"social.IsSourceAppPublisher:publisher":         "要判断的地址，base58 字符串",
	"social.GetReference:source_app_id":             "源应用 ID，十进制数字（RegisterSourceApp 返回值）",
	"social.GetReference:object_type":               "对象类别枚举（同 UpsertReference）",
	"social.GetReference:object_id":                 "稳定对象 ID 字符串",
	"social.Community:community_id":                 "社区 ID，十进制数字",
	"social.IsCommunityAdmin:community_id":          "社区 ID，十进制数字",
	"social.IsCommunityAdmin:admin":                 "要判断的地址，base58 字符串",
	"social.JoinRequest:community_id":               "社区 ID，十进制数字",
	"social.JoinRequest:member":                     "成员地址，base58 字符串",
	"social.CommunityMembership:community_id":       "社区 ID，十进制数字",
	"social.CommunityMembership:member":             "成员地址，base58 字符串",

	// ==================== funds ====================
	"funds.ClaimOperatorReward:owner": "领取人地址，须其私钥参与交易签名",
	"funds.ClaimOperatorReward:asset": "奖励资产地址，base58 字符串",
	"funds.StandardFeeSplit:app":      "应用编号，十进制数字（app_id）",
	"funds.StandardFeeSplit:asset":    "手续费资产地址，base58 字符串",
	"funds.StandardFeeSplit:total":    "手续费总额，最小单位十进制数字",
	"funds.StandardFeeSplit:policy":   "费率策略对象：{foundation_bps, staking_bps, promotion_bps}（基点，合计 ≤10000）",
	"funds.StandardFeeSplit:promoted": "是否带推广人（true 时按 promotion_bps 切一份给推广）",
	"funds.ApplicationRewardBudget:epoch": "epoch 序号，十进制数字",
	"funds.OperatorReward:owner":      "账户地址，base58 字符串",
	"funds.OperatorReward:asset":      "资产地址，base58 字符串",
	"funds.RewardReserve:asset":       "资产地址，base58 字符串",

	// ==================== commission ====================
	"commission.CreateCollection:owner": "方案 owner 地址，须其私钥参与交易签名",
	"commission.CreateCollection:rules": "收单规则对象 {asset, merchant_recipient, promoter?, commission_bps, refund_mode(0/1/2), refund_window_ms, settlement_delay_ms, refund_authority, max_order_validity_secs, min_amount, fixed_amount}",
	"commission.StopCollection:owner_signer":    "方案 owner 地址，须其私钥参与交易签名",
	"commission.StopCollection:scheme_id":       "收单方案编号，十进制数字",
	"commission.DestroyCollection:owner_signer": "方案 owner 地址，须其私钥参与交易签名",
	"commission.DestroyCollection:scheme_id":    "收单方案编号，十进制数字",
	"commission.PayCollection:payer":              "付款人地址，须其私钥参与交易签名",
	"commission.PayCollection:collection_address": "收单地址，base58 字符串（CreateCollection 返回的 collection_address）",
	"commission.PayCollection:order_key":          "订单键，24 字节（B96）hex 或 base58 字符串",
	"commission.PayCollection:amount":             "付款金额，最小单位十进制数字",
	"commission.RunCollectionTask:order_id":   "待推进的订单地址，base58 字符串",
	"commission.RunCollectionTask:gas_address": "任务执行 gas 账户地址，base58 字符串",
	"commission.RunCollectionTask:step":       "任务步序号，十进制数字（u8，分片推进用）",
	"commission.RefundOrder:authority":        "退款权限人地址，须其私钥参与交易签名",
	"commission.RefundOrder:order_id":         "订单地址，base58 字符串",
	"commission.RefundOrder:refund_key":       "退款凭据键，32 字节（B256）hex 或 base58 字符串",
	"commission.RefundOrder:target_refunded":  "累计退款目标额，最小单位十进制数字（须递增且 ≤ 已付额）",
	"commission.SettleOrder:order_id":         "订单地址，base58 字符串",
	"commission.ClaimMerchant:order_id":       "订单地址，base58 字符串",
	"commission.ClaimPromoter:order_id":       "订单地址，base58 字符串",
	"commission.CollectionScheme:scheme_id":   "收单方案编号，十进制数字",
	"commission.CollectionOrderId:collection_address": "收单地址，base58 字符串",
	"commission.CollectionOrderId:order_key":          "订单键，24 字节（B96）",
	"commission.CollectionOrder:order_id":     "订单地址，base58 字符串",
	"commission.Order:order_id":               "订单地址，base58 字符串",
	"commission.OrderId:source":               "订单来源对象 {app?(option<u8>), owner}",
	"commission.OrderId:order_key":            "订单键，24 字节（B96）",
	"commission.RefundReceipt:order_id":       "订单地址，base58 字符串",
	"commission.RefundReceipt:refund_key":     "退款凭据键，32 字节（B256）",
	"commission.OrderOverview:order_id":       "订单地址，base58 字符串",
	"commission.QuoteCommission:amount":       "试算基数金额，最小单位十进制数字",
	"commission.QuoteCommission:bps":          "佣金基点，0-10000 十进制数字",

	// ==================== demo ====================

	"demo.OpenOrder:operator":               "运营方地址，须其私钥参与交易签名（结算须同一人）",
	"demo.OpenOrder:order_id":               "自定义订单号字符串（不可重复）",
	"demo.PayOrder:payer":                   "付款人地址，须其私钥参与交易签名",
	"demo.PayOrder:order_id":                "订单号字符串",
	"demo.PayOrder:token":                   "代币地址，base58 字符串",
	"demo.PayOrder:amount":                  "支付数量，十进制数字（最小单位）",
	"demo.SettleOrder:operator":             "运营方地址，须其私钥参与交易签名（须与开单相同）",
	"demo.SettleOrder:order_id":             "订单号字符串",
	"demo.SettleOrder:token":                "代币地址，base58 字符串",
	"demo.SettleOrder:to":                   "收款地址，base58 字符串",
	"demo.SettleOrder:amount":               "结算数量，十进制数字（不得超过托管余额）",
	"demo.OrderBalance:order_id":            "订单号字符串",
	"demo.OrderBalance:token":               "代币地址，base58 字符串",
	"demo.OpenGasSponsorPool:pool":          "赞助池资源地址，base58 字符串（其管理员须与交易付款人一致）",
	"demo.ClaimSponsoredScore:claimer":      "领取者地址，须其私钥参与交易签名",
	"demo.ClaimSponsoredScore:pool":         "赞助池地址，base58 字符串",
	"demo.ClaimSponsoredScore:sponsor_seed": "赞助池编号，十进制数字（OpenGasSponsorPool 返回值）",
	"demo.ClaimSponsoredScore:amount":       "领取额度，十进制数字",
	"demo.SponsorPoolOf:sponsor_seed":       "赞助池编号，十进制数字",
	"demo.InitPool:pool":                    "池资源账户地址，须其私钥参与交易签名",
	"demo.InitPool:label":                   "标签文本字符串",
	"demo.InitDex:dex":                      "池资源账户地址，须其私钥参与交易签名",
	"demo.InitDex:label":                    "标签文本字符串",
	"demo.SetLabel:pool":                    "池地址，base58 字符串",
	"demo.SetLabel:label":                   "新标签文本字符串",
	"demo.BatchCredit:pool":                 "池地址，base58 字符串",
	"demo.BatchCredit:recipients":           "接收地址 JSON 数组（须已在池内登记）",
	"demo.BatchCredit:amount":               "每人加的积分额度，十进制数字",
	"demo.LabelOf:pool":                     "池地址，base58 字符串",
	"demo.ScoreOf:pool":                     "池地址，base58 字符串",
	"demo.ScoreOf:account":                  "查询地址，base58 字符串",
	"demo.SetTierCap:pool":                  "池地址，base58 字符串",
	"demo.SetTierCap:tier":                  "层级编号，十进制数字",
	"demo.SetTierCap:cap":                   "积分上限，十进制数字",
	"demo.TierCapOf:pool":                   "池地址，base58 字符串",
	"demo.TierCapOf:tier":                   "层级编号，十进制数字",
	"demo.EchoMode:mode":                    "枚举：\"One\" 或 {\"variant\":\"Two\",\"value\":{\"val\":数字}} 或 {\"variant\":\"Three\",\"value\":[数字,数字]}（tuple<u8,i16>）",
	"demo.LabelTotal:labels":                "JSON 对象，键为字符串、值为数字，如 {\"alpha\":10,\"beta\":20}",
	"demo.SpecialTypes:mode":                "枚举（同 EchoMode）",
	"demo.SpecialTypes:maybe_note":          "字符串或 null（option<String>）",
	"demo.SpecialTypes:tags":                "字符串 JSON 数组",
	"demo.SpecialTypes:labels":              "JSON 对象，键为字符串、值为数字",
	"demo.SpecialTypes:pair":                "两元素数组 [数字, 数字]（tuple<u8,i16>，第二个可为负）",
	"demo.RejectOrderInbound:operator":      "开单 operator 地址，须其私钥参与交易签名",
	"demo.RejectOrderInbound:order_id":      "订单编号，字符串",
	"demo.ForwardOrderInbound:operator":     "开单 operator 地址，须其私钥参与交易签名",
	"demo.ForwardOrderInbound:order_id":     "订单编号，字符串",
	"demo.ForwardOrderInbound:forward_seed": "转发种子，十进制数字（参与转发目标派生）",
	"demo.SplitOrderInbound:operator":       "开单 operator 地址，须其私钥参与交易签名",
	"demo.SplitOrderInbound:order_id":       "订单编号，字符串",
	"demo.SplitOrderInbound:first":          "第一收款地址，base58 字符串",
	"demo.SplitOrderInbound:second":         "第二收款地址，base58 字符串",
	"demo.SplitOrderInbound:first_bps":      "第一收款人份额，基点（万分之一，0-10000）",
	"demo.DrawU64:caller":                   "调用者地址，须其私钥参与交易签名",
	"demo.DrawU64:tag":                      "随机数用途标签，字符串",
	"demo.DrawBytes32:caller":               "调用者地址，须其私钥参与交易签名",
	"demo.DrawBytes32:tag":                  "随机数用途标签，字符串",
	"demo.DrawRange:caller":                 "调用者地址，须其私钥参与交易签名",
	"demo.DrawRange:tag":                    "随机数用途标签，字符串",
	"demo.DrawRange:lo":                     "随机区间下界，十进制数字（含）",
	"demo.DrawRange:hi":                     "随机区间上界，十进制数字（含）",
	"demo.ScheduleWake:caller":              "登记人地址，须其私钥参与交易签名",
	"demo.ScheduleWake:due_ms":              "多少毫秒后到期，十进制数字",
	"demo.OrderVault:order_id":              "订单编号，字符串",
	"demo.SetScore:pool":                    "池地址，base58 字符串",
	"demo.SetScore:account":                 "目标账户地址，base58 字符串",
	"demo.SetScore:score":                   "设置的积分值，十进制数字",
	"demo.TierCapDetail:pool":               "池地址，base58 字符串",
	"demo.TierCapDetail:tier":               "等级编号，十进制数字",
	"demo.LabelChangesOf:pool":              "池地址，base58 字符串",
	"demo.OrderLastInbound:order_id":        "订单编号，字符串"}
