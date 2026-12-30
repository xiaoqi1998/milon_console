package handler

import (
	"net/http"

	"milon-api-server/types"

	"github.com/gin-gonic/gin"
)

// ==================== 体检中心:L2 字段级对账矩阵(唯一真相源) ====================
// 每行声明:对象 × 字段 × 链上来源 × scan 索引来源 × 本地来源 × 比较方式 × 是否可比。
// 任何一行 Comparable=false 都是「已声明盲区」:链上无 O(1) 对照来源,只能做索引自洽,
// 页面对账子视图顶部「盲区清单」直接由此表派生。
// 注意:链上/scan 字段名以实测响应为准(reconcile 实现时逐个核对);本表只做声明。

type checkupMatrixRow struct {
	Object      string `json:"object"`     // account | token | sft | block | tx
	Field       string `json:"field"`      // 字段标识(如 total_supply)
	Onchain     string `json:"onchain"`    // 链上来源
	Index       string `json:"index"`      // scan 索引来源
	Local       string `json:"local"`      // 本地来源(可为空)
	Compare     string `json:"compare"`    // 比较方式
	Comparable  bool   `json:"comparable"` // false = 盲区
	BlindReason string `json:"blindReason,omitempty"`
}

// checkupFieldMatrix 覆盖设计稿 L2 四张表的全部行。
var checkupFieldMatrix = []checkupMatrixRow{
	// ---------- Account ----------
	{Object: "account", Field: "balance", Onchain: "mc.BalanceOf(addr)", Index: "/index/account/{a} → mil_info.balance", Local: "account_book 快照(参考)", Compare: "整数精确比较", Comparable: true},
	{Object: "account", Field: "frozen", Onchain: "链上账户资源(IDL view)", Index: "/index/account/{a} → rpc frozen 字段", Local: "", Compare: "整数精确比较", Comparable: true},
	{Object: "account", Field: "did_alias", Onchain: "链上 DID 文档(IDL view)", Index: "rpc_account.alias / did", Local: "account_book 名称(参考)", Compare: "字符串相等(都为空=pass)", Comparable: true},
	{Object: "account", Field: "vc_compliance", Onchain: "链上有效 VC 校验(IDL view)", Index: "mil_info 合规列表", Local: "", Compare: "集合比较", Comparable: true},
	{Object: "account", Field: "tx_count", Onchain: "—", Index: "/index/account/{a}/tx_list total 自洽", Local: "", Compare: "索引内部自洽", Comparable: false, BlindReason: "链上无按账户枚举 tx 的 view,只能做索引内部自洽(declared blind)"},

	// ---------- Token ----------
	{Object: "token", Field: "total_supply", Onchain: "token.TotalSupply(IDL view)", Index: "/index/token/{t} → token_supply", Local: "", Compare: "整数精确比较(u64 防精度丢)", Comparable: true},
	{Object: "token", Field: "metadata", Onchain: "token.Metadata(IDL view)", Index: "/index/token/{t} → rpc_token_metadata(name/symbol/decimals)", Local: "", Compare: "字符串/整数相等", Comparable: true},
	{Object: "token", Field: "holder_count", Onchain: "—", Index: "holder_count vs /token/{t}/holder_list 实际条数", Local: "", Compare: "索引自洽 + 抽样逐个 BalanceOf", Comparable: false, BlindReason: "链上无 O(1) 持有人计数;索引自洽 + 抽样逐个 BalanceOf"},
	{Object: "token", Field: "holder_balance", Onchain: "token.BalanceOf(holder)", Index: "/token/{t}/holder_list → token_balance", Local: "", Compare: "整数精确比较(抽样上限 10)", Comparable: true},
	{Object: "token", Field: "transfer_count", Onchain: "—", Index: "transfer_list total vs list 长度", Local: "", Compare: "索引内部自洽", Comparable: false, BlindReason: "盲区:链上无按代币枚举全部转账的 O(1) 对照,只做索引自洽"},

	// ---------- SFT ----------
	{Object: "sft", Field: "total_supply", Onchain: "sftoken.TotalSupply", Index: "/index/sft_list → total_supply", Local: "", Compare: "整数精确比较(未就绪 1298 → skip)", Comparable: true},
	{Object: "sft", Field: "class_count", Onchain: "sft_list.class_count", Index: "/index/sft/{s}/class_list", Local: "", Compare: "整数精确比较(索引自洽)", Comparable: true},
	{Object: "sft", Field: "token_count", Onchain: "sftoken.SftMetadata / class 查询", Index: "/index/sft/{s}/token_list", Local: "", Compare: "整数精确比较", Comparable: true},
	{Object: "sft", Field: "total_balance_of", Onchain: "sftoken.TotalBalanceOf(owner)", Index: "holder 列表聚合求和", Local: "", Compare: "整数精确比较(未就绪 1297 → skip)", Comparable: true},
	{Object: "sft", Field: "token_holder_balance", Onchain: "sftoken.BalanceOf(owner,sft,tokenId)", Index: "token_holders 项", Local: "", Compare: "整数精确比较(抽样上限 5)", Comparable: true},
	{Object: "sft", Field: "class_meta", Onchain: "sftoken.ClassMetadata / IsClassTransferable", Index: "class_list 的 rpc_sft_class_metadata / transferable", Local: "", Compare: "字段相等", Comparable: true},
	{Object: "sft", Field: "holder_count", Onchain: "—", Index: "holder_stats 之和 vs holder_list 条数", Local: "", Compare: "索引内部自洽", Comparable: false, BlindReason: "链上无 O(1) SFT 持有人统计,只做索引自洽"},

	// ---------- Block ----------
	{Object: "block", Field: "hash", Onchain: "/api/rpc/blocks/:height → hash", Index: "/index/block/{block} → hash", Local: "", Compare: "十六进制字符串相等", Comparable: true},
	{Object: "block", Field: "prev_hash", Onchain: "/api/rpc/blocks/:height → prevHash", Index: "/index/block/{block} → prev_hash", Local: "", Compare: "十六进制字符串相等", Comparable: true},
	{Object: "block", Field: "timestamp", Onchain: "/api/rpc/blocks/:height → timestamp", Index: "/index/block/{block} → timestamp", Local: "", Compare: "整数相等(按毫秒/秒归一后)", Comparable: true},
	{Object: "block", Field: "tx_count", Onchain: "/api/rpc/blocks/:height → txs 长度", Index: "/index/block/{block} → tx_count", Local: "", Compare: "整数精确比较", Comparable: true},
	{Object: "block", Field: "tx_hashes", Onchain: "/api/rpc/blocks/:height → txs[].hash 顺序", Index: "/index/block/{block} → tx 列表", Local: "", Compare: "有序列表相等", Comparable: true},

	// ---------- Transaction ----------
	{Object: "tx", Field: "status", Onchain: "/api/transactions/:hash → status", Index: "tx 详情/tx_list 项 status", Local: "", Compare: "成功/失败归一后相等", Comparable: true},
	{Object: "tx", Field: "block_height", Onchain: "/api/transactions/:hash → blockHeight", Index: "tx 项 block_height", Local: "", Compare: "整数精确比较", Comparable: true},
	{Object: "tx", Field: "block_hash", Onchain: "/api/transactions/:hash → blockHash", Index: "tx 项 block_hash", Local: "", Compare: "字符串相等", Comparable: true},
	{Object: "tx", Field: "payer", Onchain: "/api/transactions/:hash → payer", Index: "tx 项 payer", Local: "", Compare: "地址字符串相等", Comparable: true},
	{Object: "tx", Field: "timestamp", Onchain: "/api/transactions/:hash → timestamp", Index: "tx 项 timestamp", Local: "", Compare: "整数相等(归一后)", Comparable: true},
	{Object: "tx", Field: "fee", Onchain: "/api/transactions/:hash → fee", Index: "tx 项 fee", Local: "", Compare: "整数精确比较", Comparable: true},
}

// checkupMatrixBlind 从矩阵派生盲区清单。
func checkupMatrixBlind() []map[string]any {
	out := make([]map[string]any, 0, 6)
	for _, r := range checkupFieldMatrix {
		if r.Comparable {
			continue
		}
		out = append(out, map[string]any{
			"object": r.Object,
			"field":  r.Field,
			"index":  r.Index,
			"reason": r.BlindReason,
		})
	}
	return out
}

// CheckupMatrix GET /api/checkup/matrix → {rows, blind, total, comparableCount}
func (h *CheckupHandler) CheckupMatrix(c *gin.Context) {
	blind := checkupMatrixBlind()
	rows := make([]checkupMatrixRow, len(checkupFieldMatrix))
	copy(rows, checkupFieldMatrix)
	c.JSON(http.StatusOK, types.SuccessResponse(gin.H{
		"rows":            rows,
		"blind":           blind,
		"total":           len(rows),
		"comparableCount": len(rows) - len(blind),
	}, "ok"))
}
