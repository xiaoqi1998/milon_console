package handler

import (
	"fmt"
	"net/url"
	"strings"

	"github.com/milon-labs/milon-go-sdk/api"
)

// ==================== 体检中心:L2 SFT 对账 ====================
// 字段:total_supply(未就绪 1298 → skip)/ slot_count(索引自洽)/ token_count(索引自洽)/
// total_balance_of(未就绪 1297 → skip)/ token_holder_balance 抽样(上限 5)/
// slot_meta(ClassMetadata + IsClassTransferable);holder_count 为矩阵声明的盲区。
// 链上无 O(1) 槽位计数/份额计数 view(ClassOf 需逐个 token_id 反查),
// slot_count 与 token_count 以「索引自洽」方式核对并在 evidence 里标注 note。

const sftFlowAppName = "sftoken"

func fetchCheckupSftIndexItem(cc *checkupCtx, sft string) (map[string]any, error) {
	q := url.Values{"sft": {sft}, "page": {"1"}, "page_size": {"10"}}
	raw, resp := checkupScanGet(cc, "/index/sft_list", q)
	if err := checkupScanRespError(resp); err != nil {
		return nil, err
	}
	d := checkupDecodeObject(raw)
	if d == nil {
		return nil, nil
	}
	list, _ := d["list"].([]any)
	if len(list) == 0 {
		return nil, nil
	}
	it, _ := list[0].(map[string]any)
	return it, nil
}

func checkupScanListToMaps(raw map[string]any) []map[string]any {
	if raw == nil {
		return nil
	}
	arr, _ := raw["list"].([]any)
	out := make([]map[string]any, 0, len(arr))
	for _, x := range arr {
		if m, ok := x.(map[string]any); ok {
			out = append(out, m)
		}
	}
	return out
}

func fetchCheckupSftMapList(cc *checkupCtx, path string) ([]map[string]any, any, error) {
	raw, resp := checkupScanGet(cc, path, url.Values{"page": {"1"}, "page_size": {"100"}})
	if err := checkupScanRespError(resp); err != nil {
		return nil, nil, err
	}
	d := checkupDecodeObject(raw)
	return checkupScanListToMaps(d), checkupMapGetFold(d, "total"), nil
}

func fetchCheckupSftSlotList(cc *checkupCtx, sft string) ([]map[string]any, error) {
	list, _, err := fetchCheckupSftMapList(cc, "/index/sft/"+url.PathEscape(sft)+"/slot_list")
	return list, err
}

func fetchCheckupSftSlotTokenList(cc *checkupCtx, sft, slot string) ([]map[string]any, any, error) {
	return fetchCheckupSftMapList(cc, "/index/sft/"+url.PathEscape(sft)+"/slot/"+url.PathEscape(slot)+"/token_list")
}

func fetchCheckupSftHolderList(cc *checkupCtx, sft string) ([]map[string]any, any, error) {
	return fetchCheckupSftMapList(cc, "/index/sft/"+url.PathEscape(sft)+"/holder_list")
}

func fetchCheckupSftTokenHolderList(cc *checkupCtx, sft, tokenID string) ([]map[string]any, error) {
	list, _, err := fetchCheckupSftMapList(cc, "/index/sft/"+url.PathEscape(sft)+"/token/"+url.PathEscape(tokenID)+"/holder_list")
	return list, err
}

// checkupSftNotReady 识别 SFT 聚合未就绪错误(1297 TotalBalanceNotReady / 1298 TotalSupplyNotReady)。
func checkupSftNotReady(v any) string {
	notReadyCode := func(code uint64, msg string) bool {
		if code == 1297 || code == 1298 {
			return true
		}
		lm := strings.ToLower(msg)
		return strings.Contains(lm, "notready") || strings.Contains(lm, "not ready")
	}
	if f, ok := v.(*api.ApiFailure); ok {
		code := uint64(0)
		if f.Code != nil {
			code = uint64(*f.Code)
		}
		if notReadyCode(code, f.Message) {
			return fmt.Sprintf("%d %s", code, f.Message)
		}
	}
	if m, ok := v.(map[string]any); ok {
		code := uint64(0)
		if c := checkupMapGetFold(m, "Code"); c != nil {
			code, _ = checkupAnyU64(c)
		}
		msg := checkupScalarText(checkupMapGetFold(m, "Message"))
		if notReadyCode(code, msg) {
			return fmt.Sprintf("%d %s", code, msg)
		}
	}
	return ""
}

type checkupSftBalanceSample struct {
	tokenID string
	holder  string
	index   any
}

// collectCheckupSftTokenHolderSamples 遍历 slot → token_list → token holder_list,
// 收集至多 max 个 (token_id, holder, amount) 抽样对。
func collectCheckupSftTokenHolderSamples(cc *checkupCtx, sft string, max int) ([]checkupSftBalanceSample, error) {
	out := []checkupSftBalanceSample{}
	slots, err := fetchCheckupSftSlotList(cc, sft)
	if err != nil {
		return nil, err
	}
	for _, sl := range slots {
		slotID := checkupScalarText(sl["slot_id"])
		if slotID == "" {
			continue
		}
		tokens, _, err := fetchCheckupSftSlotTokenList(cc, sft, slotID)
		if err != nil {
			return out, err
		}
		for _, tk := range tokens {
			tokenID := checkupScalarText(tk["token_id"])
			if tokenID == "" {
				continue
			}
			holders, err := fetchCheckupSftTokenHolderList(cc, sft, tokenID)
			if err != nil {
				return out, err
			}
			for _, hr := range holders {
				holder := checkupScalarText(hr["holder"])
				if holder == "" {
					continue
				}
				out = append(out, checkupSftBalanceSample{tokenID: tokenID, holder: holder, index: hr["amount"]})
				if len(out) >= max {
					return out, nil
				}
			}
		}
	}
	return out, nil
}

func checkupSlotMetaCanon(meta map[string]any, transferable any) string {
	if meta == nil && transferable == nil {
		return ""
	}
	name := checkupScalarText(checkupMapGetFold(meta, "name"))
	symbol := checkupScalarText(checkupMapGetFold(meta, "symbol"))
	cover := checkupScalarText(checkupMapGetFold(meta, "cover_url"))
	tr := strings.ToLower(checkupScalarText(transferable))
	return "transferable=" + tr + ";name=" + name + ";symbol=" + symbol + ";cover_url=" + cover
}

// reconcileSFTs SFT 对账(见文件头字段清单)。
func reconcileSFTs(cc *checkupCtx, tg checkupTargets) []CheckupItem {
	r := cc.chainReader()
	items := make([]CheckupItem, 0, len(tg.SFTs)*8)
	for _, t := range tg.SFTs {
		addr := t.Address
		if addr == "" {
			continue
		}

		// 1) total_supply:TotalSupply onchain vs sft_list(total_supply 优先,total_value 兜底)
		items = append(items, reconcileL2Field(cc, "sft", t, "total_supply", func() (any, any, error) {
			if r == nil {
				return nil, nil, fmt.Errorf("链上客户端不可用")
			}
			v, err := r.CallView(sftFlowAppName, "TotalSupply", map[string]any{"sft": addr})
			if err != nil {
				return nil, nil, fmt.Errorf("链上 TotalSupply: %w", err)
			}
			if why := checkupSftNotReady(v); why != "" {
				return nil, nil, fmt.Errorf("%w: %s", errCheckupNotReady, why)
			}
			sup, err := checkupViewU64(v)
			if err != nil {
				return nil, nil, err
			}
			li, err := fetchCheckupSftIndexItem(cc, addr)
			if err != nil {
				return nil, nil, err
			}
			if li == nil {
				return sup, nil, nil
			}
			idx, has := li["total_supply"]
			if !has {
				idx = li["total_value"]
			}
			return sup, idx, nil
		}))

		// 2) slot_count:索引自洽 sft_list.slots vs slot_list 条数(total 优先)
		items = append(items, reconcileL2Field(cc, "sft", t, "slot_count", func() (any, any, error) {
			li, err := fetchCheckupSftIndexItem(cc, addr)
			if err != nil {
				return nil, nil, err
			}
			if li == nil {
				return nil, nil, nil
			}
			slots, total, err := fetchCheckupSftMapList(cc, "/index/sft/"+url.PathEscape(addr)+"/slot_list")
			if err != nil {
				return nil, nil, err
			}
			var idx any = len(slots)
			if total != nil {
				idx = total
			}
			return li["slots"], idx, nil
		}))

		// 3) token_count:索引自洽 sft_list.token_count vs Σ slot_list[].token_count
		items = append(items, reconcileL2Field(cc, "sft", t, "token_count", func() (any, any, error) {
			li, err := fetchCheckupSftIndexItem(cc, addr)
			if err != nil {
				return nil, nil, err
			}
			if li == nil {
				return nil, nil, nil
			}
			slots, err := fetchCheckupSftSlotList(cc, addr)
			if err != nil {
				return nil, nil, err
			}
			if len(slots) == 0 {
				return li["token_count"], nil, nil
			}
			sum := uint64(0)
			for _, sl := range slots {
				if n, err := checkupAnyU64(sl["token_count"]); err == nil {
					sum += n
				}
			}
			return li["token_count"], sum, nil
		}))

		// 4) total_balance_of:TotalBalanceOf(owner) onchain vs holder_list[owner].total_value
		items = append(items, reconcileL2Field(cc, "sft", t, "total_balance_of", func() (any, any, error) {
			if r == nil {
				return nil, nil, fmt.Errorf("链上客户端不可用")
			}
			ov, err := r.CallView(sftFlowAppName, "SftOwnerOf", map[string]any{"sft": addr})
			if err != nil {
				return nil, nil, fmt.Errorf("链上 SftOwnerOf: %w", err)
			}
			if why := checkupSftNotReady(ov); why != "" {
				return nil, nil, fmt.Errorf("%w: %s", errCheckupNotReady, why)
			}
			owner := checkupScalarText(ov)
			if owner == "" {
				return nil, nil, fmt.Errorf("SftOwnerOf 返回空 owner: %s", checkupViewFailureMsg(ov))
			}
			v, err := r.CallView(sftFlowAppName, "TotalBalanceOf", map[string]any{"sft": addr, "owner": owner})
			if err != nil {
				return nil, nil, fmt.Errorf("链上 TotalBalanceOf: %w", err)
			}
			if why := checkupSftNotReady(v); why != "" {
				return nil, nil, fmt.Errorf("%w: %s", errCheckupNotReady, why)
			}
			tb, err := checkupViewU64(v)
			if err != nil {
				return nil, nil, err
			}
			list, _, err := fetchCheckupSftHolderList(cc, addr)
			if err != nil {
				return nil, nil, err
			}
			var idx any
			for _, row := range list {
				if checkupScalarText(row["holder"]) == owner {
					idx = row["total_value"]
					if idx == nil {
						idx = row["total_balance"]
					}
					break
				}
			}
			return tb, idx, nil
		}))

		// 5) 槽位级:slot.{id}.token_count 对账 + slot.{id}.meta
		slotList, slotErr := fetchCheckupSftSlotList(cc, addr)
		if slotErr != nil {
			it := checkupL2SkipItem("sft", t, "slot_list", checkupErrCategory(slotErr),
				"scan slot_list 取数失败: "+truncateErr(slotErr), map[string]any{"error": slotErr.Error()})
			it.Status = CheckupStatusFail
			items = append(items, it)
		} else if len(slotList) == 0 {
			items = append(items, checkupL2SkipItem("sft", t, "slot_list", "", "slot_list 为空,无槽位可对账", nil))
		} else {
			for _, sl := range slotList {
				slotID := checkupScalarText(sl["slot_id"])
				if slotID == "" {
					continue
				}

				// slot token_count vs token_list 长度(total 优先)
				fieldTC := "slot." + slotID + ".token_count"
				items = append(items, reconcileL2Field(cc, "sft", t, fieldTC, func() (any, any, error) {
					slots, err := fetchCheckupSftSlotList(cc, addr)
					if err != nil {
						return nil, nil, err
					}
					var cur any
					for _, x := range slots {
						if checkupScalarText(x["slot_id"]) == slotID {
							cur = x["token_count"]
							break
						}
					}
					if cur == nil {
						return nil, nil, nil
					}
					list, total, err := fetchCheckupSftSlotTokenList(cc, addr, slotID)
					if err != nil {
						return nil, nil, err
					}
					var idx any = len(list)
					if total != nil {
						idx = total
					}
					return cur, idx, nil
				}))

				// slot meta:ClassMetadata + IsClassTransferable vs rpc_sft_slot_metadata / transferable
				fieldMeta := "slot." + slotID + ".meta"
				items = append(items, reconcileL2Field(cc, "sft", t, fieldMeta, func() (any, any, error) {
					if r == nil {
						return nil, nil, fmt.Errorf("链上客户端不可用")
					}
					mv, err := r.CallView(sftFlowAppName, "ClassMetadata", map[string]any{"sft": addr, "class_id": slotID})
					if err != nil {
						return nil, nil, fmt.Errorf("链上 ClassMetadata: %w", err)
					}
					m, ok := mv.(map[string]any)
					if !ok || m == nil {
						return nil, nil, fmt.Errorf("链上 ClassMetadata 返回异常: %s", checkupViewFailureMsg(mv))
					}
					tv, err := r.CallView(sftFlowAppName, "IsClassTransferable", map[string]any{"sft": addr, "class_id": slotID})
					if err != nil {
						return nil, nil, fmt.Errorf("链上 IsClassTransferable: %w", err)
					}
					onCanon := checkupSlotMetaCanon(m, tv)
					slots, err := fetchCheckupSftSlotList(cc, addr)
					if err != nil {
						return nil, nil, err
					}
					var cur map[string]any
					for _, x := range slots {
						if checkupScalarText(x["slot_id"]) == slotID {
							cur = x
							break
						}
					}
					if cur == nil {
						return onCanon, nil, nil
					}
					// 索引槽位字段历史改名:旧版 rpc_sft_slot_transferable / rpc_sft_slot_metadata,
					// 现版顶层 transferable(2026-12-21 体检实锤:读旧字段导致 100 条误判脏数据)。
					// 新字段优先,旧字段兜底。
					im, _ := checkupMapGetFold(cur, "rpc_sft_slot_metadata", "slot_metadata").(map[string]any)
					tr := checkupMapGetFold(cur, "transferable", "rpc_sft_slot_transferable", "is_transferable")
					if im == nil && tr == nil {
						return onCanon, nil, nil
					}
					return onCanon, checkupSlotMetaCanon(im, tr), nil
				}))
			}
		}

		// 6) token_holder_balance 抽样(上限 5)
		samples, serr := collectCheckupSftTokenHolderSamples(cc, addr, checkupSFTTokenSampleLimit)
		if serr != nil {
			it := checkupL2SkipItem("sft", t, "token_holder_balance", checkupErrCategory(serr),
				"scan SFT token/holder 列表取数失败: "+truncateErr(serr), map[string]any{"error": serr.Error()})
			it.Status = CheckupStatusFail
			items = append(items, it)
		} else if len(samples) == 0 {
			items = append(items, checkupL2SkipItem("sft", t, "token_holder_balance", "", "无 token/holder 样本,跳过抽样", nil))
		} else {
			for _, smp := range samples {
				tokenID, holder := smp.tokenID, smp.holder
				field := "token_holder_balance." + tokenID + "." + holder
				items = append(items, reconcileL2Field(cc, "sft", t, field, func() (any, any, error) {
					if r == nil {
						return nil, nil, fmt.Errorf("链上客户端不可用")
					}
					var tokenArg any = tokenID
					if u, err := checkupAnyU64(tokenID); err == nil {
						tokenArg = u
					}
					v, err := r.CallView(sftFlowAppName, "BalanceOf", map[string]any{
						"sft": addr, "token_id": tokenArg, "owner": holder,
					})
					if err != nil {
						return nil, nil, fmt.Errorf("链上 BalanceOf: %w", err)
					}
					bal, err := checkupViewU64(v)
					if err != nil {
						return nil, nil, err
					}
					holders, err := fetchCheckupSftTokenHolderList(cc, addr, tokenID)
					if err != nil {
						return nil, nil, err
					}
					var idx any
					for _, hr := range holders {
						if checkupScalarText(hr["holder"]) == holder {
							idx = hr["amount"]
							break
						}
					}
					return bal, idx, nil
				}))
			}
		}
	}
	return items
}
