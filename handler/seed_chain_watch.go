package handler

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// ==================== 播种器:链重置检测 ====================
// 链上没有「创世完成」标志位,但每次重置都会产生新的 genesisHash(block 0 哈希)。
// 把它与本地记录的上次值比对,即可判定「这条链是否被重建」。
//
// 记录文件:data/seed_chain_seen.json
//   {"10010": {"genesisHash":"...", "firstSeenAt":ms, "lastSeenAt":ms}}
// 自动生成配置:data/seed_auto.json
//   {"enabled":false, "preset":"standard"}

const (
	seedChainSeenPath = "data/seed_chain_seen.json"
	seedAutoConfigPath = "data/seed_auto.json"
)

// chainSeenRecord 单个 chainId 的链标识记录。
// GenesisTimeMs 取自链上 block 0 的 timestamp(真正的创世时间);
// FirstSeenAt 是本地第一次观测到该链的时间(链上取不到时才用它兜底)。
type chainSeenRecord struct {
	GenesisHash   string `json:"genesisHash"`
	GenesisTimeMs int64  `json:"genesisTimeMs"`
	FirstSeenAt   int64  `json:"firstSeenAt"`
	LastSeenAt    int64  `json:"lastSeenAt"`
	// pending:检测到新创世、但自动生成尚未被触发。落盘而非一次性消费——
	// 谁先观测(前端 /chain-status 或 watcher)都不会把重置信号弄丢,
	// 直到自动任务真的起起来才由 consumeChainPending 清掉。
	// 旧文件无这三个字段 = 无 pending(向后兼容)。
	PendingReset       bool   `json:"pendingReset,omitempty"`
	PendingGenesisHash string `json:"pendingGenesisHash,omitempty"`
	PendingSince       int64  `json:"pendingSince,omitempty"`
}

func loadChainSeenAll(path string) map[string]chainSeenRecord {
	out := map[string]chainSeenRecord{}
	raw, err := os.ReadFile(path)
	if err != nil || len(raw) == 0 {
		return out
	}
	if json.Unmarshal(raw, &out) != nil || out == nil {
		return map[string]chainSeenRecord{}
	}
	return out
}

func saveChainSeenAll(path string, all map[string]chainSeenRecord) error {
	raw, err := seedMarshalIndent(all)
	if err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, raw, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

func loadChainSeen(path string, chainID uint64) (chainSeenRecord, bool) {
	all := loadChainSeenAll(path)
	rec, ok := all[chainIDKey(chainID)]
	return rec, ok
}

// seedChainSeenMu 观测文件互斥:SeedChainStatus(HTTP) 与 checkOnce(轮询器)
// 并发观测时,裸 load→改→save 会互相覆盖丢失对方的记录(审查 D-02)。
var seedChainSeenMu sync.Mutex

// recordChainSeen 记录一次观测。
//   - 已存在且哈希相同:保留 FirstSeenAt 与 GenesisTimeMs,只更新 LastSeenAt(pending 原样保留)
//   - 哈希变化(链重置):FirstSeenAt 重置为 now,GenesisTimeMs 用新链的创世时间,
//     并落 pending 标记(自动生成尚未触发)
func recordChainSeen(path string, chainID uint64, genesisHash string, genesisTimeMs, nowMs int64) error {
	seedChainSeenMu.Lock()
	defer seedChainSeenMu.Unlock()
	all := loadChainSeenAll(path)
	key := chainIDKey(chainID)
	rec, existed := all[key]
	reset := existed && chainResetDetected(rec, genesisHash)
	if !existed || reset {
		rec.FirstSeenAt = nowMs
	}
	if reset {
		rec.PendingReset = true
		rec.PendingGenesisHash = genesisHash
		rec.PendingSince = nowMs
	}
	rec.GenesisHash = genesisHash
	if genesisTimeMs > 0 {
		rec.GenesisTimeMs = genesisTimeMs
	}
	rec.LastSeenAt = nowMs
	all[key] = rec
	return saveChainSeenAll(path, all)
}

// consumeChainPending 消费 pending:仅当标记的创世哈希与当前一致时才清。
// 哈希不一致(读到的是另一条链 / 标记已过期)一律保留,避免误消费。
// 无记录或无 pending 时是幂等空操作。
func consumeChainPending(path string, chainID uint64, genesisHash string) error {
	seedChainSeenMu.Lock()
	defer seedChainSeenMu.Unlock()
	all := loadChainSeenAll(path)
	key := chainIDKey(chainID)
	rec, ok := all[key]
	if !ok || !rec.PendingReset || rec.PendingGenesisHash != genesisHash {
		return nil
	}
	rec.PendingReset = false
	rec.PendingGenesisHash = ""
	rec.PendingSince = 0
	all[key] = rec
	return saveChainSeenAll(path, all)
}

// clearChainPendingAll 清掉全部链的 pending(观测记录本身不动)。
// 用于「已经有人手动起过造数任务」的场景:否则 watcher 下一轮会因 pending 未消费
// 再起一个全量任务,造成重复造数。
func clearChainPendingAll(path string) error {
	seedChainSeenMu.Lock()
	defer seedChainSeenMu.Unlock()
	all := loadChainSeenAll(path)
	changed := false
	for k, rec := range all {
		if !rec.PendingReset && rec.PendingGenesisHash == "" && rec.PendingSince == 0 {
			continue
		}
		rec.PendingReset = false
		rec.PendingGenesisHash = ""
		rec.PendingSince = 0
		all[k] = rec
		changed = true
	}
	if !changed {
		return nil
	}
	return saveChainSeenAll(path, all)
}

// clearStaleSeedData 链重置后清空旧数据——链上已不存在,留着是脏数据。
// 清理范围:seed_state.json、数据集登记表、seed_jobs 落盘记录。
// 不动 seed_chain_seen.json(否则每次轮询都当首次,永远检测不到重置)。
// 返回清理的条目数(状态阶段数 + 登记项数 + job 文件数)。
func clearStaleSeedData(statePath, registryPath, jobsDir string) (int, error) {
	n := 0
	// 1) 断点状态(全局锁内改,与 runner/删除端点互斥——审查 D-02)
	if err := mutateSeedStateFile(statePath, func(st *SeedState) {
		for key, stages := range st.Data() {
			n += len(stages)
			st.DeleteKey(key)
		}
	}); err != nil {
		return n, err
	}
	// 2) 数据集登记表
	reg := loadSeedDatasetRegistry(registryPath)
	n += len(reg)
	if len(reg) > 0 {
		if err := saveSeedDatasetRegistry(registryPath, map[string]seedDatasetMeta{}); err != nil {
			return n, err
		}
	}
	// 3) job 落盘记录
	if ents, err := os.ReadDir(jobsDir); err == nil {
		for _, e := range ents {
			if e.IsDir() || !strings.HasSuffix(e.Name(), ".json") {
				continue
			}
			if os.Remove(filepath.Join(jobsDir, e.Name())) == nil {
				n++
			}
		}
	}
	return n, nil
}

// chainResetDetected 判定是否发生了链重置:
//   - 无历史记录(首次见到该链)→ false(不算重置)
//   - 历史哈希为空 → false(之前拿不到 genesisHash,无从比较)
//   - 当前哈希为空 → false(节点不提供,不能妄下结论)
//   - 哈希不同 → true
func chainResetDetected(prev chainSeenRecord, currentHash string) bool {
	if prev.GenesisHash == "" || currentHash == "" {
		return false
	}
	return prev.GenesisHash != currentHash
}

func chainIDKey(id uint64) string {
	return uintToString(id)
}

func uintToString(v uint64) string {
	if v == 0 {
		return "0"
	}
	buf := make([]byte, 0, 20)
	for v > 0 {
		buf = append([]byte{byte('0' + v%10)}, buf...)
		v /= 10
	}
	return string(buf)
}

// ==================== 自动生成配置 ====================

// seedAutoConfig 自动生成开关(默认关闭——会消耗水龙头额度)。
// LastJob 由服务端写入(首次启动 / 续跑),POST /auto 的入参不接受它。
type seedAutoConfig struct {
	Enabled bool        `json:"enabled"`
	Preset  string      `json:"preset"`
	LastJob *seedAutoJob `json:"lastJob,omitempty"`
}

func loadSeedAutoConfig(path string) seedAutoConfig {
	cfg := seedAutoConfig{Enabled: false, Preset: "standard"}
	raw, err := os.ReadFile(path)
	if err != nil || len(raw) == 0 {
		return cfg
	}
	var parsed seedAutoConfig
	if json.Unmarshal(raw, &parsed) != nil {
		return cfg
	}
	if parsed.Preset == "" {
		parsed.Preset = "standard"
	}
	return parsed
}

func saveSeedAutoConfig(path string, cfg seedAutoConfig) error {
	if cfg.Preset == "" {
		cfg.Preset = "standard"
	}
	raw, err := seedMarshalIndent(cfg)
	if err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, raw, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// seedNowMs 便于测试注入(当前实现直接取系统时间)。
var seedNowMs = func() int64 { return time.Now().UnixMilli() }

// pruneSeedNamespaces 清掉不在 keep 集合里的命名空间(链重置后旧链残留)。
// 返回清理的模块键数。keep 为空 = 全清。
func pruneSeedNamespaces(statePath string, keep map[string]bool) (int, error) {
	n := 0
	err := mutateSeedStateFile(statePath, func(st *SeedState) { // 全局锁内改(审查 D-02)
		for key := range st.Data() {
			ns := key
			if i := strings.Index(key, ":"); i >= 0 {
				ns = key[:i]
			}
			if keep[ns] {
				continue
			}
			st.DeleteKey(key)
			n++
		}
	})
	if n == 0 {
		return 0, nil
	}
	return n, err
}
