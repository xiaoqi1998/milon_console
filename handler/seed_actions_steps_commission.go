package handler

import (
	"fmt"

	"github.com/milon-labs/milon-go-sdk/api"
	"github.com/milon-labs/milon-go-sdk/provider"
)

func seedPaymentRules(asset, admin string) map[string]any {
	return map[string]any{
		"asset": asset, "recipient": admin,
		"amount":              map[string]any{"variant": "Fixed", "fields": []any{uint64(100)}},
		"promotion":           nil,
		"refund":              map[string]any{"variant": "Authorized", "value": map[string]any{"authority": admin, "window_ms": uint64(60000)}},
		"settlement_delay_ms": uint64(120000),
	}
}

func actCommissionScheme(x *seedActCtx) seedStepOutcome {
	r := x.r
	if len(r.plan.Tokens) == 0 || r.plan.Tokens[0].Symbol != x.target {
		return x.skip("仅对首个普通测试代币执行")
	}
	token, admin, payer := r.acct(x.target), r.acct("admin"), r.seedPickUser("", 0)
	if token == nil || admin == nil || payer == nil || admin.Address == payer.Address {
		return x.skip("需要测试代币、收款管理员和独立付款人")
	}
	pd := r.mc.GetAllPd()["commission"]
	if pd == nil {
		return x.skip("当前网络缺少 commission IDL")
	}
	registry, err := provider.NewIDLRegistry(map[string]*provider.Provider{"commission": pd})
	if err != nil {
		return x.failf("支付事件注册: %v", err)
	}
	if err := seedEnsureTokenBalance(r, x.target, payer, 100); err != nil {
		return x.failf("付款余额: %v", err)
	}
	tx, err := seedSendSingle(r.mc, "commission", "CreateScheme", provider.Args{
		"admin": admin.Address, "rules": seedPaymentRules(token.Address, admin.Address),
	}, admin)
	if err != nil {
		return x.failf("CreateScheme: %v", err)
	}
	x.pushTx(tx, "CreateScheme")
	event, err := seedAppEvent(r, pd, registry, tx, "SchemeCreated")
	id, ok := event["scheme_id"].(uint64)
	address, hasAddress := event["payment_address"].(interface{ ToBase58() string })
	if err != nil || !ok || !hasAddress {
		return x.failf("SchemeCreated 缺少方案编号或收款地址: %v", err)
	}
	payment := address.ToBase58()
	scheme := provider.Args{"scheme_id": id}
	if result := x.probeViews("commission", []seedViewProbe{
		{Name: "PaymentScheme", Args: scheme, Required: true},
		{Name: "PaymentSchemeByAddress", Args: provider.Args{"payment_address": payment}, Required: true},
	}); result.Err != nil {
		return result
	}
	for _, method := range []string{"PauseScheme", "ResumeScheme"} {
		tx, err = seedSendSingle(r.mc, "commission", method, provider.Args{"admin": admin.Address, "scheme_id": id}, admin)
		if err != nil {
			return x.failf("%s 方案 %d: %v", method, id, err)
		}
		x.pushTx(tx, method)
	}
	request := map[string]any{"payment_address": payment, "order_key": x.params.Str("orderKey", fmt.Sprintf("%024x", id)), "amount": uint64(100)}
	quote, err := flowCallView(r.mc, "commission", "QuotePayment", provider.Args{"request": request})
	quoted, _ := quote.(map[string]any)
	order, ok := quoted["order_id"].(interface{ ToBase58() string })
	if err != nil || !ok || quoted["amount"] != uint64(100) {
		if failure, isFailure := quote.(*api.ApiFailure); isFailure {
			err = fmt.Errorf("%s", failure.Message)
		} else if err == nil {
			err = fmt.Errorf("报价类型 %T，金额 %v，错误 %v", quote, quoted["amount"], quoted["Message"])
		}
		stop, stopErr := seedSendSingle(r.mc, "commission", "StopScheme", provider.Args{"admin": admin.Address, "scheme_id": id}, admin)
		if stopErr != nil {
			return x.failf("QuotePayment 方案 %d: %v；停止方案失败: %v", id, err, stopErr)
		}
		x.pushTx(stop, "StopScheme")
		return x.failf("QuotePayment 方案 %d 已停止，报价未匹配: %v", id, err)
	}
	orderID := order.ToBase58()
	tx, err = seedSendSingle(r.mc, "commission", "Pay", provider.Args{"payer": payer.Address, "request": request}, payer)
	if err != nil {
		return x.failf("Pay %s: %v", orderID, err)
	}
	x.pushTx(tx, "Pay")
	tx, err = seedSendSingle(r.mc, "commission", "RefundOrder", provider.Args{
		"authority": admin.Address, "order_id": orderID, "expected_refunded": uint64(0), "target_refunded": uint64(100),
	}, admin)
	if err != nil {
		return x.failf("RefundOrder %s: %v", orderID, err)
	}
	x.pushTx(tx, "RefundOrder")
	tx, err = seedSendSingle(r.mc, "commission", "StopScheme", provider.Args{"admin": admin.Address, "scheme_id": id}, admin)
	if err != nil {
		return x.failf("StopScheme %d: %v", id, err)
	}
	x.pushTx(tx, "StopScheme")
	view, err := flowCallView(r.mc, "commission", "OrderOverview", provider.Args{"order_id": orderID})
	info, _ := view.(map[string]any)
	if err != nil || info["paid_amount"] != uint64(100) || info["refunded_amount"] != uint64(100) {
		return x.failf("OrderOverview 未确认全额退款 %s: %v", orderID, err)
	}
	return x.ok("支付并全额退款，方案已停止", x.txData(map[string]any{"schemeId": id, "orderId": orderID}))
}
