package handler

import (
	"context"
	"fmt"
	"os"
	"strings"
	"sync"
	"time"

	"milon-api-server/client"
	"milon-api-server/types"

	"github.com/gin-gonic/gin"
	milon "github.com/milon-labs/milon-go-sdk"
)

// ==================== 播种器:链重置定时轮询 ====================
// 定时检测链头。发现新创世(genesisHash 变化)时:
//   1. 清空本地旧数据(链上已不存在)
//   2. 若自动生成开关打开 → 按预设起一个全量任务
// 失败只记录,不阻塞下一周期(下周期自然重试)。

// seedChainPollIntervalDefault 轮询周期默认值。
// 原为 10 分钟:2026-12-17 实测创世 11:06:13 → 自动起任务 11:15:29,空窗 9 分 16 秒,
// 且重置信号被前端 /chain-status 抢消费。降到 1 分钟把空窗压到分钟级。
const seedChainPollIntervalDefault = time.Minute

// seedChainPollInterval 实际轮询周期:默认 1 分钟,可用环境变量
// SEED_CHAIN_POLL_INTERVAL(time.ParseDuration 语法,如 30s / 2m)覆盖;
// 未设 / 非法 / 非正数一律回落默认值。
func seedChainPollInterval() time.Duration {
	raw := strings.TrimSpace(os.Getenv("SEED_CHAIN_POLL_INTERVAL"))
	if raw == "" {
		return seedChainPollIntervalDefault
	}
	d, err := time.ParseDuration(raw)
	if err != nil || d <= 0 {
		return seedChainPollIntervalDefault
	}
	return d
}

// seedAutoNeedFirst 是否需要「首次生成」(而非续跑)。
// pending 优先于 hasSeedData:新链创世若给 admin 预分了余额,余额兜底会把
// hasSeedData 判成 true,此时仍须按 pending 造数,否则永远不造。
func seedAutoNeedFirst(reset, pending, hasSeedData bool) bool {
	return reset || pending || !hasSeedData
}

// chainWatcher 轮询器状态(便于前端查询最近一次结果)。
type chainWatcher struct {
	mu         sync.Mutex
	lastCheck  int64
	lastStatus *seedChainStatus
	lastError  string
	lastAutoJob string
}

var seedChainWatcher = &chainWatcher{}

func (w *chainWatcher) snapshot() gin.H {
	w.mu.Lock()
	lastJob := w.lastAutoJob
	lastCheck, lastErr, lastStatus := w.lastCheck, w.lastError, w.lastStatus
	w.mu.Unlock()
	return gin.H{
		"lastCheckAt":     lastCheck,
		"lastError":       lastErr,
		"lastAutoJobId":   lastJob,
		"status":          lastStatus,
		"autoJob":         seedAutoJobView(lastJob),
		"pollIntervalSec": int(seedChainPollInterval().Seconds()),
	}
}

// StartChainWatch 启动后台轮询。nm 用于取当前网络 client。
// 立即先跑一次(不等 10 分钟),之后按间隔重复。
func StartChainWatch(ctx context.Context, nm *client.NetworkManager, h *SeedJobHandler) {
	go func() {
		// 启动后稍等,避免和启动日志/首次请求抢资源
		select {
		case <-ctx.Done():
			return
		case <-time.After(5 * time.Second):
		}
		checkOnce(nm, h)

		ticker := time.NewTicker(seedChainPollInterval())
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				checkOnce(nm, h)
			}
		}
	}()
}

// checkOnce 单次检测。无 client / 查询失败只记错误。
func checkOnce(nm *client.NetworkManager, h *SeedJobHandler) {
	if nm == nil {
		return
	}
	mc, _ := nm.GetCurrent()
	if mc == nil {
		seedChainWatcher.setError("无可用网络 client")
		return
	}
	chainID, height, gHash, gTime, err := chainHeadInfo(mc)
	if err != nil {
		seedChainWatcher.setError("查链头失败: " + err.Error())
		return
	}

	prev, hadPrev := loadChainSeen(seedChainSeenPath, chainID)
	reset := hadPrev && chainResetDetected(prev, gHash)
	// pending:上一轮(或前端 /chain-status)已观测到新创世,但自动生成还没起起来。
	// 必须与当前创世哈希一致才算数,避免把别的链/旧链的标记误消费。
	pending := hadPrev && prev.PendingReset && prev.PendingGenesisHash == gHash
	// roundErr:本轮自动生成阶段出的错。原先这些错走 setError,但函数末尾会无条件
	// 把 lastError 清空,导致「自动生成启动失败」在 /chain-watch 里看不见——排查
	// 「为什么没自动造数」时最关键的一条信息恰好丢了。改为末尾统一写入。
	var roundErr string

	status := &seedChainStatus{
		ChainID: chainID, BlockHeight: height,
		GenesisHash: gHash, GenesisTimeMs: gTime, ResetDetected: reset,
		PendingReset: reset || pending,
	}
	if hadPrev {
		status.LastSeenHash = prev.GenesisHash
		status.FirstSeenAt = prev.FirstSeenAt
	}
	if gTime > 0 {
		status.GenesisTimeISO = msToISO(gTime)
	}

	if reset {
		n, cerr := clearStaleSeedData(h.statePath, seedDatasetRegistryPath, seedJobDir())
		if cerr != nil {
			seedChainWatcher.setError("清空旧数据失败: " + cerr.Error())
			return
		}
		status.ClearedStages = n
	}
	if err := recordChainSeen(seedChainSeenPath, chainID, gHash, gTime, seedNowMs()); err != nil {
		seedChainWatcher.setError("写链标识记录失败: " + err.Error())
		return
	}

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

	// 自动生成:开关打开 + 当前无任务在跑 + (重置 / pending / 无数据 → 首次;否则检测中断续跑)
	if auto.Enabled && !h.isAnyRunning() {
		needFirst := seedAutoNeedFirst(reset, pending, status.HasSeedData)
		snap, found := seedJobSnapshot{}, false
		if auto.LastJob != nil {
			snap, found = loadSeedJobSnapshot(auto.LastJob.ID)
		}
		resume := !needFirst && seedShouldResumeAuto(auto, gHash, snap, found, false)
		if needFirst || resume {
			jobID, aerr := h.startAutoSeed(mc, auto.Preset)
			if aerr != nil {
				roundErr = "自动生成启动失败: " + aerr.Error()
			} else {
				count := 0
				if resume && auto.LastJob != nil {
					count = auto.LastJob.ResumeCount + 1
					snap.Status = "interrupted"
					snap.FinishedAt = seedNowMs()
					snap.Error = "原任务中断，已启动续跑任务 " + jobID
					if err := saveSeedJobSnapshot(snap); err != nil {
						roundErr = "保存中断任务状态失败: " + err.Error()
					}
				}
				auto.LastJob = &seedAutoJob{ID: jobID, Preset: auto.Preset,
					GenesisHash: gHash, StartedAt: seedNowMs(), ResumeCount: count}
				if serr := saveSeedAutoConfig(seedAutoConfigPath, auto); serr != nil {
					roundErr = "写自动生成记录失败: " + serr.Error()
				}
				// 任务已起 → 消费 pending。写盘失败必须记错:任务在跑期间 isAnyRunning
				// 会挡住重复启动,但任务结束后 pending 仍在会再起一个全量任务。
				if cerr := consumeChainPending(seedChainSeenPath, chainID, gHash); cerr != nil {
					roundErr = "消费 pending 标记失败: " + cerr.Error()
				} else {
					status.PendingReset = false
				}
				seedChainWatcher.mu.Lock()
				seedChainWatcher.lastAutoJob = jobID
				seedChainWatcher.mu.Unlock()
				if resume {
					status.Suggestion += fmt.Sprintf("(已续跑中断的任务 %s,第 %d 次)", jobID, count)
				} else {
					status.Suggestion += fmt.Sprintf("(已自动启动任务 %s)", jobID)
				}
			}
		}
	} else if auto.Enabled {
		status.Suggestion += "(有任务在运行,本轮跳过自动生成)"
		if pending {
			status.Suggestion += "(pending 保留,任务结束后自动生成)"
		}
	}

	seedChainWatcher.mu.Lock()
	seedChainWatcher.lastCheck = seedNowMs()
	seedChainWatcher.lastStatus = status
	seedChainWatcher.lastError = roundErr
	seedChainWatcher.mu.Unlock()
}

// startAutoSeed 用指定预设起一个全量任务(复用正常启动路径)。
func (h *SeedJobHandler) startAutoSeed(mc *milon.Client, preset string) (string, error) {
	return h.launchJobByRequest(mc, seedStartRequest{
		Preset: preset,
		Run:    &SeedRunOptions{OnError: "continue"},
	})
}

func (w *chainWatcher) setError(msg string) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.lastError = msg
	w.lastCheck = seedNowMs()
}

// SeedChainWatchStatus GET /api/tool/seed/chain-watch —— 轮询器最近一次结果。
func (h *SeedJobHandler) SeedChainWatchStatus(c *gin.Context) {
	c.PureJSON(200, types.SuccessResponse(seedChainWatcher.snapshot(), "ok"))
}
