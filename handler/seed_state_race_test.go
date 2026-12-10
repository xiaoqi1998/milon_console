package handler

import (
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

// D-02（需求书九・代码审查）：seed_state.json 是无锁 load-modify-save 多写者
// 模型——runner 持长命实例每步全量 Save,删除端点/链观测各自 Load→改→全量
// 覆盖。跑 A 数据集时删 B,B 的删除会被 runner 下一次全量 Save 回滚;runner
// 新写的键也会被删除端点的覆盖丢掉。修法:全局互斥 + runner 合并式保存
// (磁盘为底,只覆盖仍在盘上的键与自己数据集的键)。

// TestSeedState_SaveMerged_RespectsConcurrentDelete 删除数据集 B 后,runner(A)
// 的后续保存不得把 B 写回磁盘。
func TestSeedState_SaveMerged_RespectsConcurrentDelete(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "seed_state.json")
	if err := os.WriteFile(p, []byte(`{"aaa:actions":{"old":"1"},"bbb:actions":{"gone":"1"}}`), 0o644); err != nil {
		t.Fatal(err)
	}

	// runner:带 prefix 的长命实例,持续写自己数据集的键
	runner := LoadSeedState(p)
	runner.UsePrefix("aaa")
	for i := 0; i < 5; i++ {
		runner.Mark("actions", "step"+string(rune('a'+i)), map[string]any{"i": i})
		if err := runner.SaveMerged(); err != nil {
			t.Fatal(err)
		}
	}

	// 并发删除数据集 B(锁内 load→delete→save,即删除端点的路径)
	if err := mutateSeedStateFile(p, func(st *SeedState) {
		for key := range st.Data() {
			if strings.HasPrefix(key, "bbb:") {
				st.DeleteKey(key)
			}
		}
	}); err != nil {
		t.Fatal(err)
	}

	// runner 再写 5 步:此前实现的全量覆盖会把 bbb 写回
	for i := 5; i < 10; i++ {
		runner.Mark("actions", "step"+string(rune('a'+i)), map[string]any{"i": i})
		if err := runner.SaveMerged(); err != nil {
			t.Fatal(err)
		}
	}

	after := LoadSeedState(p)
	if _, back := after.Data()["bbb:actions"]; back {
		t.Fatalf("已删除的 bbb 数据集被 runner 保存回滚了: %v", after.Data())
	}
	for i := 0; i < 10; i++ {
		if v := runner.Get("actions", "step"+string(rune('a'+i))); v == nil {
			t.Fatalf("runner 自己的 step%d 丢了", i)
		}
	}
}

// TestSeedState_SaveMerged_KeepsConcurrentForeignKeys runner 保存时,其他写者
// 并发写入的无前缀键(链观测 chain_watch 等)不得被覆盖丢失。
func TestSeedState_SaveMerged_KeepsConcurrentForeignKeys(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "seed_state.json")
	if err := os.WriteFile(p, []byte(`{}`), 0o644); err != nil {
		t.Fatal(err)
	}

	runner := LoadSeedState(p)
	runner.UsePrefix("aaa")

	var wg sync.WaitGroup
	wg.Add(2)
	go func() { // 模拟 runner:反复写自己数据集
		defer wg.Done()
		for i := 0; i < 20; i++ {
			runner.Mark("actions", "step"+string(rune('a'+i%26)), map[string]any{"i": i})
			_ = runner.SaveMerged()
		}
	}()
	go func() { // 模拟链观测:写无前缀的 chain_watch 键
		defer wg.Done()
		for i := 0; i < 10; i++ {
			_ = mutateSeedStateFile(p, func(st *SeedState) {
				st.Mark("chain_watch", "seen", map[string]any{"n": i})
			})
		}
	}()
	wg.Wait()

	after := LoadSeedState(p)
	if after.Get("chain_watch", "seen") == nil {
		t.Fatalf("chain_watch 观测被 runner 覆盖丢了: %v", after.Data())
	}
	if runner.Get("actions", "stept") == nil {
		t.Fatalf("runner 的 actions 键丢了: %v", after.Data())
	}
}

// TestMutateSeedStateFile_Serializes 两个 mutateSeedStateFile 并发时改动都落盘
// (此前两个裸 Load→改→Save 互相覆盖,后写者丢前写者的改动)。
func TestMutateSeedStateFile_Serializes(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "seed_state.json")
	if err := os.WriteFile(p, []byte(`{}`), 0o644); err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		for i := 0; i < 10; i++ {
			_ = mutateSeedStateFile(p, func(st *SeedState) { st.Mark("m1", "k", "v1") })
		}
	}()
	go func() {
		defer wg.Done()
		for i := 0; i < 10; i++ {
			_ = mutateSeedStateFile(p, func(st *SeedState) { st.Mark("m2", "k", "v2") })
		}
	}()
	wg.Wait()
	after := LoadSeedState(p)
	if after.Get("m1", "k") == nil || after.Get("m2", "k") == nil {
		t.Fatalf("并发 mutate 互相覆盖: %v", after.Data())
	}
}
