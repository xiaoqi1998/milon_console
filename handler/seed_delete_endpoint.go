package handler

import (
	"net/http"
	"strings"

	"milon-api-server/types"

	"github.com/gin-gonic/gin"
)

// ==================== 播种器:本地记录删除 ====================
// 只删 data/seed_state.json 里的幂等记录,链上资产一律不动。
// 数据集删除 = 清该 datasetId 前缀下所有模块;单动作重置 = 只删一个 stage。

// SeedDeleteDataset 删除一个数据集的全部本地记录(DELETE /api/tool/seed/dataset/:id)。
func (h *SeedJobHandler) SeedDeleteDataset(c *gin.Context) {
	id := c.Param("id")
	if id == "" {
		c.PureJSON(http.StatusBadRequest, types.ErrorResponse(types.ERR_INVALID_PARAMETER, "datasetId 不能为空", nil))
		return
	}
	if h.isRunningDataset(id) {
		c.PureJSON(http.StatusConflict, types.ErrorResponse(types.ERR_INVALID_PARAMETER,
			"该数据集有任务正在运行,请等待结束后再删除", nil))
		return
	}
	prefix := id + ":"
	removed := 0
	// 全局锁内 load→delete→save:正在跑的任务用合并式保存,不会再把这次
	// 删除回滚(审查 D-02)
	if err := mutateSeedStateFile(h.statePath, func(st *SeedState) {
		for key := range st.Data() {
			if strings.HasPrefix(key, prefix) {
				removed += len(st.Data()[key])
				st.DeleteKey(key)
			}
		}
	}); err != nil {
		c.PureJSON(http.StatusInternalServerError, types.ErrorResponse(types.ERR_SDK_ERROR, err.Error(), nil))
		return
	}
	if removed == 0 {
		c.PureJSON(http.StatusNotFound, types.ErrorResponse(types.ERR_INVALID_PARAMETER,
			"数据集不存在或没有本地记录: "+id, nil))
		return
	}
	// 同步删登记项与账号本快照
	_ = removeSeedDatasetRegistered(seedDatasetRegistryPath, id)
	_ = removeAccountSnapshot(seedAccountBookDir, id)
	c.PureJSON(http.StatusOK, types.SuccessResponse(gin.H{
		"datasetId": id, "removedStages": removed,
		"note": "仅删除本地记录，链上数据保持不变",
	}, "ok"))
}

// SeedResetStage 删除单个动作的幂等记录(DELETE /api/tool/seed/dataset/:id/stage/:stage)。
func (h *SeedJobHandler) SeedResetStage(c *gin.Context) {
	id := c.Param("id")
	stage := c.Param("stage")
	if id == "" || stage == "" {
		c.PureJSON(http.StatusBadRequest, types.ErrorResponse(types.ERR_INVALID_PARAMETER, "datasetId/stage 不能为空", nil))
		return
	}
	key := id + ":" + seedActionsModule
	notFound := ""
	// 全局锁内 load→delete→save(审查 D-02)
	if err := mutateSeedStateFile(h.statePath, func(st *SeedState) {
		stages, ok := st.Data()[key]
		if !ok {
			notFound = "数据集不存在: " + id
			return
		}
		if _, ok := stages[stage]; !ok {
			notFound = "阶段不存在: " + stage
			return
		}
		st.DeleteStageIn(key, stage)
	}); err != nil {
		c.PureJSON(http.StatusInternalServerError, types.ErrorResponse(types.ERR_SDK_ERROR, err.Error(), nil))
		return
	}
	if notFound != "" {
		c.PureJSON(http.StatusNotFound, types.ErrorResponse(types.ERR_INVALID_PARAMETER, notFound, nil))
		return
	}
	c.PureJSON(http.StatusOK, types.SuccessResponse(gin.H{
		"datasetId": id, "stage": stage,
		"note": "仅删除本地记录，链上数据保持不变",
	}, "ok"))
}

// isRunningDataset 该数据集是否有任务在跑。
func (h *SeedJobHandler) isRunningDataset(datasetID string) bool {
	h.jobsMu.Lock()
	defer h.jobsMu.Unlock()
	if h.runningID == "" {
		return false
	}
	job := h.jobs[h.runningID]
	if job == nil {
		return false
	}
	return job.DatasetID == datasetID
}
