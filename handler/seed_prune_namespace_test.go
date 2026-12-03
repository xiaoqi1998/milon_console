package handler

import (
	"path/filepath"
	"testing"
)

// ==================== 清理旧链残留命名空间 ====================
// 场景:检测上线前链已重置,seed_state.json 里积压多个旧链的 datasetId 命名空间
// (实测 12 个),其中 cmp.credential_id 的旧 credentialId 会被下游动作脏读。
//
// 修法:以「登记表 + 当前 genesisHash 首次观测时间」为界,把明显早于当前链的
// 命名空间清掉。这里测纯函数:给定保留集合,清掉其余。

func TestSeedPruneStaleNamespaces(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "seed_state.json")
	writeStateFile(t, p, map[string]map[string]any{
		"keep1:actions": {"a": map[string]any{"x": 1}},
		"keep2:actions": {"b": map[string]any{"y": 2}},
		"stale1:actions": {"c": map[string]any{"z": 3}},
		"stale2:multisig": {"d": map[string]any{"w": 4}},
	})

	keep := map[string]bool{"keep1": true, "keep2": true}
	n, err := pruneSeedNamespaces(p, keep)
	if err != nil {
		t.Fatal(err)
	}
	if n != 2 {
		t.Fatalf("应清 2 个命名空间, got %d", n)
	}
	st := LoadSeedState(p)
	for key := range st.Data() {
		ns := key
		if i := indexByte(key, ':'); i > 0 {
			ns = key[:i]
		}
		if !keep[ns] {
			t.Fatalf("残留未清的命名空间: %s", key)
		}
	}
}

func TestSeedPruneStaleNamespaces_KeepAll(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "seed_state.json")
	writeStateFile(t, p, map[string]map[string]any{
		"a:actions": {"x": map[string]any{}},
	})
	n, err := pruneSeedNamespaces(p, map[string]bool{"a": true})
	if err != nil {
		t.Fatal(err)
	}
	if n != 0 {
		t.Fatalf("全部保留时应清 0, got %d", n)
	}
}

func TestSeedPruneStaleNamespaces_EmptyKeepClearsAll(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "seed_state.json")
	writeStateFile(t, p, map[string]map[string]any{
		"a:actions": {"x": map[string]any{}},
		"b:actions": {"y": map[string]any{}},
	})
	n, err := pruneSeedNamespaces(p, map[string]bool{})
	if err != nil {
		t.Fatal(err)
	}
	if n != 2 {
		t.Fatalf("应清 2 个, got %d", n)
	}
	if len(LoadSeedState(p).Data()) != 0 {
		t.Fatal("应全部清空")
	}
}

// indexByte 小工具(避免为一行引入 strings)。
func indexByte(s string, b byte) int {
	for i := 0; i < len(s); i++ {
		if s[i] == b {
			return i
		}
	}
	return -1
}
