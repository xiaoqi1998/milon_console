package handler

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"strings"
	"time"

	"milon-api-server/client"
	"milon-api-server/types"

	"github.com/btcsuite/btcutil/base58"
	"github.com/gin-gonic/gin"
	"github.com/milon-labs/milon-go-sdk/crypto"
)

// VC attestation 相关常量（与 Python scripts/generate_vc_attestation.py 一致，勿改）
const (
	// ATTESTATION_DOMAIN 凭证断言签名域。
	// 2026-12-23 SDK 同步：新版 identity.DiscloseVcAttestation 引入 serial，摘要域升级为 v2
	// （见 gosdk example/identity_demo/compliance_demo.go vcAttestationSigningDigest）。
	attestationDomain = "milon.identity.vc-attestation.v2"
	// identityAppID DiscloseVcAttestation 的 app id
	identityAppID = 4
	// defaultChainID 缺省链 ID（VC 签名摘要的组成部分）。
	//
	// 必须与链的实际 chain id 一致：链端按自己的 chain id 重算摘要校验，
	// 不一致时签发的凭证链端不认。取 SDK 内置的开发集群 chain id，换链时
	// 随 SDK 一起更新，避免这里再次滞留旧值。
	defaultChainID = int(client.DevNetChainId)
)

// VcAttestationHandler 生成 DiscloseVcAttestation 凭证参数（milon-vc-disclosure 包装格式）。
type VcAttestationHandler struct {
}

// NewVcAttestationHandler creates a VcAttestationHandler.
func NewVcAttestationHandler() *VcAttestationHandler {
	return &VcAttestationHandler{}
}

// generateVcAttestationRequest 是 GenerateVcAttestation 的请求体。
// 字段与 Python 脚本 generate_vc_attestation() 参数一一对应。
type generateVcAttestationRequest struct {
	IssuerPrivateKey  string `json:"issuerPrivateKey"`  // issuer 私钥（hex/base58：32 字节经典 Ed25519 密钥或 1281 字节 FN-DSA-512 密钥，必填）
	IssuerPublicKey   string `json:"issuerPublicKey"`   // issuer 公钥（hex/base58，897 字节）；issuer 为 FN-DSA-512 密钥时必填（SDK 无法从签名密钥反推公钥）
	ChainID           *int64 `json:"chainId"`           // 链 ID，缺省 10010（与开发集群一致）
	SubjectPrivateKey string `json:"subjectPrivateKey"` // subject 私钥（hex）—— 与 subjectAddress 二选一；同时传时以 subjectAddress 为准
	SubjectAddress    string `json:"subjectAddress"`    // subject 地址（bs58，20 字节）—— 与 subjectPrivateKey 二选一；两者同时传时以此地址为准
	IssuerKeyID       *int    `json:"issuerKeyId"`       // issuer 密钥索引，缺省 0
	CredentialSchema  string  `json:"credentialSchema"`  // 凭证 schema，缺省 KycLevelCredential
	Serial            *uint64 `json:"serial"`            // 2026-12-23 SDK 同步：凭证序列号（新版 IDL 必填），缺省 1
	CredentialJson    string `json:"credentialJson"`    // 凭证规范化 JSON 字符串（sha256 作为 credential_hash）
	ValidUntilMs      *int64 `json:"validUntilMs"`      // 有效期毫秒时间戳；传 0 表示不过期（与 validUntil 二选一，显式传入优先）
	ValidUntil        string `json:"validUntil"`        // 有效期 ISO8601（如 2027-08-24T00:00:00.000Z）
	CredentialName    string `json:"credentialName"`    // 凭证展示名称
	CredentialDesc    string `json:"credentialDesc"`    // 凭证描述
	IssuedAt          string `json:"issuedAt"`          // 签发时间 ISO8601；缺省取当前 UTC
}

// vcCredentialMeta 对应 milon-vc-disclosure 的 credential 段。
type vcCredentialMeta struct {
	Name        string  `json:"name"`
	Description string  `json:"description"`
	IssuedAt    string  `json:"issued_at"`
	ValidUntil  *string `json:"valid_until"` // null 表示不过期
}

// vcDisclosureArgs 对应 disclosure.args，字段顺序与 vc_attestation_custom.json 一致。
type vcDisclosureArgs struct {
	Subject          string `json:"subject"`
	Issuer           string `json:"issuer"`
	IssuerKeyID      int    `json:"issuer_key_id"`
	CredentialSchema string `json:"credential_schema"`
	Serial           uint64 `json:"serial"` // 2026-12-23 SDK 同步：新版 IDL 新增 serial
	CredentialHash   []int  `json:"credential_hash"`
	ValidUntilMs     *int64 `json:"valid_until_ms"` // null 表示不过期
	IssuerSignature  string `json:"issuer_signature"`
}

// vcDisclosureBody 对应 disclosure 段。
type vcDisclosureBody struct {
	App    string           `json:"app"`
	Method string           `json:"method"`
	Args   vcDisclosureArgs `json:"args"`
}

// generateVcAttestationResponse 即最终输出的裸 JSON 文档（milon-vc-disclosure），
// 与 Python 脚本 / TS 参考实现的输出文件字节级同构（字段顺序一致）。
type generateVcAttestationResponse struct {
	Format     string           `json:"format"`
	Version    int              `json:"version"`
	Credential vcCredentialMeta `json:"credential"`
	Disclosure vcDisclosureBody `json:"disclosure"`
}

// GenerateVcAttestation handles POST /api/util/vc-attestation
func (h *VcAttestationHandler) GenerateVcAttestation(c *gin.Context) {
	var req generateVcAttestationRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		logParamError(c, "GenerateVcAttestation", err)
		c.JSON(http.StatusBadRequest, types.ErrorResponse(types.ERR_INVALID_PARAMETER, "invalid request body: "+err.Error(), nil))
		return
	}

	if strings.TrimSpace(req.IssuerPrivateKey) == "" {
		logParamError(c, "GenerateVcAttestation", fmt.Errorf("issuerPrivateKey is required"))
		c.JSON(http.StatusBadRequest, types.ErrorResponse(types.ERR_INVALID_PARAMETER, "issuerPrivateKey is required", nil))
		return
	}

	if strings.TrimSpace(req.SubjectPrivateKey) == "" && strings.TrimSpace(req.SubjectAddress) == "" {
		logParamError(c, "GenerateVcAttestation", fmt.Errorf("subjectPrivateKey or subjectAddress is required"))
		c.JSON(http.StatusBadRequest, types.ErrorResponse(types.ERR_INVALID_PARAMETER, "subjectPrivateKey 与 subjectAddress 必须提供其一", nil))
		return
	}

	// ---- 有效期：显式 validUntilMs（0 = 不过期）> validUntil(ISO 推导) > 缺省当前时间 + 1 年 ----
	// 缺省用动态「now+1 年」而非写死的 1900000000000(2030),避免固定值随时间失去意义
	validUntilValue := time.Now().AddDate(1, 0, 0).UnixMilli()
	if req.ValidUntilMs != nil {
		validUntilValue = *req.ValidUntilMs
	} else if strings.TrimSpace(req.ValidUntil) != "" {
		ms, err := isoToMs(req.ValidUntil)
		if err != nil {
			logParamError(c, "GenerateVcAttestation", err)
			c.JSON(http.StatusBadRequest, types.ErrorResponse(types.ERR_INVALID_PARAMETER, "invalid validUntil: "+err.Error(), nil))
			return
		}
		validUntilValue = ms
	}
	// 过期/秒级前置拦截(对齐 vc-flow 语义):链端拒绝披露当前无效的凭证(1067),
	// 秒级时间戳按毫秒解释恒为 1970 年 → 用户侧恒显 "Invalid disclosed VC data."
	if err := validateVcAttestationValidUntil(validUntilValue, time.Now().UnixMilli()); err != nil {
		logParamError(c, "GenerateVcAttestation", err)
		c.JSON(http.StatusBadRequest, types.ErrorResponse(types.ERR_INVALID_PARAMETER, err.Error(), nil))
		return
	}

	// 与 Python 脚本语义一致：0 表示不过期（签名摘要取 0，输出 null）
	var validUntilForSign *int64 // 传给摘要构造：nil 表示不过期
	if validUntilValue != 0 {
		v := validUntilValue
		validUntilForSign = &v
	}

	chainID := defaultChainID
	if req.ChainID != nil {
		chainID = int(*req.ChainID)
	}

	issuerKeyID := 0
	if req.IssuerKeyID != nil {
		issuerKeyID = *req.IssuerKeyID
	}

	// 2026-12-23 SDK 同步：新版 IDL 引入 serial（缺省 1）。
	serial := uint64(1)
	if req.Serial != nil {
		serial = *req.Serial
	}

	credentialSchema := strings.TrimSpace(req.CredentialSchema)
	if credentialSchema == "" {
		credentialSchema = "KycLevelCredential"
	}

	credentialJSON := req.CredentialJson
	if strings.TrimSpace(credentialJSON) == "" {
		credentialJSON = `{"credentialSubject":{"id":"did:milon:subject","kycLevel":2},"id":"urn:uuid:12345678-1234-5678-1234-567812345678","issuer":"did:milon:issuer","type":["VerifiableCredential","KycLevelCredential"]}`
	}

	credentialName := req.CredentialName
	if credentialName == "" {
		credentialName = "KycLevel Credential"
	}
	credentialDesc := req.CredentialDesc
	if credentialDesc == "" {
		credentialDesc = "A mock KYC credential for testing the DID web upload flow."
	}

	issuedAt := req.IssuedAt
	if strings.TrimSpace(issuedAt) == "" {
		issuedAt = time.Now().UTC().Format("2006-01-02T15:04:05.000Z")
	}

	// ---- issuer 密钥、公钥与地址（按私钥长度自动识别经典 Ed25519 / FN-DSA-512 后量子密钥）----
	issuerSK, issuerPub, issuerAddr, err := resolveIssuerIdentity(req.IssuerPrivateKey, req.IssuerPublicKey)
	if err != nil {
		logParamError(c, "GenerateVcAttestation", err)
		c.JSON(http.StatusBadRequest, types.ErrorResponse(types.ERR_INVALID_PARAMETER, err.Error(), nil))
		return
	}

	// ---- subject 地址：显式 subjectAddress 优先；未传时才从 subjectPrivateKey 派生（Ed25519） ----
	var subjectAddr *crypto.Address
	if strings.TrimSpace(req.SubjectAddress) != "" {
		decoded := base58.Decode(req.SubjectAddress)
		if len(decoded) != crypto.AddressRawLen {
			logParamError(c, "GenerateVcAttestation", fmt.Errorf("subject 地址解码后必须为 20 字节, got %d", len(decoded)))
			c.JSON(http.StatusBadRequest, types.ErrorResponse(types.ERR_INVALID_PARAMETER, fmt.Sprintf("subject 地址解码后必须为 20 字节, got %d", len(decoded)), nil))
			return
		}
		subjectAddr, err = crypto.NewAddressFromBytes(decoded)
		if err != nil {
			logSDKError(c, "GenerateVcAttestation", err)
			c.JSON(http.StatusBadRequest, types.ErrorResponse(types.ERR_INVALID_PARAMETER, "invalid subjectAddress: "+err.Error(), nil))
			return
		}
	} else {
		subjectSK := &crypto.ClassicalSecretKey{}
		if err := subjectSK.FromStringRelaxed(req.SubjectPrivateKey); err != nil {
			logSDKError(c, "GenerateVcAttestation", err)
			c.JSON(http.StatusBadRequest, types.ErrorResponse(types.ERR_INVALID_PARAMETER, "invalid subjectPrivateKey: "+err.Error(), nil))
			return
		}
		subjectAddr, err = crypto.NewAddressFromPublicKey(subjectSK.Ed25519Public())
		if err != nil {
			logSDKError(c, "GenerateVcAttestation", err)
			c.JSON(http.StatusInternalServerError, types.ErrorResponse(types.ERR_SDK_ERROR, "failed to derive subject address: "+err.Error(), nil))
			return
		}
	}

	// ---- credential_hash = sha256(canonical_credential) ----
	credentialHash := sha256.Sum256([]byte(credentialJSON))

	// ---- 签名摘要（与 gosdk DiscloseVcAttestation v2 digest 一致，含 serial） ----
	signingDigest := vcAttestationDigest(
		chainID,
		subjectAddr.Bytes[:],
		issuerAddr.Bytes[:],
		issuerKeyID,
		credentialSchema,
		serial,
		credentialHash[:],
		validUntilForSign,
	)

	// ---- issuer 签名并本地验签：Ed25519 产出 64 字节，FN-DSA-512 产出 666 字节 ----
	sig, err := signVcAttestationDigest(issuerSK, issuerPub, signingDigest[:])
	if err != nil {
		logSDKError(c, "GenerateVcAttestation", err)
		c.JSON(http.StatusInternalServerError, types.ErrorResponse(types.ERR_SDK_ERROR, err.Error(), nil))
		return
	}
	issuerSignature := hex.EncodeToString(sig.Bytes)

	// ---- 组装 milon-vc-disclosure 裸文档（字段顺序与 vc_attestation_custom.json 一致） ----
	var validUntilISO *string
	var validUntilMsOut *int64
	if validUntilValue != 0 {
		s := msToIso(validUntilValue)
		validUntilISO = &s
		v := validUntilValue
		validUntilMsOut = &v
	}

	credentialHashList := make([]int, len(credentialHash))
	for i, b := range credentialHash {
		credentialHashList[i] = int(b)
	}

	resp := generateVcAttestationResponse{
		Format:  "milon-vc-disclosure",
		Version: 1,
		Credential: vcCredentialMeta{
			Name:        credentialName,
			Description: credentialDesc,
			IssuedAt:    issuedAt,
			ValidUntil:  validUntilISO,
		},
		Disclosure: vcDisclosureBody{
			App:    "Identity",
			Method: "DiscloseVcAttestation",
			Args: vcDisclosureArgs{
				Subject:          subjectAddr.ToBase58(),
				Issuer:           issuerAddr.ToBase58(),
				IssuerKeyID:      issuerKeyID,
				CredentialSchema: credentialSchema,
				Serial:           serial,
				CredentialHash:   credentialHashList,
				ValidUntilMs:     validUntilMsOut,
				IssuerSignature:  issuerSignature,
			},
		},
	}

	// 直接输出裸 JSON 文档（无 success/code/data 包装），与脚本产物文件结构完全一致
	// envelope=true：包统一信封返回（2026-11 六刀刀2）。缺省保持裸文档——
	// console 前端与既有脚本直接消费 milon-vc-disclosure 原文，不破坏；
	// MCP 壳的 parseEnvelope 只认信封，裸文档曾致 structuredContent 缺失、
	// 错误信号丢失（「MCP vc_attestation 静默失败」的根因）。
	if c.Query("envelope") == "true" {
		c.JSON(http.StatusOK, types.SuccessResponse(resp, "ok"))
		return
	}
	c.JSON(http.StatusOK, resp)
}

// resolveIssuerIdentity 解析 issuer 私钥并得到对应公钥与地址。
// 按密钥字节数自动识别：32 字节经典私钥走 Ed25519（公钥可直接推导）；
// 1281 字节为 FN-DSA-512 后量子签名密钥，Go SDK 无法从签名密钥反推验证公钥，
// 必须额外提供 issuerPublicKey（hex/base58，897 字节，可用 /api/account/generate?keyType=fndsa512 生成）。
func resolveIssuerIdentity(issuerPrivateKey, issuerPublicKey string) (crypto.SecretKeyer, *crypto.PublicKey, *crypto.Address, error) {
	sker, err := crypto.SecretKeyerFromStringRelaxed(issuerPrivateKey)
	if err != nil {
		return nil, nil, nil, fmt.Errorf("invalid issuerPrivateKey: %w", err)
	}

	var pub *crypto.PublicKey
	if fk := crypto.AsFnDsa512SecretKey(sker); fk != nil {
		if strings.TrimSpace(issuerPublicKey) == "" {
			return nil, nil, nil, fmt.Errorf("issuerPublicKey is required when issuer private key is FN-DSA-512")
		}
		pub, err = crypto.NewPublicKeyFromStringRelaxed(issuerPublicKey)
		if err != nil {
			return nil, nil, nil, fmt.Errorf("invalid issuerPublicKey: %w", err)
		}
		if !pub.IsFnDsa512() {
			return nil, nil, nil, fmt.Errorf("issuerPrivateKey is FN-DSA-512 but issuerPublicKey is %s", keyTypeName(pub.Variant))
		}
	} else {
		ck := crypto.AsClassicalSecretKey(sker)
		if ck == nil {
			return nil, nil, nil, fmt.Errorf("unsupported issuer private key type: only Ed25519 (32 bytes) and FN-DSA-512 (1281 bytes) are supported")
		}
		pub = ck.Ed25519Public()
	}

	addr, err := crypto.NewAddressFromPublicKey(pub)
	if err != nil {
		return nil, nil, nil, fmt.Errorf("failed to derive issuer address: %w", err)
	}
	return sker, pub, addr, nil
}

// signVcAttestationDigest 用 issuer 私钥对断言摘要签名并立即本地验签。
// FN-DSA-512 产出 666 字节签名（HASH_ID_RAW，对摘要原文签名），Ed25519 产出 64 字节。
func signVcAttestationDigest(sker crypto.SecretKeyer, pub *crypto.PublicKey, digest []byte) (*crypto.Signature, error) {
	var sig *crypto.Signature
	var err error
	if fk := crypto.AsFnDsa512SecretKey(sker); fk != nil {
		sig, err = fk.SignFnDsa512(digest)
	} else {
		sig = crypto.AsClassicalSecretKey(sker).SignEd25519(digest)
	}
	if err != nil {
		return nil, fmt.Errorf("failed to sign attestation: %w", err)
	}
	if err := sig.Verify(digest, pub); err != nil {
		return nil, fmt.Errorf("local signature verification failed: %w", err)
	}
	return sig, nil
}

// vcAttestationDigest 构造 DiscloseVcAttestation 签名摘要（v2）。
// 摘要 = Blake3(Milon-blake3 || milon.identity.vc-attestation.v2
//
//	|| u64le(chain_id) || 0x04 || subject || issuer || u8(issuer_key_id)
//	|| u16le(len(schema)) || schema || u64le(serial) || credential_hash
//	|| u8(has_expiry) || u64le(valid_until_ms or 0))
func vcAttestationDigest(
	chainID int,
	subject []byte,
	issuer []byte,
	issuerKeyID int,
	credentialSchema string,
	serial uint64,
	credentialHash []byte,
	validUntilMs *int64,
) [32]byte {
	schema := []byte(credentialSchema)
	hasExpiry := byte(0)
	var vUntil uint64
	if validUntilMs != nil {
		hasExpiry = 1
		vUntil = uint64(*validUntilMs)
	}
	return crypto.Hash32(
		[]byte(attestationDomain),
		u64le(uint64(chainID)),
		[]byte{byte(identityAppID)},
		subject,
		issuer,
		[]byte{byte(issuerKeyID)},
		u16le(len(schema)),
		schema,
		u64le(serial),
		credentialHash,
		[]byte{hasExpiry},
		u64le(vUntil),
	)
}

// u16le 编码 16 位小端
func u16le(value int) []byte {
	return []byte{byte(value), byte(value >> 8)}
}

// u64le 编码 64 位小端
func u64le(value uint64) []byte {
	b := make([]byte, 8)
	for i := 0; i < 8; i++ {
		b[i] = byte(value >> (8 * i))
	}
	return b
}

// isoToMs 将 ISO8601 时间字符串（如 2027-08-24T00:00:00.000Z）转为毫秒时间戳。
// 兼容无时区（视为 UTC）与 "+00:00" 偏移格式。
func isoToMs(iso string) (int64, error) {
	s := strings.TrimSpace(iso)
	layouts := []string{
		time.RFC3339Nano,
		"2006-01-02T15:04:05.000",
		"2006-01-02T15:04:05",
		"2006-01-02",
	}
	for _, layout := range layouts {
		if t, err := time.Parse(layout, s); err == nil {
			return t.UTC().UnixMilli(), nil
		}
	}
	return 0, fmt.Errorf("无法解析时间: %s", iso)
}

// vcValidUntilSecondCutoff 区分「秒级时间戳」与「毫秒时间戳」的下界:
// 10 位秒级时间戳最大约 9.9e9,任何作为有效期的毫秒值都应远大于 1e11
// (1e11 ms ≈ 1973 年)。
const vcValidUntilSecondCutoff = 100_000_000_000

// validateVcAttestationValidUntil 校验披露有效期(0=不过期放行):
//   - 非零但小于秒级/毫秒分界 → 几乎必然是应用误传了 10 位秒级时间戳,
//     链端按毫秒解释恒为 1970 年 → 披露恒报 1067(用户侧表现为
//     "Invalid disclosed VC data."),提前 400 拦截并给出换算指引;
//   - 毫秒但已过期(<= nowMs) → 链端同样拒绝(1067),提前拦截。
func validateVcAttestationValidUntil(validUntilMs, nowMs int64) error {
	if validUntilMs == 0 {
		return nil
	}
	if validUntilMs < vcValidUntilSecondCutoff {
		return fmt.Errorf(
			"validUntilMs=%d 疑似秒级时间戳(10 位):链端按毫秒解释会落在 1970 年,披露将被拒(错误 1067,用户侧显示 Invalid disclosed VC data);请改为 13 位毫秒时间戳,如 %d",
			validUntilMs, time.Now().AddDate(1, 0, 0).UnixMilli())
	}
	if validUntilMs <= nowMs {
		return fmt.Errorf(
			"validUntilMs=%d 已过期(当前 %d):链端拒绝披露当前无效的凭证(错误 1067 Only a currently valid VC attestation can be accepted,用户侧显示 Invalid disclosed VC data);请传未来的毫秒时间戳,0 表示不过期",
			validUntilMs, nowMs)
	}
	return nil
}

// msToIso 将毫秒时间戳转为 ISO8601 UTC 字符串（如 2027-08-24T00:00:00.000Z）。
func msToIso(ms int64) string {
	return time.UnixMilli(ms).UTC().Format("2006-01-02T15:04:05.000Z")
}
