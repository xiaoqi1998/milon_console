package handler

import "testing"

func TestDeriveSeedEntities_Token(t *testing.T) {
	stages := map[string]any{
		"tok.create:ST01": map[string]any{
			"address": "49F6zi", "symbol": "ST01", "decimals": float64(6),
			"name": "Seed Token ST01 6dp", "status": "ok",
		},
	}
	e := deriveSeedEntities(stages)
	if len(e.Tokens) != 1 {
		t.Fatalf("代币数 %d", len(e.Tokens))
	}
	if e.Tokens[0]["symbol"] != "ST01" || e.Tokens[0]["address"] != "49F6zi" {
		t.Fatalf("字段不符: %+v", e.Tokens[0])
	}
}

func TestDeriveSeedEntities_SftSlotTokens(t *testing.T) {
	stages := map[string]any{
		"sft.create:set01": map[string]any{"address": "4Wa7DE", "status": "ok"},
		"sft.slot:set01|transferable": map[string]any{
			"slotId": float64(5), "transferable": true,
			"tokenIds": []any{float64(13), float64(14)},
			"status":   "ok",
		},
	}
	e := deriveSeedEntities(stages)
	if len(e.Sfts) != 1 {
		t.Fatalf("SFT 数 %d", len(e.Sfts))
	}
	sft := e.Sfts[0]
	if sft["key"] != "set01" || sft["address"] != "4Wa7DE" {
		t.Fatalf("SFT 字段不符: %+v", sft)
	}
	slots, _ := sft["slots"].([]map[string]any)
	if len(slots) != 1 || slots[0]["slotId"] != uint64(5) {
		t.Fatalf("slot 派生失败: %+v", sft["slots"])
	}
}

func TestDeriveSeedEntities_IgnoresNonCreateStages(t *testing.T) {
	stages := map[string]any{
		"acct.faucet:test01": map[string]any{"status": "skipped"},
		"tok.mint:ST01":      map[string]any{"status": "ok"},
	}
	e := deriveSeedEntities(stages)
	if len(e.Tokens) != 0 {
		t.Fatalf("非 create 阶段不得产出实体: %+v", e.Tokens)
	}
}

func TestDeriveSeedEntities_Empty(t *testing.T) {
	e := deriveSeedEntities(nil)
	if e.Accounts == nil || e.Tokens == nil || e.Sfts == nil {
		t.Fatal("空输入须返回空切片(非 nil),前端可直接渲染")
	}
	if len(e.Accounts)+len(e.Tokens)+len(e.Sfts) != 0 {
		t.Fatal("空输入不得产出实体")
	}
}

func TestDeriveSeedEntities_AllKinds(t *testing.T) {
	stages := map[string]any{
		"acct.faucet:test01":     map[string]any{"status": "ok"},
		"ms.create:ms01":         map[string]any{"status": "ok"},
		"tok.create:ST01":        map[string]any{"symbol": "ST01", "address": "A1", "decimals": float64(6)},
		"sft.create:set01":       map[string]any{"address": "S1"},
		"vest.create:vp01":       map[string]any{"status": "ok"},
		"vc.issue:kycorg|test01": map[string]any{"status": "ok"},
		"cmp.create_token:SCUSD": map[string]any{"symbol": "SCUSD", "address": "C1"},
	}
	e := deriveSeedEntities(stages)
	if len(e.Accounts) != 1 || len(e.Multisig) != 1 || len(e.Tokens) != 1 ||
		len(e.Sfts) != 1 || len(e.Vestings) != 1 || len(e.Credentials) != 1 || len(e.Compliance) != 1 {
		t.Fatalf("实体归类不全: %+v", e)
	}
}
