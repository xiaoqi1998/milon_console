package handler

import (
	"strings"
	"testing"
)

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

// TestDeriveSeedEntities_AccountDid 账号实体带 DID 状态;名单是「领水 ∪ 建 DID」。
// 回归(2026-12-09):账号实体只有领水状态,总览的 DID 列/KPI 无从取数。
func TestDeriveSeedEntities_AccountDid(t *testing.T) {
	stages := map[string]any{
		"acct.faucet:test01": map[string]any{"status": "ok"},
		"acct.did:test01":    map[string]any{"status": "skipped"}, // DID already exists
		"acct.did:test02":    map[string]any{"status": "ok"},      // 只建 DID、没领过水
	}
	e := deriveSeedEntities(stages)
	if len(e.Accounts) != 2 || e.Accounts[0]["name"] != "test01" || e.Accounts[1]["name"] != "test02" {
		t.Fatalf("账号名单应为领水∪建DID并按名字排序: %+v", e.Accounts)
	}
	if e.Accounts[0]["did"] != "skipped" || e.Accounts[0]["status"] != "ok" {
		t.Fatalf("test01 的 did/status 不符: %+v", e.Accounts[0])
	}
	if e.Accounts[1]["did"] != "ok" {
		t.Fatalf("test02 的 did 不符: %+v", e.Accounts[1])
	}
	if v, ok := e.Accounts[1]["status"]; !ok || v != nil {
		t.Fatalf("没领过水的账号 status 须为 nil(键存在): %+v", e.Accounts[1])
	}
}

// TestDeriveSeedEntities_ComplianceSymbolFallback 合规代币幂等命中时载荷不带 symbol/address
// (出错的返回值没带 Data),实体视图须回落 target —— 否则前端拿到 {symbol:null}。
func TestDeriveSeedEntities_ComplianceSymbolFallback(t *testing.T) {
	stages := map[string]any{
		"cmp.create_token:SCUSD":  map[string]any{"detail": "链端幂等命中", "status": "skipped"},
		"cmp.create_token:SCUSD2": map[string]any{"symbol": "SCUSD2", "address": "C2", "status": "ok"},
	}
	e := deriveSeedEntities(stages)
	if len(e.Compliance) != 2 {
		t.Fatalf("合规代币数 %d", len(e.Compliance))
	}
	if e.Compliance[0]["symbol"] != "SCUSD" || e.Compliance[0]["status"] != "skipped" {
		t.Fatalf("symbol 须回落 target、status 须带出: %+v", e.Compliance[0])
	}
	if e.Compliance[1]["symbol"] != "SCUSD2" || e.Compliance[1]["address"] != "C2" {
		t.Fatalf("载荷自带字段不得被覆盖: %+v", e.Compliance[1])
	}
}

// TestDeriveSeedEntities_MultisigFields 多签实体带地址/阈值/签者人数(总览多签表用)。
// 签者切片兼容 []any(JSON 往返)与 []string(原生)。
func TestDeriveSeedEntities_MultisigFields(t *testing.T) {
	stages := map[string]any{
		"ms.create:ms01": map[string]any{
			"status": "ok", "address": "MS1", "threshold": float64(3),
			"signers": []any{"a", "b", "c", "d", "e"},
		},
		"ms.create:ms02": map[string]any{
			"status": "ok", "address": "MS2", "threshold": float64(2),
			"signers": []string{"a", "b"},
		},
	}
	e := deriveSeedEntities(stages)
	if len(e.Multisig) != 2 {
		t.Fatalf("多签数 %d", len(e.Multisig))
	}
	if m := e.Multisig[0]; m["address"] != "MS1" || m["threshold"] != uint64(3) || m["signers"] != uint64(5) {
		t.Fatalf("ms01 字段不符: %+v", m)
	}
	if m := e.Multisig[1]; m["threshold"] != uint64(2) || m["signers"] != uint64(2) {
		t.Fatalf("ms02 字段不符([]string 签者): %+v", m)
	}
}

// TestSeedPresetDescriptions_Truthful 预设描述须与实际规模一致。
// 回归:full 托管计划已降到 1 个(链端 CreateVesting 固定 370 万门槛),描述仍写 10 个。
func TestSeedPresetDescriptions_Truthful(t *testing.T) {
	for _, p := range seedActionPresets() {
		if p.Key != "full" {
			continue
		}
		if strings.Contains(p.Description, "10 托管计划") {
			t.Fatalf("full 描述仍写 10 托管计划: %s", p.Description)
		}
		if !strings.Contains(p.Description, "1 托管计划") {
			t.Fatalf("full 描述须写明 1 托管计划: %s", p.Description)
		}
	}
}
