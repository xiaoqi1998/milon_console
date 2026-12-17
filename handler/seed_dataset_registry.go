package handler

import (
	"encoding/json"
	"os"
	"time"
)

// ==================== 播种器:数据集登记表 ====================
// data/seed_datasets.json 记录 datasetId → 可读 seed 短语。
// 状态文件只有 hash,页面下拉框要显示人可读名称必须靠这张表。
// 缺文件/损坏一律视为空表,不阻断主流程。

// var 而非 const:体检测试要注入临时登记表路径。
var seedDatasetRegistryPath = "data/seed_datasets.json"

type seedDatasetMeta struct {
	SeedPhrase string `json:"seedPhrase"`
	CreatedAt  int64  `json:"createdAt"`
	Note       string `json:"note,omitempty"`
}

func loadSeedDatasetRegistry(path string) map[string]seedDatasetMeta {
	out := map[string]seedDatasetMeta{}
	raw, err := os.ReadFile(path)
	if err != nil || len(raw) == 0 {
		return out
	}
	if json.Unmarshal(raw, &out) != nil || out == nil {
		return map[string]seedDatasetMeta{}
	}
	return out
}

func saveSeedDatasetRegistry(path string, reg map[string]seedDatasetMeta) error {
	raw, err := seedMarshalIndent(reg)
	if err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, raw, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// ensureSeedDatasetRegistered 首次登记;已存在则保持原 CreatedAt 不变。
func ensureSeedDatasetRegistered(path, datasetID, seedPhrase string) error {
	if datasetID == "" || seedPhrase == "" {
		return nil
	}
	reg := loadSeedDatasetRegistry(path)
	if _, ok := reg[datasetID]; ok {
		return nil
	}
	reg[datasetID] = seedDatasetMeta{
		SeedPhrase: seedPhrase,
		CreatedAt:  time.Now().UnixMilli(),
	}
	return saveSeedDatasetRegistry(path, reg)
}

// removeSeedDatasetRegistered 删除登记项(数据集本地记录被删时同步)。
func removeSeedDatasetRegistered(path, datasetID string) error {
	reg := loadSeedDatasetRegistry(path)
	if _, ok := reg[datasetID]; !ok {
		return nil
	}
	delete(reg, datasetID)
	return saveSeedDatasetRegistry(path, reg)
}
