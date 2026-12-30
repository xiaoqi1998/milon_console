package handler

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"strings"
	"time"

	"milon-api-server/client"
	"milon-api-server/types"

	"github.com/gin-gonic/gin"
	milon "github.com/milon-labs/milon-go-sdk"
)

// ==================== 体检中心:定时体检 + 90 天保留清理 ====================
// 配置落在 data/checkup/schedule.json;缺省 enabled=true / 1800s / 只读 / L0,L1,L2。
// 后台协程:启动延迟 15s 跑首次,之后按配置间隔循环;每轮都会重新读配置,
// 因此前端改配置下一轮即生效。运行结束与启动时按 90 天保留期清理历史。

const (
	checkupScheduleMinIntervalSecs = 60
	checkupScheduleDefaultInterval = 1800
)

// checkupScheduleFirstDelay 启动后首次定时体检延迟(var:测试可缩短)。
var checkupScheduleFirstDelay = 15 * time.Second

// checkupScheduleConfig 定时体检配置。
type checkupScheduleConfig struct {
	Enabled      bool     `json:"enabled"`
	IntervalSecs int      `json:"intervalSecs"`
	Mode         string   `json:"mode"`
	Layers       []string `json:"layers"`
	LastRunID    string   `json:"lastRunId,omitempty"`
	LastRunAt    int64    `json:"lastRunAt,omitempty"`
}

// defaultCheckupScheduleLayers 缺省定时跑的层(读体检里最快、最稳的三层)。
func defaultCheckupScheduleLayers() []string {
	return []string{"L0", "L1", "L2"}
}

func defaultCheckupSchedule() checkupScheduleConfig {
	return checkupScheduleConfig{
		Enabled:      true,
		IntervalSecs: checkupScheduleDefaultInterval,
		Mode:         CheckupModeReadonly,
		Layers:       defaultCheckupScheduleLayers(),
	}
}

// normalizeCheckupScheduleLayers 去空/大写/去重,保持原顺序。
func normalizeCheckupScheduleLayers(in []string) []string {
	seen := map[string]bool{}
	out := make([]string, 0, len(in))
	for _, l := range in {
		c := strings.ToUpper(strings.TrimSpace(l))
		if c == "" || seen[c] {
			continue
		}
		seen[c] = true
		out = append(out, c)
	}
	if len(out) == 0 {
		return defaultCheckupScheduleLayers()
	}
	return out
}

// normalizeCheckupSchedule 补齐缺省值并把间隔钳到下限(>=60s)。
// 注意:Enabled=false 是合法配置(暂停定时),这里不做覆盖。
func normalizeCheckupSchedule(cfg checkupScheduleConfig) checkupScheduleConfig {
	if cfg.IntervalSecs <= 0 {
		cfg.IntervalSecs = checkupScheduleDefaultInterval
	}
	if cfg.IntervalSecs < checkupScheduleMinIntervalSecs {
		cfg.IntervalSecs = checkupScheduleMinIntervalSecs
	}
	cfg.Mode = normalizeCheckupMode(cfg.Mode)
	cfg.Layers = normalizeCheckupScheduleLayers(cfg.Layers)
	return cfg
}

// loadCheckupSchedule 读配置;文件缺失/损坏回落到缺省值,JSON 缺字段按缺省补齐
// (enabled 字段缺省视为 true)。
func loadCheckupSchedule(path string) checkupScheduleConfig {
	raw, err := os.ReadFile(path)
	if err != nil {
		return defaultCheckupSchedule()
	}
	var in struct {
		Enabled      *bool    `json:"enabled"`
		IntervalSecs int      `json:"intervalSecs"`
		Mode         string   `json:"mode"`
		Layers       []string `json:"layers"`
		LastRunID    string   `json:"lastRunId"`
		LastRunAt    int64    `json:"lastRunAt"`
	}
	if json.Unmarshal(raw, &in) != nil {
		return defaultCheckupSchedule()
	}
	cfg := checkupScheduleConfig{
		Enabled:      true,
		IntervalSecs: in.IntervalSecs,
		Mode:         in.Mode,
		Layers:       in.Layers,
		LastRunID:    in.LastRunID,
		LastRunAt:    in.LastRunAt,
	}
	if in.Enabled != nil {
		cfg.Enabled = *in.Enabled
	}
	return normalizeCheckupSchedule(cfg)
}

// saveCheckupSchedule 规范化后原子写盘。
func saveCheckupSchedule(path string, cfg checkupScheduleConfig) error {
	cfg = normalizeCheckupSchedule(cfg)
	return checkupWriteJSONAtomic(path, cfg)
}

// scheduledNetworkClient 取当前网络名与 client(nm 为 nil 时返回空)。
func scheduledNetworkClient(nm *client.NetworkManager) (string, *milon.Client) {
	if nm == nil {
		return "", nil
	}
	mc, cfg := nm.GetCurrent()
	return cfg.Name, mc
}

// runScheduledOnce 触发一轮定时体检并回写 LastRunID/LastRunAt。
func runScheduledOnce(nm *client.NetworkManager, h *CheckupHandler, cfg checkupScheduleConfig) string {
	netName, mc := scheduledNetworkClient(nm)
	id, err := h.RunAsync(mc, netName, cfg.Mode, cfg.Layers, "schedule")
	if err != nil {
		return ""
	}
	cur := loadCheckupSchedule(checkupSchedulePath(checkupDir))
	cur.LastRunID = id
	cur.LastRunAt = checkupNow()
	_ = saveCheckupSchedule(checkupSchedulePath(checkupDir), cur)
	return id
}

// StartCheckupSchedule 启动后台定时体检协程(非阻塞)。ctx 取消即退出;
// 返回的 channel 在协程完全退出后关闭(测试可等待它再还原全局变量,避免 data race)。
func StartCheckupSchedule(ctx context.Context, nm *client.NetworkManager, h *CheckupHandler) <-chan struct{} {
	done := make(chan struct{})
	if h == nil {
		close(done)
		return done
	}
	go func() {
		defer close(done)
		// 启动即按 90 天保留期清理一次历史。
		pruneCheckupRuns(checkupDir, checkupNow()-checkupRetentionMs)

		select {
		case <-ctx.Done():
			return
		case <-time.After(checkupScheduleFirstDelay):
		}
		cfg := loadCheckupSchedule(checkupSchedulePath(checkupDir))
		if cfg.Enabled {
			runScheduledOnce(nm, h, cfg)
		}

		for {
			interval := loadCheckupSchedule(checkupSchedulePath(checkupDir)).IntervalSecs
			if interval < checkupScheduleMinIntervalSecs {
				interval = checkupScheduleMinIntervalSecs
			}
			select {
			case <-ctx.Done():
				return
			case <-time.After(time.Duration(interval) * time.Second):
			}
			cfg = loadCheckupSchedule(checkupSchedulePath(checkupDir))
			if !cfg.Enabled {
				continue
			}
			runScheduledOnce(nm, h, cfg)
		}
	}()
	return done
}

// CheckupScheduleGet GET /api/checkup/schedule
func (h *CheckupHandler) CheckupScheduleGet(c *gin.Context) {
	cfg := loadCheckupSchedule(checkupSchedulePath(checkupDir))
	c.JSON(http.StatusOK, types.SuccessResponse(cfg, "ok"))
}

// CheckupScheduleSet POST /api/checkup/schedule
// body 可为部分字段;未给的字段沿用当前配置;layers 未知层名返回 400。
func (h *CheckupHandler) CheckupScheduleSet(c *gin.Context) {
	cur := loadCheckupSchedule(checkupSchedulePath(checkupDir))
	var req struct {
		Enabled      *bool    `json:"enabled"`
		IntervalSecs *int     `json:"intervalSecs"`
		Mode         *string  `json:"mode"`
		Layers       []string `json:"layers"`
	}
	if err := c.ShouldBindJSON(&req); err != nil && !errors.Is(err, io.EOF) {
		c.JSON(http.StatusBadRequest, types.ErrorResponse(types.ERR_INVALID_PARAMETER, "invalid request body", err.Error()))
		return
	}
	if req.Enabled != nil {
		cur.Enabled = *req.Enabled
	}
	if req.IntervalSecs != nil {
		cur.IntervalSecs = *req.IntervalSecs
	}
	if req.Mode != nil {
		cur.Mode = *req.Mode
	}
	if req.Layers != nil {
		resolved, err := resolveCheckupLayers(req.Layers)
		if err != nil {
			c.JSON(http.StatusBadRequest, types.ErrorResponse(types.ERR_INVALID_PARAMETER, err.Error(), nil))
			return
		}
		cur.Layers = resolved
	}
	cur = normalizeCheckupSchedule(cur)
	if err := saveCheckupSchedule(checkupSchedulePath(checkupDir), cur); err != nil {
		c.JSON(http.StatusInternalServerError, types.ErrorResponse(types.ERR_SDK_ERROR, "保存定时配置失败: "+err.Error(), nil))
		return
	}
	c.JSON(http.StatusOK, types.SuccessResponse(cur, "已保存"))
}
