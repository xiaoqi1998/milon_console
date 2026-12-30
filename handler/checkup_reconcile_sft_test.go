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
				"sft": "SFT1", "class_count": json.Number("1"), "token_count": json.Number("2"),
				"total_supply": json.Number("207"),
			},
		}},
		"/index/sft/SFT1/class_list": map[string]any{"list": []any{
			map[string]any{
				"class_id":               json.Number("1"),
				"token_count":            defaultTokenCount,
				"transferable":           true,
				"rpc_sft_class_metadata": map[string]any{"name": "Class1", "symbol": "C1", "cover_url": "u"},
			},
		}},
		"/index/sft/SFT1/class/1/token_list": map[string]any{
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
				return map[string]any{"name": "Class1", "symbol": "C1", "cover_url": "u"}, nil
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
	assertItem(t, items, "L2.sft.SFT1.class_count", CheckupStatusPass, "")
	assertItem(t, items, "L2.sft.SFT1.token_count", CheckupStatusPass, "")
	assertItem(t, items, "L2.sft.SFT1.total_balance_of", CheckupStatusPass, "")
	assertItem(t, items, "L2.sft.SFT1.class.1.token_count", CheckupStatusPass, "")
	assertItem(t, items, "L2.sft.SFT1.class.1.meta", CheckupStatusPass, "")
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

// sft_list 缺新字段 total_supply 时不得拿旧 total_value 兜底判定通过。
func TestReconcileSFTsTotalSupplyDoesNotFallbackToTotalValue(t *testing.T) {
	shrinkCheckupReconcileDelay(t)
	routes := newFakeSFTHappyScan(json.Number("2"))
	routes["/index/sft_list"] = map[string]any{"list": []any{
		map[string]any{"sft": "SFT1", "class_count": json.Number("1"), "token_count": json.Number("2"), "total_value": json.Number("207")},
	}}
	newFakeCheckupScan(t, routes)
	cc := &checkupCtx{Ctx: context.Background(), reader: newFakeSFTReader()}
	items := reconcileSFTs(cc, checkupTargets{SFTs: []checkupTarget{{Kind: "sft", Address: "SFT1"}}})

	assertItem(t, items, "L2.sft.SFT1.total_supply", CheckupStatusSkip, "")
}

func TestReconcileSFTsClassTokenCountMismatchDirty(t *testing.T) {
	shrinkCheckupReconcileDelay(t)
	routes := newFakeSFTHappyScan(json.Number("5")) // class_list 说 5 个 token
	routes["/index/sft/SFT1/class/1/token_list"] = map[string]any{
		"list": []any{map[string]any{"token_id": json.Number("1")}, map[string]any{"token_id": json.Number("2")}},
		// 不给 total → 回退 len(list)=2,与 5 不一致
	}
	routes["/index/sft_list"] = map[string]any{"list": []any{
		map[string]any{
			"sft": "SFT1", "class_count": json.Number("1"), "token_count": json.Number("5"),
			"total_supply": json.Number("207"),
		},
	}}
	newFakeCheckupScan(t, routes)
	cc := &checkupCtx{Ctx: context.Background(), reader: newFakeSFTReader()}
	items := reconcileSFTs(cc, checkupTargets{SFTs: []checkupTarget{{Kind: "sft", Address: "SFT1"}}})

	it := assertItem(t, items, "L2.sft.SFT1.class.1.token_count", CheckupStatusFail, CheckupCatDirty)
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
	routes["/index/sft/SFT1/class_list"] = map[string]any{"list": []any{
		map[string]any{
			"class_id": json.Number("1"), "token_count": json.Number("1"), "transferable": true,
			"rpc_sft_class_metadata": map[string]any{"name": "Class1", "symbol": "C1", "cover_url": "u"},
		},
	}}
	routes["/index/sft_list"] = map[string]any{"list": []any{
		map[string]any{"sft": "SFT1", "class_count": json.Number("1"), "token_count": json.Number("1"), "total_supply": json.Number("207")},
	}}
	routes["/index/sft/SFT1/class/1/token_list"] = map[string]any{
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

func TestReconcileSFTsClassListScanDownAPIError(t *testing.T) {
	shrinkCheckupReconcileDelay(t)
	newFakeCheckupScan(t, map[string]any{
		"/index/sft_list": map[string]any{"list": []any{
			map[string]any{"sft": "SFT1", "class_count": json.Number("1"), "token_count": json.Number("2"), "total_supply": json.Number("207")},
		}},
	})
	cc := &checkupCtx{Ctx: context.Background(), reader: newFakeSFTReader()}
	items := reconcileSFTs(cc, checkupTargets{SFTs: []checkupTarget{{Kind: "sft", Address: "SFT1"}}})
	it := assertItem(t, items, "L2.sft.SFT1.class_list", CheckupStatusFail, CheckupCatUpstream)
	if it.Evidence["error"] == nil {
		t.Fatalf("应带 error evidence: %+v", it.Evidence)
	}
	assertItem(t, items, "L2.sft.SFT1.token_holder_balance", CheckupStatusFail, CheckupCatUpstream)
}

func TestReconcileSFTsClassMetaTopLevelTransferable(t *testing.T) {
	shrinkCheckupReconcileDelay(t)
	routes := newFakeSFTHappyScan(json.Number("2"))
	routes["/index/sft/SFT1/class_list"] = map[string]any{"list": []any{
		map[string]any{
			"class_id": json.Number("1"), "token_count": json.Number("2"),
			"transferable": true, "rpc_sft_class_metadata": map[string]any{"name": "Class1", "symbol": "C1", "cover_url": "u"},
		},
	}}
	newFakeCheckupScan(t, routes)
	cc := &checkupCtx{Ctx: context.Background(), reader: newFakeSFTReader()}
	items := reconcileSFTs(cc, checkupTargets{SFTs: []checkupTarget{{Kind: "sft", Address: "SFT1"}}})
	it := assertItem(t, items, "L2.sft.SFT1.class.1.meta", CheckupStatusPass, "")
	if checkupScalarText(it.Evidence["index"]) != "transferable=true;name=Class1;symbol=C1;cover_url=u" {
		t.Fatalf("索引侧应读到新字段 transferable 与 class metadata: %+v", it.Evidence)
	}
}

func TestReconcileSFTsClassMetaTransferableMismatchDirty(t *testing.T) {
	shrinkCheckupReconcileDelay(t)
	routes := newFakeSFTHappyScan(json.Number("2"))
	routes["/index/sft/SFT1/class_list"] = map[string]any{"list": []any{
		map[string]any{
			"class_id": json.Number("1"), "token_count": json.Number("2"),
			"transferable": false, "rpc_sft_class_metadata": map[string]any{"name": "Class1", "symbol": "C1", "cover_url": "u"},
		},
	}}
	newFakeCheckupScan(t, routes)
	cc := &checkupCtx{Ctx: context.Background(), reader: newFakeSFTReader()}
	items := reconcileSFTs(cc, checkupTargets{SFTs: []checkupTarget{{Kind: "sft", Address: "SFT1"}}})
	assertItem(t, items, "L2.sft.SFT1.class.1.meta", CheckupStatusFail, CheckupCatDirty)
}

func TestSFTCheckupMatrixUsesClassScanEndpoints(t *testing.T) {
	foundClassCount, foundClassMeta := false, false
	for _, row := range checkupFieldMatrix {
		if row.Object != "sft" {
			continue
		}
		switch row.Field {
		case "class_count":
			foundClassCount = true
			if row.Index != "/index/sft/{s}/class_list" {
				t.Fatalf("class_count Index = %q", row.Index)
			}
		case "class_meta":
			foundClassMeta = true
			if row.Index != "class_list 的 rpc_sft_class_metadata / transferable" {
				t.Fatalf("class_meta Index = %q", row.Index)
			}
		case "slot_count", "slot_meta":
			t.Fatalf("SFT 矩阵仍暴露旧字段 %s", row.Field)
		}
	}
	if !foundClassCount || !foundClassMeta {
		t.Fatalf("SFT 矩阵缺少 class_count/class_meta: found=%v/%v", foundClassCount, foundClassMeta)
	}
}
