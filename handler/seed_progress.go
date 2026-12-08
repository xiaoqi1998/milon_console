package handler

// ==================== 进度 + 中断续跑(D7) ====================

// seedProgress 任务进度快照(总步数由 resolveTargets 预先算出)。
type seedProgress struct {
	Total     int    `json:"total"`
	Done      int    `json:"done"`
	Action    string `json:"action,omitempty"`
	Label     string `json:"label,omitempty"`
	Percent   int    `json:"percent"`
	ElapsedMs int64  `json:"elapsedMs"`
	EtaMs     int64  `json:"etaMs"`
}

// withElapsed 重算 percent 与 eta(已完成的步数 × 平均耗时外推)。
func (p seedProgress) withElapsed(_ int64) seedProgress {
	if p.Total <= 0 {
		p.Percent, p.EtaMs = 0, 0
		return p
	}
	pct := p.Done * 100 / p.Total
	if pct > 100 {
		pct = 100
	}
	if pct < 0 {
		pct = 0
	}
	p.Percent = pct
	if p.Done > 0 && p.Done < p.Total && p.ElapsedMs > 0 {
		p.EtaMs = p.ElapsedMs * int64(p.Total-p.Done) / int64(p.Done)
	} else {
		p.EtaMs = 0
	}
	return p
}

// seedAutoJob 自动生成任务记录(服务端管理,POST /auto 入参不接受)。
type seedAutoJob struct {
	ID          string `json:"id"`
	Preset      string `json:"preset"`
	GenesisHash string `json:"genesisHash"`
	StartedAt   int64  `json:"startedAt"`
	ResumeCount int    `json:"resumeCount"`
}

// seedAutoResumeMax 自动续跑次数上限:连续 5 次没跑完就停,留给人工处理。
const seedAutoResumeMax = 5

// seedShouldResumeAuto 判定是否需要续跑上一个自动任务:
// 开关开 + 同一条链 + 当前无任务在跑 + 上一个任务的落盘快照仍 running 且无结束时间
// (说明进程重启过)+ 续跑次数未用尽。
func seedShouldResumeAuto(auto seedAutoConfig, genesisHash string,
	snap seedJobSnapshot, snapFound, anyRunning bool) bool {
	if !auto.Enabled || auto.LastJob == nil || anyRunning {
		return false
	}
	if auto.LastJob.GenesisHash == "" || auto.LastJob.GenesisHash != genesisHash {
		return false
	}
	if auto.LastJob.ResumeCount >= seedAutoResumeMax {
		return false
	}
	if !snapFound {
		return false
	}
	return snap.Status == "running" && snap.FinishedAt == 0
}

// seedAutoJobView /chain-watch 里的 autoJob 字段:任务 id + 状态 + 计数。
func seedAutoJobView(jobID string) map[string]any {
	if jobID == "" {
		return nil
	}
	snap, ok := loadSeedJobSnapshot(jobID)
	if !ok {
		return map[string]any{"id": jobID, "status": "unknown"}
	}
	out := map[string]any{"id": snap.ID, "status": snap.Status}
	if snap.Report != nil {
		out["counts"] = snap.Report.Counts
	}
	if snap.Progress != nil {
		out["progress"] = snap.Progress
	}
	return out
}
