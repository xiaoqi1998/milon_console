package handler

import (
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"strings"
	"time"

	milon "github.com/milon-labs/milon-go-sdk"
	"github.com/milon-labs/milon-go-sdk/lib"
)

// ==================== 体检中心:L0 环境体检 ====================
// 查「跑体检的这台服务与它所连的链/节点/配置是否正常」:
//   服务自身、配置 chainId 与链头一致、当前 RPC 是否命中废弃地址、
//   多节点可达/高度差/分叉、链头新鲜度、链重置、本地数据完整性、IDL 完整性。
// 探测结果先聚合成 checkupEnvSnapshot(纯数据),再由 checkupEnvItems 产出检查项,
// 便于单测(不连网)。

const (
	checkupExpectIDLMethods  = 357
	checkupDefaultNodeDiff   = 5
	checkupDefaultHeadFreshS = 60
	checkupDeprecatedRPCsEnv = "CHECKUP_DEPRECATED_RPCS"
)

// checkupNodeInfo 单个网络的探测结果。
type checkupNodeInfo struct {
	Name        string `json:"name"`
	URL         string `json:"url,omitempty"`
	Reachable   bool   `json:"reachable"`
	Height      uint64 `json:"height,omitempty"`
	ChainID     uint64 `json:"chainId,omitempty"`
	GenesisHash string `json:"genesisHash,omitempty"`
	LatencyMs   int64  `json:"latencyMs,omitempty"`
	Err         string `json:"err,omitempty"`
}

// checkupEnvSnapshot L0 探测快照(纯数据,可单测)。
type checkupEnvSnapshot struct {
	SelfOK          bool              `json:"selfOk"`
	SelfVersion     string            `json:"selfVersion,omitempty"`
	DataDirOK       bool              `json:"dataDirOk"`
	ConfigChainID   uint64            `json:"configChainId,omitempty"`
	HeadChainID     uint64            `json:"headChainId,omitempty"`
	CurrentRPC      string            `json:"currentRpc,omitempty"`
	DeprecatedRPCs  []string          `json:"deprecatedRpcs,omitempty"`
	Nodes           []checkupNodeInfo `json:"nodes,omitempty"`
	HeadHeight      uint64            `json:"headHeight,omitempty"`
	HeadTS          int64             `json:"headTs,omitempty"`
	NowMs           int64             `json:"nowMs"`
	MaxNodeDiff     uint64            `json:"maxNodeDiff,omitempty"`
	HeadFreshSecs   int64             `json:"headFreshSecs,omitempty"`
	LastGenesisHash string            `json:"lastGenesisHash,omitempty"`
	CurGenesisHash  string            `json:"curGenesisHash,omitempty"`
	IDLApps         int               `json:"idlApps,omitempty"`
	IDLMethods      int               `json:"idlMethods,omitempty"`
	ExpectMethods   int               `json:"expectMethods,omitempty"`
	SeedDatasetCnt  int               `json:"seedDatasetCount,omitempty"`
}

// checkupRedactURL 只保留 scheme://host/path,去掉可能存在的凭据与查询参数。
func checkupRedactURL(raw string) string {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Host == "" {
		return ""
	}
	return u.Scheme + "://" + u.Host + u.Path
}

// checkupDeprecatedRPCs 从 env 读已知废弃 RPC 列表(逗号分隔,支持完整 URL 或 host 片段)。
func checkupDeprecatedRPCs() []string {
	v := strings.TrimSpace(os.Getenv(checkupDeprecatedRPCsEnv))
	if v == "" {
		return nil
	}
	out := make([]string, 0, 4)
	for _, p := range strings.Split(v, ",") {
		if s := strings.TrimSpace(p); s != "" {
			out = append(out, s)
		}
	}
	return out
}

// checkupRPCIsDeprecated 当前 RPC 是否命中废弃列表。
func checkupRPCIsDeprecated(current string, deprecated []string) (string, bool) {
	cur := strings.ToLower(strings.TrimRight(checkupRedactURL(current), "/"))
	if cur == "" {
		return "", false
	}
	for _, d := range deprecated {
		dd := strings.ToLower(strings.TrimRight(checkupRedactURL(d), "/"))
		if dd == "" {
			dd = strings.ToLower(strings.TrimSpace(d))
		}
		if dd == "" {
			continue
		}
		if cur == dd || strings.Contains(cur, dd) {
			return d, true
		}
	}
	return "", false
}

// checkupDataDirOK 本地 data 目录存在且关键 JSON 可解析。
func checkupDataDirOK() bool {
	if st, err := os.Stat("data"); err != nil || !st.IsDir() {
		return false
	}
	for _, p := range []string{seedStatePath, seedDatasetRegistryPath} {
		raw, err := os.ReadFile(p)
		if err != nil || len(raw) == 0 {
			continue
		}
		var m map[string]any
		if json.Unmarshal(raw, &m) != nil {
			return false
		}
	}
	return true
}

// collectCheckupEnv 采集 L0 快照(真实调 SDK;调用方负责超时)。
func collectCheckupEnv(cc *checkupCtx) checkupEnvSnapshot {
	s := checkupEnvSnapshot{
		NowMs:          checkupNow(),
		ExpectMethods:  checkupExpectIDLMethods,
		MaxNodeDiff:    checkupDefaultNodeDiff,
		HeadFreshSecs:  checkupDefaultHeadFreshS,
		DeprecatedRPCs: checkupDeprecatedRPCs(),
	}
	if cc == nil {
		return s
	}
	s.SelfOK = cc.MC != nil
	s.SelfVersion = GetBuildInfo().GitCommit
	s.DataDirOK = checkupDataDirOK()
	if cc.MC != nil {
		if pds := cc.MC.GetAllPd(); pds != nil {
			s.IDLApps = len(pds)
			for _, pd := range pds {
				if pd != nil {
					s.IDLMethods += len(pd.IDL.Instructions)
				}
			}
		}
	}
	if cc.NM != nil {
		for _, ni := range cc.NM.ListNetworks() {
			node := checkupNodeInfo{Name: ni.Name, URL: checkupRedactURL(ni.RpcUrl)}
			mc, _, err := cc.NM.ClientFor(ni.Name)
			if err != nil || mc == nil {
				if err != nil {
					node.Err = err.Error()
				} else {
					node.Err = "no client"
				}
				s.Nodes = append(s.Nodes, node)
				continue
			}
			start := time.Now()
			chainID, height, gHash, _, herr := chainHeadInfo(mc)
			node.LatencyMs = time.Since(start).Milliseconds()
			if herr != nil {
				node.Err = herr.Error()
			} else {
				node.Reachable = true
				node.Height = height
				node.ChainID = chainID
				node.GenesisHash = gHash
			}
			s.Nodes = append(s.Nodes, node)
			if ni.Current {
				s.CurrentRPC = ni.RpcUrl
				s.ConfigChainID = ni.ChainId
				if node.Reachable {
					s.HeadChainID = chainID
					s.HeadHeight = height
					s.CurGenesisHash = gHash
					if bres, berr := mc.GetBlockByHeight(height, milon.WithRequestID(lib.RequestID(checkupNow()))); berr == nil && bres.BodyBlock != nil {
						s.HeadTS = int64(bres.BodyBlock.Timestamp)
					}
				}
			}
		}
	}
	if s.CurGenesisHash != "" && s.HeadChainID != 0 {
		if prev, ok := loadChainSeen(seedChainSeenPath, s.HeadChainID); ok {
			s.LastGenesisHash = prev.GenesisHash
		}
	}
	s.SeedDatasetCnt = len(loadSeedDatasetRegistry(seedDatasetRegistryPath))
	return s
}

// checkupEnvItems 把 L0 快照转成检查项(纯函数)。
func checkupEnvItems(s checkupEnvSnapshot) []CheckupItem {
	items := []CheckupItem{}
	add := func(it CheckupItem) { items = append(items, it) }

	maxDiff := s.MaxNodeDiff
	if maxDiff == 0 {
		maxDiff = checkupDefaultNodeDiff
	}
	freshSecs := s.HeadFreshSecs
	if freshSecs == 0 {
		freshSecs = checkupDefaultHeadFreshS
	}

	// 1. 服务自身
	{
		it := CheckupItem{ID: "L0.env.self", Layer: "L0", Group: "env", Title: "服务自身", Status: CheckupStatusPass}
		if s.SelfOK {
			it.Conclusion = "服务运行中,已取得网络客户端"
		} else {
			it.Status = CheckupStatusFail
			it.Category = CheckupCatAPIError
			it.Conclusion = "未取得网络客户端(当前网络不可用)"
		}
		it.Evidence = map[string]any{"version": s.SelfVersion, "selfOk": s.SelfOK}
		add(it)
	}

	// 2. 配置 chainId vs 链头 chainId
	{
		it := CheckupItem{ID: "L0.env.chainid", Layer: "L0", Group: "env", Title: "chainId 一致性", Status: CheckupStatusPass}
		switch {
		case s.ConfigChainID == 0:
			it.Status = CheckupStatusSkip
			it.Conclusion = "未配置 chainId 基线"
		case s.HeadChainID == 0:
			it.Status = CheckupStatusSkip
			it.Conclusion = "链头不可达,无法比对 chainId"
		case s.ConfigChainID == s.HeadChainID:
			it.Conclusion = fmt.Sprintf("配置 chainId=%d 与链头一致", s.ConfigChainID)
		default:
			it.Status = CheckupStatusFail
			it.Category = CheckupCatConfig
			it.Conclusion = fmt.Sprintf("配置 chainId=%d 与链头 %d 不一致", s.ConfigChainID, s.HeadChainID)
		}
		it.Evidence = map[string]any{"configChainId": s.ConfigChainID, "headChainId": s.HeadChainID}
		add(it)
	}

	// 3. RPC 废弃地址
	{
		it := CheckupItem{ID: "L0.env.rpc_deprecated", Layer: "L0", Group: "env", Title: "RPC 地址有效性", Status: CheckupStatusPass}
		if strings.TrimSpace(s.CurrentRPC) == "" {
			it.Status = CheckupStatusSkip
			it.Conclusion = "当前网络无 RPC 地址"
		} else if hit, ok := checkupRPCIsDeprecated(s.CurrentRPC, s.DeprecatedRPCs); ok {
			it.Status = CheckupStatusWarn
			it.Category = CheckupCatConfig
			it.Conclusion = "当前 RPC 命中已知废弃地址: " + checkupRedactURL(hit)
		} else {
			it.Conclusion = "当前 RPC 未命中废弃列表"
		}
		it.Evidence = map[string]any{"rpc": checkupRedactURL(s.CurrentRPC)}
		add(it)
	}

	// 4. 多节点可达性
	{
		it := CheckupItem{ID: "L0.env.nodes", Layer: "L0", Group: "env", Title: "多节点可达性", Status: CheckupStatusPass}
		if len(s.Nodes) == 0 {
			it.Status = CheckupStatusSkip
			it.Conclusion = "未配置多节点"
		} else {
			var bad []string
			for _, n := range s.Nodes {
				if !n.Reachable {
					bad = append(bad, n.Name)
				}
			}
			if len(bad) > 0 {
				it.Status = CheckupStatusWarn
				it.Category = CheckupCatAPIError
				it.Conclusion = fmt.Sprintf("%d/%d 个节点不可达: %s", len(bad), len(s.Nodes), strings.Join(bad, ","))
			} else {
				it.Conclusion = fmt.Sprintf("%d 个节点全部可达", len(s.Nodes))
			}
		}
		it.Evidence = map[string]any{"nodes": s.Nodes}
		add(it)
	}

	// 5. 节点高度差
	{
		it := CheckupItem{ID: "L0.env.node_height_diff", Layer: "L0", Group: "env", Title: "节点高度差", Status: CheckupStatusPass}
		var reachable []checkupNodeInfo
		for _, n := range s.Nodes {
			if n.Reachable {
				reachable = append(reachable, n)
			}
		}
		if len(reachable) < 2 {
			it.Status = CheckupStatusSkip
			it.Conclusion = "可达节点不足 2 个,无法比较高度差"
		} else {
			lo, hi := reachable[0], reachable[0]
			for _, n := range reachable[1:] {
				if n.Height < lo.Height {
					lo = n
				}
				if n.Height > hi.Height {
					hi = n
				}
			}
			diff := hi.Height - lo.Height
			if diff > maxDiff {
				it.Status = CheckupStatusFail
				it.Category = CheckupCatConfig
				it.Conclusion = fmt.Sprintf("高度差 %d 超阈值 %d(最高 %s=%d,最低 %s=%d)", diff, maxDiff, hi.Name, hi.Height, lo.Name, lo.Height)
			} else {
				it.Conclusion = fmt.Sprintf("高度差 %d ≤ 阈值 %d", diff, maxDiff)
			}
			it.Evidence = map[string]any{"diff": diff, "maxAllowed": maxDiff, "highest": hi.Name, "lowest": lo.Name}
		}
		add(it)
	}

	// 6. 分叉检测(genesis 或 chainId 不一致)
	{
		it := CheckupItem{ID: "L0.env.fork", Layer: "L0", Group: "env", Title: "分叉检测", Status: CheckupStatusPass}
		gen := map[string]bool{}
		cids := map[uint64]bool{}
		n := 0
		for _, nd := range s.Nodes {
			if !nd.Reachable {
				continue
			}
			n++
			if nd.GenesisHash != "" {
				gen[nd.GenesisHash] = true
			}
			if nd.ChainID != 0 {
				cids[nd.ChainID] = true
			}
		}
		if n < 2 {
			it.Status = CheckupStatusSkip
			it.Conclusion = "可达节点不足 2 个,无法检测分叉"
		} else if len(gen) > 1 || len(cids) > 1 {
			it.Status = CheckupStatusFail
			it.Category = CheckupCatConfig
			it.Conclusion = fmt.Sprintf("节点间不一致: 创世哈希 %d 种, chainId %d 种", len(gen), len(cids))
		} else {
			it.Conclusion = "各节点创世哈希与 chainId 一致"
		}
		add(it)
	}

	// 7. 链头新鲜度
	{
		it := CheckupItem{ID: "L0.env.head_fresh", Layer: "L0", Group: "env", Title: "链头新鲜度", Status: CheckupStatusPass}
		if s.HeadTS == 0 {
			it.Status = CheckupStatusSkip
			it.Conclusion = "链头时间戳不可用"
		} else {
			age := s.NowMs - s.HeadTS
			if age < 0 {
				age = 0
			}
			if age > freshSecs*1000 {
				it.Status = CheckupStatusFail
				it.Category = CheckupCatAPIError
				it.Conclusion = fmt.Sprintf("最新块已滞后 %d 秒(阈值 %d 秒),链可能停滞", age/1000, freshSecs)
			} else {
				it.Conclusion = fmt.Sprintf("最新块距今 %d 毫秒", age)
			}
			it.Evidence = map[string]any{"headTs": s.HeadTS, "nowMs": s.NowMs, "ageMs": age, "thresholdSecs": freshSecs}
		}
		add(it)
	}

	// 8. 链重置观测
	{
		it := CheckupItem{ID: "L0.env.chain_reset", Layer: "L0", Group: "env", Title: "链重置观测", Status: CheckupStatusPass}
		switch {
		case s.LastGenesisHash == "":
			it.Status = CheckupStatusSkip
			it.Conclusion = "首次观测,无上次创世哈希可比较"
		case s.CurGenesisHash == "":
			it.Status = CheckupStatusSkip
			it.Conclusion = "当前创世哈希不可用"
		case s.LastGenesisHash == s.CurGenesisHash:
			it.Conclusion = "创世哈希未变化"
		default:
			it.Status = CheckupStatusWarn
			it.Conclusion = "创世哈希变化,链可能已重置(本地旧数据已失效)"
		}
		it.Evidence = map[string]any{"lastGenesisHash": s.LastGenesisHash, "curGenesisHash": s.CurGenesisHash}
		add(it)
	}

	// 9. 本地数据完整性
	{
		it := CheckupItem{ID: "L0.env.local_data", Layer: "L0", Group: "env", Title: "本地数据完整性", Status: CheckupStatusPass}
		if s.DataDirOK {
			it.Conclusion = fmt.Sprintf("data 目录可读,播种数据集 %d 个", s.SeedDatasetCnt)
		} else {
			it.Status = CheckupStatusWarn
			it.Category = CheckupCatConfig
			it.Conclusion = "data 目录缺失或关键 JSON 损坏"
		}
		it.Evidence = map[string]any{"dataDirOk": s.DataDirOK, "seedDatasets": s.SeedDatasetCnt}
		add(it)
	}

	// 10. IDL 完整性
	{
		it := CheckupItem{ID: "L0.env.idl", Layer: "L0", Group: "env", Title: "IDL 完整性", Status: CheckupStatusPass}
		switch {
		case s.IDLApps == 0:
			it.Status = CheckupStatusWarn
			it.Category = CheckupCatConfig
			it.Conclusion = "IDL 未加载"
		case s.ExpectMethods > 0 && s.IDLMethods != s.ExpectMethods:
			it.Status = CheckupStatusWarn
			it.Category = CheckupCatConfig
			it.Conclusion = fmt.Sprintf("IDL 方法数 %d(%d 个 app),期望 %d,可能发生 IDL 升级或漂移", s.IDLMethods, s.IDLApps, s.ExpectMethods)
		default:
			it.Conclusion = fmt.Sprintf("IDL %d 个 app / %d 个方法,符合预期", s.IDLApps, s.IDLMethods)
		}
		it.Evidence = map[string]any{"apps": s.IDLApps, "methods": s.IDLMethods, "expectMethods": s.ExpectMethods}
		add(it)
	}

	return items
}

func init() {
	registerCheckupLayer(checkupLayerDef{
		Layer: "L0", Title: "环境体检", DefaultScheduled: true,
		Fn: func(cc *checkupCtx) []CheckupItem {
			return checkupEnvItems(collectCheckupEnv(cc))
		},
	})
}
