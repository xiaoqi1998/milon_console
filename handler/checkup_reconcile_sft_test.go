package handler

import (
	"context"
	"encoding/json"
	"fmt"
	"testing"

	"github.com/milon-labs/milon-go-sdk/api"
)

func newFakeSFTHappyScan(defaultTokenCount any) map[string]any {
	return map[string]any{
		"/index/sft_list": map[string]any{"list": []any{
			map[string]any{
				"sft": "SFT1", "slots": json.Number("1"), "token_count": json.Number("2"),
				"total_supply": json.Number("207"),
			},
		}},
		"/index/sft/SFT1/slot_list": map[string]any{"list": []any{
			map[string]any{
				"slot_id":                   json.Number("1"),
				"token_count":               defaultTokenCount,
				"rpc_sft_slot_transferable": true,
				"rpc_sft_slot_metadata":     map[string]any{"name": "Slot1", "symbol": "S1", "cover_url": "u"},
			},
		}},
		"/index/sft/SFT1/slot/1/token_list": map[string]any{
			"list":  []any{map[string]any{"token_id": json.Number("1")}, map[string]any{"token_id": json.Number("2")}},
			"total": json.Number("2"),
		},
		"/index/sft/SFT1/holder_list": map[string]any{"list": []any{
			map[string]any{"holder": "Owner1", "total_value": json.Number("100")},
		}},
		"/index/sft/SFT1/token/1/holder_list": map[string]any{"list": []any{
			map[string]any{"holder": "H1", "amount": json.Number("10")},
		}},
		"/index/sft/SFT1/token/2/holder_list": map[string]any{"list": []any{
			map[string]any{"holder": "H2", "amount": json.Number("20")},
		}},
	}
}

func newFakeSFTReader() *fakeCheckupReader {
	return &fakeCheckupReader{
		viewFn: func(app, method string, args map[string]any) (any, error) {
			if app != "sftoken" {
				return nil, fmt.Errorf("unexpected app %s", app)
			}
			switch method {
			case "TotalSupply":
				return uint64(207), nil
			case "SftOwnerOf":
				return "Owner1", nil
			case "TotalBalanceOf":
				return uint64(100), nil
			case "ClassMetadata":
				return map[string]any{"name": "Slot1", "symbol": "S1", "cover_url": "u"}, nil
			case "IsClassTransferable":
				return true, nil
			case "BalanceOf":
				tid, _ := checkupAnyU64(args["token_id"])
				owner, _ := args["owner"].(string)
				if tid == 1 && owner == "H1" {
					return uint64(10), nil
				}
				if tid == 2 && owner == "H2" {
					return uint64(20), nil
				}
				return uint64(0), nil
			}
			return nil, fmt.Errorf("unexpected view %s.%s", app, method)
		},
	}
}

func TestReconcileSFTsHappyPath(t *testing.T) {
	shrinkCheckupReconcileDelay(t)
	newFakeCheckupScan(t, newFakeSFTHappyScan(json.Number("2")))
	cc := &checkupCtx{Ctx: context.Background(), reader: newFakeSFTReader()}
	items := reconcileSFTs(cc, checkupTargets{SFTs: []checkupTarget{{Kind: "sft", Address: "SFT1"}}})

	assertItem(t, items, "L2.sft.SFT1.total_supply", CheckupStatusPass, "")
	assertItem(t, items, "L2.sft.SFT1.slot_count", CheckupStatusPass, "")
	assertItem(t, items, "L2.sft.SFT1.token_count", CheckupStatusPass, "")
	assertItem(t, items, "L2.sft.SFT1.total_balance_of", CheckupStatusPass, "")
	assertItem(t, items, "L2.sft.SFT1.slot.1.token_count", CheckupStatusPass, "")
	assertItem(t, items, "L2.sft.SFT1.slot.1.meta", CheckupStatusPass, "")
	assertItem(t, items, "L2.sft.SFT1.token_holder_balance.1.H1", CheckupStatusPass, "")
	assertItem(t, items, "L2.sft.SFT1.token_holder_balance.2.H2", CheckupStatusPass, "")
}

func TestReconcileSFTsTotalSupplyNotReadySkip(t *testing.T) {
	shrinkCheckupReconcileDelay(t)
	newFakeCheckupScan(t, map[string]any{}) // 其它字段 502,不影响本条断言
	code := uint16(1298)
	reader := &fakeCheckupReader{
		viewFn: func(app, method string, args map[string]any) (any, error) {
			switch method {
			case "TotalSupply":
				return &api.ApiFailure{Code: &code, Message: "TotalSupplyNotReady"}, nil
			case "SftOwnerOf":
				return "Owner1", nil
			case "TotalBalanceOf":
				c := uint16(1297)
				return &api.ApiFailure{Code: &c, Message: "TotalBalanceNotReady"}, nil
			}
			return nil, fmt.Errorf("unexpected %s", method)
		},
	}
	cc := &checkupCtx{Ctx: context.Background(), reader: reader}
	items := reconcileSFTs(cc, checkupTargets{SFTs: []checkupTarget{{Kind: "sft", Address: "SFT1"}}})

	it := assertItem(t, items, "L2.sft.SFT1.total_supply", CheckupStatusSkip, "")
	if it.Conclusion == "" {
		t.Fatalf("未就绪 skip 应有结论说明")
	}
	tb := assertItem(t, items, "L2.sft.SFT1.total_balance_of", CheckupStatusSkip, "")
	if tb.Conclusion == "" {
		t.Fatalf("1297 未就绪 skip 应有结论说明")
	}
}

func TestReconcileSFTsSlotTokenCountMismatchDirty(t *testing.T) {
	shrinkCheckupReconcileDelay(t)
	routes := newFakeSFTHappyScan(json.Number("5")) // slot_list 说 5 个 token
	routes["/index/sft/SFT1/slot/1/token_list"] = map[string]any{
		"list": []any{map[string]any{"token_id": json.Number("1")}, map[string]any{"token_id": json.Number("2")}},
		// 不给 total → 回退 len(list)=2,与 5 不一致
	}
	// token_count 顶层自洽改成 5 以免干扰
	routes["/index/sft_list"] = map[string]any{"list": []any{
		map[string]any{
			"sft": "SFT1", "slots": json.Number("1"), "token_count": json.Number("5"),
			"total_supply": json.Number("207"),
		},
	}}
	newFakeCheckupScan(t, routes)
	cc := &checkupCtx{Ctx: context.Background(), reader: newFakeSFTReader()}
	items := reconcileSFTs(cc, checkupTargets{SFTs: []checkupTarget{{Kind: "sft", Address: "SFT1"}}})

	it := assertItem(t, items, "L2.sft.SFT1.slot.1.token_count", CheckupStatusFail, CheckupCatDirty)
	if it.Evidence["onchain"] != "5" || it.Evidence["index"] != "2" {
		t.Fatalf("evidence 原值不对: %+v", it.Evidence)
	}
}

func TestReconcileSFTsHolderSampleLimit(t *testing.T) {
	shrinkCheckupReconcileDelay(t)
	holdersArr := []any{}
	for i := 1; i <= 8; i++ {
		holdersArr = append(holdersArr, map[string]any{
			"holder": fmt.Sprintf("H%d", i), "amount": json.Number(fmt.Sprintf("%d", i*10)),
		})
	}
	routes := newFakeSFTHappyScan(json.Number("1"))
	routes["/index/sft/SFT1/slot_list"] = map[string]any{"list": []any{
		map[string]any{
			"slot_id": json.Number("1"), "token_count": json.Number("1"),
			"rpc_sft_slot_transferable": true,
			"rpc_sft_slot_metadata":     map[string]any{"name": "Slot1", "symbol": "S1", "cover_url": "u"},
		},
	}}
	routes["/index/sft_list"] = map[string]any{"list": []any{
		map[string]any{"sft": "SFT1", "slots": json.Number("1"), "token_count": json.Number("1"), "total_supply": json.Number("207")},
	}}
	routes["/index/sft/SFT1/slot/1/token_list"] = map[string]any{
		"list": []any{map[string]any{"token_id": json.Number("1")}}, "total": json.Number("1"),
	}
	routes["/index/sft/SFT1/token/1/holder_list"] = map[string]any{"list": holdersArr}
	newFakeCheckupScan(t, routes)

	reader := newFakeSFTReader()
	oldView := reader.viewFn
	reader.viewFn = func(app, method string, args map[string]any) (any, error) {
		if method == "BalanceOf" {
			amount, _ := checkupAnyU64(args["owner"].(string)[1:])
			return amount * 10, nil
		}
		return oldView(app, method, args)
	}
	cc := &checkupCtx{Ctx: context.Background(), reader: reader}
	items := reconcileSFTs(cc, checkupTargets{SFTs: []checkupTarget{{Kind: "sft", Address: "SFT1"}}})

	n := 0
	for _, it := range items {
		if len(it.ID) > len("L2.sft.SFT1.token_holder_balance.") && it.ID[:len("L2.sft.SFT1.token_holder_balance.")] == "L2.sft.SFT1.token_holder_balance." {
			n++
		}
	}
	if n != checkupSFTTokenSampleLimit {
		t.Fatalf("holder 抽样上限应为 %d, got %d", checkupSFTTokenSampleLimit, n)
	}
	assertItem(t, items, "L2.sft.SFT1.token_holder_balance.1.H1", CheckupStatusPass, "")
}

func TestReconcileSFTsSlotListScanDownAPIError(t *testing.T) {
	shrinkCheckupReconcileDelay(t)
	// sft_list ok, slot_list 502
	newFakeCheckupScan(t, map[string]any{
		"/index/sft_list": map[string]any{"list": []any{
			map[string]any{"sft": "SFT1", "slots": json.Number("1"), "token_count": json.Number("2"), "total_supply": json.Number("207")},
		}},
	})
	cc := &checkupCtx{Ctx: context.Background(), reader: newFakeSFTReader()}
	items := reconcileSFTs(cc, checkupTargets{SFTs: []checkupTarget{{Kind: "sft", Address: "SFT1"}}})
	it := assertItem(t, items, "L2.sft.SFT1.slot_list", CheckupStatusFail, CheckupCatUpstream)
	if it.Evidence["error"] == nil {
		t.Fatalf("应带 error evidence: %+v", it.Evidence)
	}
	assertItem(t, items, "L2.sft.SFT1.token_holder_balance", CheckupStatusFail, CheckupCatUpstream)
}

// TestReconcileSFTsSlotMetaNewTransferableField 复现 2026-12-21 体检误报:
// 索引槽位接口已把 rpc_sft_slot_transferable 改名为顶层 transferable,
// 体检读旧字段拿到空值 → 10 个 SFT × 10 槽位共 100 条 slot meta 全被判脏数据。
func TestReconcileSFTsSlotMetaNewTransferableField(t *testing.T) {
	shrinkCheckupReconcileDelay(t)
	routes := newFakeSFTHappyScan(json.Number("2"))
	routes["/index/sft/SFT1/slot_list"] = map[string]any{"list": []any{
		map[string]any{
			"slot_id":               json.Number("1"),
			"token_count":           json.Number("2"),
			"transferable":          true, // 新版顶层字段(旧字段已下线)
			"rpc_sft_slot_metadata": map[string]any{"name": "Slot1", "symbol": "S1", "cover_url": "u"},
		},
	}}
	newFakeCheckupScan(t, routes)
	cc := &checkupCtx{Ctx: context.Background(), reader: newFakeSFTReader()}
	items := reconcileSFTs(cc, checkupTargets{SFTs: []checkupTarget{{Kind: "sft", Address: "SFT1"}}})
	it := assertItem(t, items, "L2.sft.SFT1.slot.1.meta", CheckupStatusPass, "")
	if checkupScalarText(it.Evidence["index"]) != "transferable=true;name=Slot1;symbol=S1;cover_url=u" {
		t.Fatalf("索引侧应读到新字段 transferable: %+v", it.Evidence)
	}
}

// TestReconcileSFTsSlotMetaTransferableMismatchDirty 新字段读到但真不一致时仍要报脏数据
// (防止「改成新字段后一律 pass」把真实差异盖掉)。
func TestReconcileSFTsSlotMetaTransferableMismatchDirty(t *testing.T) {
	shrinkCheckupReconcileDelay(t)
	routes := newFakeSFTHappyScan(json.Number("2"))
	routes["/index/sft/SFT1/slot_list"] = map[string]any{"list": []any{
		map[string]any{
			"slot_id":               json.Number("1"),
			"token_count":           json.Number("2"),
			"transferable":          false, // 链上 IsClassTransferable=true
			"rpc_sft_slot_metadata": map[string]any{"name": "Slot1", "symbol": "S1", "cover_url": "u"},
		},
	}}
	newFakeCheckupScan(t, routes)
	cc := &checkupCtx{Ctx: context.Background(), reader: newFakeSFTReader()}
	items := reconcileSFTs(cc, checkupTargets{SFTs: []checkupTarget{{Kind: "sft", Address: "SFT1"}}})
	assertItem(t, items, "L2.sft.SFT1.slot.1.meta", CheckupStatusFail, CheckupCatDirty)
}
