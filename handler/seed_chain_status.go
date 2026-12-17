package handler

import (
	"net/http"
	"time"

	"milon-api-server/middleware"
	"milon-api-server/types"

	"github.com/gin-gonic/gin"
	milon "github.com/milon-labs/milon-go-sdk"
	"github.com/milon-labs/milon-go-sdk/lib"
)

// ==================== 播种器:链重置检测与自动生成 ====================
// 判定信号:genesisHash(block 0 哈希)+ block 0 的 timestamp(创世时间)。
// 每次链重建都会产生新哈希;哈希变化即「新创世」,旧的本地造数记录全部作废
// (链上已不存在),须清空后按预设重建。

// seedChainStatus 链状态检测结果。
type seedChainStatus struct {
	ChainID          uint64 `json:"chainId"`
	BlockHeight      uint64 `json:"blockHeight"`
	GenesisHash      string `json:"genesisHash"`
	GenesisTimeMs    int64  `json:"genesisTimeMs"` // 链上 block 0 时间戳;取不到为 0
	GenesisTimeISO   string `json:"genesisTimeIso,omitempty"`
	LastSeenHash     string `json:"lastSeenGenesisHash,omitempty"`
	ResetDetected    bool   `json:"resetDetected"`
	// PendingReset:已观测到新创世、但自动生成尚未被触发(落盘标记,不会被"看一眼"消费掉)。
	PendingReset     bool   `json:"pendingReset,omitempty"`
	FirstSeenAt      int64  `json:"firstSeenAt,omitempty"`
	HasSeedData      bool   `json:"hasSeedData"`
	ClearedStages    int    `json:"clearedStages,omitempty"`
	PrunedNamespaces int    `json:"prunedNamespaces,omitempty"`
	AutoEnabled      bool   `json:"autoEnabled"`
	AutoPreset       string `json:"autoPreset"`
	Suggestion       string `json:"suggestion"`
}

// chainHeadInfo 取链头(含 genesisHash)与创世时间。
func chainHeadInfo(mc *milon.Client) (chainID, height uint64, genesisHash string, genesisTimeMs int64, err error) {
	reqID := lib.RequestID(seedNowMs())
	res, gerr := mc.GetChainHead(milon.WithRequestID(reqID))
	if gerr != nil {
		return 0, 0, "", 0, gerr
	}
	ch := res.BodyChainHead
	chainID, height = ch.ChainId, ch.BlockHeight
	if ch.GenesisHash != ([32]byte{}) {
		genesisHash = hexEncode32(ch.GenesisHash)
	}
	// block 0 的 timestamp = 创世时间
	if bres, berr := mc.GetBlockByHeight(0, milon.WithRequestID(reqID)); berr == nil && bres.BodyBlock != nil {
		genesisTimeMs = int64(bres.BodyBlock.Timestamp)
	}
	return chainID, height, genesisHash, genesisTimeMs, nil
}

// SeedChainStatus GET /api/tool/seed/chain-status
// 检测链是否被重置;若重置则清空本地旧数据并给出建议。
func (h *SeedJobHandler) SeedChainStatus(c *gin.Context) {
	mc := middleware.ClientFrom(c)
	if mc == nil {
		c.PureJSON(http.StatusInternalServerError, types.ErrorResponse(types.ERR_SDK_ERROR, "no active network client", nil))
		return
	}
	chainID, height, gHash, gTime, err := chainHeadInfo(mc)
	if err != nil {
		c.PureJSON(http.StatusInternalServerError, types.ErrorResponse(types.ERR_SDK_ERROR, "查链头失败: "+err.Error(), nil))
		return
	}

	prev, hadPrev := loadChainSeen(seedChainSeenPath, chainID)
	reset := hadPrev && chainResetDetected(prev, gHash)
	// pending:已观测到新创世但自动生成尚未触发(本端点只记录、不起任务)。
	pending := hadPrev && prev.PendingReset && prev.PendingGenesisHash == gHash

	status := seedChainStatus{
		ChainID: chainID, BlockHeight: height,
		GenesisHash: gHash, GenesisTimeMs: gTime,
		ResetDetected: reset,
		PendingReset:  reset || pending,
	}
	if hadPrev {
		status.LastSeenHash = prev.GenesisHash
		status.FirstSeenAt = prev.FirstSeenAt
	}
	if gTime > 0 {
		status.GenesisTimeISO = msToISO(gTime)
	}

	// 重置:清空旧数据(链上已不存在)。清空在记录更新之前,避免中途失败后
	// 误判为「已处理过重置」。
	if reset {
		n, cerr := clearStaleSeedData(h.statePath, seedDatasetRegistryPath, seedJobDir())
		if cerr != nil {
			c.PureJSON(http.StatusInternalServerError, types.ErrorResponse(types.ERR_SDK_ERROR,
				"清空旧数据失败: "+cerr.Error(), nil))
			return
		}
		status.ClearedStages = n
	} else {
		// 未判重置,但仍可能有「检测上线前」积压的旧链命名空间:
		// 以登记表为准,清掉查不到登记的孤儿命名空间。
		keep := map[string]bool{}
		for id := range loadSeedDatasetRegistry(seedDatasetRegistryPath) {
			keep[id] = true
		}
		if n, perr := pruneSeedNamespaces(h.statePath, keep); perr == nil && n > 0 {
			status.PrunedNamespaces = n
		}
	}

	// 更新观测记录(重置后 FirstSeenAt 会刷新)
	if err := recordChainSeen(seedChainSeenPath, chainID, gHash, gTime, seedNowMs()); err != nil {
		c.PureJSON(http.StatusInternalServerError, types.ErrorResponse(types.ERR_SDK_ERROR,
			"写链标识记录失败: "+err.Error(), nil))
		return
	}

	// 是否已有该链的造数数据(本地记录 + 抽查 admin 余额)
	status.HasSeedData = h.hasSeedDataForChain(mc, chainID)

	auto := loadSeedAutoConfig(seedAutoConfigPath)
	status.AutoEnabled = auto.Enabled
	status.AutoPreset = auto.Preset

	switch {
	case reset:
		status.Suggestion = "检测到链已重置(创世哈希变化),本地旧记录已清空;建议生成全套测试数据"
	case pending:
		status.Suggestion = "检测到新创世,自动生成尚未触发(pending 未消费);待自动生成"
	case !status.HasSeedData:
		status.Suggestion = "本链尚无测试数据;建议生成"
	default:
		status.Suggestion = "本链数据已就绪,无需重建"
	}

	c.PureJSON(http.StatusOK, types.SuccessResponse(status, "ok"))
}

// hasSeedDataForChain 判定本链是否已造过数:本地记录优先,无记录时抽查 admin 余额。
func (h *SeedJobHandler) hasSeedDataForChain(mc *milon.Client, chainID uint64) bool {
	st := LoadSeedState(h.statePath)
	for key, stages := range st.Data() {
		if len(stages) == 0 {
			continue
		}
		// 键形如 "<datasetId>:actions";有任一非空模块即认为造过数
		if key != "" {
			return true
		}
	}
	// 本地无记录:抽查默认短语派生的 admin 地址余额
	plan, err := BuildSeedPlanFromActions(SeedDefaultPhrase, nil)
	if err != nil {
		return false
	}
	accts, err := SeedBuildAccounts(plan)
	if err != nil {
		return false
	}
	admin, ok := accts["admin"]
	if !ok || admin.ADR == nil {
		return false
	}
	if bal, berr := mc.BalanceOf(admin.ADR); berr == nil && bal > 0 {
		return true
	}
	return false
}

// SeedAutoConfigGet GET /api/tool/seed/auto —— 读自动生成配置。
func (h *SeedJobHandler) SeedAutoConfigGet(c *gin.Context) {
	c.PureJSON(http.StatusOK, types.SuccessResponse(loadSeedAutoConfig(seedAutoConfigPath), "ok"))
}

// SeedAutoConfigSet POST /api/tool/seed/auto —— 改自动生成配置。
// body: {"enabled": true, "preset": "standard"}
func (h *SeedJobHandler) SeedAutoConfigSet(c *gin.Context) {
	var req seedAutoConfig
	if err := c.ShouldBindJSON(&req); err != nil {
		logParamError(c, "SeedAutoConfigSet", err)
		c.PureJSON(http.StatusBadRequest, types.ErrorResponse(types.ERR_INVALID_PARAMETER, "invalid request body: "+err.Error(), nil))
		return
	}
	if req.Preset != "" {
		if _, err := SeedActionsForPreset(req.Preset); err != nil {
			c.PureJSON(http.StatusBadRequest, types.ErrorResponse(types.ERR_INVALID_PARAMETER,
				"未知预设: "+req.Preset+"(可选 minimal/standard/full)", nil))
			return
		}
	}
	// lastJob 由服务端管理:请求里带的一律丢弃,沿用磁盘上的值
	prev := loadSeedAutoConfig(seedAutoConfigPath)
	req.LastJob = prev.LastJob
	if err := saveSeedAutoConfig(seedAutoConfigPath, req); err != nil {
		c.PureJSON(http.StatusInternalServerError, types.ErrorResponse(types.ERR_SDK_ERROR, err.Error(), nil))
		return
	}
	c.PureJSON(http.StatusOK, types.SuccessResponse(loadSeedAutoConfig(seedAutoConfigPath), "ok"))
}

// SeedChainReset POST /api/tool/seed/chain-reset —— 手动清空本地旧数据。
// 用于「我知道链重置了但想自己重来」的场景;不动 seed_chain_seen.json。
func (h *SeedJobHandler) SeedChainReset(c *gin.Context) {
	if h.isAnyRunning() {
		c.PureJSON(http.StatusConflict, types.ErrorResponse(types.ERR_INVALID_PARAMETER,
			"有任务正在运行,请等待结束后再清空", nil))
		return
	}
	n, err := clearStaleSeedData(h.statePath, seedDatasetRegistryPath, seedJobDir())
	if err != nil {
		c.PureJSON(http.StatusInternalServerError, types.ErrorResponse(types.ERR_SDK_ERROR, err.Error(), nil))
		return
	}
	c.PureJSON(http.StatusOK, types.SuccessResponse(gin.H{
		"clearedStages": n,
		"note":          "已清空本地记录(状态/登记表/执行记录),链上数据不受影响",
	}, "ok"))
}

// isAnyRunning 是否有任务在跑。
func (h *SeedJobHandler) isAnyRunning() bool {
	h.jobsMu.Lock()
	defer h.jobsMu.Unlock()
	return h.runningID != ""
}

// 小工具:避免在多个文件重复引入 encoding/hex。
func hexEncode32(b [32]byte) string {
	const hexdigits = "0123456789abcdef"
	out := make([]byte, 64)
	for i, v := range b {
		out[i*2] = hexdigits[v>>4]
		out[i*2+1] = hexdigits[v&0x0f]
	}
	return string(out)
}

// msToISO 毫秒时间戳 → ISO8601(本地时区)。
func msToISO(ms int64) string {
	return time.UnixMilli(ms).Format("2006-01-02T15:04:05Z07:00")
}
