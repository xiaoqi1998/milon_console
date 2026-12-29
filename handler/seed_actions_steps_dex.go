package handler

import (
	"fmt"

	"github.com/milon-labs/milon-go-sdk/api"
	"github.com/milon-labs/milon-go-sdk/provider"
)

func seedEventFields(decoded map[string]any) (map[string]any, error) {
	fields, ok := decoded["data"].(map[string]any)
	if !ok {
		return nil, fmt.Errorf("事件缺少 data 字段")
	}
	return fields, nil
}

func seedAppEvent(r *seedRunner, pd *provider.Provider, registry *provider.IDLRegistry, tx, name string) (map[string]any, error) {
	for _, event := range seedEventsOf(r, tx) {
		definition, ok := pd.GetEventByTypeTag(event.Data.TypeTag)
		if ok && definition.Name == name {
			decoded, err := registry.DecodeEventDataByTag(event.Data.TypeTag, event.Data.Value)
			if err != nil {
				return nil, err
			}
			return seedEventFields(decoded)
		}
	}
	return nil, fmt.Errorf("交易 %s 缺少 %s 事件", tx, name)
}

func seedDexConfig() map[string]any {
	return map[string]any{
		"base_lot_atoms": 100, "quote_atoms_per_lot_tick": 1,
		"min_tick": 1, "max_tick": 1000, "max_order_lots": 100, "max_fills_per_action": 8,
	}
}

func seedDexOrder() map[string]any {
	return map[string]any{
		"side": "Ask", "price_tick": 10, "base_lots": 1, "time_in_force": "GoodTilCancel",
		"self_trade_policy": "CancelTaker", "max_fills": 8,
	}
}

func actDexMarket(x *seedActCtx) seedStepOutcome {
	r := x.r
	if len(r.plan.Tokens) == 0 || r.plan.Tokens[0].Symbol != x.target {
		return x.skip("仅对首个普通代币执行")
	}
	base := r.acct(x.target)
	quote := api.MILToken.ToBase58()
	admin, maker := r.acct("admin"), r.seedPickUser("", 0)
	if base == nil || admin == nil || maker == nil || base.Address == quote {
		return x.skip("缺少交易对、市场管理员或挂单用户")
	}
	pd := r.mc.GetAllPd()["dex"]
	if pd == nil {
		return x.skip("当前网络缺少 dex IDL")
	}
	registry, err := provider.NewIDLRegistry(map[string]*provider.Provider{"dex": pd})
	if err != nil {
		return x.failf("DEX 事件注册: %v", err)
	}
	if err := seedEnsureTokenBalance(r, x.target, maker, 100); err != nil {
		return x.failf("DEX 挂单余额: %v", err)
	}
	tx, err := seedSendSingle(r.mc, "dex", "CreateMarket", provider.Args{
		"authority": admin.Address, "base_token": base.Address, "quote_token": quote,
		"config": seedDexConfig(),
	}, admin)
	if err != nil {
		return x.failf("CreateMarket: %v", err)
	}
	x.pushTx(tx, "CreateMarket")
	event, err := seedAppEvent(r, pd, registry, tx, "MarketCreated")
	market, ok := event["market_id"].(interface{ ToBase58() string })
	if err != nil || !ok {
		return x.failf("MarketCreated 未返回市场地址: %v", err)
	}
	id := market.ToBase58()
	if result := x.probeViews("dex", []seedViewProbe{
		{Name: "MarketInfo", Args: provider.Args{"market_id": id}, Required: true},
		{Name: "BestBidAsk", Args: provider.Args{"market_id": id}, Required: true},
		{Name: "OrderbookDepth", Args: provider.Args{"market_id": id, "depth": 5}, Required: true},
		{Name: "VaultLiability", Args: provider.Args{"market_id": id, "token": base.Address}, Required: true},
	}); result.Err != nil {
		return result
	}
	tx, err = seedSendSingle(r.mc, "dex", "PlaceLimitOrder", provider.Args{
		"owner": maker.Address, "market_id": id, "promoter": admin.Address,
		"order": seedDexOrder(),
	}, maker)
	if err != nil && tx == "" {
		return x.failf("PlaceLimitOrder %s: %v", id, err)
	}
	x.pushTx(tx, "PlaceLimitOrder")
	event, err = seedAppEvent(r, pd, registry, tx, "OrderPlaced")
	order, ok := event["order_id"].(uint64)
	if err != nil || !ok {
		return x.failf("OrderPlaced 未返回订单号: %v", err)
	}
	args := provider.Args{"market_id": id, "order_id": order}
	readback := x.probeViews("dex", []seedViewProbe{
		{Name: "OrderInfoView", Args: args, Required: true},
		{Name: "OrdersAtLevel", Args: provider.Args{"market_id": id, "side": "Ask", "tick": 10, "cursor_order_id": 0, "limit": 5}, Required: true},
	})
	cancel, err := seedSendSingle(r.mc, "dex", "CancelOrder", provider.Args{
		"owner": maker.Address, "market_id": id, "order_id": order,
	}, maker)
	if err != nil && cancel == "" {
		return x.failf("CancelOrder %s/%d: %v", id, order, err)
	}
	x.pushTx(cancel, "CancelOrder")
	event, err = seedAppEvent(r, pd, registry, cancel, "OrderCancelled")
	if err != nil || event["order_id"] != order {
		return x.failf("订单 %d 未确认撤销: %v", order, err)
	}
	if readback.Err != nil {
		return readback
	}
	return x.ok("创建市场、挂单、回读并撤单", x.txData(map[string]any{"marketId": id, "orderId": order}))
}
