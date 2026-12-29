package handler

import (
	"path/filepath"
	"slices"
	"testing"

	"github.com/milon-labs/milon-go-sdk/provider"
)

func TestSeedCoverageLocalIDL(t *testing.T) {
	paths, err := filepath.Glob("../gosdk-develop/provider/IDL/*.idl.json")
	if err != nil || len(paths) == 0 {
		t.Fatalf("读取 SDK IDL: %v", err)
	}
	var apps []idlAppMeta
	for _, path := range paths {
		pd, err := provider.LoadProviderFromFile(path)
		if err != nil {
			t.Fatal(err)
		}
		apps = append(apps, buildAppMeta(pd.IDL.Metadata.Name, pd))
	}
	report := seedCoverageReport(apps)
	if report.Pending != 0 {
		t.Errorf("仍有 %d 个方法缺少动作或受阻原因", report.Pending)
	}
	for _, app := range report.Apps {
		for _, method := range app.Methods {
			if method.Covered && seedCoverageBlockers[app.App+"."+method.Name] != "" {
				t.Errorf("%s.%s 同时登记为已覆盖和受阻", app.App, method.Name)
			}
		}
	}
}
func TestSeedExtendedReadbacks(t *testing.T) {
	index := seedCoverageIndex()
	expected := map[string][]string{
		"stk.readback":       {"staking.CommissionSchedule", "staking.OwnerPools", "staking.PoolMembers", "staking.PoolAssetRewards", "staking.CloseProgress"},
		"sft.readback_slot":  {"sftoken.ClassBalanceOf", "sftoken.ActiveClassBalanceOf", "sftoken.ClassTotalSupply", "sftoken.ClassTotalMinted", "sftoken.IsClassActive", "sftoken.ClassMetadataOverride", "sftoken.TokenMetadata", "sftoken.TokenInfo"},
		"sft.readback_rest":  {"sftoken.SftOwnerOf"},
		"tok.readback_rest":  {"token.CumulativeSupply", "token.BalanceInfo", "token.PendingBalance"},
		"soc.readback":       {"social.FollowRecord"},
		"idn.readback_rest":  {"identity.Resolve", "identity.AddressByName"},
		"acct.readback_rest": {"account.AutoRegistrationEnabled"},
		"sys.readback":       {"system.EpochClock"},
	}
	for action, methods := range expected {
		for _, method := range methods {
			parts := splitMethodRef(method)
			if !slices.Contains(index[parts[0]][parts[1]], action) {
				t.Errorf("%s 缺少 %s", action, method)
			}
		}
	}
}
func TestSeedExtendedLifecycle(t *testing.T) {
	index := seedCoverageIndex()
	for action, methods := range map[string][]string{
		"idn.keys":         {"identity.UpdateKeyLabel"},
		"soc.request_join": {"social.CancelJoinRequest", "social.RejectJoinRequest"},
		"soc.follow":       {"social.UnfollowBatch"},
		"sft.attributes":   {"sftoken.SetTokenMetadata"},
		"acct.ms_admin":    {"account.AddSignerByAddress"},
	} {
		for _, method := range methods {
			parts := splitMethodRef(method)
			if !slices.Contains(index[parts[0]][parts[1]], action) {
				t.Errorf("%s 缺少 %s", action, method)
			}
		}
	}
}
func TestSeedSignerSlotFromIDL(t *testing.T) {
	view := map[string]any{"signers": []any{
		map[string]any{"identity": map[string]any{"variant": "FnDsa512", "fields": []any{[]byte{1, 2, 3}}}, "index": uint8(4), "weight": uint8(1)},
	}}
	if slot := seedFindSignerSlot(view, "010203"); slot != 4 {
		t.Fatalf("signer index=%d, want 4", slot)
	}
}
func TestSeedTimedReadbacks(t *testing.T) {
	index := seedCoverageIndex()
	for _, method := range []string{"VestingInfo", "VestingClaimable"} {
		if !slices.Contains(index["token"][method], "vest.claim") {
			t.Errorf("vest.claim 缺少 %s", method)
		}
	}
	if !slices.Contains(index["identity"]["AddressByNumber"], "idn.readback_rest") {
		t.Error("缺少 DID 编号反查")
	}
}
func TestSeedScheduledTransferAction(t *testing.T) {
	spec, ok := seedActionIndex()["tok.schedule_cancel"]
	if !ok || !slices.Contains(spec.Requires, "tok.mint") {
		t.Fatal("定时转账动作须依赖已铸造的代币")
	}
	for _, name := range []string{"ScheduleTransfer", "ScheduledTransfer", "CancelScheduledTransfer"} {
		if !slices.Contains(seedCoverageIndex()["token"][name], "tok.schedule_cancel") {
			t.Errorf("缺少 %s", name)
		}
	}
}
func TestSeedExtraQueries(t *testing.T) {
	index := seedCoverageIndex()
	for action, methods := range map[string][]string{
		"sys.readback":      {"funds.StandardFeeSplit", "commission.QuoteCommission", "funds.AppRewardBudget"},
		"sft.approve":       {"sftoken.ApprovalOf"},
		"tok.readback_rest": {"token.FreezeLimit"},
		"soc.readback":      {"social.FollowSponsor"},
	} {
		for _, method := range methods {
			parts := splitMethodRef(method)
			if !slices.Contains(index[parts[0]][parts[1]], action) {
				t.Errorf("%s 缺少 %s", action, method)
			}
		}
	}
}
func TestSeedDexMarket(t *testing.T) {
	spec, ok := seedActionIndex()["dex.market"]
	if !ok || !slices.Contains(spec.Requires, "tok.mint") {
		t.Fatal("缺少 DEX 市场动作或代币依赖")
	}
	for _, name := range []string{"CreateMarket", "MarketInfo", "BestBidAsk", "OrderbookDepth", "VaultLiability", "PlaceLimitOrder", "OrderInfoView", "OrdersAtLevel", "CancelOrder"} {
		if !slices.Contains(seedCoverageIndex()["dex"][name], "dex.market") {
			t.Errorf("DEX 缺少 %s", name)
		}
	}
}
func TestSeedDEXWire(t *testing.T) {
	pd, err := provider.LoadProviderFromFile("../gosdk-develop/provider/IDL/dex.idl.json")
	if err != nil {
		t.Fatal(err)
	}
	addr := "3stHPVEDHkA9Y97hBpJV5cXgJxKz"
	for method, args := range map[string]provider.Args{
		"CreateMarket":    {"authority": addr, "base_token": addr, "quote_token": "3AtaqWSpswjmGy8fwoa5FnQbDtbG", "config": seedDexConfig()},
		"PlaceLimitOrder": {"owner": addr, "market_id": addr, "promoter": addr, "order": seedDexOrder()},
	} {
		if _, err := encodeWithCoercion(pd, method, args); err != nil {
			t.Errorf("%s: %v", method, err)
		}
	}
}
func TestSeedCommissionScheme(t *testing.T) {
	index := seedCoverageIndex()
	for _, name := range []string{"CreateScheme", "PauseScheme", "ResumeScheme", "StopScheme", "PaymentScheme", "PaymentSchemeByAddress", "QuotePayment", "Pay", "OrderOverview", "RefundOrder"} {
		if !slices.Contains(index["commission"][name], "commission.scheme") {
			t.Errorf("支付方案缺少 %s", name)
		}
	}
}
func TestSeedCommissionWire(t *testing.T) {
	pd, err := provider.LoadProviderFromFile("../gosdk-develop/provider/IDL/commission.idl.json")
	if err != nil {
		t.Fatal(err)
	}
	addr := "3stHPVEDHkA9Y97hBpJV5cXgJxKz"
	for method, args := range map[string]provider.Args{
		"CreateScheme": {"admin": addr, "rules": seedPaymentRules(addr, addr)},
		"Pay":          {"payer": addr, "request": map[string]any{"payment_address": addr, "order_key": "000000000000000000000001", "amount": uint64(100)}},
	} {
		if _, err := encodeWithCoercion(pd, method, args); err != nil {
			t.Errorf("%s: %v", method, err)
		}
	}
}
func TestSeedAppEventFields(t *testing.T) {
	fields, err := seedEventFields(map[string]any{"data": map[string]any{"scheme_id": uint64(1)}})
	if err != nil || fields["scheme_id"] != uint64(1) {
		t.Fatalf("事件字段解析失败: %v", err)
	}
}
