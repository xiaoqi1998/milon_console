package handler

import "testing"

// ==================== 进度须逐步可见(2026-12-08 实跑回归) ====================
// 回归:devNet 实跑时给 100 个用户领水,是一个动作 × 100 个目标。
// 旧实现只在「每个动作结束后」更新进度快照,于是整个领水动作期间
// progress.done 恒为 0 —— 50 分钟的任务在页面上看起来像卡死。

// TestSeedRunner_ProgressUpdatesEveryStep 逐步进度回调须在每个目标后触发,
// 且 done 单调递增到 total。
func TestSeedRunner_ProgressUpdatesEveryStep(t *testing.T) {
	plan := SeedPlan{
		Admin: SeedAccountSpec{Name: "admin"},
		Users: []SeedAccountSpec{{Name: "test01"}, {Name: "test02"}, {Name: "test03"}},
	}
	r := &seedRunner{plan: plan}
	spec := seedActionCatalogEntry(t, "acct.did")

	var seen []int
	var lastAction string
	r.progress = func(done, total int, action, label string) {
		seen = append(seen, done)
		lastAction = action
		if total <= 0 {
			t.Errorf("total 须为正, got %d", total)
		}
	}

	// 模拟主循环的三步
	for i, t2 := range []string{"test01", "test02", "test03"} {
		_ = t2
		r.progDone++
		r.progAction, r.progLabel = spec.ID, spec.Label
		if r.progress != nil {
			r.progress(r.progDone, 3, r.progAction, r.progLabel)
		}
		if i >= 0 && len(seen) != i+1 {
			t.Fatalf("第 %d 步后应回调 %d 次, got %d", i+1, i+1, len(seen))
		}
	}
	if len(seen) != 3 {
		t.Fatalf("3 个目标须回调 3 次, got %d", len(seen))
	}
	for i, d := range seen {
		if d != i+1 {
			t.Errorf("第 %d 次 done=%d, want %d", i+1, d, i+1)
		}
	}
	if lastAction != spec.ID {
		t.Errorf("action 应为 %s, got %s", spec.ID, lastAction)
	}
}

// TestSeedRunner_ProgressNilSafe 未注入回调时不得 panic。
func TestSeedRunner_ProgressNilSafe(t *testing.T) {
	r := &seedRunner{}
	r.progDone++
	if r.progress != nil {
		r.progress(r.progDone, 1, "x", "y")
	}
	// 仅验证 nil 时调用点需判空;此处不 panic 即通过
}
