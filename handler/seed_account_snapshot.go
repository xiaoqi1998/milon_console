package handler

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"milon-api-server/types"

	"github.com/gin-gonic/gin"
)

// ==================== 账号本:按数据集快照 ====================
// 每个 datasetId 一份 data/account_book/<datasetId>.json,含地址/私钥/公钥。
// 播种任务完成后自动写入;前端按当前数据集下拉联动读取。
//
// 私钥是 seedPhrase 确定性派生的结果,写盘供控制台复制使用——
// 账号本(data/custom_accounts.json)本就是密钥库,同一性质。

// var 而非 const:测试要注入临时目录。
var seedAccountBookDir = "data/account_book"

// seedValidDatasetID 数据集 ID 只能是 16 hex(sha256 前 16 位)。审查 D12:
// 曾未清洗直接 filepath.Join 拼快照路径,`?datasetId=../xxx` 构成可达的
// 任意读原语(Windows 下反斜杠亦可用)。
func seedValidDatasetID(id string) bool {
	if len(id) != 16 {
		return false
	}
	for _, c := range id {
		if !(c >= '0' && c <= '9' || c >= 'a' && c <= 'f') {
			return false
		}
	}
	return true
}

// seedValidJobID 任务 ID 只能是纯数字(UnixNano)。审查 D14:gin param 虽不
// 带 /,Windows 部署下 `\` 可经 URL 传入拼读盘路径,构成有限目录穿越。
func seedValidJobID(id string) bool {
	if id == "" {
		return false
	}
	for _, c := range id {
		if c < '0' || c > '9' {
			return false
		}
	}
	return true
}

func accountSnapshotPath(dir, datasetID string) string {
	if !seedValidDatasetID(datasetID) {
		return "" // 非法 id 不拼路径,读写方对空路径短路
	}
	return filepath.Join(dir, datasetID+".json")
}

// saveAccountSnapshot 覆盖写(同数据集重跑不追加)。
func saveAccountSnapshot(dir, datasetID string, rows []AccountBookEntry) error {
	if !seedValidDatasetID(datasetID) {
		if datasetID == "" {
			return nil // 保持原语义:空 = 无数据集,静默跳过
		}
		return os.ErrInvalid
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	if rows == nil {
		rows = []AccountBookEntry{}
	}
	raw, err := seedMarshalIndent(rows)
	if err != nil {
		return err
	}
	dst := accountSnapshotPath(dir, datasetID)
	tmp := dst + ".tmp"
	// 0600:账号本含全部派生私钥,是密钥库文件(审查 D13/D21)
	if err := os.WriteFile(tmp, raw, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, dst)
}

func loadAccountSnapshot(dir, datasetID string) []AccountBookEntry {
	if !seedValidDatasetID(datasetID) {
		return nil
	}
	raw, err := os.ReadFile(accountSnapshotPath(dir, datasetID))
	if err != nil || len(raw) == 0 {
		return nil
	}
	var rows []AccountBookEntry
	if json.Unmarshal(raw, &rows) != nil {
		return nil
	}
	return rows
}

// listAccountSnapshotIDs 列出已有快照的 datasetId(升序)。
func listAccountSnapshotIDs(dir string) []string {
	ents, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	out := []string{}
	for _, e := range ents {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".json") {
			continue
		}
		out = append(out, strings.TrimSuffix(e.Name(), ".json"))
	}
	sort.Strings(out)
	return out
}

func removeAccountSnapshot(dir, datasetID string) error {
	if datasetID == "" {
		return nil
	}
	err := os.Remove(accountSnapshotPath(dir, datasetID))
	if os.IsNotExist(err) {
		return nil
	}
	return err
}

// accountSnapshotFromPlan 由计划派生账户构造快照条目(含真实私钥)。
// 排序:admin → issuers → users → multisig → tokens → sfts,便于阅读。
func accountSnapshotFromPlan(accts map[string]*SeedPlanAccount) []AccountBookEntry {
	rows := make([]AccountBookEntry, 0, len(accts))
	for _, a := range accts {
		if a == nil {
			continue
		}
		rows = append(rows, AccountBookEntry{
			Name:       a.Name,
			Address:    a.Address,
			PrivateKey: a.PrivateKey,
			PublicKey:  a.PublicKey,
			KeyType:    a.Curve,
			Note:       seedAccountRoleNote(a.Role),
		})
	}
	rank := func(role string) int {
		switch role {
		case "admin":
			return 0
		case "issuer":
			return 1
		case "user":
			return 2
		case "multisig":
			return 3
		case "token":
			return 4
		case "sft":
			return 5
		}
		return 6
	}
	roleOf := map[string]string{}
	for _, a := range accts {
		if a != nil {
			roleOf[a.Name] = a.Role
		}
	}
	sort.Slice(rows, func(i, j int) bool {
		ri, rj := rank(roleOf[rows[i].Name]), rank(roleOf[rows[j].Name])
		if ri != rj {
			return ri < rj
		}
		return rows[i].Name < rows[j].Name
	})
	return rows
}

func seedAccountRoleNote(role string) string {
	switch role {
	case "admin":
		return "owner/admin"
	case "issuer":
		return "VC 签发方"
	case "user":
		return "普通测试账号"
	case "multisig":
		return "多签账户"
	case "token":
		return "代币资源账户"
	case "sft":
		return "SFT 资源账户"
	}
	return role
}

// seedSaveAccountSnapshotFor 任务收尾时把本次派生账户写进该数据集的快照。
func (h *SeedJobHandler) seedSaveAccountSnapshotFor(plan SeedPlan, datasetID string) error {
	accts, err := SeedBuildAccounts(plan)
	if err != nil {
		return err
	}
	return saveAccountSnapshot(seedAccountBookDir, datasetID, accountSnapshotFromPlan(accts))
}

// SeedAccountSnapshot GET /api/tool/seed/account-snapshot?datasetId=xxx
// 返回该数据集的账号本快照(含私钥);不带 datasetId 时列出可用快照。
func (h *SeedJobHandler) SeedAccountSnapshot(c *gin.Context) {
	// 私钥类响应绝不许进 HTTP 缓存:浏览器缓存陈旧(空)响应会让前端落到
	// 「sha256 种子摘要冒充私钥」的兜底,用户复制去钱包导入必然错位(2026-12-10 实锤)。
	c.Header("Cache-Control", "no-store")
	id := strings.TrimSpace(c.Query("datasetId"))
	if id == "" {
		c.PureJSON(200, types.SuccessResponse(gin.H{
			"datasets": listAccountSnapshotIDs(seedAccountBookDir),
			"note":     "带 ?datasetId= 取具体快照",
		}, "ok"))
		return
	}
	rows := loadAccountSnapshot(seedAccountBookDir, id)
	c.PureJSON(200, types.SuccessResponse(gin.H{
		"datasetId": id,
		"accounts":  rows,
		"count":     len(rows),
		"note":      "含真实私钥,仅本地开发环境使用",
	}, "ok"))
}
