package handler

import (
	"encoding/json"
	"fmt"
	"net/http"
	"time"

	"milon-api-server/client"
	"milon-api-server/middleware"
	"milon-api-server/types"

	"github.com/gin-gonic/gin"
	milon "github.com/milon-labs/milon-go-sdk"
	"github.com/milon-labs/milon-go-sdk/api"
	"github.com/milon-labs/milon-go-sdk/crypto"
	"github.com/milon-labs/milon-go-sdk/lib"
	"github.com/milon-labs/milon-go-sdk/provider"
)

// FaucetHandler exposes faucet claim and balance query endpoints.
type FaucetHandler struct {
	nm *client.NetworkManager
}

// NewFaucetHandler creates a FaucetHandler bound to the given NetworkManager.
func NewFaucetHandler(nm *client.NetworkManager) *FaucetHandler {
	return &FaucetHandler{nm: nm}
}

// claimFaucetRequest is the request body for POST /api/faucet/claim.
// 宽容化（2026-10 AI 易用性）：signatureMode 缺省时从 privateKey 自动派生
// （keyType 声明曲线，缺省 secp256k1）；privateKey 放开 required——address 命中
// 已配置操作账户时免私钥领水（ClaimFaucet 内显式校验并回填）。
type claimFaucetRequest struct {
	PrivateKey string `json:"privateKey,omitempty"`
	Address    string `json:"address" binding:"required"`
	// PublicKey 直接传公钥（2026-11-30 批一易用性）：account_generate 返回的
	// 就是 publicKey，用户自然会直接传它，而非手工包装成 signatureMode JSON。
	// fndsa512 无法从私钥派生公钥，而领水是账户首笔交易（必然未上链，链上
	// 回查必失败），所以这条路径是 fndsa512 领水的唯一顺畅用法。
	PublicKey     string          `json:"publicKey,omitempty"`
	SignatureMode json.RawMessage `json:"signatureMode"`
	KeyType       string          `json:"keyType,omitempty"`
}

// ClaimFaucet handles POST /api/faucet/claim
// Claims gas tokens from the faucet for the given address.
func (h *FaucetHandler) ClaimFaucet(c *gin.Context) {
	var req claimFaucetRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		logParamError(c, "ClaimFaucet", err)
		c.JSON(http.StatusBadRequest, types.ErrorResponse(types.ERR_INVALID_PARAMETER, "invalid request body: "+err.Error(), nil))
		return
	}

	// 地址即引用：无私钥且 address 命中配置账户 → 回填私钥/签名模式/曲线
	fillFromConfiguredAccounts(c, accountRole{
		Addr: &req.Address, Priv: &req.PrivateKey, SigMode: &req.SignatureMode, KeyType: &req.KeyType,
	})
	if req.PrivateKey == "" {
		// 原「必填」语义改为显式校验，附配置账户 hint
		logParamError(c, "ClaimFaucet", fmt.Errorf("privateKey is required（或地址为已配置操作账户，免私钥领水）"+configuredAccountHint))
		c.JSON(http.StatusBadRequest, types.ErrorResponse(types.ERR_INVALID_PARAMETER,
			"privateKey is required（或地址为已配置操作账户，免私钥领水）"+configuredAccountHint, nil))
		return
	}

	sk, err := types.ParseSecretKey(req.PrivateKey)
	if err != nil {
		logParamError(c, "ClaimFaucet", err)
		c.JSON(http.StatusBadRequest, types.ErrorResponse(types.ERR_INVALID_PARAMETER, "invalid privateKey: "+err.Error(), nil))
		return
	}

	addr, err := types.ParseAddress(req.Address)
	if err != nil {
		logParamError(c, "ClaimFaucet", err)
		c.JSON(http.StatusBadRequest, types.ErrorResponse(types.ERR_INVALID_PARAMETER, "invalid address: "+err.Error(), nil))
		return
	}

	var mode lib.AccountSignatureMode
	switch {
	case req.PublicKey != "":
		// 批一：直接传 publicKey 的捷径（account_generate 原样返回即可用）
		pk, perr := types.ParsePublicKey(req.PublicKey)
		if perr != nil {
			logParamError(c, "ClaimFaucet", perr)
			c.JSON(http.StatusBadRequest, types.ErrorResponse(types.ERR_INVALID_PARAMETER, "invalid publicKey: "+perr.Error(), nil))
			return
		}
		mode = lib.PubKeySignatureMode{PublicKey: *pk}
	case len(req.SignatureMode) == 0:
		pk, derr := derivePublicKeyByType(sk, keyTypeOrDefault(req.KeyType))
		if derr != nil {
			logParamError(c, "ClaimFaucet", derr)
			// 批一：不再只说「无法派生」，直接给可复制的两条出路。
			c.JSON(http.StatusBadRequest, types.ErrorResponse(types.ERR_INVALID_PARAMETER,
				"signatureMode 缺省且无法从 privateKey 派生："+derr.Error()+
					"；请直接传 publicKey（account_generate 的返回原样可用），或传 signatureMode={\"type\":\"pubkey\",\"publicKey\":\"<base58公钥>\"}", nil))
			return
		}
		mode = lib.PubKeySignatureMode{PublicKey: *pk}
	default:
		mode, err = types.ParseSignatureModeFromJSON(req.SignatureMode)
		if err != nil {
			logParamError(c, "ClaimFaucet", err)
			c.JSON(http.StatusBadRequest, types.ErrorResponse(types.ERR_INVALID_PARAMETER, "invalid signatureMode: "+err.Error(), nil))
			return
		}
	}

	mc := middleware.ClientFrom(c)

	// 账户已上链时公钥模式会被链端拒绝（错误 285 PubkeyModeForbidden）→ 自动切签名者列表模式
	mode, err = normalizeSignatureModeForAccount(mc, addr, mode)
	if err != nil {
		logParamError(c, "ClaimFaucet", err)
		c.JSON(http.StatusBadRequest, types.ErrorResponse(types.ERR_INVALID_PARAMETER, err.Error(), nil))
		return
	}

	tx, err := buildClaimFaucetTx(mc, addr, sk, mode)
	if err != nil {
		logSDKError(c, "ClaimFaucet", err)
		c.JSON(http.StatusInternalServerError, types.ErrorResponse(types.ERR_SDK_ERROR, err.Error(), nil))
		return
	}
	if err := submitClaimFaucetTx(mc, tx); err != nil {
		logSDKError(c, "ClaimFaucet", err)
		c.JSON(http.StatusInternalServerError, types.ErrorResponse(types.ERR_SDK_ERROR, "failed to claim faucet: "+withChainErrorHint(err.Error()), nil))
		return
	}
	txHash := txHashHex(tx)

	// Wait for the transaction to be confirmed (like the SDK's ClaimFaucet does internally)
	_, err = mc.WaitForTransaction(txHash, milon.WithWaitRequestID(lib.RequestID(1)))
	if err != nil {
		logSDKError(c, "ClaimFaucet", err)
		// Still return the txHash so the caller can track it, but note the wait error
		c.JSON(http.StatusOK, types.SuccessResponse(gin.H{
			"address": req.Address,
			"claimed": false,
			"txHash":  txHash,
			"error":   "transaction submitted but wait failed: " + withChainErrorHint(err.Error()),
		}, "submitted"))
		return
	}

	logBusinessInfo(c, "ClaimFaucet", "address", req.Address, "txHash", txHash)
	c.JSON(http.StatusOK, types.SuccessResponse(gin.H{
		"address": req.Address,
		"claimed": true,
		"txHash":  txHash,
	}, "ok"))
}

// buildClaimFaucetTx builds the sponsored ClaimFaucet transaction, mirroring SDK
// rpcClientV1.ClaimFaucet: SplitPayerSelfPay with no gas signer (the claimer signs
// only ix bit0), because claim_faucet is sponsor=true in the IDL and the node
// honors it.
//
// Rule: a sponsored-form tx (no gas signer) must go through the sponsored-aware
// paths — ValidateWireWith(sponsorIxes) and SubmitTxWithSponsorIxes(tx, sponsorIxes).
// The non-sponsored paths (ValidateWire / SubmitTx) self-reject it with
// "gas signer required for ix 0".
func buildClaimFaucetTx(mc *milon.Client, addr crypto.Address, sk crypto.SecretKeyer, mode lib.AccountSignatureMode) (*lib.Transaction, error) {
	pd, ok := mc.GetAllPd()["token"]
	if !ok {
		return nil, fmt.Errorf("token IDL not found")
	}
	wire, err := pd.Encode("ClaimFaucet", provider.Args{"claimer": addr})
	if err != nil {
		return nil, fmt.Errorf("failed to encode ClaimFaucet: %w", err)
	}

	tx, err := lib.NewTransactionBuilder([]api.PackedInstruction{wire}).
		AddIxesSig(addr, sk, []uint8{0}, false, mode).
		Build()
	if err != nil {
		return nil, fmt.Errorf("failed to create tx: %w", err)
	}
	if err := tx.ValidateWireWith([]uint8{0}); err != nil {
		return nil, fmt.Errorf("transaction validation failed: %w", err)
	}
	return tx, nil
}

// submitClaimFaucetTx submits a sponsored ClaimFaucet tx with ix0 marked sponsored.
func submitClaimFaucetTx(mc *milon.Client, tx *lib.Transaction) error {
	_, err := mc.SubmitTxWithSponsorIxes(tx, []uint8{0}, milon.WithRequestID(lib.RequestID(time.Now().UnixMilli())))
	return err
}

// GetBalance handles GET /api/faucet/balance/:address
// Queries the MIL token balance of the given address.
func (h *FaucetHandler) GetBalance(c *gin.Context) {
	addrStr := c.Param("address")
	if addrStr == "" {
		logParamError(c, "GetBalance", fmt.Errorf("address is required"))
		c.JSON(http.StatusBadRequest, types.ErrorResponse(types.ERR_INVALID_PARAMETER, "address is required", nil))
		return
	}

	addr, err := types.ParseAddress(addrStr)
	if err != nil {
		logParamError(c, "GetBalance", err)
		c.JSON(http.StatusBadRequest, types.ErrorResponse(types.ERR_INVALID_PARAMETER, "invalid address: "+err.Error(), nil))
		return
	}

	mc := middleware.ClientFrom(c)

	balance, err := mc.BalanceOf(&addr)
	if err != nil {
		logSDKError(c, "GetBalance", err)
		c.JSON(http.StatusInternalServerError, types.ErrorResponse(types.ERR_SDK_ERROR, "failed to get balance: "+err.Error(), nil))
		return
	}

	c.JSON(http.StatusOK, types.SuccessResponse(gin.H{"address": addrStr, "balance": balance}, "ok"))
}
