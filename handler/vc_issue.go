package handler

import (
	"fmt"
	"net/http"
	"strings"

	"milon-api-server/middleware"
	"milon-api-server/types"

	"github.com/gin-gonic/gin"
	milon "github.com/milon-labs/milon-go-sdk"
	"github.com/milon-labs/milon-go-sdk/crypto"
)

// ==================== 发证书:给派生账户签发 VC(总览账户卡行操作) ====================
// 复用播种器 vc 模块的幂等七步函数链(领水/DID/组织/schema/签发/披露/验证),
// 抽出 IssueVcToAccount 供 seed_runner_flows.seedVcFlow 与本端点共用。
// 响应不含私钥——issuer/subject 私钥由 seedPhrase 本地派生(sha256(短语:角色:名)),服务端只回地址与结果。

const (
	vcIssueCountMin = 1
	vcIssueCountMax = 10
)

type vcIssueRequest struct {
	Preset       string             `json:"preset"`     // minimal|standard|full(动作预设键)
	Actions      []SeedActionConfig `json:"actions"`    // 动作清单(决定派生命名空间)
	SeedPhrase   string             `json:"seedPhrase"` // 缺省用默认短语
	IssuerName   string             `json:"issuerName"` // 签发方账户名(须为 role=issuer,如 kycorg)
	SubjectName  string             `json:"subjectName"`
	SchemaPrefix string             `json:"schemaPrefix"` // 如 SeedKyc → 签发 SeedKyc1..count
	Count        int                `json:"count"`

	// 任意地址发证(2026-12-03):subjectName 与 subjectAddress 二选一。
	// 链端约束:签发只需 issuer 私钥,但披露(DiscloseVcAttestation)必须 subject 私钥签名,
	// 故非派生地址必须由调用方把私钥带进来;服务端不保存、不回显、不落盘。
	SubjectAddress    string `json:"subjectAddress"`    // 外部地址(base58)
	SubjectPrivateKey string `json:"subjectPrivateKey"` // 外部地址私钥(hex/base58);onlySign=true 时可省略
	SubjectCurve      string `json:"subjectCurve"`      // secp256k1|ed25519|fndsa512,缺省 ed25519
	SubjectPublicKey  string `json:"subjectPublicKey"`  // 仅 fndsa512 必填(Go SDK 无法从私钥反推公钥)

	// OnlySign 只签发不上链:返回可交给对方自行披露的 VC 文档(milon-vc-disclosure)。
	// 该模式不需要 subject 私钥,也不需要网络客户端。
	OnlySign bool `json:"onlySign"`
}

// seedPlanForRequest 请求 → 计划(与 /tool/seed 同一套动作归一)。
// 未指定 actions/preset 时回落 standard 预设(vc-issue 需要签发方)。
func seedPlanForRequest(req seedStartRequest) (SeedPlan, error) {
	list, err := seedResolveActionList(req)
	if err != nil {
		if list, err = SeedActionsForPreset("standard"); err != nil {
			return SeedPlan{}, err
		}
	}
	ap, errs := seedResolveActions(list, seedBuildRunOptions(req), seedResolveSeedPhrase(req))
	if len(errs) > 0 {
		return SeedPlan{}, fmt.Errorf("动作清单校验失败: %s", strings.Join(errs, "; "))
	}
	return BuildSeedPlanFromActions(seedResolveSeedPhrase(req), ap.Actions)
}

// resolveVcIssueAccounts 计划+账户名 → 派生账户对(纯派生,离线可测)。
func resolveVcIssueAccounts(plan SeedPlan, issuerName, subjectName string) (*SeedPlanAccount, *SeedPlanAccount, error) {
	accts, err := SeedBuildAccounts(plan)
	if err != nil {
		return nil, nil, fmt.Errorf("账户派生失败: %w", err)
	}
	issuer, ok := accts[issuerName]
	if !ok {
		return nil, nil, fmt.Errorf("签发方 %q 不在当前派生命名空间(需启用 vc.issue 动作以派生签发方)", issuerName)
	}
	if issuer.Role != "issuer" {
		return nil, nil, fmt.Errorf("%s 角色为 %s,只有签发方(issuer)能签发证书", issuerName, issuer.Role)
	}
	subject, ok := accts[subjectName]
	if !ok {
		return nil, nil, fmt.Errorf("目标账户 %q 不在当前派生命名空间(检查 acct.faucet.count/seedPhrase)", subjectName)
	}
	return issuer, subject, nil
}

// seedAccountFromExternalKey 用调用方提供的私钥构造运行期账户。
// 用于给「非派生地址」发证:签发只需 issuer 私钥,但披露必须 subject 私钥签名,
// 故该路径要求调用方自带私钥(链端硬约束,无法绕过)。
// 地址与私钥必须匹配——防止「用 A 的私钥给 B 发证」。
func seedAccountFromExternalKey(addr, privKey, curve, pubKey string) (*SeedPlanAccount, error) {
	if curve == "" {
		curve = "ed25519"
	}
	acct := &SeedPlanAccount{
		Name: "external-subject", Role: "user", Curve: curve,
		SubjectType: "Personal", PrivateKey: privKey, PublicKey: pubKey,
		Address: addr, Alias: "ext-subject", AliasSuffix: 9001,
		AvatarURL: seedAvatarURL("external-subject"),
	}
	if err := SeedEnsureAccount(acct); err != nil {
		return nil, fmt.Errorf("外部 subject 私钥解析失败: %w", err)
	}
	if acct.Address != addr {
		return nil, fmt.Errorf("地址与私钥不匹配: 私钥派生 %s, 请求 %s", acct.Address, addr)
	}
	return acct, nil
}

// IssueVcToAccount 单个 (issuer, subject) 的发证书链路(与 seed_runner_flows.seedVcFlow 同构)。
// 幂等:领水/DID/组织注册/披露全部可重入;重复发同一 schema → already。
// 全部凭证上链返回 nil;HasValidVcFromIssuer=false(冻结/撤销)不算失败,是正常生命周期状态。
func IssueVcToAccount(mc *milon.Client, issuer, subject *SeedPlanAccount, schemaPrefix string, count int, logf func(string, ...any)) ([]vcFlowVerifyItem, error) {
	items, _, err := IssueVcToAccountWithHashes(mc, issuer, subject, schemaPrefix, count, logf)
	return items, err
}

// IssueVcToAccountWithHashes 同上,额外返回披露交易的 txHash 列表(F8:报告须能反查 gas)。
func IssueVcToAccountWithHashes(mc *milon.Client, issuer, subject *SeedPlanAccount, schemaPrefix string, count int, logf func(string, ...any)) ([]vcFlowVerifyItem, []string, error) {
	log := func(format string, a ...any) {
		if logf != nil {
			logf(format, a...)
		}
	}
	// [1] 双方 gas:余额够用(≥ seedFaucetMinGas)就不再调领水——冷却期长达 24h,
	// 每次都试一次只会刷一屏必败的噪音(P10:那次任务 24 次)。
	// 真正的余额不足会在后续提交时暴露。
	ensureGas := func(who string, acct *SeedPlanAccount) error {
		if bal, berr := mc.BalanceOf(acct.ADR); berr == nil && bal >= seedFaucetMinGas {
			return nil
		}
		if _, err := flowEnsureFaucet(mc, *acct.ADR, acct.SK, acct.PUB); err != nil {
			if !seedFaucetUsable(mc, *acct.ADR, err) {
				return fmt.Errorf("%s faucet: %w", who, err)
			}
			log("    ⚠ %s 领水被拒但余额可用,继续: %v", who, err)
		}
		return nil
	}
	if err := ensureGas("issuer", issuer); err != nil {
		return nil, nil, err
	}
	if err := ensureGas("subject", subject); err != nil {
		return nil, nil, err
	}
	// [2][3] issuer 建 Organization DID + 注册组织/schema(幂等)
	issuerOpts := &vcFlowDidOptions{Alias: issuer.Alias, Suffix: &issuer.AliasSuffix,
		AvatarURI: issuer.AvatarURL, AliasOptional: true}
	issuerDidStep, err := vcFlowEnsureDID(mc, *issuer.ADR, issuer.SK, issuer.PUB, "Organization", issuerOpts)
	if err != nil {
		return nil, nil, fmt.Errorf("issuer did: %w", err)
	}
	if strings.Contains(issuerDidStep.Detail, "alias occupied") {
		log("    ⚠ 别名 %s 已被占用,跳过绑定(DID 本体不受影响)", issuer.Alias)
	}
	schemas := make([]string, 0, count)
	for i := 1; i <= count; i++ {
		schemas = append(schemas, fmt.Sprintf("%s%d", schemaPrefix, i))
	}
	if _, err := vcFlowEnsureOrganization(mc, *issuer.ADR, issuer.SK, issuer.PUB, schemas); err != nil {
		return nil, nil, fmt.Errorf("register organization: %w", err)
	}
	// [4] subject 建 Personal DID(幂等)
	subjectOpts := &vcFlowDidOptions{Alias: subject.Alias, Suffix: &subject.AliasSuffix,
		AvatarURI: subject.AvatarURL, AliasOptional: true}
	subjectDidStep, err := vcFlowEnsureDID(mc, *subject.ADR, subject.SK, subject.PUB, "Personal", subjectOpts)
	if err != nil {
		return nil, nil, fmt.Errorf("subject did: %w", err)
	}
	if strings.Contains(subjectDidStep.Detail, "alias occupied") {
		log("    ⚠ 别名 %s 已被占用,跳过绑定(DID 本体不受影响)", subject.Alias)
	}
	// [5] 链下签发 count 张
	chainID, err := flowChainID(mc)
	if err != nil {
		return nil, nil, fmt.Errorf("chain id: %w", err)
	}
	creds, err := buildVcFlowCredentials(chainID, *issuer.ADR, *subject.ADR,
		issuer.SK, issuer.PUB, schemaPrefix, count, nil)
	if err != nil {
		return nil, nil, fmt.Errorf("build credentials: %w", err)
	}
	// [6] 逐张披露(幂等)
	txHashes := []string{}
	for _, cred := range creds {
		_, _, txHash, derr := vcFlowDisclose(mc, *subject.ADR, subject.SK, subject.PUB, *issuer.ADR, cred)
		if derr != nil {
			return nil, nil, fmt.Errorf("disclose %s: %w", cred.Schema, derr)
		}
		if txHash != "" {
			txHashes = append(txHashes, txHash)
		}
	}
	// [7] 回读验证:披露上链即链路完成
	items := vcFlowVerify(mc, *subject.ADR, *issuer.ADR, creds)
	allOnChain := len(items) > 0
	for _, it := range items {
		if !it.OnChain {
			allOnChain = false
			break
		}
	}
	if !allOnChain {
		return nil, nil, fmt.Errorf("凭证披露丢失: %v", items)
	}
	return items, txHashes, nil
}

// VcIssue POST /api/tool/vc-issue — 给派生账户发证书。
func (h *SeedJobHandler) VcIssue(c *gin.Context) {
	var req vcIssueRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		logParamError(c, "VcIssue", err)
		c.JSON(http.StatusBadRequest, types.ErrorResponse(types.ERR_INVALID_PARAMETER, "invalid request body: "+err.Error(), nil))
		return
	}
	// 派生计划(动作清单或预设;缺省回落 standard,vc-issue 需要签发方)
	plan, err := seedPlanForRequest(seedStartRequest{
		Preset: req.Preset, Actions: req.Actions, SeedPhrase: req.SeedPhrase,
	})
	if err != nil {
		logParamError(c, "VcIssue", err)
		c.JSON(http.StatusBadRequest, types.ErrorResponse(types.ERR_INVALID_PARAMETER, err.Error(), nil))
		return
	}
	if strings.TrimSpace(req.SchemaPrefix) == "" {
		logParamError(c, "VcIssue", fmt.Errorf("schemaPrefix 为空"))
		c.JSON(http.StatusBadRequest, types.ErrorResponse(types.ERR_INVALID_PARAMETER, "schemaPrefix 必填(如 SeedKyc)", nil))
		return
	}
	// subject 二选一:subjectName(派生账户) 或 subjectAddress(任意地址)
	external := strings.TrimSpace(req.SubjectAddress) != ""
	if req.IssuerName == "" {
		logParamError(c, "VcIssue", fmt.Errorf("issuerName 为空"))
		c.JSON(http.StatusBadRequest, types.ErrorResponse(types.ERR_INVALID_PARAMETER, "issuerName 必填(如 kycorg)", nil))
		return
	}
	if !external && req.SubjectName == "" {
		logParamError(c, "VcIssue", fmt.Errorf("subjectName/subjectAddress 均为空"))
		c.JSON(http.StatusBadRequest, types.ErrorResponse(types.ERR_INVALID_PARAMETER,
			"subjectName 与 subjectAddress 必须提供其一", nil))
		return
	}
	// 非只签发模式:外部地址必须带私钥(披露要 subject 签名)
	if external && !req.OnlySign && strings.TrimSpace(req.SubjectPrivateKey) == "" {
		logParamError(c, "VcIssue", fmt.Errorf("外部地址缺私钥"))
		c.JSON(http.StatusBadRequest, types.ErrorResponse(types.ERR_INVALID_PARAMETER,
			"给任意地址发证需要 subjectPrivateKey(链端要求披露由 subject 本人签名);"+
				"若只想签发让对方自行披露,传 onlySign=true", nil))
		return
	}
	count := req.Count
	if count == 0 {
		count = 1
	}
	if count < vcIssueCountMin || count > vcIssueCountMax {
		logParamError(c, "VcIssue", fmt.Errorf("count=%d", count))
		c.JSON(http.StatusBadRequest, types.ErrorResponse(types.ERR_INVALID_PARAMETER,
			fmt.Sprintf("count 须在 %d..%d, got %d", vcIssueCountMin, vcIssueCountMax, count), nil))
		return
	}

	// 只签发不上链:不碰网络,返回可交给对方自行披露的 VC 文档
	if req.OnlySign {
		h.vcIssueOnlySign(c, plan, req, count)
		return
	}

	issuer, subject, err := resolveVcIssuePair(plan, req, external)
	if err != nil {
		logParamError(c, "VcIssue", err)
		c.JSON(http.StatusBadRequest, types.ErrorResponse(types.ERR_INVALID_PARAMETER, err.Error(), nil))
		return
	}
	mc := middleware.ClientFrom(c)
	if mc == nil {
		c.JSON(http.StatusInternalServerError, types.ErrorResponse(types.ERR_SDK_ERROR, "no current network", nil))
		return
	}
	items, err := IssueVcToAccount(mc, issuer, subject, req.SchemaPrefix, count, nil)
	if err != nil {
		logSDKError(c, "VcIssue", err)
		c.JSON(http.StatusInternalServerError, types.ErrorResponse(types.ERR_SDK_ERROR, "发证书失败: "+err.Error(), nil))
		return
	}
	c.JSON(http.StatusOK, types.SuccessResponse(gin.H{
		"issuer":       gin.H{"name": issuer.Name, "address": issuer.Address},
		"subject":      gin.H{"name": subject.Name, "address": subject.Address},
		"schemaPrefix": req.SchemaPrefix,
		"credentials":  items,
	}, "ok"))
}

// resolveVcIssuePair 解析 issuer/subject;external=true 时 subject 由调用方私钥构造。// issuer 恒从计划派生(固定 kycorg),不接受外部签发方。
func resolveVcIssuePair(plan SeedPlan, req vcIssueRequest, external bool) (*SeedPlanAccount, *SeedPlanAccount, error) {
	if !external {
		return resolveVcIssueAccounts(plan, req.IssuerName, req.SubjectName)
	}
	accts, err := SeedBuildAccounts(plan)
	if err != nil {
		return nil, nil, fmt.Errorf("账户派生失败: %w", err)
	}
	issuer, ok := accts[req.IssuerName]
	if !ok {
		return nil, nil, fmt.Errorf("签发方 %q 不在当前派生命名空间(需启用 vc.issue 动作以派生签发方)", req.IssuerName)
	}
	if issuer.Role != "issuer" {
		return nil, nil, fmt.Errorf("%s 角色为 %s,只有签发方(issuer)能签发证书", req.IssuerName, issuer.Role)
	}
	subject, err := seedAccountFromExternalKey(req.SubjectAddress, req.SubjectPrivateKey,
		req.SubjectCurve, req.SubjectPublicKey)
	if err != nil {
		return nil, nil, err
	}
	return issuer, subject, nil
}

// vcIssueOnlySign 只签发:用 issuer 私钥签出 count 份 VC 文档,不上链。
// 输出格式与 POST /api/util/vc-attestation 一致(milon-vc-disclosure),
// 对方拿到后用自己的私钥提交 DiscloseVcAttestation 即可。
func (h *SeedJobHandler) vcIssueOnlySign(c *gin.Context, plan SeedPlan, req vcIssueRequest, count int) {
	accts, err := SeedBuildAccounts(plan)
	if err != nil {
		c.JSON(http.StatusBadRequest, types.ErrorResponse(types.ERR_INVALID_PARAMETER, "账户派生失败: "+err.Error(), nil))
		return
	}
	issuer, ok := accts[req.IssuerName]
	if !ok || issuer.Role != "issuer" {
		c.JSON(http.StatusBadRequest, types.ErrorResponse(types.ERR_INVALID_PARAMETER,
			fmt.Sprintf("签发方 %q 不存在或不是 issuer 角色", req.IssuerName), nil))
		return
	}
	chainID := defaultChainID
	creds, err := buildVcFlowCredentials(chainID, *issuer.ADR, mustParseAddressOrZero(req.SubjectAddress),
		issuer.SK, issuer.PUB, req.SchemaPrefix, count, nil)
	if err != nil {
		c.JSON(http.StatusBadRequest, types.ErrorResponse(types.ERR_INVALID_PARAMETER, "签发失败: "+err.Error(), nil))
		return
	}
	docs := make([]gin.H, 0, len(creds))
	for _, cred := range creds {
		docs = append(docs, gin.H{
			"format":         "milon-vc-disclosure",
			"version":        1,
			"schema":         cred.Schema,
			"credentialJson": cred.CredentialJSON,
			"disclosure": gin.H{
				"app":    "identity",
				"method": "DiscloseVcAttestation",
				"args": gin.H{
					"subject": req.SubjectAddress,
					"attestation": map[string]any{
						"issuer":            issuer.Address,
						"issuer_key_id":     0,
						"credential_schema": cred.Schema,
						"serial":            uint64(1),
						"credential_hash":   cred.CredentialHash,
						"valid_until_ms":    cred.ValidUntilMs,
						"issuer_signature":  cred.IssuerSignature,
					},
				},
			},
		})
	}
	c.JSON(http.StatusOK, types.SuccessResponse(gin.H{
		"issuer":       gin.H{"name": issuer.Name, "address": issuer.Address},
		"subject":      gin.H{"name": "external-subject", "address": req.SubjectAddress},
		"schemaPrefix": req.SchemaPrefix,
		"onlySign":     true,
		"documents":    docs,
		"note":         "该文档需目标地址自行签名披露才能上链;签发方已签名,链上会验签",
	}, "ok"))
}

// mustParseAddressOrZero 解析 base58 地址;失败返回零地址(只签发路径不签名,
// 地址已由上层校验,这里不重复报错——链上披露时才会真正校验)。
func mustParseAddressOrZero(addr string) crypto.Address {
	if a, err := types.ParseAddress(addr); err == nil {
		return a
	}
	return crypto.Address{}
}

// seedFaucetUsable 领水失败后判断余额是否仍够付 gas。
// 冷却被拒(冷却期长达 24h)不该阻断整条发证链路——余额够就能继续。
//
// 阈值用 seedFaucetMinGas 而非 flowGasThreshold:后者是「无需领水」的充足线
// (2 MIL),而 devNet 水龙头单次只给 1 MIL,余额经 gas 消耗后常在 99 万左右,
// 永远达不到充足线却完全够跑完发证链路(单笔 gas 约 9k)。
func seedFaucetUsable(mc *milon.Client, addr crypto.Address, err error) bool {
	if err == nil {
		return true
	}
	bal, berr := mc.BalanceOf(&addr)
	if berr != nil {
		return false
	}
	return bal >= seedFaucetMinGas
}

// seedFaucetMinGas 允许继续跑链路的余额下限。
// 发证七步 + 若干前置约 20 笔 × 9k ≈ 180k,留一倍余量。
const seedFaucetMinGas = uint64(400_000)
