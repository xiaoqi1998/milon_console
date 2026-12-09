package handler

import (
	"fmt"
	"sort"
	"strings"
)

// ==================== 播种器:数据集实体视图 ====================
// 把 <actionId>[:<target>] → payload 的原始 stage map 派生成按实体归类的视图。
// 纯函数,零 IO,便于单测;前端不再自己解析 stage 键(那是 v2 总览失效的根因)。

type seedDatasetEntities struct {
	Accounts    []map[string]any `json:"accounts"`
	Multisig    []map[string]any `json:"multisig"`
	Tokens      []map[string]any `json:"tokens"`
	Sfts        []map[string]any `json:"sfts"`
	Vestings    []map[string]any `json:"vestings"`
	Credentials []map[string]any `json:"credentials"`
	Compliance  []map[string]any `json:"compliance"`
}

// splitStageKey 拆 "<actionId>:<target>";无 target 时 target 为空。
func splitStageKey(key string) (action, target string) {
	if i := strings.Index(key, ":"); i >= 0 {
		return key[:i], key[i+1:]
	}
	return key, ""
}

func deriveSeedEntities(stages map[string]any) seedDatasetEntities {
	e := seedDatasetEntities{
		Accounts: []map[string]any{}, Multisig: []map[string]any{},
		Tokens: []map[string]any{}, Sfts: []map[string]any{},
		Vestings: []map[string]any{}, Credentials: []map[string]any{},
		Compliance: []map[string]any{},
	}
	sftSlots := map[string][]map[string]any{}
	sftAddr := map[string]string{}
	acctFaucet := map[string]any{} // 账号名 → 领水状态
	acctDid := map[string]any{}    // 账号名 → 建 DID 状态

	keys := make([]string, 0, len(stages))
	for k := range stages {
		keys = append(keys, k)
	}
	sort.Strings(keys)

	for _, key := range keys {
		action, target := splitStageKey(key)
		payload, _ := stages[key].(map[string]any)
		if payload == nil {
			continue
		}
		switch action {
		case "acct.faucet":
			acctFaucet[target] = payload["status"]
		case "acct.did":
			acctDid[target] = payload["status"]
		case "ms.create":
			e.Multisig = append(e.Multisig, map[string]any{
				"name": target, "status": payload["status"], "address": payload["address"],
				"threshold": seedEntityUint(payload["threshold"]), "signers": seedEntityLen(payload["signers"]),
			})
		case "tok.create":
			e.Tokens = append(e.Tokens, map[string]any{
				"symbol": payload["symbol"], "address": payload["address"],
				"decimals": seedEntityUint(payload["decimals"]), "name": payload["name"],
			})
		case "sft.create":
			sftAddr[target] = fmt.Sprint(payload["address"])
		case "sft.slot":
			sftKey, scen := target, ""
			if i := strings.Index(target, "|"); i >= 0 {
				sftKey, scen = target[:i], target[i+1:]
			}
			// 场景段可带 #序号:拆成 scenario + index 两个字段,前端据此展示
			scenKey, scenIdx := seedParseSlotScene(scen)
			slots := sftSlots[sftKey]
			slots = append(slots, map[string]any{
				"scenario": scenKey, "index": scenIdx,
				"slotId": seedEntityUint(payload["slotId"]),
				"transferable": payload["transferable"], "tokenIds": payload["tokenIds"],
			})
			sftSlots[sftKey] = slots
		case "vest.create":
			e.Vestings = append(e.Vestings, map[string]any{
				"key": target, "status": payload["status"],
			})
		case "vc.issue":
			e.Credentials = append(e.Credentials, map[string]any{
				"target": target, "status": payload["status"],
			})
		case "cmp.create_token":
			// 幂等命中分支落盘的载荷不带 symbol(2026-12-09 实测),target 就是符号
			sym, _ := payload["symbol"].(string)
			if sym == "" {
				sym = target
			}
			e.Compliance = append(e.Compliance, map[string]any{
				"symbol": sym, "address": payload["address"], "status": payload["status"],
			})
		}
	}

	// 账号名单 = 领水 ∪ 建 DID:只开其中一个动作时也要有账号可展示
	acctNames := make([]string, 0, len(acctFaucet)+len(acctDid))
	for name := range acctFaucet {
		acctNames = append(acctNames, name)
	}
	for name := range acctDid {
		if _, ok := acctFaucet[name]; !ok {
			acctNames = append(acctNames, name)
		}
	}
	sort.Strings(acctNames)
	for _, name := range acctNames {
		e.Accounts = append(e.Accounts, map[string]any{
			"name": name, "status": acctFaucet[name], "did": acctDid[name],
		})
	}

	sftKeys := make([]string, 0, len(sftAddr))
	for k := range sftAddr {
		sftKeys = append(sftKeys, k)
	}
	sort.Strings(sftKeys)
	for _, k := range sftKeys {
		slots := sftSlots[k]
		if slots == nil {
			slots = []map[string]any{}
		}
		e.Sfts = append(e.Sfts, map[string]any{
			"key": k, "address": sftAddr[k], "slots": slots,
		})
	}
	return e
}

// seedEntityUint 兼容 JSON 反序列化后的 float64 与原生整数。
// (不复用 args_coerce.toUint64:那个返回 error,展示用途不需要)
func seedEntityUint(v any) uint64 {
	switch n := v.(type) {
	case float64:
		return uint64(n)
	case int:
		return uint64(n)
	case int64:
		return uint64(n)
	case uint64:
		return n
	case uint32:
		return uint64(n)
	case int32:
		return uint64(n)
	}
	return 0
}

// seedEntityLen 兼容 []any(JSON 往返)与 []string(原生)两种切片,取长度。
func seedEntityLen(v any) uint64 {
	switch s := v.(type) {
	case []any:
		return uint64(len(s))
	case []string:
		return uint64(len(s))
	}
	return 0
}
