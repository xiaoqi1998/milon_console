package handler

import "time"

// ==================== 体检中心:数据模型 ====================
// 体检中心(Checkup Center)是独立于 8 个既有页签的「现在一切正常吗」体检能力。
// 六层: L0 环境 / L1 接口 / L2 三方对账 / L3 业务不变量 / L4 时间维回归 / L5 场景用例。
// 结果统一落盘 data/checkup/ ,页面只读展示;详见
// docs/superpowers/specs/2026-12-17-checkup-center-design.md 。

// 检查项状态。
const (
	CheckupStatusPass = "pass"
	CheckupStatusWarn = "warn"
	CheckupStatusFail = "fail"
	CheckupStatusSkip = "skip"
)

// 差异分类(与状态配合使用;pass 时为空)。
const (
	CheckupCatFlaky     = "flaky"     // 抖动:首次失败/不一致,重试通过
	CheckupCatLag       = "lag"       // 索引滞后
	CheckupCatPrecision = "precision" // 精度/单位差异可解释
	CheckupCatMissing   = "missing"   // 索引缺失对象/空列表
	CheckupCatDirty     = "dirty"     // 重读确认后仍不一致(真实差异)
	CheckupCatBlind     = "blind"     // 盲区:链上无对照,只能索引自洽
	CheckupCatAPIError  = "api_error" // 接口/链上取数失败(本服务或链端问题)
	CheckupCatUpstream  = "upstream"  // 上游 scan 索引异常(传输失败/5xx/scan 内部错误码),不算脏数据
	CheckupCatInvariant = "invariant" // 不变量违背
	CheckupCatConfig    = "config"    // 配置漂移
	CheckupCatObserved  = "observed"  // 观察项(负例被拒但码不同等)
	CheckupCatCase      = "case"      // L5 用例断言失败/用例文件非法
)

// 运行状态。
const (
	CheckupRunRunning     = "running"
	CheckupRunDone        = "done"
	CheckupRunInterrupted = "interrupted"
)

// 运行模式。
const (
	CheckupModeReadonly = "readonly"
	CheckupModeWrite    = "write"
)

// 历史保留时长:3 个月(90 天)。
const checkupRetentionMs int64 = 90 * 24 * 3600 * 1000

// CheckupItem 单条检查项。ID 稳定( <layer>.<group>.<target>.<field> ),
// 是 L4 diff / 基线 / 趋势的键。
type CheckupItem struct {
	ID         string         `json:"id"`
	Layer      string         `json:"layer"`
	Group      string         `json:"group"`
	Title      string         `json:"title"`
	Target     map[string]any `json:"target,omitempty"`
	Status     string         `json:"status"`
	Category   string         `json:"category,omitempty"`
	Conclusion string         `json:"conclusion,omitempty"`
	Evidence   map[string]any `json:"evidence,omitempty"`
}

// CheckupLayer 一层体检结果。
type CheckupLayer struct {
	Layer string        `json:"layer"`
	Title string        `json:"title"`
	Items []CheckupItem `json:"items"`
}

// CheckupLayerCount 单层计数。
type CheckupLayerCount struct {
	Pass  int `json:"pass"`
	Warn  int `json:"warn"`
	Fail  int `json:"fail"`
	Skip  int `json:"skip"`
	Blind int `json:"blind"`
}

// CheckupSummary 汇总计数。Blind 是横切计数:Category==blind 的项只计入 Blind,
// 不再计入 Warn(它们状态通常是 warn,但不该拉低健康度——"测不了"不等于"有问题")。
type CheckupSummary struct {
	Total      int                          `json:"total"`
	Pass       int                          `json:"pass"`
	Warn       int                          `json:"warn"`
	Fail       int                          `json:"fail"`
	Skip       int                          `json:"skip"`
	Blind      int                          `json:"blind"`
	DurationMs int64                        `json:"durationMs,omitempty"`
	ByLayer    map[string]CheckupLayerCount `json:"byLayer,omitempty"`
}

// checkupTarget 体检的目标对象(账户/代币/SFT/交易/区块)。
type checkupTarget struct {
	Kind    string `json:"kind"`
	Address string `json:"address"`
	Label   string `json:"label,omitempty"`
}

// checkupTargets 一次体检解析出的目标集合(L2 对账与 L3 不变量共用)。
type checkupTargets struct {
	Accounts []checkupTarget `json:"accounts,omitempty"`
	Tokens   []checkupTarget `json:"tokens,omitempty"`
	SFTs     []checkupTarget `json:"sfts,omitempty"`
	Txs      []checkupTarget `json:"txs,omitempty"`
	Blocks   []uint64        `json:"blocks,omitempty"`
}

// CheckupRun 一次体检的完整结果,落盘 runs/<id>.json。
type CheckupRun struct {
	ID           string         `json:"id"`
	Mode         string         `json:"mode"`    // readonly | write
	Trigger      string         `json:"trigger"` // manual | schedule
	Status       string         `json:"status"`  // running | done | interrupted
	Network      string         `json:"network,omitempty"`
	ChainID      uint64         `json:"chainId,omitempty"`
	Layers       []string       `json:"layers"` // 本次请求的层
	StartedAt    int64          `json:"startedAt"`
	FinishedAt   int64          `json:"finishedAt,omitempty"`
	DurationMs   int64          `json:"durationMs,omitempty"`
	ChainHead    map[string]any `json:"chainHead,omitempty"`
	Summary      CheckupSummary `json:"summary"`
	LayersData   []CheckupLayer `json:"layersData,omitempty"`
	BaselineDiff map[string]any `json:"baselineDiff,omitempty"`
	Error        string         `json:"error,omitempty"`
}

// CheckupIndexEntry index.json 里的运行摘要(不含 items,列表/趋势用)。
type CheckupIndexEntry struct {
	ID         string         `json:"id"`
	Mode       string         `json:"mode"`
	Trigger    string         `json:"trigger"`
	Status     string         `json:"status"`
	Network    string         `json:"network,omitempty"`
	StartedAt  int64          `json:"startedAt"`
	DurationMs int64          `json:"durationMs,omitempty"`
	Summary    CheckupSummary `json:"summary"`
}

// checkupRunToIndexEntry 从全量 run 抽摘要。
func checkupRunToIndexEntry(run *CheckupRun) CheckupIndexEntry {
	if run == nil {
		return CheckupIndexEntry{}
	}
	return CheckupIndexEntry{
		ID: run.ID, Mode: run.Mode, Trigger: run.Trigger, Status: run.Status,
		Network: run.Network, StartedAt: run.StartedAt, DurationMs: run.DurationMs,
		Summary: run.Summary,
	}
}

// summarizeCheckup 统计各状态计数(blind 优先于 status,见 CheckupSummary 说明)。
func summarizeCheckup(layers []CheckupLayer) CheckupSummary {
	s := CheckupSummary{ByLayer: map[string]CheckupLayerCount{}}
	for _, l := range layers {
		c := s.ByLayer[l.Layer]
		for _, it := range l.Items {
			s.Total++
			switch {
			case it.Category == CheckupCatBlind:
				s.Blind++
				c.Blind++
			case it.Status == CheckupStatusPass:
				s.Pass++
				c.Pass++
			case it.Status == CheckupStatusWarn:
				s.Warn++
				c.Warn++
			case it.Status == CheckupStatusFail:
				s.Fail++
				c.Fail++
			default:
				s.Skip++
				c.Skip++
			}
		}
		s.ByLayer[l.Layer] = c
	}
	return s
}

// checkupNow 便于测试注入当前时间。
var checkupNow = func() int64 { return time.Now().UnixMilli() }

// checkupValidRunID 运行 ID 只允许字母数字与连字符(防路径穿越)。
func checkupValidRunID(id string) bool {
	if id == "" || len(id) > 64 {
		return false
	}
	for _, c := range id {
		if (c >= '0' && c <= '9') || (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || c == '-' || c == '_' {
			continue
		}
		return false
	}
	return true
}
