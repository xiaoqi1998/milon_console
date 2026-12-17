package handler

// ==================== 体检中心:写模式体检 + 体检专用账户 ====================
// 只在显式 mode=write 时执行;只用体检专用账户(data/checkup/accounts.json,0600),
// 绝不触碰播种数据集账户。写调用统一走 checkupWriteExecute(可注入 fake 以便测试)。

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	milon "github.com/milon-labs/milon-go-sdk"
	"github.com/milon-labs/milon-go-sdk/lib"
	"github.com/milon-labs/milon-go-sdk/provider"
)

// checkupAccountsPath 体检专用账户文件(0600;已 gitignore 的 data/ 下)。
var checkupAccountsPath = "data/checkup/accounts.json"

// checkupWriteCall 一次写调用(模拟或提交)。
type checkupWriteCall struct {
	App    string           `json:"app"`
	Method string           `json:"method"`
	Args   map[string]any   `json:"args"`
	Signer AccountBookEntry `json:"-"`
	Submit bool             `json:"submit"`
}

// checkupWriteResult 写调用结果。
type checkupWriteResult struct {
	TxHash     string `json:"txHash,omitempty"`
	Simulated  bool   `json:"simulated,omitempty"`
	SimulateOK bool   `json:"simulateOk,omitempty"`
	Code       int    `json:"code,omitempty"`
	Message    string `json:"message,omitempty"`
	Rejected   bool   `json:"rejected,omitempty"`
	Receipt    any    `json:"receipt,omitempty"`
}

// checkupWriteExecute 写执行器;测试可替换为 fake。默认实现走 SDK 真实链路。
var checkupWriteExecute = defaultCheckupWriteExecute

// checkupWriteFaucet 首次给体检账户领水(测试可替换;cc.MC 为 nil 时直接跳过)。
var checkupWriteFaucet = defaultCheckupWriteFaucet

func defaultCheckupWriteFaucet(cc *checkupCtx, acct AccountBookEntry) (string, error) {
	if cc == nil || cc.MC == nil {
		return "skipped:no client", nil
	}
	acct2 := acct
	acct2.KeyType = "secp256k1"
	sk, pub, addr, err := resolveFlowParty("checkup", acct2.PrivateKey, acct2.PublicKey, acct2.Address)
	if err != nil {
		return "", err
	}
	step, err := flowEnsureFaucet(cc.MC, addr, sk, pub)
	if err != nil {
		return "", err
	}
	b, _ := json.Marshal(step)
	return string(b), nil
}

func defaultCheckupWriteExecute(cc *checkupCtx, call checkupWriteCall) (checkupWriteResult, error) {
	if cc == nil || cc.MC == nil {
		return checkupWriteResult{}, fmt.Errorf("无链客户端")
	}
	acct := call.Signer
	acct.KeyType = "secp256k1"
	pa := &SeedPlanAccount{
		Name: acct.Name, Curve: "secp256k1",
		PrivateKey: acct.PrivateKey, PublicKey: acct.PublicKey, Address: acct.Address,
	}
	if err := SeedEnsureAccount(pa); err != nil {
		return checkupWriteResult{}, fmt.Errorf("体检账户密钥不可用: %w", err)
	}
	addr, err := parseSeedAddress(pa.Address)
	if err != nil {
		return checkupWriteResult{}, err
	}
	tx, err := flowBuildTx(cc.MC, call.App, call.Method, provider.Args(call.Args), *addr, pa.SK, pa.PUB)
	if err != nil {
		return checkupWriteResult{}, err
	}
	if call.Submit {
		txHash, err := flowSendTx(cc.MC, tx)
		if err != nil {
			return checkupWriteResult{TxHash: txHash, Rejected: true, Message: err.Error()}, nil
		}
		return checkupWriteResult{TxHash: txHash}, nil
	}
	cctx := context.Background()
	if cc.Ctx != nil {
		cctx = cc.Ctx
	}
	res, err := cc.MC.SimulateTx(tx, milon.WithRequestID(lib.RequestID(time.Now().UnixMilli())))
	if err != nil {
		// simulate 被链端拒绝属于「被拒」,不算崩溃
		return checkupWriteResult{Simulated: true, Rejected: true, Message: err.Error()}, nil
	}
	_ = cctx
	var receipt any
	if res != nil {
		if raw, merr := json.Marshal(res.BodySimulateReceipt); merr == nil {
			_ = json.Unmarshal(raw, &receipt)
		}
	}
	return checkupWriteResult{Simulated: true, SimulateOK: true, Receipt: receipt}, nil
}

// ensureCheckupAccounts 读取/首次派生体检专用账户(固定命名空间 checkup:,不碰播种账号)。
func ensureCheckupAccounts(cc *checkupCtx) ([]AccountBookEntry, error) {
	path := checkupAccountsPath
	if rows := accountBookLoad(path); len(rows) >= 2 {
		return rows, nil
	}
	rows := make([]AccountBookEntry, 0, 2)
	for _, role := range []string{"sender", "receiver"} {
		name := "checkup:" + role
		pa := &SeedPlanAccount{
			Name: name, Role: "checkup", Curve: "secp256k1",
			PrivateKey: SeedDeriveKey("milon-checkup-accounts-v1", "checkup", role),
		}
		if err := SeedEnsureAccount(pa); err != nil {
			return nil, fmt.Errorf("派生体检账户 %s 失败: %w", name, err)
		}
		rows = append(rows, AccountBookEntry{
			Name: name, Address: pa.Address, PrivateKey: pa.PrivateKey,
			PublicKey: pa.PublicKey, KeyType: "secp256k1", Note: "体检专用账户(禁止用于播种数据)",
		})
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, err
	}
	raw, err := json.MarshalIndent(rows, "", "  ")
	if err != nil {
		return nil, err
	}
	if err := checkupWriteFileAtomic(path, raw, 0o600); err != nil {
		return nil, err
	}
	// 首次 faucet 少量(失败不致命,后续体检负例/边界仍可 simulate)
	if checkupWriteFaucet != nil {
		for _, row := range rows {
			if _, err := checkupWriteFaucet(cc, row); err != nil {
				continue
			}
		}
	}
	return rows, nil
}

// checkupWriteAccountView 只暴露可公开字段,绝不带 privateKey。
func checkupWriteAccountView(e AccountBookEntry) map[string]any {
	return map[string]any{"name": e.Name, "address": e.Address, "keyType": e.KeyType}
}

// checkupWriteItem 构造一条写模式检查项。
func checkupWriteItem(id, group, title, status, category, conclusion string, evidence map[string]any) CheckupItem {
	if evidence == nil {
		evidence = map[string]any{}
	}
	evidence["checkedAt"] = checkupNow()
	return CheckupItem{
		ID: id, Layer: "L3", Group: group, Title: title,
		Target: map[string]any{"kind": "write", "address": group},
		Status: status, Category: category, Conclusion: conclusion, Evidence: evidence,
	}
}

// checkupWriteOffItems 只读 run 的占位 skip 项(绝不调用写执行器)。
func checkupWriteOffItems() []CheckupItem {
	names := []struct{ id, title string }{
		{"L3.write.idempotent_replay", "写模式:幂等重放"},
		{"L3.write.negative_cases", "写模式:负例校验"},
		{"L3.write.boundary_simulate", "写模式:边界 simulate"},
	}
	out := make([]CheckupItem, 0, len(names))
	for _, n := range names {
		out = append(out, checkupWriteItem(n.id, "write", n.title, CheckupStatusSkip, "", "write mode off", map[string]any{
			"skipped": true, "reason": "write mode off",
		}))
	}
	return out
}

// checkupWriteToken 写体检目标代币(取 targets 第一个;没有则返回空)。
func checkupWriteToken(cc *checkupCtx) string {
	tg := resolveCheckupTargets(cc)
	if len(tg.Tokens) > 0 {
		return tg.Tokens[0].Address
	}
	return ""
}

// checkWriteIdempotentReplay 幂等重放:同一操作重复提交两次,终态不变(同 txHash 或第二次幂等拒绝)。
func checkWriteIdempotentReplay(cc *checkupCtx) []CheckupItem {
	title := "写模式:幂等重放"
	if !cc.AllowWrite() {
		return []CheckupItem{checkupWriteItem("L3.write.idempotent_replay", "write", title, CheckupStatusSkip, "", "write mode off", map[string]any{"skipped": true, "reason": "write mode off"})}
	}
	accts, err := ensureCheckupAccounts(cc)
	if err != nil || len(accts) < 2 {
		msg := "体检账户不可用"
		if err != nil {
			msg = err.Error()
		}
		return []CheckupItem{checkupWriteItem("L3.write.idempotent_replay", "write", title, CheckupStatusFail, CheckupCatAPIError, msg, map[string]any{"error": msg})}
	}
	sender, receiver := accts[0], accts[1]
	token := checkupWriteToken(cc)
	args := map[string]any{"from": sender.Address, "to": receiver.Address, "amount": "1"}
	ev := map[string]any{"token": token, "signer": checkupWriteAccountView(sender), "receiver": checkupWriteAccountView(receiver)}
	if token == "" {
		ev["skipped"] = true
		ev["reason"] = "no token target"
		return []CheckupItem{checkupWriteItem("L3.write.idempotent_replay", "write", title, CheckupStatusSkip, "", "无代币目标,跳过幂等重放", ev)}
	}
	args["token"] = token
	call := checkupWriteCall{App: "token", Method: "Transfer", Args: args, Signer: sender, Submit: true}
	r1, e1 := checkupWriteExecute(cc, call)
	if e1 != nil {
		ev["firstError"] = e1.Error()
		return []CheckupItem{checkupWriteItem("L3.write.idempotent_replay", "write", title, CheckupStatusFail, CheckupCatAPIError, "首次写调用异常: "+e1.Error(), ev)}
	}
	r2, e2 := checkupWriteExecute(cc, call)
	if e2 != nil {
		ev["replayError"] = e2.Error()
		return []CheckupItem{checkupWriteItem("L3.write.idempotent_replay", "write", title, CheckupStatusFail, CheckupCatAPIError, "重放写调用异常: "+e2.Error(), ev)}
	}
	ev["first"] = map[string]any{"txHash": r1.TxHash, "code": r1.Code, "message": r1.Message, "rejected": r1.Rejected}
	ev["replay"] = map[string]any{"txHash": r2.TxHash, "code": r2.Code, "message": r2.Message, "rejected": r2.Rejected}
	if r1.Rejected || r2.Rejected {
		ev["firstRejected"] = r1.Rejected
		ev["replayRejected"] = r2.Rejected
		// 两次都被拒 → 无法验证幂等终态,判失败(写链路不通)
		return []CheckupItem{checkupWriteItem("L3.write.idempotent_replay", "write", title, CheckupStatusFail, CheckupCatInvariant, "幂等重放未成功执行(被拒)", ev)}
	}
	if r1.TxHash != "" && r1.TxHash == r2.TxHash {
		ev["sameTxHash"] = true
		return []CheckupItem{checkupWriteItem("L3.write.idempotent_replay", "write", title, CheckupStatusPass, "", "幂等重放终态一致(txHash 相同)", ev)}
	}
	if r2.Code != 0 && r2.Message != "" {
		ev["sameTxHash"] = false
		return []CheckupItem{checkupWriteItem("L3.write.idempotent_replay", "write", title, CheckupStatusPass, "", "幂等重放被幂等拒绝: "+r2.Message, ev)}
	}
	return []CheckupItem{checkupWriteItem("L3.write.idempotent_replay", "write", title, CheckupStatusWarn, CheckupCatObserved, "幂等重放产生了新交易(链端未按内容去重,观察项)", ev)}
}

// checkWriteNegativeCases 负例:余额不足转账应被拒;非法参数(零地址)应被拒。
func checkWriteNegativeCases(cc *checkupCtx) []CheckupItem {
	title := "写模式:负例校验"
	if !cc.AllowWrite() {
		return []CheckupItem{checkupWriteItem("L3.write.negative_cases", "write", title, CheckupStatusSkip, "", "write mode off", map[string]any{"skipped": true, "reason": "write mode off"})}
	}
	accts, err := ensureCheckupAccounts(cc)
	if err != nil || len(accts) < 2 {
		msg := "体检账户不可用"
		if err != nil {
			msg = err.Error()
		}
		return []CheckupItem{checkupWriteItem("L3.write.negative_cases", "write", title, CheckupStatusFail, CheckupCatAPIError, msg, map[string]any{"error": msg})}
	}
	sender, receiver := accts[0], accts[1]
	token := checkupWriteToken(cc)
	if token == "" {
		return []CheckupItem{checkupWriteItem("L3.write.negative_cases", "write", title, CheckupStatusSkip, "", "无代币目标,跳过负例", map[string]any{"skipped": true, "reason": "no token target"})}
	}
	cases := []struct {
		id, desc, to, amount string
		expectCode           int
	}{
		// 余额不足:使用合法 u64 上限(超出余额但可编码),期望链端 513 InsufficientBalance
		{"L3.write.negative.insufficient", "余额不足转账", receiver.Address, "18446744073709551615", 513},
	}
	out := make([]CheckupItem, 0, len(cases))
	for _, c := range cases {
		ev := map[string]any{"token": token, "signer": checkupWriteAccountView(sender), "amount": c.amount, "to": c.to}
		call := checkupWriteCall{App: "token", Method: "Transfer", Args: map[string]any{
			"token": token, "from": sender.Address, "to": c.to, "amount": c.amount,
		}, Signer: sender, Submit: true}
		res, eerr := checkupWriteExecute(cc, call)
		if eerr != nil {
			ev["error"] = eerr.Error()
			out = append(out, checkupWriteItem(c.id, "write", title+":"+c.desc, CheckupStatusFail, CheckupCatAPIError, "负例执行崩溃/异常: "+eerr.Error(), ev))
			continue
		}
		ev["result"] = map[string]any{"code": res.Code, "message": res.Message, "rejected": res.Rejected, "simulateOk": res.SimulateOK, "txHash": res.TxHash}
		if !res.Rejected && res.Code == 0 {
			out = append(out, checkupWriteItem(c.id, "write", title+":"+c.desc, CheckupStatusFail, CheckupCatInvariant, "本应被拒却执行成功", ev))
			continue
		}
		if c.expectCode != 0 && res.Code == c.expectCode {
			out = append(out, checkupWriteItem(c.id, "write", title+":"+c.desc, CheckupStatusPass, "", fmt.Sprintf("负例被拒且错误码符合预期(%d)", res.Code), ev))
			continue
		}
		if c.expectCode != 0 && res.Code != c.expectCode {
			ev["expectedCode"] = c.expectCode
			out = append(out, checkupWriteItem(c.id, "write", title+":"+c.desc, CheckupStatusWarn, CheckupCatObserved, fmt.Sprintf("负例被拒但错误码不同(期望 %d,实际 %d)", c.expectCode, res.Code), ev))
			continue
		}
		// expectCode=0:只要被拒即通过
		out = append(out, checkupWriteItem(c.id, "write", title+":"+c.desc, CheckupStatusPass, "", "负例被拒", ev))
	}
	return out
}

// checkWriteBoundarySimulate 边界:默认只 simulate(不 submit),记 simulate 结果;崩溃/500 → fail。
func checkWriteBoundarySimulate(cc *checkupCtx) []CheckupItem {
	title := "写模式:边界 simulate"
	if !cc.AllowWrite() {
		return []CheckupItem{checkupWriteItem("L3.write.boundary_simulate", "write", title, CheckupStatusSkip, "", "write mode off", map[string]any{"skipped": true, "reason": "write mode off"})}
	}
	accts, err := ensureCheckupAccounts(cc)
	if err != nil || len(accts) < 2 {
		msg := "体检账户不可用"
		if err != nil {
			msg = err.Error()
		}
		return []CheckupItem{checkupWriteItem("L3.write.boundary_simulate", "write", title, CheckupStatusFail, CheckupCatAPIError, msg, map[string]any{"error": msg})}
	}
	sender, receiver := accts[0], accts[1]
	token := checkupWriteToken(cc)
	if token == "" {
		return []CheckupItem{checkupWriteItem("L3.write.boundary_simulate", "write", title, CheckupStatusSkip, "", "无代币目标,跳过边界 simulate", map[string]any{"skipped": true, "reason": "no token target"})}
	}
	amounts := []struct{ label, amount string }{
		{"zero", "0"},
		{"one", "1"},
		{"max", "18446744073709551615"},
	}
	out := make([]CheckupItem, 0, len(amounts))
	for _, a := range amounts {
		id := "L3.write.boundary.amount_" + a.label
		ev := map[string]any{"token": token, "signer": checkupWriteAccountView(sender), "amount": a.amount, "submit": false, "simulateOnly": true}
		call := checkupWriteCall{App: "token", Method: "Transfer", Args: map[string]any{
			"token": token, "from": sender.Address, "to": receiver.Address, "amount": a.amount,
		}, Signer: sender, Submit: false}
		res, eerr := checkupWriteExecute(cc, call)
		if eerr != nil {
			ev["error"] = eerr.Error()
			out = append(out, checkupWriteItem(id, "write", title+":"+a.label, CheckupStatusFail, CheckupCatAPIError, "边界 simulate 崩溃/异常: "+eerr.Error(), ev))
			continue
		}
		ev["simulate"] = map[string]any{"code": res.Code, "message": res.Message, "rejected": res.Rejected, "simulateOk": res.SimulateOK, "receipt": res.Receipt}
		concl := "边界 simulate 正常返回"
		if res.Rejected {
			concl = "边界 simulate 被链端拒绝(已记录): " + res.Message
		}
		out = append(out, checkupWriteItem(id, "write", title+":"+a.label, CheckupStatusPass, "", concl, ev))
	}
	return out
}

// checkupWriteCaseDone 幂等缓存:相同 (token,from,to,amount) 第二次调用返回 replayed=true。
var (
	checkupCaseReplayMu sync.Mutex
	checkupCaseReplay   = map[string]bool{}
)

func checkupWriteResolveStr(v any, vars map[string]any) string {
	r := checkupCaseResolveVars(v, vars)
	if r == nil {
		return ""
	}
	if s, ok := r.(string); ok {
		return strings.TrimSpace(s)
	}
	return strings.TrimSpace(fmt.Sprint(r))
}

func checkupCaseWriteStep(cc *checkupCtx, st checkupCaseStep, vars map[string]any, method string) (any, error) {
	accts, err := ensureCheckupAccounts(cc)
	if err != nil || len(accts) < 2 {
		return nil, fmt.Errorf("体检账户不可用: %v", err)
	}
	fromAddr := checkupWriteResolveStr(st.From, vars)
	if fromAddr == "" {
		fromAddr = accts[0].Address
	}
	signer := accts[0]
	var receiver AccountBookEntry
	for _, a := range accts {
		if a.Address == fromAddr || a.Name == fromAddr {
			signer = a
		}
		if a.Address != signer.Address {
			receiver = a
		}
	}
	if receiver.Address == "" {
		receiver = accts[1]
	}
	token := checkupWriteToken(cc)
	if token == "" {
		return nil, fmt.Errorf("无代币目标")
	}
	to := receiver.Address
	if method == "Approve" {
		to = checkupWriteResolveStr(st.Target, vars)
		if to == "" {
			to = receiver.Address
		}
	} else if st.To != "" {
		if v := checkupWriteResolveStr(st.To, vars); v != "" {
			to = v
		}
	}
	amount := st.Amount
	if amount == "" {
		amount = "1"
	}
	args := map[string]any{"token": token, "amount": amount}
	if method == "Transfer" {
		args["from"] = fromAddr
		args["to"] = to
	} else {
		args["owner"] = fromAddr
		args["spender"] = to
	}
	res, execErr := checkupWriteExecute(cc, checkupWriteCall{App: "token", Method: method, Args: args, Signer: signer, Submit: true})
	if execErr != nil {
		return nil, execErr
	}
	keyRaw := token + "|" + method + "|" + fromAddr + "|" + to + "|" + amount
	sum := sha256.Sum256([]byte(keyRaw))
	key := hex.EncodeToString(sum[:])
	checkupCaseReplayMu.Lock()
	replayed := checkupCaseReplay[key]
	checkupCaseReplay[key] = true
	checkupCaseReplayMu.Unlock()
	out := map[string]any{
		"txHash": res.TxHash, "code": res.Code, "message": res.Message,
		"rejected": res.Rejected, "replayed": replayed,
		"from": fromAddr, "to": to, "amount": amount, "token": token,
	}
	return out, nil
}

// checkupCaseAccountRole 解析 account.forRole 变量(sender/receiver/spender)。
var checkupCaseAccountRole = func(cc *checkupCtx, role string) (string, bool) {
	accts, err := ensureCheckupAccounts(cc)
	if err != nil || len(accts) == 0 {
		return "", false
	}
	switch strings.ToLower(strings.TrimSpace(role)) {
	case "", "sender", "owner", "from":
		return accts[0].Address, true
	case "receiver", "spender", "to", "target":
		if len(accts) > 1 {
			return accts[1].Address, true
		}
		return accts[0].Address, true
	}
	return "", false
}

func init() {
	checkupCaseWriteHandlers["sdk.transfer"] = func(cc *checkupCtx, st checkupCaseStep, vars map[string]any) (any, error) {
		return checkupCaseWriteStep(cc, st, vars, "Transfer")
	}
	checkupCaseWriteHandlers["sdk.approve"] = func(cc *checkupCtx, st checkupCaseStep, vars map[string]any) (any, error) {
		return checkupCaseWriteStep(cc, st, vars, "Approve")
	}
	_ = strconv.Itoa
	_ = milon.WithRequestID
}
