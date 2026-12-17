package handler

import (
	"strings"
	"testing"
)

func checkupEnvTestBase() checkupEnvSnapshot {
	return checkupEnvSnapshot{
		SelfOK: true, DataDirOK: true,
		ConfigChainID: 10010, HeadChainID: 10010,
		CurrentRPC: "https://dev-api.milonlabs.com/v1/rpc",
		Nodes: []checkupNodeInfo{
			{Name: "devNet", Reachable: true, Height: 100, ChainID: 10010, GenesisHash: "g1"},
			{Name: "dev-node1", Reachable: true, Height: 102, ChainID: 10010, GenesisHash: "g1"},
		},
		HeadHeight: 100, HeadTS: 1_000_000, NowMs: 1_030_000,
		MaxNodeDiff: 5, HeadFreshSecs: 60,
		LastGenesisHash: "g1", CurGenesisHash: "g1",
		IDLApps: 13, IDLMethods: 357, ExpectMethods: 357,
		SeedDatasetCnt: 2,
	}
}

func TestCheckupEnvItemsAllPass(t *testing.T) {
	items := checkupEnvItems(checkupEnvTestBase())
	if len(items) != 10 {
		t.Fatalf("env items = %d, want 10", len(items))
	}
	byID := map[string]CheckupItem{}
	for _, it := range items {
		byID[it.ID] = it
		if it.Layer != "L0" {
			t.Errorf("%s layer=%s", it.ID, it.Layer)
		}
		if it.Status != CheckupStatusPass {
			t.Errorf("%s status=%s (%s), want pass", it.ID, it.Status, it.Conclusion)
		}
	}
	for _, id := range []string{"L0.env.self", "L0.env.chainid", "L0.env.rpc_deprecated", "L0.env.nodes",
		"L0.env.node_height_diff", "L0.env.fork", "L0.env.head_fresh", "L0.env.chain_reset",
		"L0.env.local_data", "L0.env.idl"} {
		if _, ok := byID[id]; !ok {
			t.Errorf("missing item %s", id)
		}
	}
}

func TestCheckupEnvItemsProblems(t *testing.T) {
	// 逐项注入异常,断言对应状态
	s := checkupEnvTestBase()
	s.SelfOK = false
	s.ConfigChainID = 1
	s.DeprecatedRPCs = []string{"dev-api.milonlabs.com"}
	s.Nodes = []checkupNodeInfo{
		{Name: "devNet", Reachable: true, Height: 100, ChainID: 10010, GenesisHash: "g1"},
		{Name: "dev-node1", Reachable: true, Height: 200, ChainID: 10010, GenesisHash: "g2"},
		{Name: "dev-node2", Reachable: false, Err: "timeout"},
	}
	s.HeadTS = s.NowMs - 120_000
	s.LastGenesisHash = "g0"
	s.DataDirOK = false
	s.IDLMethods = 300
	items := checkupEnvItems(s)
	byID := map[string]CheckupItem{}
	for _, it := range items {
		byID[it.ID] = it
	}
	cases := []struct {
		id     string
		status string
		cat    string
	}{
		{"L0.env.self", CheckupStatusFail, CheckupCatAPIError},
		{"L0.env.chainid", CheckupStatusFail, CheckupCatConfig},
		{"L0.env.rpc_deprecated", CheckupStatusWarn, CheckupCatConfig},
		{"L0.env.nodes", CheckupStatusWarn, CheckupCatAPIError},
		{"L0.env.node_height_diff", CheckupStatusFail, CheckupCatConfig},
		{"L0.env.fork", CheckupStatusFail, CheckupCatConfig},
		{"L0.env.head_fresh", CheckupStatusFail, CheckupCatAPIError},
		{"L0.env.chain_reset", CheckupStatusWarn, ""},
		{"L0.env.local_data", CheckupStatusWarn, CheckupCatConfig},
		{"L0.env.idl", CheckupStatusWarn, CheckupCatConfig},
	}
	for _, c := range cases {
		it, ok := byID[c.id]
		if !ok {
			t.Errorf("missing %s", c.id)
			continue
		}
		if it.Status != c.status {
			t.Errorf("%s status=%s want %s (%s)", c.id, it.Status, c.status, it.Conclusion)
		}
		if c.cat != "" && it.Category != c.cat {
			t.Errorf("%s category=%s want %s", c.id, it.Category, c.cat)
		}
	}
	if !strings.Contains(byID["L0.env.nodes"].Conclusion, "dev-node2") {
		t.Errorf("nodes conclusion should name unreachable node: %s", byID["L0.env.nodes"].Conclusion)
	}
}

func TestCheckupEnvItemsSkips(t *testing.T) {
	s := checkupEnvSnapshot{NowMs: 1000, MaxNodeDiff: 5, HeadFreshSecs: 60}
	items := checkupEnvItems(s)
	byID := map[string]CheckupItem{}
	for _, it := range items {
		byID[it.ID] = it
	}
	for _, id := range []string{"L0.env.chainid", "L0.env.rpc_deprecated", "L0.env.nodes",
		"L0.env.node_height_diff", "L0.env.fork", "L0.env.head_fresh", "L0.env.chain_reset"} {
		if byID[id].Status != CheckupStatusSkip {
			t.Errorf("%s status=%s, want skip (%s)", id, byID[id].Status, byID[id].Conclusion)
		}
	}
	// self 在 SelfOK=false 时是 fail(不是 skip)
	if byID["L0.env.self"].Status != CheckupStatusFail {
		t.Errorf("self status=%s want fail", byID["L0.env.self"].Status)
	}
	// IDL 未加载 → warn
	if byID["L0.env.idl"].Status != CheckupStatusWarn {
		t.Errorf("idl status=%s want warn", byID["L0.env.idl"].Status)
	}
}

func TestCheckupRPCIsDeprecated(t *testing.T) {
	if _, ok := checkupRPCIsDeprecated("https://dev-api.milonlabs.com/v1/rpc", []string{"dev-api.milonlabs.com"}); !ok {
		t.Error("host fragment should match")
	}
	if _, ok := checkupRPCIsDeprecated("https://user:pass@old.example.com/v1/rpc?token=1", []string{"https://old.example.com/v1/rpc"}); !ok {
		t.Error("full URL should match after redaction")
	}
	if _, ok := checkupRPCIsDeprecated("https://dev-api.milonlabs.com/v1/rpc", []string{"other.example.com"}); ok {
		t.Error("unrelated host must not match")
	}
	if got := checkupRedactURL("https://user:pass@host.example.com/v1/rpc?x=1"); got != "https://host.example.com/v1/rpc" {
		t.Errorf("redact = %q", got)
	}
}
