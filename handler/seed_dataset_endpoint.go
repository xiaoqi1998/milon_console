package handler

import (
	"net/http"
	"os"
	"sort"
	"strings"

	"milon-api-server/types"

	"github.com/gin-gonic/gin"
)

// ==================== 播种器:数据集总览(状态文件只读视图) ====================
// GET /api/tool/seed/dataset — 读断点状态文件,按 configHash 命名空间汇总,
// 供总览页展示"当前生效数据集"(各模块完成阶段 + 代币/SFT 地址等原始产物)。
// 只读不改状态;产物原样透出,展示层自行取用。

type seedDatasetEntry struct {
	DatasetID  string                    `json:"datasetId"`            // 16 hex;v1 遗留(无前缀键)为 ""
	SeedPhrase string                    `json:"seedPhrase,omitempty"` // 从登记表取;未登记则空
	Legacy     bool                      `json:"legacy"`               // 登记表里查不到 = 旧数据
	Entities   seedDatasetEntities       `json:"entities"`             // 结构化实体视图
	Modules    map[string]map[string]any `json:"modules"`              // 模块 → 阶段 → 产物(原始)
	StageCount int                       `json:"stageCount"`
}

// redactSeedDatasetStages 对 stage 产物做出口脱敏：pqsigners:/pqowner: 阶段
// 在 state 里存的是明文 FN-DSA-512 私钥（2562 hex，运行时多签签名要用，
// 见 seed_pq_signers.go），但本端点是展示出口，前端不消费私钥——曾原样透出
// 造成私钥经 HTTP 泄漏（审查缺陷 D-01）。递归剥离 privateKey 字段，保留
// publicKey/address 供排查；只深拷贝被脱敏的 stage，普通 stage 原样透出。
func redactSeedDatasetStages(stages map[string]any) map[string]any {
	out := stages
	copied := false
	for name, v := range stages {
		if !strings.HasPrefix(name, "pqsigners:") && !strings.HasPrefix(name, "pqowner:") {
			continue
		}
		if !copied {
			cp := make(map[string]any, len(stages))
			for k, item := range stages {
				cp[k] = item
			}
			out = cp
			copied = true
		}
		out[name] = redactSeedPqValue(v)
	}
	return out
}

// redactSeedPqValue 递归拷贝并剥离 privateKey 字段（owner 是单对象，
// signers 是数组载体，两种都要覆盖）。
func redactSeedPqValue(v any) any {
	switch t := v.(type) {
	case []any:
		out := make([]any, len(t))
		for i, item := range t {
			out[i] = redactSeedPqValue(item)
		}
		return out
	case map[string]any:
		out := make(map[string]any, len(t))
		for k, item := range t {
			if k == "privateKey" {
				continue
			}
			out[k] = redactSeedPqValue(item)
		}
		return out
	default:
		return v
	}
}

func (h *SeedJobHandler) SeedDataset(c *gin.Context) {
	// 可选过滤:多数据集并存时前端须按当前 datasetId 取,不能硬取第一个
	// (字典序第一个不是「当前正在用的」)。未知 id 返回空列表,不是 404。
	wantID := strings.TrimSpace(c.Query("datasetId"))
	st := LoadSeedState(h.statePath)
	entries := map[string]*seedDatasetEntry{}
	get := func(hash string) *seedDatasetEntry {
		if entries[hash] == nil {
			entries[hash] = &seedDatasetEntry{DatasetID: hash, Modules: map[string]map[string]any{}}
		}
		return entries[hash]
	}
	for key, stages := range st.Data() {
		hash := ""
		module := key
		if i := strings.Index(key, ":"); i >= 0 {
			hash, module = key[:i], key[i+1:]
		}
		if wantID != "" && hash != wantID {
			continue
		}
		e := get(hash)
		e.Modules[module] = redactSeedDatasetStages(stages)
		e.StageCount += len(stages)
	}
	// 补齐登记表信息 + 结构化实体视图
	reg := loadSeedDatasetRegistry(seedDatasetRegistryPath)
	for hash, e := range entries {
		if meta, ok := reg[hash]; ok {
			e.SeedPhrase = meta.SeedPhrase
		} else if hash != "" {
			e.Legacy = true // 登记表里没有 = 旧数据(命名空间口径变更前产生)
		}
		if stages, ok := e.Modules[seedActionsModule]; ok {
			e.Entities = deriveSeedEntities(stages)
		} else {
			e.Entities = deriveSeedEntities(map[string]any{})
		}
	}

	hashes := make([]string, 0, len(entries))
	for hash := range entries {
		hashes = append(hashes, hash)
	}
	sort.Strings(hashes)
	out := make([]seedDatasetEntry, 0, len(hashes))
	for _, hash := range hashes {
		out = append(out, *entries[hash])
	}
	var updatedAt int64
	if fi, err := os.Stat(h.statePath); err == nil {
		updatedAt = fi.ModTime().UnixMilli()
	}
	c.PureJSON(http.StatusOK, types.SuccessResponse(gin.H{
		"datasets":  out,
		"updatedAt": updatedAt,
	}, "ok"))
}
