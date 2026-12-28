package handler

import (
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"sync"
	"time"

	"milon-api-server/client"
	"milon-api-server/middleware"
	"milon-api-server/types"

	"github.com/gin-gonic/gin"
	milon "github.com/milon-labs/milon-go-sdk"
	"github.com/milon-labs/milon-go-sdk/api"
	"github.com/milon-labs/milon-go-sdk/crypto"
	"github.com/milon-labs/milon-go-sdk/gen"
	"github.com/milon-labs/milon-go-sdk/lib"
	"github.com/milon-labs/milon-go-sdk/provider"
)

// Payment mode constants supported by simulate/write endpoints.
const (
	PaymentModeUnifiedPayerAll     = "unified_payer_all"
	PaymentModeUnifiedDualSign     = "unified_dual_sign"
	PaymentModeUnifiedPayerOnlyGas = "unified_payer_only_gas"
	PaymentModeSplit               = "split"
	PaymentModeMultiSigner         = "multi_signer"
	PaymentModeSponsored           = "sponsored"
)

// ContractHandler exposes contract read (view) endpoints.
type ContractHandler struct {
	nm *client.NetworkManager
}

// NewContractHandler creates a ContractHandler bound to the given NetworkManager.
func NewContractHandler(nm *client.NetworkManager) *ContractHandler {
	return &ContractHandler{nm: nm}
}

// readContractRequest is the request body for POST /api/read.
type readContractRequest struct {
	AppName      string        `json:"appName" binding:"required"`
	MethodName   string        `json:"methodName" binding:"required"`
	Args         provider.Args `json:"args"`
	PayerAddress string        `json:"payerAddress"`
}

// ReadContract handles POST /api/read
func (h *ContractHandler) ReadContract(c *gin.Context) {
	var req readContractRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		logParamError(c, "ReadContract", err)
		c.JSON(http.StatusBadRequest, types.ErrorResponse(types.ERR_INVALID_PARAMETER, "invalid request body", err.Error()))
		return
	}

	mc := middleware.ClientFrom(c)
	requestId := lib.RequestID(time.Now().UnixMilli())

	if req.Args == nil {
		req.Args = provider.Args{}
	}

	pd, ok := mc.GetAllPd()[req.AppName]
	if !ok {
		logParamError(c, "ReadContract", fmt.Errorf("IDL app %q not found", req.AppName))
		c.JSON(http.StatusBadRequest, types.ErrorResponse(types.ERR_INVALID_PARAMETER, fmt.Sprintf("failed to load IDL for app %q", req.AppName), nil))
		return
	}
	methodName := resolveMethodNameLenient(pd, req.MethodName)
	wire, err := encodeWithCoercion(pd, methodName, req.Args)
	if err != nil {
		logParamError(c, "ReadContract", err)
		c.JSON(http.StatusBadRequest, types.ErrorResponse(types.ERR_INVALID_PARAMETER, fmt.Sprintf("failed to encode instruction: %s", err.Error()), nil))
		return
	}

	result, err := mc.BatchView([]api.PackedInstruction{wire}, milon.WithRequestID(requestId))
	if err != nil {
		logSDKError(c, "ReadContract", err)
		c.JSON(http.StatusInternalServerError, types.ErrorResponse(types.ERR_SDK_ERROR, "failed to read contract: "+err.Error(), nil))
		return
	}

	bodyValues, err := pd.DecodeViewData(methodName, result.HTTPResponseBody)
	if err != nil {
		// Ok 载荷按 IDL 返回类型解码失败（典型场景：链上部署的程序版本旧于 IDL，
		// 实际返回形状与 IDL 声明不一致）。返回结构化降级而非 500，
		// 让调用方拿到链上原始字节与解码错误，便于诊断版本漂移。
		logSDKError(c, "ReadContract", err)
		c.JSON(http.StatusOK, types.SuccessResponse(gin.H{
			"raw":         hexEncodeRaw(result.HTTPResponseBody),
			"decodeError": err.Error(),
		}, "ok (raw fallback: view payload does not match IDL return type)"))
		return
	}

	c.JSON(http.StatusOK, types.SuccessResponse(bodyValues, "ok"))
}

// readContractMultiRequest is the request body for POST /api/read/multi.
type readContractMultiRequest struct {
	Instructions []readContractMultiItem `json:"instructions" binding:"required"`
}

type readContractMultiItem struct {
	AppName    string        `json:"appName" binding:"required"`
	MethodName string        `json:"methodName" binding:"required"`
	Args       provider.Args `json:"args"`
}

// ReadContractMulti handles POST /api/read/multi
// Executes multiple view queries in a single request using View.
func (h *ContractHandler) ReadContractMulti(c *gin.Context) {
	var req readContractMultiRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		logParamError(c, "ReadContractMulti", err)
		c.JSON(http.StatusBadRequest, types.ErrorResponse(types.ERR_INVALID_PARAMETER, "invalid request body", err.Error()))
		return
	}

	if len(req.Instructions) == 0 {
		err := fmt.Errorf("instructions cannot be empty")
		logParamError(c, "ReadContractMulti", err)
		c.JSON(http.StatusBadRequest, types.ErrorResponse(types.ERR_INVALID_PARAMETER, "instructions cannot be empty", nil))
		return
	}

	mc := middleware.ClientFrom(c)
	requestId := lib.RequestID(time.Now().UnixMilli())

	// Build wires for each instruction
	wires := make([]api.PackedInstruction, 0, len(req.Instructions))
	for i, ix := range req.Instructions {
		if ix.Args == nil {
			ix.Args = provider.Args{}
		}
		pd, ok := mc.GetAllPd()[ix.AppName]
		if !ok {
			logParamError(c, "ReadContractMulti", fmt.Errorf("IDL app %q not found", ix.AppName))
			c.JSON(http.StatusBadRequest, types.ErrorResponse(types.ERR_INVALID_PARAMETER, fmt.Sprintf("failed to load IDL for app %q (instruction %d)", ix.AppName, i), nil))
			return
		}
		wire, err := encodeWithCoercion(pd, ix.MethodName, ix.Args)
		if err != nil {
			logParamError(c, "ReadContractMulti", err)
			c.JSON(http.StatusBadRequest, types.ErrorResponse(types.ERR_INVALID_PARAMETER, fmt.Sprintf("failed to encode instruction %d (%s.%s): %s", i, ix.AppName, ix.MethodName, err.Error()), nil))
			return
		}
		wires = append(wires, wire)
	}

	result, err := mc.BatchView(wires, milon.WithRequestID(requestId))
	if err != nil {
		logSDKError(c, "ReadContractMulti", err)
		c.JSON(http.StatusInternalServerError, types.ErrorResponse(types.ERR_SDK_ERROR, "failed to read multi: "+err.Error(), nil))
		return
	}

	// 2026-11-30 批三：view 逐条按 IDL 解码。
	// 评测实测 contract_read 回 1000000、contract_read_multi 回裸 postcard hex
	// （0x0200039af...），同一语义两种形态，后者 AI 拿到手用不了——
	// "批量读省往返"的设计意图被废掉。
	//
	// 默认已翻转为 decoded（2026-11-30 定稿）：裸 hex 是功能性缺陷而非可选
	// 风格，过渡期结束后以解码后形态为默认。显式 view=raw 保留原始字节出口。
	if resolveReadMultiView(c.Query("view")) == readMultiViewDecoded {
		specs := make([]multiDecodeSpec, 0, len(req.Instructions))
		for i, ix := range req.Instructions {
			spec := multiDecodeSpec{MethodName: ix.MethodName}
			if i < len(result.BodyBatchViewItems) && result.BodyBatchViewItems[i] != nil {
				item := result.BodyBatchViewItems[i]
				if item.Failure != nil {
					spec.Failure = item.Failure.Message
				} else {
					spec.Data = item.Data
				}
			}
			specs = append(specs, spec)
		}
		items := make([]multiDecodedItem, 0, len(specs))
		// GetAllPd 每次调用都复制整个 map——必须提到循环外，否则 N 条指令
		// 就是 N 次全量复制。
		pds := mc.GetAllPd()
		for i, spec := range specs {
			pd := pds[req.Instructions[i].AppName]
			if pd == nil {
				items = append(items, multiDecodedItem{Error: "IDL app not loaded"})
				continue
			}
			decoded, derr := decodeBatchItemsByIDL(pd, []multiDecodeSpec{spec})
			if derr != nil || len(decoded) == 0 {
				items = append(items, multiDecodedItem{Error: fmt.Sprintf("decode failed: %v", derr)})
				continue
			}
			items = append(items, decoded[0])
		}
		c.JSON(http.StatusOK, types.SuccessResponse(gin.H{
			"view":  "decoded",
			"items": items,
			"raw":   hexEncodeRaw(result.HTTPResponseBody),
		}, "ok"))
		return
	}

	// 显式 view=raw：保留原始 postcard hex 出口（需要自行解码/存档的调用方）。
	// 保持原有返回形态（裸 hex 字符串），不额外包一层——这是过渡期就存在的
	// 契约，显式请求 raw 的调用方按原样消费。
	c.JSON(http.StatusOK, types.SuccessResponse(hexEncodeRaw(result.HTTPResponseBody), "ok"))
}

// simulateContractRequest is the request body for POST /api/simulate.
type simulateContractRequest struct {
	AppName       string          `json:"appName" binding:"required"`
	MethodName    string          `json:"methodName" binding:"required"`
	Args          provider.Args   `json:"args"`
	PaymentMode   string          `json:"paymentMode" binding:"required"`
	PayerAddress  string          `json:"payerAddress"`
	SignatureMode json.RawMessage `json:"signatureMode"`
	// 私钥字段（2026-11-30 批一）：模拟阶段**不签名上链**，私钥仅用于派生
	// 公钥/地址。此前本结构体没有这些字段，WriteSafe 构造模拟请求时把私钥丢掉，
	// 模拟阶段 sk 恒为 nil，进而报出"或提供私钥自动派生"这种与事实相反的错
	// （第三方评测实测三次失败）。
	PayerPrivateKey string `json:"payerPrivateKey"`
	// Fields for unified_dual_sign mode (optional)
	IxAddress       string          `json:"ixAddress"`
	IxPrivateKey    string          `json:"ixPrivateKey"`
	IxSignatureMode json.RawMessage `json:"ixSignatureMode"`
	// Owner fields for split mode (optional, replaces PayerAddress)
	OwnerPrivateKey string `json:"ownerPrivateKey"`
	OwnerAddress    string `json:"ownerAddress"`
	// Fields for multi_signer mode (optional)
	Signers  []types.SignerEntry `json:"signers"`
	GasPayer *types.SignerEntry  `json:"gasPayer"`
	// KeyType 声明各私钥的曲线（secp256k1 缺省/ed25519/bls12381/fndsa512），
	// 仅在地址/签名模式缺省、需从私钥自动派生时使用（2026-10 AI 易用性）。
	KeyType string `json:"keyType,omitempty"`
}

// SimulateContract handles POST /api/simulate
// It builds a simulated-signature transaction and runs it against the node's simulate endpoint.
func (h *ContractHandler) SimulateContract(c *gin.Context) {
	var req simulateContractRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		logParamError(c, "SimulateContract", err)
		c.JSON(http.StatusBadRequest, types.ErrorResponse(types.ERR_INVALID_PARAMETER, "invalid request body", err.Error()))
		return
	}
	h.fillSimulateRequest(c, &req) // 配置账户「地址即引用」回填（签名模式注入）

	mc := middleware.ClientFrom(c)
	requestId := lib.RequestID(time.Now().UnixMilli())

	if req.Args == nil {
		req.Args = provider.Args{}
	}

	if err := validatePaymentModeFields(req.PaymentMode, req.Signers, req.PayerAddress, "", false); err != nil {
		logParamError(c, "SimulateContract", err)
		c.JSON(http.StatusBadRequest, types.ErrorResponse(types.ERR_INVALID_PARAMETER, err.Error(), nil))
		return
	}

	result, tx, err := h.dispatchSimulate(mc, &req, requestId)
	if err != nil {
		logSDKError(c, "SimulateContract", err)
		c.JSON(http.StatusInternalServerError, types.ErrorResponse(types.ERR_SDK_ERROR, "failed to simulate contract: "+withChainErrorHint(err.Error()), nil))
		return
	}

	c.JSON(http.StatusOK, types.SuccessResponse(gin.H{
		"receipt": result.BodySimulateReceipt,
		"rawTx":   serializeTx(tx),
	}, "ok"))
}

// txHashHex converts a transaction's txHash to a hex string.
func txHashHex(tx *lib.Transaction) string {
	hash := tx.TxHash()
	return hex.EncodeToString(hash[:])
}

// rawSignatureEntry is the JSON-friendly view of a single crypto.Signature.
type rawSignatureEntry struct {
	Type  string `json:"type"`  // 真实曲线名，见 signatureTypeName
	Bytes string `json:"bytes"` // hex-encoded signature bytes
}

// signatureTypeName 把 crypto.SignatureType 映射为曲线名（2026-11-30 批二）。
//
// 此前这里硬编码 "ed25519"：用 secp256k1 私钥签名（公钥是 33 字节压缩格式）
// 也会被标成 ed25519。链端按长度推断能验通，但返回给客户端的元数据是错的，
// 任何基于该字段做校验的客户端都会误判（第三方评测实测指出）。
func signatureTypeName(t crypto.SignatureType) string {
	switch t {
	case crypto.SignatureTypeSecp256k1:
		return "secp256k1"
	case crypto.SignatureTypeEd25519:
		return "ed25519"
	case crypto.SignatureTypeBLS12381:
		return "bls12381"
	case crypto.SignatureTypeFnDsa512:
		return "fndsa512"
	default:
		return "unknown"
	}
}

// rawAccountSignatureEntry is the JSON-friendly view of an AccountSignature.
type rawAccountSignatureEntry struct {
	AuthBit    string              `json:"authBit"`    // hex of uint64 (e.g. "0x8000000000000001")
	SigBit     string              `json:"sigBit"`     // hex of uint64
	Signatures []rawSignatureEntry `json:"signatures"` // list of signatures
	PubKey     string              `json:"pubKey"`     // hex-encoded public key, empty if multisig mode
}

// rawTransactionSignatureEntry is the JSON-friendly view of a TransactionSignatures.
type rawTransactionSignatureEntry struct {
	Address          string                   `json:"address"` // 0x-prefixed address
	AccountSignature rawAccountSignatureEntry `json:"accountSignature"`
}

// rawTransaction is the JSON-friendly view of a Transaction.
type rawTransaction struct {
	Stamp        int64                          `json:"stamp"`        // unix milliseconds
	Payer        string                         `json:"payer"`        // 0x-prefixed address, empty if nil
	Instructions []string                       `json:"instructions"` // list of hex-encoded postcard bytes
	TxSigs       []rawTransactionSignatureEntry `json:"txSigs"`
	TxHash       string                         `json:"txHash"` // hex-encoded tx hash
}

// serializeTx converts a Transaction to a JSON-friendly map for inspection.
// Returns nil if tx is nil.
func serializeTx(tx *lib.Transaction) *rawTransaction {
	if tx == nil {
		return nil
	}

	payer := ""
	if tx.Payer != nil {
		payer = "0x" + tx.Payer.ToHex()
	}

	instrs := make([]string, 0, len(tx.Instructions))
	for _, ix := range tx.Instructions {
		instrs = append(instrs, "0x"+hex.EncodeToString(ix))
	}

	sigs := make([]rawTransactionSignatureEntry, 0, len(tx.TxSigs))
	for _, ts := range tx.TxSigs {
		entry := rawTransactionSignatureEntry{
			Address: "0x" + ts.Address.ToHex(),
		}
		entry.AccountSignature.AuthBit = fmt.Sprintf("0x%016x", ts.AccountSignature.AuthBit.Raw())
		entry.AccountSignature.SigBit = fmt.Sprintf("0x%016x", ts.AccountSignature.SigBit.Raw())
		for _, sig := range ts.AccountSignature.Signatures {
			entry.AccountSignature.Signatures = append(entry.AccountSignature.Signatures, rawSignatureEntry{
				Type:  signatureTypeName(sig.Variant),
				Bytes: "0x" + hex.EncodeToString(sig.Bytes),
			})
		}
		if ts.AccountSignature.PubKey != nil {
			entry.AccountSignature.PubKey = "0x" + ts.AccountSignature.PubKey.ToHex()
		}
		sigs = append(sigs, entry)
	}

	txHash := tx.TxHash()
	return &rawTransaction{
		Stamp:        int64(tx.Stamp),
		Payer:        payer,
		Instructions: instrs,
		TxSigs:       sigs,
		TxHash:       "0x" + hex.EncodeToString(txHash[:]),
	}
}

// simulateAndReturn wraps SimulateTx to also return the built tx for raw inspection.
func simulateAndReturn(mc *milon.Client, tx *lib.Transaction, requestId lib.RequestID) (*milon.SimulateTxResult, *lib.Transaction, error) {
	result, err := mc.SimulateTx(tx, milon.WithRequestID(requestId))
	if err != nil {
		return nil, nil, err
	}
	return result, tx, nil
}

// submitAndReturn wraps SubmitTx to also return the built tx for raw inspection.
func submitAndReturn(mc *milon.Client, tx *lib.Transaction, requestId lib.RequestID) (*lib.Transaction, error) {
	if _, err := mc.SubmitTx(tx, milon.WithRequestID(requestId)); err != nil {
		return nil, err
	}
	return tx, nil
}

// validatePaymentModeFields validates payment-mode-specific fields before dispatch.
// For multi_signer: signers must not be empty.
// For split: payerAddress (or ownerAddress) is required; payerPrivateKey is required when requirePayerKey is true.
// For sponsored: payerAddress is required; payerPrivateKey is required when requirePayerKey is true.
// For unified_* write paths (requirePayerKey=true): payerPrivateKey is required
// （空私钥在 handler 层以 400 拦截并附配置账户 hint，而非落进 dispatch 的 500）。
func validatePaymentModeFields(paymentMode string, signers []types.SignerEntry, payerAddress, payerPrivateKey string, requirePayerKey bool) error {
	switch paymentMode {
	case PaymentModeMultiSigner:
		if len(signers) == 0 {
			return fmt.Errorf("signers cannot be empty")
		}
	case PaymentModeUnifiedPayerAll, PaymentModeUnifiedPayerOnlyGas, PaymentModeUnifiedDualSign:
		if requirePayerKey && payerPrivateKey == "" {
			return fmt.Errorf("payerPrivateKey is required for %s mode%s", paymentMode, configuredAccountHint)
		}
	case PaymentModeSplit:
		if payerAddress == "" {
			return fmt.Errorf("payerAddress (or ownerAddress) is required for split mode")
		}
		if requirePayerKey && payerPrivateKey == "" {
			return fmt.Errorf("payerPrivateKey is required for split mode%s", configuredAccountHint)
		}
	case PaymentModeSponsored:
		if payerAddress == "" {
			return fmt.Errorf("payer is required for sponsored mode")
		}
		if requirePayerKey && payerPrivateKey == "" {
			return fmt.Errorf("payerPrivateKey is required for sponsored mode%s", configuredAccountHint)
		}
	}
	return nil
}

// dispatchSimulate builds a simulated-signature transaction and runs it against the node's simulate endpoint.
// It selects the appropriate signing strategy based on paymentMode.
// Returns the simulate result and the built transaction (for raw inspection).
// simulateSecretKey 解析模拟请求里的私钥（2026-11-30 批一）。
//
// 模拟阶段私钥**只用于派生公钥/地址**，不参与签名上链。空串返回 nil（合法：
// contract_simulate 允许不带私钥）；非空但非法则报错——用户传了坏私钥应当
// 明确告知，而不是静默降级成「无私钥」再报一个误导性的「未上链」。
func simulateSecretKey(raw string) (crypto.SecretKeyer, error) {
	if raw == "" {
		return nil, nil
	}
	sk, err := types.ParseSecretKey(raw)
	if err != nil {
		return nil, fmt.Errorf("invalid privateKey: %w", err)
	}
	return sk, nil
}

func (h *ContractHandler) dispatchSimulate(mc *milon.Client, req *simulateContractRequest, requestId lib.RequestID) (*milon.SimulateTxResult, *lib.Transaction, error) {
	// Load IDL and encode the instruction wire once.
	pd, ok := mc.GetAllPd()[req.AppName]
	if !ok {
		return nil, nil, fmt.Errorf("failed to load IDL: app %q not found", req.AppName)
	}
	wire, err := encodeWithCoercion(pd, req.MethodName, req.Args)
	if err != nil {
		return nil, nil, fmt.Errorf("failed to encode instruction: %w", err)
	}
	instructions := []api.PackedInstruction{wire}

	// 2026-11-30 批一：解析各角色私钥（仅用于派生，签名仍走 AddSimulate*）。
	payerSk, err := simulateSecretKey(req.PayerPrivateKey)
	if err != nil {
		return nil, nil, err
	}
	ixSk, err := simulateSecretKey(req.IxPrivateKey)
	if err != nil {
		return nil, nil, fmt.Errorf("invalid ixPrivateKey: %w", err)
	}
	ownerSk, err := simulateSecretKey(req.OwnerPrivateKey)
	if err != nil {
		return nil, nil, fmt.Errorf("invalid ownerPrivateKey: %w", err)
	}

	switch req.PaymentMode {
	case PaymentModeUnifiedPayerAll:
		payerAddr, mode, err := h.parsePayerAndMode(mc, req.PayerAddress, req.SignatureMode, payerSk, req.KeyType)
		if err != nil {
			return nil, nil, err
		}
		builder := lib.NewTransactionBuilder(instructions).
			WithPayer(&payerAddr).
			AddSimulateIxAndPayerSig(payerAddr, 0, mode)
		tx, err := builder.Build()
		if err != nil {
			return nil, nil, fmt.Errorf("failed to create tx: %w", err)
		}
		if err := tx.ValidateWire(); err != nil {
			return nil, nil, fmt.Errorf("transaction validation failed: %w", err)
		}
		return simulateAndReturn(mc, tx, requestId)

	case PaymentModeUnifiedDualSign:
		payerAddr, payerMode, err := h.parsePayerAndMode(mc, req.PayerAddress, req.SignatureMode, payerSk, req.KeyType)
		if err != nil {
			return nil, nil, err
		}
		ixAddr, ixMode, err := h.parsePayerAndMode(mc, req.IxAddress, req.IxSignatureMode, ixSk, req.KeyType)
		if err != nil {
			return nil, nil, fmt.Errorf("invalid ix fields: %w", err)
		}
		builder := lib.NewTransactionBuilder(instructions).
			WithPayer(&payerAddr).
			AddSimulatePayerSig(payerAddr, payerMode).
			AddSimulateIxesSig(ixAddr, []uint8{0}, false, ixMode)
		tx, err := builder.Build()
		if err != nil {
			return nil, nil, fmt.Errorf("failed to create tx: %w", err)
		}
		if err := tx.ValidateWire(); err != nil {
			return nil, nil, fmt.Errorf("transaction validation failed: %w", err)
		}
		return simulateAndReturn(mc, tx, requestId)

	case PaymentModeUnifiedPayerOnlyGas:
		payerAddr, mode, err := h.parsePayerAndMode(mc, req.PayerAddress, req.SignatureMode, payerSk, req.KeyType)
		if err != nil {
			return nil, nil, err
		}
		builder := lib.NewTransactionBuilder(instructions).
			WithPayer(&payerAddr).
			AddSimulatePayerSig(payerAddr, mode)
		tx, err := builder.Build()
		if err != nil {
			return nil, nil, fmt.Errorf("failed to create tx: %w", err)
		}
		if err := tx.ValidateWire(); err != nil {
			return nil, nil, fmt.Errorf("transaction validation failed: %w", err)
		}
		return simulateAndReturn(mc, tx, requestId)

	case PaymentModeSplit:
		ownerAddrStr := req.OwnerAddress
		if ownerAddrStr == "" {
			ownerAddrStr = req.PayerAddress
		}
		// owner 私钥缺省取 payer 私钥（与 dispatchSubmit 的 split 分支一致）
		splitSk := ownerSk
		if splitSk == nil {
			splitSk = payerSk
		}
		ownerAddr, mode, err := h.parsePayerAndMode(mc, ownerAddrStr, req.SignatureMode, splitSk, req.KeyType)
		if err != nil {
			return nil, nil, err
		}
		builder := lib.NewTransactionBuilder(instructions).
			WithPayer(&ownerAddr).
			AddSimulateIxAndPayerSig(ownerAddr, 0, mode)
		tx, err := builder.Build()
		if err != nil {
			return nil, nil, fmt.Errorf("failed to create tx: %w", err)
		}
		if err := tx.ValidateWire(); err != nil {
			return nil, nil, fmt.Errorf("transaction validation failed: %w", err)
		}
		return simulateAndReturn(mc, tx, requestId)

	case PaymentModeMultiSigner:
		// 2026-11-30 批一自查修正：ParseSignerList 第二参是 requirePrivateKey
		// （是否**强制**要求私钥），不是"是否允许派生"。传 true 会拒绝
		// "不带私钥、只传 signatureMode" 的合法模拟用法，破坏免私钥试跑。
		// 保持 false：有私钥则自动派生，无私钥则要求显式 signatureMode。
		signerAddrs, signerSks, signerModes, err := types.ParseSignerList(req.Signers, false)
		if err != nil {
			return nil, nil, fmt.Errorf("invalid signers: %w", err)
		}
		_ = signerSks
		if err := normalizeSignerModes(mc, signerAddrs, signerModes); err != nil {
			return nil, nil, fmt.Errorf("invalid signers: %w", err)
		}

		var gasPayerAddr *crypto.Address
		var gasPayerMode lib.AccountSignatureMode
		if req.GasPayer != nil {
			gasSk, gerr := simulateSecretKey(req.GasPayer.PrivateKey)
			if gerr != nil {
				return nil, nil, fmt.Errorf("invalid gasPayer privateKey: %w", gerr)
			}
			addr, mode, err := h.parsePayerAndMode(mc, req.GasPayer.Address, req.GasPayer.SignatureMode, gasSk, req.GasPayer.KeyType)
			if err != nil {
				return nil, nil, fmt.Errorf("invalid gasPayer: %w", err)
			}
			gasPayerAddr = &addr
			gasPayerMode = mode
		}

		tx, err := h.buildMultiSignerSimulateTransaction(mc, req.AppName, req.MethodName, req.Args, signerAddrs, signerModes, gasPayerAddr, gasPayerMode)
		if err != nil {
			return nil, nil, err
		}

		return simulateAndReturn(mc, tx, requestId)

	case PaymentModeSponsored:
		if req.PayerAddress == "" {
			return nil, nil, fmt.Errorf("payer is required for sponsored mode")
		}
		payerAddr, mode, err := h.parsePayerAndMode(mc, req.PayerAddress, req.SignatureMode, payerSk, req.KeyType)
		if err != nil {
			return nil, nil, err
		}

		tx, err := h.buildSponsoredSimulateTransaction(mc, req.AppName, req.MethodName, req.Args, payerAddr, mode)
		if err != nil {
			return nil, nil, err
		}

		return simulateAndReturn(mc, tx, requestId)

	default:
		return nil, nil, fmt.Errorf("unsupported paymentMode: %s", req.PaymentMode)
	}
}

// parsePayerAndMode parses address + signatureMode JSON into the SDK types.
// 解析后会按账户链上状态自动修正签名模式（见 normalizeSignatureModeForAccount）。
// mc 来自请求级网络（middleware.ClientFrom），由 dispatch* 调用方传入。
//
// 宽容化（2026-10 AI 易用性）：sk 为该账户对应的私钥（无私钥场景如 simulate 传 nil）、
// keyType 为其曲线声明（空串缺省 secp256k1）。缺省补齐规则：
//   - 地址未传：从显式 signatureMode.publicKey 或私钥派生；
//   - signatureMode 未传或缺 publicKey：从私钥派生公钥模式（fndsa512 无法派生，
//     明确指引显式传公钥）；无私钥时账户已上链且唯一签名者 → 缺省签名者列表模式，
//     否则返回附示例的可自纠错误。
func (h *ContractHandler) parsePayerAndMode(mc *milon.Client, addrStr string, sigModeRaw json.RawMessage, sk crypto.SecretKeyer, keyType string) (crypto.Address, lib.AccountSignatureMode, error) {
	// 抗量子兜底：keyType 缺省且私钥为 1281 字节 FN-DSA-512 时自动识别为 fndsa512
	keyType = types.NormalizeKeyTypeForKey(sk, keyType)
	modeType, pkBase58, msIndex, err := types.ParseSignatureModeParts(sigModeRaw)
	if err != nil {
		return crypto.Address{}, nil, err
	}
	var explicitPK *crypto.PublicKey
	if pkBase58 != "" {
		explicitPK, err = types.ParsePublicKey(pkBase58)
		if err != nil {
			return crypto.Address{}, nil, fmt.Errorf("invalid signatureMode.publicKey: %w", err)
		}
	}

	// 地址：显式 > 公钥派生 > 私钥派生
	var addr crypto.Address
	if addrStr != "" {
		addr, err = types.ParseAddress(addrStr)
		if err != nil {
			return crypto.Address{}, nil, fmt.Errorf("invalid address: %w", err)
		}
	} else {
		switch {
		case explicitPK != nil:
			derived, derr := crypto.NewAddressFromPublicKey(explicitPK)
			if derr != nil {
				return crypto.Address{}, nil, fmt.Errorf("从 signatureMode.publicKey 派生地址失败: %w", derr)
			}
			addr = *derived
		case sk != nil:
			pk, derr := derivePublicKeyByType(sk, keyType)
			if derr != nil {
				// 2026-11-30 批一：fndsa512 无法派生时不能只说「无法派生」，
				// 要指出正确出路（显式传 publicKey），且不暗示「私钥可自动派生」。
				return crypto.Address{}, nil, fmt.Errorf(
					"地址缺省且无法从私钥派生（%w）；请显式传 payerAddress（account_generate 返回的地址），或传 signatureMode.publicKey 由服务端派生地址", derr)
			}
			derived, derr := crypto.NewAddressFromPublicKey(pk)
			if derr != nil {
				return crypto.Address{}, nil, fmt.Errorf("从私钥公钥派生地址失败: %w", derr)
			}
			addr = *derived
		default:
			// 2026-11-30 批一：原文案「或提供对应私钥由服务端自动派生」在
			// fndsa512 下是假话——私钥在，也派生不出来。改为如实说明两条路。
			return crypto.Address{}, nil, fmt.Errorf(
				"address is required: 请传 payerAddress；或传 payerPrivateKey + keyType（经典曲线 secp256k1/ed25519/bls12381 可派生，fndsa512 无法派生需改用 payerAddress）")
		}
	}

	// 模式：显式 > 私钥派生（fndsa512 走链上回查） > 链上签名者列表（无私钥场景）
	var mode lib.AccountSignatureMode
	switch {
	case modeType == "":
		if sk != nil {
			pk := explicitPK
			if pk == nil {
				// 2026-11-30 批一：fndsa512 无法从私钥派生，改走链上回查；
				// 回查不到时 deriveOrLookupPublicKey 给出可自纠错误。
				pk, err = deriveOrLookupPublicKey(mc, sk, keyType, addr)
				if err != nil {
					return crypto.Address{}, nil, err
				}
			}
			mode = lib.PubKeySignatureMode{PublicKey: *pk}
		} else {
			keys, onchain := listOnchainSigners(mc, addr)
			if !onchain {
				// 批一：补一次绕过缓存的直查，覆盖「刚领水刚上链」的 60s 窗口。
				keys, onchain = listOnchainSignersFresh(mc, addr)
			}
			if !onchain {
				return crypto.Address{}, nil, fmt.Errorf(
					"signatureMode is required: 账户 %s 链上查不到签名者（可能尚未上链），且本次请求未带私钥；请传 signatureMode，如 {\"type\":\"pubkey\",\"publicKey\":\"<base58公钥>\"}", addr)
			}
			mode, err = defaultSignersModeFor(addr, keys)
			if err != nil {
				return crypto.Address{}, nil, err
			}
		}
	case modeType == "pubkey":
		pk := explicitPK
		if pk == nil {
			if sk == nil {
				return crypto.Address{}, nil, fmt.Errorf(
					"signatureMode.publicKey is required: pubkey 模式必须携带公钥（本次请求无私钥可派生），如 {\"type\":\"pubkey\",\"publicKey\":\"<base58公钥>\"}")
			}
			pk, err = deriveOrLookupPublicKey(mc, sk, keyType, addr)
			if err != nil {
				return crypto.Address{}, nil, err
			}
		}
		mode = lib.PubKeySignatureMode{PublicKey: *pk}
	default: // "multisig"（ParseSignatureModeParts 已保证）
		msMode := lib.MultisigKeySignatureMode{Index: uint8(*msIndex)}
		if explicitPK != nil {
			msMode.PublicKey = *explicitPK
		} else if sk != nil {
			if pk, derr := deriveOrLookupPublicKey(mc, sk, keyType, addr); derr == nil {
				msMode.PublicKey = *pk
			}
		}
		mode = msMode
	}

	mode, err = normalizeSignatureModeForAccount(mc, addr, mode)
	if err != nil {
		return crypto.Address{}, nil, err
	}
	return addr, mode, nil
}

// mergeWaitInfo 在 wait=true 时同请求内等待交易确认，把 confirmed / waitError
// 并入响应（2026-10 AI 提速：写+确认 2 次调用并 1 次；等待失败不改变 200 语义——
// 交易已提交，与 faucet_claim 的处理一致）。timeoutSecs<=0 时缺省 60s。
func mergeWaitInfo(mc *milon.Client, data gin.H, txHash string, wait bool, timeoutSecs int) {
	if !wait {
		return
	}
	if timeoutSecs <= 0 {
		timeoutSecs = 60
	}
	_, err := mc.WaitForTransaction(txHash,
		milon.WithWaitPollTimeout(time.Duration(timeoutSecs)*time.Second),
		milon.WithWaitRequestID(lib.RequestID(time.Now().UnixMilli())))
	if err != nil {
		data["confirmed"] = false
		data["waitError"] = err.Error()
		data["tip"] = "交易已提交但等待确认失败：用 tx_track 查最终状态"
		return
	}
	data["confirmed"] = true
}

// keyTypeOrDefault 归一曲线名：空串缺省 secp256k1（全服务端约定：32 字节
// 经典私钥的曲线由调用方声明，无法从字节本身区分）。
func keyTypeOrDefault(keyType string) string {
	if keyType == "" {
		return "secp256k1"
	}
	return keyType
}

// defaultSignersModeFor 从链上签名者列表推导缺省签名模式（无私钥的 simulate 场景）：
// 唯一签名者 → 签名者列表模式使用链上 index；多签名者 → 要求显式指定（列出可选 index）。
func defaultSignersModeFor(addr crypto.Address, keys map[uint8]string) (lib.AccountSignatureMode, error) {
	switch {
	case len(keys) == 1:
		for index, key := range keys {
			pk, err := crypto.NewPublicKeyFromStringRelaxed(key)
			if err != nil {
				return nil, fmt.Errorf("账户 %s 的链上签名者公钥解析失败: %w", addr, err)
			}
			return lib.MultisigKeySignatureMode{Index: index, PublicKey: *pk}, nil
		}
		return nil, fmt.Errorf("账户 %s 无可用的链上签名者", addr)
	case len(keys) > 1:
		return nil, fmt.Errorf(
			"signatureMode is required: 账户 %s 有 %d 个链上签名者 %v，多签账户请显式传 {\"type\":\"multisig\",\"index\":N,\"publicKey\":\"<base58公钥>\"}", addr, len(keys), keys)
	default:
		return nil, fmt.Errorf("signatureMode is required: 账户 %s 无可用的链上签名者，请传 signatureMode 如 {\"type\":\"pubkey\",\"publicKey\":\"<base58公钥>\"}", addr)
	}
}

// ==================== 签名模式自动修正（链端错误 285 PubkeyModeForbidden） ====================
//
// 公钥模式（SigBit=0 且携带 PubKey）只在账户尚未在链上注册时被链端接受。账户一旦已有
// Account 资源（signers 列表），submit 会被 account 模块拒绝：
//
//	status 6: {Message:Account <addr> exists; pubkey mode not allowed}   // 错误码 285
//
// 因此这里在构建交易前先查一次账户的链上 signers 列表：
//   - 账户未上链            → 保持公钥模式（这正是首笔交易 / 隐式开户需要的）
//   - 已上链且公钥在列表中  → 升级为签名者列表模式 MultisigKeySignatureMode{Index: i}
//     （线格式 SigBit = 1<<i 且不携带公钥，链端按账户登记的 signers 列表验签）
//   - 已上链但公钥不在列表  → 直接返回明确错误，而不是让链端抛 285
//   - 查询失败              → 不修正、不阻断，交给链端判定
//
// 只缓存「已上链」这一正向结果（账户不会消失，缓存安全）；「未上链」不缓存，
// 避免刚注册（如刚领水）的账户被误判成公钥模式。

const onchainSignersTTL = 60 * time.Second

type onchainSigners struct {
	keys map[uint8]string
	at   time.Time
}

var (
	onchainSignersMu    sync.Mutex
	onchainSignersCache = map[string]onchainSigners{}
)

// listOnchainSigners 查询账户链上 signers 公钥（链上 index 到 base58 的映射）。
// 返回 ok=false 表示账户不存在或查询失败。
func listOnchainSigners(mc *milon.Client, addr crypto.Address) (map[uint8]string, bool) {
	return listOnchainSignersOpt(mc, addr, false)
}

// listOnchainSignersFresh 绕过缓存直查链上 signers（2026-11-30 批一）。
//
// 场景：刚领水（刚上链）的账户，在 onchainSignersTTL=60s 内可能被「未上链」
// 的判定挡住——这正是第三方评测遇到的时序。回查失败后调用本函数直查一次，
// 避免新上链账户被缓存误判。
func listOnchainSignersFresh(mc *milon.Client, addr crypto.Address) (map[uint8]string, bool) {
	return listOnchainSignersOpt(mc, addr, true)
}

func listOnchainSignersOpt(mc *milon.Client, addr crypto.Address, bypassCache bool) (map[uint8]string, bool) {
	cacheKey := string(addr.Bytes[:])

	if !bypassCache {
		onchainSignersMu.Lock()
		cached, hit := onchainSignersCache[cacheKey]
		onchainSignersMu.Unlock()
		if hit && time.Since(cached.at) < onchainSignersTTL {
			return cached.keys, len(cached.keys) > 0
		}
	}

	signers, err := mc.ListAccountSigners(&addr)
	if err != nil {
		return nil, false
	}
	keys := onchainSignerKeys(signers.Signers)
	if len(keys) == 0 {
		return nil, false
	}

	onchainSignersMu.Lock()
	onchainSignersCache[cacheKey] = onchainSigners{keys: keys, at: time.Now()}
	onchainSignersMu.Unlock()
	return keys, true
}

func onchainSignerKeys(signers []gen.AccountSignerInfo) map[uint8]string {
	keys := make(map[uint8]string, len(signers))
	for _, signer := range signers {
		if len(signer.Identity.Fields) != 1 {
			return nil
		}
		var raw []byte
		switch value := signer.Identity.Fields[0].(type) {
		case [32]byte:
			raw = value[:]
		case []byte:
			raw = value
		}
		if len(raw) == 0 || signer.Index > 63 || keys[signer.Index] != "" {
			return nil
		}
		keys[signer.Index] = (&crypto.PublicKey{Bytes: raw}).ToBase58()
	}
	return keys
}

// normalizeSignatureModeForAccount 按账户链上状态修正签名模式（见上方说明）。
// 调用方显式使用签名者列表模式 / multisig 模式时不做改动。
func normalizeSignatureModeForAccount(mc *milon.Client, addr crypto.Address, mode lib.AccountSignatureMode) (lib.AccountSignatureMode, error) {
	if mc == nil {
		return mode, nil
	}

	// 显式指定 multisig 时只做范围校验：给出比链端更清晰的报错，不改写调用方的选择
	if ms, ok := mode.(lib.MultisigKeySignatureMode); ok {
		if keys, onchain := listOnchainSigners(mc, addr); onchain && keys[ms.Index] == "" {
			return nil, fmt.Errorf("multisig index %d out of range: account %s has %d on-chain signer(s) %v",
				ms.Index, addr, len(keys), keys)
		}
		return mode, nil
	}

	pubMode, ok := mode.(lib.PubKeySignatureMode)
	if !ok || pubMode.SkipPubKey {
		// 已经是签名者列表模式（SkipPubKey）：尊重调用方的显式选择
		return mode, nil
	}

	keys, onchain := listOnchainSigners(mc, addr)
	if !onchain {
		// 账户尚未上链（或查询失败）：公钥模式正是链端此时需要的
		return mode, nil
	}

	pkBase58 := pubMode.PublicKey.ToBase58()
	for i, k := range keys {
		if k != pkBase58 {
			continue
		}
		if i > 63 {
			return nil, fmt.Errorf("signer index %d out of range (max 63) for account %s", i, addr)
		}
		return lib.MultisigKeySignatureMode{Index: i, PublicKey: pubMode.PublicKey}, nil
	}

	return nil, fmt.Errorf("publicKey %s is not in the on-chain signers list of account %s (signers: %v); "+
		"the account is registered on chain, so pubkey mode is rejected by the chain (error 285 PubkeyModeForbidden) — "+
		"check that signatureMode.publicKey matches the signing private key, or pass {\"type\":\"multisig\",\"index\":N} explicitly",
		pkBase58, addr, keys)
}

// normalizeSignerModes 对多签名者列表逐个按链上状态修正签名模式。
func normalizeSignerModes(mc *milon.Client, addrs []crypto.Address, modes []lib.AccountSignatureMode) error {
	for i := range modes {
		if modes[i] == nil {
			continue
		}
		fixed, err := normalizeSignatureModeForAccount(mc, addrs[i], modes[i])
		if err != nil {
			return fmt.Errorf("signers[%d]: %w", i, err)
		}
		modes[i] = fixed
	}
	return nil
}

// buildMultiSignerTransaction builds a transaction with multiple signers signing the same ix (bit0).
// If gasPayer is provided, it signs bit63 (gas) and all signers sign bit0.
// If gasPayer is nil, signers[0] signs bit63+bit0 (via AddIxAndPayerSig) and the rest sign bit0 only.
func (h *ContractHandler) buildMultiSignerTransaction(mc *milon.Client, appName, methodName string, args provider.Args, signerAddrs []crypto.Address, signerSks []crypto.SecretKeyer, signerModes []lib.AccountSignatureMode, gasPayerAddr *crypto.Address, gasPayerSk crypto.SecretKeyer, gasPayerMode lib.AccountSignatureMode) (*lib.Transaction, error) {
	pd, ok := mc.GetAllPd()[appName]
	if !ok {
		return nil, fmt.Errorf("failed to load IDL: app %q not found", appName)
	}

	wire, err := encodeWithCoercion(pd, methodName, args)
	if err != nil {
		return nil, fmt.Errorf("failed to encode instruction: %w", err)
	}

	builder := lib.NewTransactionBuilder([]api.PackedInstruction{wire})

	if gasPayerAddr != nil {
		// gasPayer signs bit63 only
		builder.WithPayer(gasPayerAddr).
			AddPayerSig(*gasPayerAddr, gasPayerSk, gasPayerMode)
		// All signers sign bit0
		for i := range signerAddrs {
			builder.AddIxesSig(signerAddrs[i], signerSks[i], []uint8{0}, false, signerModes[i])
		}
	} else {
		// No gasPayer: signers[0] signs bit63+bit0, rest sign bit0
		builder.WithPayer(&signerAddrs[0]).
			AddIxAndPayerSig(signerAddrs[0], signerSks[0], 0, signerModes[0])
		for i := 1; i < len(signerAddrs); i++ {
			builder.AddIxesSig(signerAddrs[i], signerSks[i], []uint8{0}, false, signerModes[i])
		}
	}

	tx, err := builder.Build()
	if err != nil {
		return nil, fmt.Errorf("failed to create tx: %w", err)
	}

	if err := tx.ValidateWire(); err != nil {
		return nil, fmt.Errorf("transaction validation failed: %w", err)
	}

	return tx, nil
}

// buildMultiSignerSimulateTransaction builds a simulated-signature transaction for multi_signer mode.
// Same as buildMultiSignerTransaction but uses AddSimulate* methods (no private keys needed).
func (h *ContractHandler) buildMultiSignerSimulateTransaction(mc *milon.Client, appName, methodName string, args provider.Args, signerAddrs []crypto.Address, signerModes []lib.AccountSignatureMode, gasPayerAddr *crypto.Address, gasPayerMode lib.AccountSignatureMode) (*lib.Transaction, error) {
	pd, ok := mc.GetAllPd()[appName]
	if !ok {
		return nil, fmt.Errorf("failed to load IDL: app %q not found", appName)
	}

	wire, err := encodeWithCoercion(pd, methodName, args)
	if err != nil {
		return nil, fmt.Errorf("failed to encode instruction: %w", err)
	}

	builder := lib.NewTransactionBuilder([]api.PackedInstruction{wire})

	if gasPayerAddr != nil {
		builder.WithPayer(gasPayerAddr).
			AddSimulatePayerSig(*gasPayerAddr, gasPayerMode)
		for i := range signerAddrs {
			builder.AddSimulateIxesSig(signerAddrs[i], []uint8{0}, false, signerModes[i])
		}
	} else {
		builder.WithPayer(&signerAddrs[0]).
			AddSimulateIxAndPayerSig(signerAddrs[0], 0, signerModes[0])
		for i := 1; i < len(signerAddrs); i++ {
			builder.AddSimulateIxesSig(signerAddrs[i], []uint8{0}, false, signerModes[i])
		}
	}

	tx, err := builder.Build()
	if err != nil {
		return nil, fmt.Errorf("failed to create tx: %w", err)
	}

	if err := tx.ValidateWire(); err != nil {
		return nil, fmt.Errorf("transaction validation failed: %w", err)
	}

	return tx, nil
}

// buildSponsoredTransaction builds a unified-mode transaction with sponsored ix validation.
// The payer signs bit63 (gas), and ix=0 is marked as sponsored (gas paid by sponsor pool).
func (h *ContractHandler) buildSponsoredTransaction(mc *milon.Client, appName, methodName string, args provider.Args, payerSk crypto.SecretKeyer, payerAddr crypto.Address, mode lib.AccountSignatureMode) (*lib.Transaction, error) {
	pd, ok := mc.GetAllPd()[appName]
	if !ok {
		return nil, fmt.Errorf("failed to load IDL: app %q not found", appName)
	}

	wire, err := encodeWithCoercion(pd, methodName, args)
	if err != nil {
		return nil, fmt.Errorf("failed to encode instruction: %w", err)
	}

	builder := lib.NewTransactionBuilder([]api.PackedInstruction{wire}).
		WithPayer(&payerAddr).
		AddPayerSig(payerAddr, payerSk, mode)

	tx, err := builder.Build()
	if err != nil {
		return nil, fmt.Errorf("failed to create tx: %w", err)
	}

	if err := tx.ValidateWireWith([]uint8{0}); err != nil {
		return nil, fmt.Errorf("transaction validation failed: %w", err)
	}

	return tx, nil
}

// buildSponsoredSimulateTransaction builds a simulated-signature sponsored transaction.
func (h *ContractHandler) buildSponsoredSimulateTransaction(mc *milon.Client, appName, methodName string, args provider.Args, payerAddr crypto.Address, mode lib.AccountSignatureMode) (*lib.Transaction, error) {
	pd, ok := mc.GetAllPd()[appName]
	if !ok {
		return nil, fmt.Errorf("failed to load IDL: app %q not found", appName)
	}

	wire, err := encodeWithCoercion(pd, methodName, args)
	if err != nil {
		return nil, fmt.Errorf("failed to encode instruction: %w", err)
	}

	builder := lib.NewTransactionBuilder([]api.PackedInstruction{wire}).
		WithPayer(&payerAddr).
		AddSimulatePayerSig(payerAddr, mode)

	tx, err := builder.Build()
	if err != nil {
		return nil, fmt.Errorf("failed to create tx: %w", err)
	}

	if err := tx.ValidateWireWith([]uint8{0}); err != nil {
		return nil, fmt.Errorf("transaction validation failed: %w", err)
	}

	return tx, nil
}

// writeContractRequest is the request body for POST /api/write.
type writeContractRequest struct {
	AppName         string          `json:"appName" binding:"required"`
	MethodName      string          `json:"methodName" binding:"required"`
	Args            provider.Args   `json:"args"`
	PaymentMode     string          `json:"paymentMode"`
	PayerPrivateKey string          `json:"payerPrivateKey"`
	PayerAddress    string          `json:"payerAddress"`
	SignatureMode   json.RawMessage `json:"signatureMode"`
	// Fields for unified_dual_sign mode (optional)
	IxAddress       string          `json:"ixAddress"`
	IxPrivateKey    string          `json:"ixPrivateKey"`
	IxSignatureMode json.RawMessage `json:"ixSignatureMode"`
	// Owner fields for split mode (optional)
	OwnerPrivateKey string `json:"ownerPrivateKey"`
	OwnerAddress    string `json:"ownerAddress"`
	// Fields for multi_signer mode (optional)
	Signers  []types.SignerEntry `json:"signers"`
	GasPayer *types.SignerEntry  `json:"gasPayer"`
	// KeyType 声明各私钥的曲线（secp256k1 缺省/ed25519/bls12381/fndsa512），
	// 仅在地址/签名模式缺省、需从私钥自动派生时使用（2026-10 AI 易用性）。
	KeyType string `json:"keyType,omitempty"`
	// Wait=true 时同请求内等待确认（2026-10 AI 提速：省一次 tx_track 往返），
	// 响应带 confirmed / waitError；WaitTimeoutSecs 缺省 60。
	Wait            bool `json:"wait,omitempty"`
	WaitTimeoutSecs int  `json:"waitTimeoutSecs,omitempty"`
}

// WriteContract handles POST /api/write
// It builds and submits a real signed transaction based on paymentMode.
func (h *ContractHandler) WriteContract(c *gin.Context) {
	var req writeContractRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		logParamError(c, "WriteContract", err)
		c.JSON(http.StatusBadRequest, types.ErrorResponse(types.ERR_INVALID_PARAMETER, "invalid request body", err.Error()))
		return
	}
	h.fillWriteContractRequest(c, &req) // 配置账户「地址即引用」回填（五类角色）
	// paymentMode 改为显式校验（shared struct 去掉 binding 以便专用端点缺省化）；
	// 通用端点契约不变：必须显式指定
	if req.PaymentMode == "" {
		logParamError(c, "WriteContract", fmt.Errorf("paymentMode is required"))
		c.JSON(http.StatusBadRequest, types.ErrorResponse(types.ERR_INVALID_PARAMETER,
			"paymentMode is required（unified_payer_all/unified_dual_sign/unified_payer_only_gas/split/multi_signer/sponsored）", nil))
		return
	}

	mc := middleware.ClientFrom(c)
	requestId := lib.RequestID(time.Now().UnixMilli())

	if req.Args == nil {
		req.Args = provider.Args{}
	}

	if err := validatePaymentModeFields(req.PaymentMode, req.Signers, req.PayerAddress, req.PayerPrivateKey, true); err != nil {
		logParamError(c, "WriteContract", err)
		c.JSON(http.StatusBadRequest, types.ErrorResponse(types.ERR_INVALID_PARAMETER, err.Error(), nil))
		return
	}

	txHash, tx, err := h.dispatchSubmit(mc, &req, requestId)
	if err != nil {
		logSDKError(c, "WriteContract", err)
		c.JSON(http.StatusInternalServerError, types.ErrorResponse(types.ERR_SDK_ERROR, "failed to write contract: "+withChainErrorHint(err.Error()), nil))
		return
	}

	logBusinessInfo(c, "WriteContract", "txHash", txHash, "appName", req.AppName, "methodName", req.MethodName)
	data := gin.H{"txHash": txHash, "rawTx": serializeTx(tx)}
	mergeWaitInfo(mc, data, txHash, req.Wait, req.WaitTimeoutSecs)
	c.JSON(http.StatusOK, types.SuccessResponse(data, "ok"))
}

// WriteContractMultiAgent handles POST /api/write/multi-agent
// Dedicated endpoint for unified_dual_sign mode (payer + ix are different accounts).
func (h *ContractHandler) WriteContractMultiAgent(c *gin.Context) {
	var req writeContractRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		logParamError(c, "WriteContractMultiAgent", err)
		c.JSON(http.StatusBadRequest, types.ErrorResponse(types.ERR_INVALID_PARAMETER, "invalid request body", err.Error()))
		return
	}
	h.fillWriteContractRequest(c, &req) // 配置账户「地址即引用」回填（payer/ix 双账户）

	// 端点本身已隐含模式：缺省自动填充，显式传错值仍被拒（2026-10 AI 易用性）
	if req.PaymentMode == "" {
		req.PaymentMode = PaymentModeUnifiedDualSign
	}
	if req.PaymentMode != PaymentModeUnifiedDualSign {
		err := fmt.Errorf("multi-agent endpoint requires paymentMode=unified_dual_sign")
		logParamError(c, "WriteContractMultiAgent", err)
		c.JSON(http.StatusBadRequest, types.ErrorResponse(types.ERR_INVALID_PARAMETER, "multi-agent endpoint requires paymentMode=unified_dual_sign", nil))
		return
	}

	mc := middleware.ClientFrom(c)
	requestId := lib.RequestID(time.Now().UnixMilli())

	if req.Args == nil {
		req.Args = provider.Args{}
	}

	txHash, tx, err := h.dispatchSubmit(mc, &req, requestId)
	if err != nil {
		logSDKError(c, "WriteContractMultiAgent", err)
		c.JSON(http.StatusInternalServerError, types.ErrorResponse(types.ERR_SDK_ERROR, "failed to write contract: "+withChainErrorHint(err.Error()), nil))
		return
	}

	logBusinessInfo(c, "WriteContractMultiAgent", "txHash", txHash, "appName", req.AppName, "methodName", req.MethodName)
	data := gin.H{"txHash": txHash, "rawTx": serializeTx(tx)}
	mergeWaitInfo(mc, data, txHash, req.Wait, req.WaitTimeoutSecs)
	c.JSON(http.StatusOK, types.SuccessResponse(data, "ok"))
}

// WriteContractMultisig handles POST /api/write/multisig
// Dedicated endpoint for split mode (owner pays gas + signs ix).
func (h *ContractHandler) WriteContractMultisig(c *gin.Context) {
	var req writeContractRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		logParamError(c, "WriteContractMultisig", err)
		c.JSON(http.StatusBadRequest, types.ErrorResponse(types.ERR_INVALID_PARAMETER, "invalid request body", err.Error()))
		return
	}
	h.fillWriteContractRequest(c, &req) // 配置账户「地址即引用」回填（owner/signers 角色）

	// 端点本身已隐含模式：缺省自动填充，显式传错值仍被拒（2026-10 AI 易用性）
	if req.PaymentMode == "" {
		req.PaymentMode = PaymentModeSplit
	}
	if req.PaymentMode != PaymentModeSplit {
		err := fmt.Errorf("multisig endpoint requires paymentMode=split")
		logParamError(c, "WriteContractMultisig", err)
		c.JSON(http.StatusBadRequest, types.ErrorResponse(types.ERR_INVALID_PARAMETER, "multisig endpoint requires paymentMode=split", nil))
		return
	}

	mc := middleware.ClientFrom(c)
	requestId := lib.RequestID(time.Now().UnixMilli())

	if req.Args == nil {
		req.Args = provider.Args{}
	}

	txHash, tx, err := h.dispatchSubmit(mc, &req, requestId)
	if err != nil {
		logSDKError(c, "WriteContractMultisig", err)
		c.JSON(http.StatusInternalServerError, types.ErrorResponse(types.ERR_SDK_ERROR, "failed to write contract: "+withChainErrorHint(err.Error()), nil))
		return
	}

	logBusinessInfo(c, "WriteContractMultisig", "txHash", txHash, "appName", req.AppName, "methodName", req.MethodName)
	data := gin.H{"txHash": txHash, "rawTx": serializeTx(tx)}
	mergeWaitInfo(mc, data, txHash, req.Wait, req.WaitTimeoutSecs)
	c.JSON(http.StatusOK, types.SuccessResponse(data, "ok"))
}

// fillWriteContractRequest 「地址即引用」：按配置账户回填 write 请求五类角色。
// 回填结果仅在本请求同步消费，不跨 goroutine 持有任何账户指针。
func (h *ContractHandler) fillWriteContractRequest(c *gin.Context, req *writeContractRequest) {
	roles := []accountRole{
		{Addr: &req.PayerAddress, Priv: &req.PayerPrivateKey, SigMode: &req.SignatureMode, KeyType: &req.KeyType},
		{Addr: &req.IxAddress, Priv: &req.IxPrivateKey, SigMode: &req.IxSignatureMode, KeyType: &req.KeyType},
		{Addr: &req.OwnerAddress, Priv: &req.OwnerPrivateKey, KeyType: &req.KeyType},
	}
	for i := range req.Signers {
		s := &req.Signers[i]
		roles = append(roles, accountRole{Addr: &s.Address, Priv: &s.PrivateKey, SigMode: &s.SignatureMode, KeyType: &s.KeyType})
	}
	if req.GasPayer != nil {
		g := req.GasPayer
		roles = append(roles, accountRole{Addr: &g.Address, Priv: &g.PrivateKey, SigMode: &g.SignatureMode, KeyType: &g.KeyType})
	}
	fillFromConfiguredAccounts(c, roles...)
}

// fillMultiContractRequest multi 端点（write/multi 与 simulate/multi 共用请求体）。
func (h *ContractHandler) fillMultiContractRequest(c *gin.Context, req *multiContractRequest) {
	roles := []accountRole{
		{Addr: &req.PayerAddress, Priv: &req.PayerPrivateKey, SigMode: &req.SignatureMode, KeyType: &req.KeyType},
		{Addr: &req.IxAddress, Priv: &req.IxPrivateKey, SigMode: &req.IxSignatureMode, KeyType: &req.KeyType},
		{Addr: &req.OwnerAddress, Priv: &req.OwnerPrivateKey, KeyType: &req.KeyType},
	}
	for i := range req.Signers {
		s := &req.Signers[i]
		roles = append(roles, accountRole{Addr: &s.Address, Priv: &s.PrivateKey, SigMode: &s.SignatureMode, KeyType: &s.KeyType})
	}
	if req.GasPayer != nil {
		g := req.GasPayer
		roles = append(roles, accountRole{Addr: &g.Address, Priv: &g.PrivateKey, SigMode: &g.SignatureMode, KeyType: &g.KeyType})
	}
	fillFromConfiguredAccounts(c, roles...)
}

// fillSimulateRequest simulate 单笔：无私钥字段，回填仅注入签名模式（离线账户
// 原本要求显式 signatureMode，配置账户注入 pubkey 模式后纯地址可模拟）。
func (h *ContractHandler) fillSimulateRequest(c *gin.Context, req *simulateContractRequest) {
	roles := []accountRole{
		{Addr: &req.PayerAddress, SigMode: &req.SignatureMode, KeyType: &req.KeyType},
		{Addr: &req.IxAddress, SigMode: &req.IxSignatureMode, KeyType: &req.KeyType},
		{Addr: &req.OwnerAddress, KeyType: &req.KeyType},
	}
	for i := range req.Signers {
		s := &req.Signers[i]
		roles = append(roles, accountRole{Addr: &s.Address, SigMode: &s.SignatureMode, KeyType: &s.KeyType})
	}
	if req.GasPayer != nil {
		g := req.GasPayer
		roles = append(roles, accountRole{Addr: &g.Address, SigMode: &g.SignatureMode, KeyType: &g.KeyType})
	}
	fillFromConfiguredAccounts(c, roles...)
}

// toSimulateRequest 把写请求转成模拟请求（2026-11-30 批一）。
//
// 关键：**各角色私钥必须一并带上**。模拟阶段不签名上链，但需要私钥派生
// 公钥/地址；此前这里只转地址与签名模式，私钥被丢弃，导致模拟阶段 sk=nil，
// 进而报出「或提供对应私钥由服务端自动派生」这种与请求事实相反的错
// （第三方评测实测：传了私钥却说没私钥，三次才调通）。
//
// Signers 需深拷贝：模拟请求与写请求共享同一 []SignerEntry 会带来别名风险
// （后续任何一侧的原地修改都会串味）。
func toSimulateRequest(req *writeContractRequest) *simulateContractRequest {
	sim := &simulateContractRequest{
		AppName:         req.AppName,
		MethodName:      req.MethodName,
		Args:            req.Args,
		PaymentMode:     req.PaymentMode,
		PayerAddress:    req.PayerAddress,
		SignatureMode:   req.SignatureMode,
		PayerPrivateKey: req.PayerPrivateKey,
		IxAddress:       req.IxAddress,
		IxPrivateKey:    req.IxPrivateKey,
		IxSignatureMode: req.IxSignatureMode,
		OwnerAddress:    req.OwnerAddress,
		OwnerPrivateKey: req.OwnerPrivateKey,
		KeyType:         req.KeyType,
	}
	if len(req.Signers) > 0 {
		sim.Signers = make([]types.SignerEntry, len(req.Signers))
		copy(sim.Signers, req.Signers)
	}
	if req.GasPayer != nil {
		gp := *req.GasPayer
		sim.GasPayer = &gp
	}
	return sim
}

// dispatchSubmit builds a fully-signed transaction based on paymentMode, submits it,
// and returns the hex-encoded transaction hash along with the built transaction (for raw inspection).
func (h *ContractHandler) dispatchSubmit(mc *milon.Client, req *writeContractRequest, requestId lib.RequestID) (string, *lib.Transaction, error) {
	// Load IDL and encode the instruction wire once.
	pd, ok := mc.GetAllPd()[req.AppName]
	if !ok {
		return "", nil, fmt.Errorf("failed to load IDL: app %q not found", req.AppName)
	}
	wire, err := encodeWithCoercion(pd, req.MethodName, req.Args)
	if err != nil {
		return "", nil, fmt.Errorf("failed to encode instruction: %w", err)
	}
	instructions := []api.PackedInstruction{wire}

	buildTx := func(build func() (*lib.Transaction, error)) (*lib.Transaction, error) {
		tx, err := build()
		if err != nil {
			return nil, err
		}
		if _, err := mc.SubmitTx(tx, milon.WithRequestID(requestId)); err != nil {
			return nil, err
		}
		return tx, nil
	}

	switch req.PaymentMode {
	case PaymentModeUnifiedPayerAll:
		if req.PayerPrivateKey == "" {
			return "", nil, fmt.Errorf("payerPrivateKey is required for unified_payer_all mode%s", configuredAccountHint)
		}
		payerSk, err := types.ParseSecretKey(req.PayerPrivateKey)
		if err != nil {
			return "", nil, fmt.Errorf("invalid payerPrivateKey: %w", err)
		}
		payerAddr, mode, err := h.parsePayerAndMode(mc, req.PayerAddress, req.SignatureMode, payerSk, req.KeyType)
		if err != nil {
			return "", nil, err
		}
		tx, err := buildTx(func() (*lib.Transaction, error) {
			tx, err := lib.NewTransactionBuilder(instructions).
				WithPayer(&payerAddr).
				AddIxAndPayerSig(payerAddr, payerSk, 0, mode).
				Build()
			if err != nil {
				return nil, fmt.Errorf("failed to create tx: %w", err)
			}
			return tx, nil
		})
		if err != nil {
			return "", nil, err
		}
		return txHashHex(tx), tx, nil

	case PaymentModeUnifiedDualSign:
		if req.PayerPrivateKey == "" {
			return "", nil, fmt.Errorf("payerPrivateKey is required for unified_dual_sign mode%s", configuredAccountHint)
		}
		payerSk, err := types.ParseSecretKey(req.PayerPrivateKey)
		if err != nil {
			return "", nil, fmt.Errorf("invalid payerPrivateKey: %w", err)
		}
		payerAddr, payerMode, err := h.parsePayerAndMode(mc, req.PayerAddress, req.SignatureMode, payerSk, req.KeyType)
		if err != nil {
			return "", nil, err
		}
		if req.IxPrivateKey == "" {
			return "", nil, fmt.Errorf("ixPrivateKey is required for unified_dual_sign mode%s", configuredAccountHint)
		}
		ixSk, err := types.ParseSecretKey(req.IxPrivateKey)
		if err != nil {
			return "", nil, fmt.Errorf("invalid ixPrivateKey: %w", err)
		}
		ixAddr, ixMode, err := h.parsePayerAndMode(mc, req.IxAddress, req.IxSignatureMode, ixSk, req.KeyType)
		if err != nil {
			return "", nil, fmt.Errorf("invalid ix fields: %w", err)
		}
		tx, err := buildTx(func() (*lib.Transaction, error) {
			tx, err := lib.NewTransactionBuilder(instructions).
				WithPayer(&payerAddr).
				AddPayerSig(payerAddr, payerSk, payerMode).
				AddIxesSig(ixAddr, ixSk, []uint8{0}, false, ixMode).
				Build()
			if err != nil {
				return nil, fmt.Errorf("failed to create tx: %w", err)
			}
			return tx, nil
		})
		if err != nil {
			return "", nil, err
		}
		return txHashHex(tx), tx, nil

	case PaymentModeUnifiedPayerOnlyGas:
		if req.PayerPrivateKey == "" {
			return "", nil, fmt.Errorf("payerPrivateKey is required for unified_payer_only_gas mode%s", configuredAccountHint)
		}
		payerSk, err := types.ParseSecretKey(req.PayerPrivateKey)
		if err != nil {
			return "", nil, fmt.Errorf("invalid payerPrivateKey: %w", err)
		}
		payerAddr, mode, err := h.parsePayerAndMode(mc, req.PayerAddress, req.SignatureMode, payerSk, req.KeyType)
		if err != nil {
			return "", nil, err
		}
		tx, err := buildTx(func() (*lib.Transaction, error) {
			tx, err := lib.NewTransactionBuilder(instructions).
				WithPayer(&payerAddr).
				AddPayerSig(payerAddr, payerSk, mode).
				Build()
			if err != nil {
				return nil, fmt.Errorf("failed to create tx: %w", err)
			}
			return tx, nil
		})
		if err != nil {
			return "", nil, err
		}
		return txHashHex(tx), tx, nil

	case PaymentModeSplit:
		ownerSkStr := req.OwnerPrivateKey
		if ownerSkStr == "" {
			ownerSkStr = req.PayerPrivateKey
		}
		if ownerSkStr == "" {
			return "", nil, fmt.Errorf("ownerPrivateKey (or payerPrivateKey) is required for split mode%s", configuredAccountHint)
		}
		ownerSk, err := types.ParseSecretKey(ownerSkStr)
		if err != nil {
			return "", nil, fmt.Errorf("invalid ownerPrivateKey: %w", err)
		}
		ownerAddrStr := req.OwnerAddress
		if ownerAddrStr == "" {
			ownerAddrStr = req.PayerAddress
		}
		ownerAddr, mode, err := h.parsePayerAndMode(mc, ownerAddrStr, req.SignatureMode, ownerSk, req.KeyType)
		if err != nil {
			return "", nil, err
		}
		tx, err := buildTx(func() (*lib.Transaction, error) {
			tx, err := lib.NewTransactionBuilder(instructions).
				WithPayer(&ownerAddr).
				AddIxAndPayerSig(ownerAddr, ownerSk, 0, mode).
				Build()
			if err != nil {
				return nil, fmt.Errorf("failed to create tx: %w", err)
			}
			return tx, nil
		})
		if err != nil {
			return "", nil, err
		}
		return txHashHex(tx), tx, nil

	case PaymentModeMultiSigner:
		signerAddrs, signerSks, signerModes, err := types.ParseSignerList(req.Signers, true)
		if err != nil {
			return "", nil, fmt.Errorf("invalid signers: %w", err)
		}
		if err := normalizeSignerModes(mc, signerAddrs, signerModes); err != nil {
			return "", nil, fmt.Errorf("invalid signers: %w", err)
		}

		var gasPayerAddr *crypto.Address
		var gasPayerSk crypto.SecretKeyer
		var gasPayerMode lib.AccountSignatureMode
		if req.GasPayer != nil {
			gasSk, err := types.ParseSecretKey(req.GasPayer.PrivateKey)
			if err != nil {
				return "", nil, fmt.Errorf("invalid gasPayer privateKey: %w", err)
			}
			addr, mode, err := h.parsePayerAndMode(mc, req.GasPayer.Address, req.GasPayer.SignatureMode, gasSk, req.GasPayer.KeyType)
			if err != nil {
				return "", nil, fmt.Errorf("invalid gasPayer: %w", err)
			}
			gasPayerAddr = &addr
			gasPayerSk = gasSk
			gasPayerMode = mode
		}

		tx, err := h.buildMultiSignerTransaction(mc, req.AppName, req.MethodName, req.Args, signerAddrs, signerSks, signerModes, gasPayerAddr, gasPayerSk, gasPayerMode)
		if err != nil {
			return "", nil, err
		}

		if _, err := mc.SubmitTx(tx, milon.WithRequestID(requestId)); err != nil {
			return "", nil, err
		}
		return txHashHex(tx), tx, nil

	case PaymentModeSponsored:
		if req.PayerAddress == "" {
			return "", nil, fmt.Errorf("payer is required for sponsored mode")
		}
		if req.PayerPrivateKey == "" {
			return "", nil, fmt.Errorf("payerPrivateKey is required for sponsored mode%s", configuredAccountHint)
		}
		payerSk, err := types.ParseSecretKey(req.PayerPrivateKey)
		if err != nil {
			return "", nil, fmt.Errorf("invalid payerPrivateKey: %w", err)
		}
		payerAddr, mode, err := h.parsePayerAndMode(mc, req.PayerAddress, req.SignatureMode, payerSk, req.KeyType)
		if err != nil {
			return "", nil, err
		}

		tx, err := h.buildSponsoredTransaction(mc, req.AppName, req.MethodName, req.Args, payerSk, payerAddr, mode)
		if err != nil {
			return "", nil, err
		}

		if _, err := mc.SubmitTx(tx, milon.WithRequestID(requestId)); err != nil {
			return "", nil, err
		}
		return txHashHex(tx), tx, nil

	default:
		return "", nil, fmt.Errorf("unsupported paymentMode: %s", req.PaymentMode)
	}
}

// ==================== 多指令打包（multi-instruction）====================
// 与单指令 write/simulate 的唯一区别：instructions 是数组，
// 每条指令分别 Encode 为 PackedInstruction，再一起塞进
// lib.NewTransactionBuilder，打包成单笔交易原子上链（参考 multi_ix_demo）。

// multiInstructionItem 描述一条待打包的指令（app 方法 + 参数）。
type multiInstructionItem struct {
	AppName    string        `json:"appName" binding:"required"`
	MethodName string        `json:"methodName" binding:"required"`
	Args       provider.Args `json:"args"`
}

// multiContractRequest 是 POST /api/write/multi 与 /api/simulate/multi 的请求体。
type multiContractRequest struct {
	Instructions []multiInstructionItem `json:"instructions" binding:"required"`
	PaymentMode  string                 `json:"paymentMode" binding:"required"`
	// KeyType 声明私钥曲线（缺省 secp256k1），自动派生地址/签名模式时使用。
	KeyType string `json:"keyType,omitempty"`
	// Wait=true 时同请求内等待确认，响应带 confirmed / waitError（AI 提速）。
	Wait            bool `json:"wait,omitempty"`
	WaitTimeoutSecs int  `json:"waitTimeoutSecs,omitempty"`
	// unified_payer_all / unified_payer_only_gas / sponsored：payer 账户
	PayerPrivateKey string          `json:"payerPrivateKey"`
	PayerAddress    string          `json:"payerAddress"`
	SignatureMode   json.RawMessage `json:"signatureMode"`
	// unified_dual_sign：ix 执行账户（签所有指令）
	IxAddress       string          `json:"ixAddress"`
	IxPrivateKey    string          `json:"ixPrivateKey"`
	IxSignatureMode json.RawMessage `json:"ixSignatureMode"`
	// split：owner 账户（可选，缺省取 PayerAddress）
	OwnerPrivateKey string `json:"ownerPrivateKey"`
	OwnerAddress    string `json:"ownerAddress"`
	// multi_signer：多个签名账户
	Signers  []types.SignerEntry `json:"signers"`
	GasPayer *types.SignerEntry  `json:"gasPayer"`
}

// encodeMultiInstructions 将多条指令分别编码为 PackedInstruction，下标即指令序号。
func (h *ContractHandler) encodeMultiInstructions(mc *milon.Client, items []multiInstructionItem) ([]api.PackedInstruction, error) {
	if len(items) == 0 {
		return nil, fmt.Errorf("instructions cannot be empty")
	}
	wires := make([]api.PackedInstruction, 0, len(items))
	for i, ix := range items {
		if ix.Args == nil {
			ix.Args = provider.Args{}
		}
		pd, ok := mc.GetAllPd()[ix.AppName]
		if !ok {
			return nil, fmt.Errorf("failed to load IDL: app %q not found (instruction %d)", ix.AppName, i)
		}
		wire, err := encodeWithCoercion(pd, ix.MethodName, ix.Args)
		if err != nil {
			return nil, fmt.Errorf("failed to encode instruction %d (%s.%s): %w", i, ix.AppName, ix.MethodName, err)
		}
		wires = append(wires, wire)
	}
	return wires, nil
}

// allIxIndices 返回 [0, 1, ..., n-1]，即全部指令的下标集合，供签名时声明授权范围。
func allIxIndices(n int) []uint8 {
	idx := make([]uint8, n)
	for i := range idx {
		idx[i] = uint8(i)
	}
	return idx
}

// SimulateContractMulti 处理 POST /api/simulate/multi。
// 一次请求携带多条指令，打包成单笔交易做链上模拟（dry-run），不消耗 gas。
func (h *ContractHandler) SimulateContractMulti(c *gin.Context) {
	var req multiContractRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		logParamError(c, "SimulateContractMulti", err)
		c.JSON(http.StatusBadRequest, types.ErrorResponse(types.ERR_INVALID_PARAMETER, "invalid request body", err.Error()))
		return
	}
	h.fillMultiContractRequest(c, &req) // 配置账户「地址即引用」回填（签名模式注入）

	mc := middleware.ClientFrom(c)
	requestId := lib.RequestID(time.Now().UnixMilli())

	if err := validatePaymentModeFields(req.PaymentMode, req.Signers, req.PayerAddress, "", false); err != nil {
		logParamError(c, "SimulateContractMulti", err)
		c.JSON(http.StatusBadRequest, types.ErrorResponse(types.ERR_INVALID_PARAMETER, err.Error(), nil))
		return
	}

	result, tx, err := h.dispatchSimulateMulti(mc, &req, requestId)
	if err != nil {
		logSDKError(c, "SimulateContractMulti", err)
		c.JSON(http.StatusInternalServerError, types.ErrorResponse(types.ERR_SDK_ERROR, "failed to simulate multi contract: "+withChainErrorHint(err.Error()), nil))
		return
	}

	c.JSON(http.StatusOK, types.SuccessResponse(gin.H{
		"receipt": result.BodySimulateReceipt,
		"rawTx":   serializeTx(tx),
	}, "ok"))
}

// dispatchSimulateMulti 根据 paymentMode 构建多指令模拟签名交易并执行 simulate。
func (h *ContractHandler) dispatchSimulateMulti(mc *milon.Client, req *multiContractRequest, requestId lib.RequestID) (*milon.SimulateTxResult, *lib.Transaction, error) {
	instructions, err := h.encodeMultiInstructions(mc, req.Instructions)
	if err != nil {
		return nil, nil, err
	}
	allIdx := allIxIndices(len(instructions))

	// 统一入口：Build -> ValidateWire -> SimulateTx
	build := func(tx *lib.Transaction, err error) (*milon.SimulateTxResult, *lib.Transaction, error) {
		if err != nil {
			return nil, nil, err
		}
		if err := tx.ValidateWire(); err != nil {
			return nil, nil, fmt.Errorf("transaction validation failed: %w", err)
		}
		return simulateAndReturn(mc, tx, requestId)
	}

	switch req.PaymentMode {
	case PaymentModeUnifiedPayerAll:
		// payer 签全部指令 + gas（bit63）
		payerSk, err := simulateSecretKey(req.PayerPrivateKey)
		if err != nil {
			return nil, nil, err
		}
		payerAddr, mode, err := h.parsePayerAndMode(mc, req.PayerAddress, req.SignatureMode, payerSk, req.KeyType)
		if err != nil {
			return nil, nil, err
		}
		return build(lib.NewTransactionBuilder(instructions).
			WithPayer(&payerAddr).
			AddSimulateIxesSig(payerAddr, allIdx, true, mode).
			Build())

	case PaymentModeUnifiedDualSign:
		// payer 只签 gas，ix 账户签全部指令
		payerSk, err := simulateSecretKey(req.PayerPrivateKey)
		if err != nil {
			return nil, nil, err
		}
		ixSk, err := simulateSecretKey(req.IxPrivateKey)
		if err != nil {
			return nil, nil, fmt.Errorf("invalid ixPrivateKey: %w", err)
		}
		payerAddr, payerMode, err := h.parsePayerAndMode(mc, req.PayerAddress, req.SignatureMode, payerSk, req.KeyType)
		if err != nil {
			return nil, nil, err
		}
		ixAddr, ixMode, err := h.parsePayerAndMode(mc, req.IxAddress, req.IxSignatureMode, ixSk, req.KeyType)
		if err != nil {
			return nil, nil, fmt.Errorf("invalid ix fields: %w", err)
		}
		return build(lib.NewTransactionBuilder(instructions).
			WithPayer(&payerAddr).
			AddSimulatePayerSig(payerAddr, payerMode).
			AddSimulateIxesSig(ixAddr, allIdx, false, ixMode).
			Build())

	case PaymentModeUnifiedPayerOnlyGas:
		// payer 只签 gas（指令无签名要求）
		payerSk, err := simulateSecretKey(req.PayerPrivateKey)
		if err != nil {
			return nil, nil, err
		}
		payerAddr, mode, err := h.parsePayerAndMode(mc, req.PayerAddress, req.SignatureMode, payerSk, req.KeyType)
		if err != nil {
			return nil, nil, err
		}
		return build(lib.NewTransactionBuilder(instructions).
			WithPayer(&payerAddr).
			AddSimulatePayerSig(payerAddr, mode).
			Build())

	case PaymentModeSplit:
		// owner 签全部指令 + gas
		ownerAddrStr := req.OwnerAddress
		if ownerAddrStr == "" {
			ownerAddrStr = req.PayerAddress
		}
		ownerSk, err := simulateSecretKey(req.OwnerPrivateKey)
		if err != nil {
			return nil, nil, fmt.Errorf("invalid ownerPrivateKey: %w", err)
		}
		if ownerSk == nil {
			if ownerSk, err = simulateSecretKey(req.PayerPrivateKey); err != nil {
				return nil, nil, err
			}
		}
		ownerAddr, mode, err := h.parsePayerAndMode(mc, ownerAddrStr, req.SignatureMode, ownerSk, req.KeyType)
		if err != nil {
			return nil, nil, err
		}
		return build(lib.NewTransactionBuilder(instructions).
			WithPayer(&ownerAddr).
			AddSimulateIxesSig(ownerAddr, allIdx, true, mode).
			Build())

	case PaymentModeMultiSigner:
		// 同上：requirePrivateKey=false，保留"无私钥 + 显式 signatureMode"的模拟用法。
		signerAddrs, _, signerModes, err := types.ParseSignerList(req.Signers, false)
		if err != nil {
			return nil, nil, fmt.Errorf("invalid signers: %w", err)
		}
		if err := normalizeSignerModes(mc, signerAddrs, signerModes); err != nil {
			return nil, nil, fmt.Errorf("invalid signers: %w", err)
		}
		builder := lib.NewTransactionBuilder(instructions)
		if req.GasPayer != nil {
			gasSk, gerr := simulateSecretKey(req.GasPayer.PrivateKey)
			if gerr != nil {
				return nil, nil, fmt.Errorf("invalid gasPayer privateKey: %w", gerr)
			}
			gasAddr, gasMode, err := h.parsePayerAndMode(mc, req.GasPayer.Address, req.GasPayer.SignatureMode, gasSk, req.GasPayer.KeyType)
			if err != nil {
				return nil, nil, fmt.Errorf("invalid gasPayer: %w", err)
			}
			builder.WithPayer(&gasAddr).
				AddSimulatePayerSig(gasAddr, gasMode)
			for i := range signerAddrs {
				builder.AddSimulateIxesSig(signerAddrs[i], allIdx, false, signerModes[i])
			}
		} else {
			// 无 gasPayer：signers[0] 签全部指令 + gas，其余签全部指令
			builder.WithPayer(&signerAddrs[0]).
				AddSimulateIxesSig(signerAddrs[0], allIdx, true, signerModes[0])
			for i := 1; i < len(signerAddrs); i++ {
				builder.AddSimulateIxesSig(signerAddrs[i], allIdx, false, signerModes[i])
			}
		}
		return build(builder.Build())

	case PaymentModeSponsored:
		// payer 只签 gas，全部指令由 sponsor 池代付
		if req.PayerAddress == "" {
			return nil, nil, fmt.Errorf("payer is required for sponsored mode")
		}
		payerSk, err := simulateSecretKey(req.PayerPrivateKey)
		if err != nil {
			return nil, nil, err
		}
		payerAddr, mode, err := h.parsePayerAndMode(mc, req.PayerAddress, req.SignatureMode, payerSk, req.KeyType)
		if err != nil {
			return nil, nil, err
		}
		tx, err := lib.NewTransactionBuilder(instructions).
			WithPayer(&payerAddr).
			AddSimulatePayerSig(payerAddr, mode).
			Build()
		if err != nil {
			return nil, nil, err
		}
		if err := tx.ValidateWireWith(allIdx); err != nil {
			return nil, nil, fmt.Errorf("transaction validation failed: %w", err)
		}
		return simulateAndReturn(mc, tx, requestId)

	default:
		return nil, nil, fmt.Errorf("unsupported paymentMode: %s", req.PaymentMode)
	}
}

// WriteContractMulti 处理 POST /api/write/multi。
// 一次请求携带多条指令，打包成单笔交易签名后提交上链（原子执行，全部成功或全部失败）。
func (h *ContractHandler) WriteContractMulti(c *gin.Context) {
	var req multiContractRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		logParamError(c, "WriteContractMulti", err)
		c.JSON(http.StatusBadRequest, types.ErrorResponse(types.ERR_INVALID_PARAMETER, "invalid request body", err.Error()))
		return
	}
	h.fillMultiContractRequest(c, &req) // 配置账户「地址即引用」回填（五类角色）

	mc := middleware.ClientFrom(c)
	requestId := lib.RequestID(time.Now().UnixMilli())

	if err := validatePaymentModeFields(req.PaymentMode, req.Signers, req.PayerAddress, req.PayerPrivateKey, true); err != nil {
		logParamError(c, "WriteContractMulti", err)
		c.JSON(http.StatusBadRequest, types.ErrorResponse(types.ERR_INVALID_PARAMETER, err.Error(), nil))
		return
	}

	txHash, tx, err := h.dispatchSubmitMulti(mc, &req, requestId)
	if err != nil {
		logSDKError(c, "WriteContractMulti", err)
		c.JSON(http.StatusInternalServerError, types.ErrorResponse(types.ERR_SDK_ERROR, "failed to write multi contract: "+err.Error(), nil))
		return
	}

	logBusinessInfo(c, "WriteContractMulti", "txHash", txHash, "instructionCount", len(req.Instructions))
	data := gin.H{"txHash": txHash, "rawTx": serializeTx(tx)}
	mergeWaitInfo(mc, data, txHash, req.Wait, req.WaitTimeoutSecs)
	c.JSON(http.StatusOK, types.SuccessResponse(data, "ok"))
}

// dispatchSubmitMulti 构建多指令签名交易并提交上链，返回交易哈希。
func (h *ContractHandler) dispatchSubmitMulti(mc *milon.Client, req *multiContractRequest, requestId lib.RequestID) (string, *lib.Transaction, error) {
	instructions, err := h.encodeMultiInstructions(mc, req.Instructions)
	if err != nil {
		return "", nil, err
	}
	allIdx := allIxIndices(len(instructions))

	buildTx := func(build func() (*lib.Transaction, error)) (*lib.Transaction, error) {
		tx, err := build()
		if err != nil {
			return nil, err
		}
		if _, err := mc.SubmitTx(tx, milon.WithRequestID(requestId)); err != nil {
			return nil, err
		}
		return tx, nil
	}

	switch req.PaymentMode {
	case PaymentModeUnifiedPayerAll:
		// payer 签全部指令 + gas（bit63）
		if req.PayerPrivateKey == "" {
			return "", nil, fmt.Errorf("payerPrivateKey is required for unified_payer_all mode%s", configuredAccountHint)
		}
		payerSk, err := types.ParseSecretKey(req.PayerPrivateKey)
		if err != nil {
			return "", nil, fmt.Errorf("invalid payerPrivateKey: %w", err)
		}
		payerAddr, mode, err := h.parsePayerAndMode(mc, req.PayerAddress, req.SignatureMode, payerSk, req.KeyType)
		if err != nil {
			return "", nil, err
		}
		tx, err := buildTx(func() (*lib.Transaction, error) {
			return lib.NewTransactionBuilder(instructions).
				WithPayer(&payerAddr).
				AddIxesSig(payerAddr, payerSk, allIdx, true, mode).
				Build()
		})
		if err != nil {
			return "", nil, err
		}
		return txHashHex(tx), tx, nil

	case PaymentModeUnifiedDualSign:
		// payer 只签 gas，ix 账户签全部指令
		if req.PayerPrivateKey == "" {
			return "", nil, fmt.Errorf("payerPrivateKey is required for unified_dual_sign mode%s", configuredAccountHint)
		}
		payerSk, err := types.ParseSecretKey(req.PayerPrivateKey)
		if err != nil {
			return "", nil, fmt.Errorf("invalid payerPrivateKey: %w", err)
		}
		payerAddr, payerMode, err := h.parsePayerAndMode(mc, req.PayerAddress, req.SignatureMode, payerSk, req.KeyType)
		if err != nil {
			return "", nil, err
		}
		if req.IxPrivateKey == "" {
			return "", nil, fmt.Errorf("ixPrivateKey is required for unified_dual_sign mode%s", configuredAccountHint)
		}
		ixSk, err := types.ParseSecretKey(req.IxPrivateKey)
		if err != nil {
			return "", nil, fmt.Errorf("invalid ixPrivateKey: %w", err)
		}
		ixAddr, ixMode, err := h.parsePayerAndMode(mc, req.IxAddress, req.IxSignatureMode, ixSk, req.KeyType)
		if err != nil {
			return "", nil, fmt.Errorf("invalid ix fields: %w", err)
		}
		tx, err := buildTx(func() (*lib.Transaction, error) {
			return lib.NewTransactionBuilder(instructions).
				WithPayer(&payerAddr).
				AddPayerSig(payerAddr, payerSk, payerMode).
				AddIxesSig(ixAddr, ixSk, allIdx, false, ixMode).
				Build()
		})
		if err != nil {
			return "", nil, err
		}
		return txHashHex(tx), tx, nil

	case PaymentModeUnifiedPayerOnlyGas:
		// payer 只签 gas
		if req.PayerPrivateKey == "" {
			return "", nil, fmt.Errorf("payerPrivateKey is required for unified_payer_only_gas mode%s", configuredAccountHint)
		}
		payerSk, err := types.ParseSecretKey(req.PayerPrivateKey)
		if err != nil {
			return "", nil, fmt.Errorf("invalid payerPrivateKey: %w", err)
		}
		payerAddr, mode, err := h.parsePayerAndMode(mc, req.PayerAddress, req.SignatureMode, payerSk, req.KeyType)
		if err != nil {
			return "", nil, err
		}
		tx, err := buildTx(func() (*lib.Transaction, error) {
			return lib.NewTransactionBuilder(instructions).
				WithPayer(&payerAddr).
				AddPayerSig(payerAddr, payerSk, mode).
				Build()
		})
		if err != nil {
			return "", nil, err
		}
		return txHashHex(tx), tx, nil

	case PaymentModeSplit:
		// owner 签全部指令 + gas
		ownerSkStr := req.OwnerPrivateKey
		if ownerSkStr == "" {
			ownerSkStr = req.PayerPrivateKey
		}
		if ownerSkStr == "" {
			return "", nil, fmt.Errorf("ownerPrivateKey (or payerPrivateKey) is required for split mode%s", configuredAccountHint)
		}
		ownerSk, err := types.ParseSecretKey(ownerSkStr)
		if err != nil {
			return "", nil, fmt.Errorf("invalid ownerPrivateKey: %w", err)
		}
		ownerAddrStr := req.OwnerAddress
		if ownerAddrStr == "" {
			ownerAddrStr = req.PayerAddress
		}
		ownerAddr, mode, err := h.parsePayerAndMode(mc, ownerAddrStr, req.SignatureMode, ownerSk, req.KeyType)
		if err != nil {
			return "", nil, err
		}
		tx, err := buildTx(func() (*lib.Transaction, error) {
			return lib.NewTransactionBuilder(instructions).
				WithPayer(&ownerAddr).
				AddIxesSig(ownerAddr, ownerSk, allIdx, true, mode).
				Build()
		})
		if err != nil {
			return "", nil, err
		}
		return txHashHex(tx), tx, nil

	case PaymentModeMultiSigner:
		signerAddrs, signerSks, signerModes, err := types.ParseSignerList(req.Signers, true)
		if err != nil {
			return "", nil, fmt.Errorf("invalid signers: %w", err)
		}
		if err := normalizeSignerModes(mc, signerAddrs, signerModes); err != nil {
			return "", nil, fmt.Errorf("invalid signers: %w", err)
		}

		var gasPayerAddr *crypto.Address
		var gasPayerSk crypto.SecretKeyer
		var gasPayerMode lib.AccountSignatureMode
		if req.GasPayer != nil {
			gasSk, err := types.ParseSecretKey(req.GasPayer.PrivateKey)
			if err != nil {
				return "", nil, fmt.Errorf("invalid gasPayer privateKey: %w", err)
			}
			addr, mode, err := h.parsePayerAndMode(mc, req.GasPayer.Address, req.GasPayer.SignatureMode, gasSk, req.GasPayer.KeyType)
			if err != nil {
				return "", nil, fmt.Errorf("invalid gasPayer: %w", err)
			}
			gasPayerAddr = &addr
			gasPayerSk = gasSk
			gasPayerMode = mode
		}

		builder := lib.NewTransactionBuilder(instructions)
		if gasPayerAddr != nil {
			builder.WithPayer(gasPayerAddr).
				AddPayerSig(*gasPayerAddr, gasPayerSk, gasPayerMode)
			for i := range signerAddrs {
				builder.AddIxesSig(signerAddrs[i], signerSks[i], allIdx, false, signerModes[i])
			}
		} else {
			builder.WithPayer(&signerAddrs[0]).
				AddIxesSig(signerAddrs[0], signerSks[0], allIdx, true, signerModes[0])
			for i := 1; i < len(signerAddrs); i++ {
				builder.AddIxesSig(signerAddrs[i], signerSks[i], allIdx, false, signerModes[i])
			}
		}

		tx, err := builder.Build()
		if err != nil {
			return "", nil, fmt.Errorf("failed to create tx: %w", err)
		}
		if _, err := mc.SubmitTx(tx, milon.WithRequestID(requestId)); err != nil {
			return "", nil, err
		}
		return txHashHex(tx), tx, nil

	case PaymentModeSponsored:
		// payer 只签 gas，全部指令由 sponsor 池代付
		if req.PayerAddress == "" {
			return "", nil, fmt.Errorf("payer is required for sponsored mode")
		}
		if req.PayerPrivateKey == "" {
			return "", nil, fmt.Errorf("payerPrivateKey is required for sponsored mode%s", configuredAccountHint)
		}
		payerSk, err := types.ParseSecretKey(req.PayerPrivateKey)
		if err != nil {
			return "", nil, fmt.Errorf("invalid payerPrivateKey: %w", err)
		}
		payerAddr, mode, err := h.parsePayerAndMode(mc, req.PayerAddress, req.SignatureMode, payerSk, req.KeyType)
		if err != nil {
			return "", nil, err
		}

		builder := lib.NewTransactionBuilder(instructions).
			WithPayer(&payerAddr).
			AddPayerSig(payerAddr, payerSk, mode)
		tx, err := builder.Build()
		if err != nil {
			return "", nil, fmt.Errorf("failed to create tx: %w", err)
		}
		if err := tx.ValidateWireWith(allIdx); err != nil {
			return "", nil, fmt.Errorf("transaction validation failed: %w", err)
		}
		if _, err := mc.SubmitTx(tx, milon.WithRequestID(requestId)); err != nil {
			return "", nil, err
		}
		return txHashHex(tx), tx, nil

	default:
		return "", nil, fmt.Errorf("unsupported paymentMode: %s", req.PaymentMode)
	}
}

// WriteSafe handles POST /api/write-safe
// 合约写的安全版：先用与 /api/simulate 相同的模拟路径跑一遍（模拟签名、
// 不消耗 gas），模拟失败 → 返回 stage=simulate_failed 与错误详情，绝不
// 上链；模拟通过 → 与 /api/write 完全相同的路径真签提交。
// 请求体与 /api/write 一致（含 payerPrivateKey 等真签材料，仅提交阶段使用）。
func (h *ContractHandler) WriteSafe(c *gin.Context) {
	var req writeContractRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		logParamError(c, "WriteSafe", err)
		c.JSON(http.StatusBadRequest, types.ErrorResponse(types.ERR_INVALID_PARAMETER, "invalid request body", err.Error()))
		return
	}
	h.fillWriteContractRequest(c, &req) // 配置账户「地址即引用」回填（与 /api/write 同请求体）

	mc := middleware.ClientFrom(c)
	requestId := lib.RequestID(time.Now().UnixMilli())

	if req.Args == nil {
		req.Args = provider.Args{}
	}
	if err := validatePaymentModeFields(req.PaymentMode, req.Signers, req.PayerAddress, req.PayerPrivateKey, true); err != nil {
		logParamError(c, "WriteSafe", err)
		c.JSON(http.StatusBadRequest, types.ErrorResponse(types.ERR_INVALID_PARAMETER, err.Error(), nil))
		return
	}

	// 1) 模拟（复用 /api/simulate 的构造路径）。2026-11-30 批一：私钥必须
	// 一并透传——模拟不签名上链，但需要私钥派生公钥/地址。此前这里丢掉私钥，
	// 导致「传了私钥却报无私钥可派生」的三次失败（第三方评测实测）。
	simReq := toSimulateRequest(&req)
	simResult, _, simErr := h.dispatchSimulate(mc, simReq, requestId)
	if simErr != nil {
		c.JSON(http.StatusOK, types.SuccessResponse(gin.H{
			"stage": "simulate_failed",
			"error": simErr.Error(),
			"note":  "模拟未通过，已阻止上链（未消耗 gas）",
		}, "ok"))
		return
	}

	// 2) 模拟通过 → 真签提交（与 /api/write 同路径）
	txHash, tx, err := h.dispatchSubmit(mc, &req, requestId)
	if err != nil {
		logSDKError(c, "WriteSafe", err)
		c.JSON(http.StatusInternalServerError, types.ErrorResponse(types.ERR_SDK_ERROR, "simulated ok but submit failed: "+err.Error(), nil))
		return
	}

	logBusinessInfo(c, "WriteSafe", "txHash", txHash, "appName", req.AppName, "methodName", req.MethodName)
	data := gin.H{
		"stage":   "submitted",
		"txHash":  txHash,
		"receipt": simResult.BodySimulateReceipt,
		"rawTx":   serializeTx(tx),
		"tip":     "用 tx_track 工具（GET /api/transactions/{hash}/track）跟踪确认",
	}
	mergeWaitInfo(mc, data, txHash, req.Wait, req.WaitTimeoutSecs)
	c.JSON(http.StatusOK, types.SuccessResponse(data, "ok"))
}
