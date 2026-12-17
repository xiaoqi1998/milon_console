package handler

// ==================== 体检中心:L5 声明式用例引擎 ====================
// 用例存 data/checkup/cases/<id>.json;步骤三类:
//   - setup : const → vars[as] = value
//   - call  : 只读动作(view.call / scan.get / idl.method)或写动作(sdk.transfer / sdk.approve)
//   - assert: op ∈ {eq,in,gte,contains,exists},target 支持点路径(如 m1.doc / list.0.id)
// 写用例(mode=write 或含写动作)只在显式 mode=write 的 run 中执行;只读 run 直接 skip("write case")。
// 写动作本身由 checkupCaseWriteHandlers 提供(默认未注册 → skip 提示执行器未就绪;T16 写模式接入)。

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"milon-api-server/middleware"
	"milon-api-server/types"

	"github.com/gin-gonic/gin"
)

type checkupCase struct {
	ID    string            `json:"id"`
	Title string            `json:"title"`
	Mode  string            `json:"mode,omitempty"` // readonly | write
	Steps []checkupCaseStep `json:"steps"`
}

type checkupCaseStep struct {
	Kind       string         `json:"kind,omitempty"` // setup | call | assert
	Action     string         `json:"action,omitempty"`
	As         string         `json:"as,omitempty"`
	From       string         `json:"from,omitempty"`
	To         string         `json:"to,omitempty"`
	Amount     string         `json:"amount,omitempty"`
	Target     string         `json:"target,omitempty"`
	Path       string         `json:"path,omitempty"`
	Op         string         `json:"op,omitempty"`
	Value      any            `json:"value,omitempty"`
	Args       map[string]any `json:"args,omitempty"`
	App        string         `json:"app,omitempty"`
	Method     string         `json:"method,omitempty"`
	ExpectCode bool           `json:"expectCode,omitempty"`
}

var (
	checkupCaseReadonlyActions = map[string]bool{"view.call": true, "scan.get": true, "idl.method": true}
	checkupCaseWriteActions    = map[string]bool{"sdk.transfer": true, "sdk.approve": true}
	checkupCaseAssertOps       = map[string]bool{"eq": true, "in": true, "gte": true, "contains": true, "exists": true}
)

// checkupCaseWriteHandlers 写动作执行器(由写模式模块注册;键为 action 名)。
// 签名返回 (结果, error);nil 表示未注册 → 用例该项 skip("写动作执行器未就绪")。
var checkupCaseWriteHandlers = map[string]func(cc *checkupCtx, st checkupCaseStep, vars map[string]any) (any, error){}

// errCheckupCaseActionUnavailable 写动作执行器未就绪。
var errCheckupCaseActionUnavailable = errors.New("写动作执行器未就绪")

func checkupCaseValidID(id string) bool {
	id = strings.TrimSpace(id)
	if id == "" || len(id) > 80 || strings.Contains(id, "..") {
		return false
	}
	for _, r := range id {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '.' || r == '_' || r == '-' {
			continue
		}
		return false
	}
	return true
}

func normalizeCheckupCaseMode(m string) string {
	if strings.EqualFold(strings.TrimSpace(m), CheckupModeWrite) {
		return CheckupModeWrite
	}
	return CheckupModeReadonly
}

// checkupCaseRequiresWrite 用例是否含写动作或声明 mode=write。
func checkupCaseRequiresWrite(c checkupCase) bool {
	if strings.EqualFold(strings.TrimSpace(c.Mode), CheckupModeWrite) {
		return true
	}
	for _, st := range c.Steps {
		if checkupCaseWriteActions[strings.ToLower(strings.TrimSpace(st.Action))] {
			return true
		}
	}
	return false
}

// validateCheckupCase 校验 ID / 标题 / 模式 / 步骤动作与断言 op 白名单。
func validateCheckupCase(c checkupCase) error {
	if !checkupCaseValidID(c.ID) {
		return fmt.Errorf("用例 id 非法(仅允许字母数字 . _ -,且不能含 ..): %q", c.ID)
	}
	if strings.TrimSpace(c.Title) == "" {
		return fmt.Errorf("用例 %s 缺少 title", c.ID)
	}
	if m := strings.ToLower(strings.TrimSpace(c.Mode)); m != "" && m != CheckupModeReadonly && m != CheckupModeWrite {
		return fmt.Errorf("用例 %s mode 非法: %q(只允许 readonly/write)", c.ID, c.Mode)
	}
	if len(c.Steps) == 0 {
		return fmt.Errorf("用例 %s 至少需要 1 个步骤", c.ID)
	}
	for i, st := range c.Steps {
		kind := strings.ToLower(strings.TrimSpace(st.Kind))
		switch kind {
		case "", "call":
			action := strings.ToLower(strings.TrimSpace(st.Action))
			if action == "" {
				return fmt.Errorf("用例 %s 步骤 %d 缺少 action", c.ID, i+1)
			}
			switch {
			case checkupCaseReadonlyActions[action]:
				if action == "view.call" {
					if strings.TrimSpace(st.App) == "" || strings.TrimSpace(st.Method) == "" {
						return fmt.Errorf("用例 %s 步骤 %d view.call 需要 app 与 method", c.ID, i+1)
					}
				} else if action == "scan.get" {
					if !strings.HasPrefix(strings.TrimSpace(st.Path), "/") {
						return fmt.Errorf("用例 %s 步骤 %d scan.get 需要以 / 开头的 path", c.ID, i+1)
					}
				} else if action == "idl.method" {
					if strings.TrimSpace(st.App) == "" || strings.TrimSpace(st.Method) == "" {
						return fmt.Errorf("用例 %s 步骤 %d idl.method 需要 app 与 method", c.ID, i+1)
					}
				}
			case checkupCaseWriteActions[action]:
				if action == "sdk.transfer" {
					if strings.TrimSpace(st.From) == "" || strings.TrimSpace(st.To) == "" {
						return fmt.Errorf("用例 %s 步骤 %d sdk.transfer 需要 from 与 to", c.ID, i+1)
					}
				} else if action == "sdk.approve" {
					if strings.TrimSpace(st.From) == "" || strings.TrimSpace(st.Target) == "" {
						return fmt.Errorf("用例 %s 步骤 %d sdk.approve 需要 from 与 target(spender)", c.ID, i+1)
					}
				}
			default:
				return fmt.Errorf("用例 %s 步骤 %d 未知 action %q(允许: view.call,scan.get,idl.method,sdk.transfer,sdk.approve)", c.ID, i+1, st.Action)
			}
		case "setup":
			action := strings.ToLower(strings.TrimSpace(st.Action))
			if action != "const" && action != "account.forrole" {
				return fmt.Errorf("用例 %s 步骤 %d setup 未知 action %q(允许: const,account.forRole)", c.ID, i+1, st.Action)
			}
			if strings.TrimSpace(st.As) == "" {
				return fmt.Errorf("用例 %s 步骤 %d setup 需要 as 变量名", c.ID, i+1)
			}
		case "assert":
			op := strings.ToLower(strings.TrimSpace(st.Op))
			if !checkupCaseAssertOps[op] {
				return fmt.Errorf("用例 %s 步骤 %d 未知断言 op %q(允许: eq,in,gte,contains,exists)", c.ID, i+1, st.Op)
			}
			if strings.TrimSpace(st.Target) == "" {
				return fmt.Errorf("用例 %s 步骤 %d 断言缺少 target", c.ID, i+1)
			}
		default:
			return fmt.Errorf("用例 %s 步骤 %d 未知 kind %q(允许: setup,call,assert)", c.ID, i+1, st.Kind)
		}
	}
	return nil
}

func checkupCasePath(dir, id string) string {
	return filepath.Join(checkupCasesDir(dir), id+".json")
}

// loadCheckupCases 读取 cases/*.json;返回合法用例(按 ID 排序)与加载/校验错误列表。
func loadCheckupCases(dir string) ([]checkupCase, []string) {
	cases := []checkupCase{}
	errs := []string{}
	ents, err := os.ReadDir(checkupCasesDir(dir))
	if err != nil {
		return cases, errs
	}
	for _, e := range ents {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".json") {
			continue
		}
		raw, rerr := os.ReadFile(filepath.Join(checkupCasesDir(dir), e.Name()))
		if rerr != nil {
			errs = append(errs, e.Name()+": 读取失败: "+rerr.Error())
			continue
		}
		var c checkupCase
		if jerr := json.Unmarshal(raw, &c); jerr != nil {
			errs = append(errs, e.Name()+": JSON 解析失败: "+jerr.Error())
			continue
		}
		if verr := validateCheckupCase(c); verr != nil {
			errs = append(errs, e.Name()+": "+verr.Error())
			continue
		}
		cases = append(cases, c)
	}
	sort.SliceStable(cases, func(i, j int) bool { return cases[i].ID < cases[j].ID })
	return cases, errs
}

func writeCheckupCase(dir string, c checkupCase) error {
	return checkupWriteJSONAtomic(checkupCasePath(dir, c.ID), c)
}

// checkupBuiltinCases 首版内置 5 个用例:1 个只读 + 4 个写模式模板。
func checkupBuiltinCases() []checkupCase {
	return []checkupCase{
		{
			ID: "case.idl.metadata", Title: "IDL 元数据可读(token.TotalSupply 文档存在)", Mode: CheckupModeReadonly,
			Steps: []checkupCaseStep{
				{Kind: "call", Action: "idl.method", App: "token", Method: "TotalSupply", As: "m1"},
				{Kind: "assert", Op: "eq", Target: "m1.documented", Value: true},
				{Kind: "assert", Op: "contains", Target: "m1.doc", Value: "总供应"},
			},
		},
		{
			ID: "case.transfer.ok", Title: "正常转账(体检账户自转小额)", Mode: CheckupModeWrite,
			Steps: []checkupCaseStep{
				{Kind: "setup", Action: "account.forRole", As: "sender"},
				{Kind: "call", Action: "sdk.transfer", From: "{{sender}}", To: "{{sender}}", Amount: "1", As: "tx1"},
				{Kind: "assert", Op: "exists", Target: "tx1"},
			},
		},
		{
			ID: "case.transfer.insufficient", Title: "余额不足转账被拒绝", Mode: CheckupModeWrite,
			Steps: []checkupCaseStep{
				{Kind: "setup", Action: "account.forRole", As: "sender"},
				{Kind: "call", Action: "sdk.transfer", From: "{{sender}}", To: "{{sender}}", Amount: "18446744073709551615", As: "tx1", ExpectCode: true},
				{Kind: "assert", Op: "exists", Target: "tx1"},
			},
		},
		{
			ID: "case.transfer.idempotent", Title: "同幂等键重复提交终态不变", Mode: CheckupModeWrite,
			Steps: []checkupCaseStep{
				{Kind: "setup", Action: "account.forRole", As: "sender"},
				{Kind: "call", Action: "sdk.transfer", From: "{{sender}}", To: "{{sender}}", Amount: "1", As: "first"},
				{Kind: "call", Action: "sdk.transfer", From: "{{sender}}", To: "{{sender}}", Amount: "1", As: "replay"},
				{Kind: "assert", Op: "eq", Target: "replay.replayed", Value: true},
			},
		},
		{
			ID: "case.approve.ok", Title: "授权 spender 额度并确认成功", Mode: CheckupModeWrite,
			Steps: []checkupCaseStep{
				{Kind: "setup", Action: "account.forRole", As: "sender"},
				{Kind: "setup", Action: "account.forRole", As: "spender"},
				{Kind: "call", Action: "sdk.approve", From: "{{sender}}", Target: "{{spender}}", Amount: "1", As: "ap1"},
				{Kind: "assert", Op: "exists", Target: "ap1"},
			},
		},
	}
}

// ensureCheckupSeedCases 首次(目录不存在或无 .json)写入内置用例;已有用例不覆盖(用户可增删)。
func ensureCheckupSeedCases(dir string) {
	if ents, err := os.ReadDir(checkupCasesDir(dir)); err == nil {
		for _, e := range ents {
			if !e.IsDir() && strings.HasSuffix(e.Name(), ".json") {
				return
			}
		}
	}
	for _, c := range checkupBuiltinCases() {
		if validateCheckupCase(c) == nil {
			_ = writeCheckupCase(dir, c)
		}
	}
}

// ---------- 执行 ----------

func checkupCaseResolveVars(v any, vars map[string]any) any {
	s, ok := v.(string)
	if !ok {
		return v
	}
	if strings.HasPrefix(s, "{{") && strings.HasSuffix(s, "}}") {
		name := strings.TrimSpace(s[2 : len(s)-2])
		if val, exists := vars[name]; exists {
			return val
		}
	}
	return s
}

// checkupCaseLookup 变量点路径查找:map 键(忽略大小写优先精确)/ slice 数字下标。
func checkupCaseLookup(vars map[string]any, target string) (any, bool) {
	parts := strings.Split(strings.TrimSpace(target), ".")
	if len(parts) == 0 || parts[0] == "" {
		return nil, false
	}
	cur, ok := vars[parts[0]]
	if !ok {
		return nil, false
	}
	for _, p := range parts[1:] {
		switch x := cur.(type) {
		case map[string]any:
			got, found := x[p]
			if !found {
				got = checkupMapGetFold(x, p)
				found = got != nil
			}
			if !found {
				return nil, false
			}
			cur = got
		case []any:
			idx := -1
			if _, err := fmt.Sscanf(p, "%d", &idx); err != nil || idx < 0 || idx >= len(x) {
				return nil, false
			}
			cur = x[idx]
		default:
			return nil, false
		}
	}
	return cur, true
}

// checkupCaseEvalAssert 断言求值。
func checkupCaseEvalAssert(op string, actual, expected any) (bool, string) {
	op = strings.ToLower(strings.TrimSpace(op))
	switch op {
	case "exists":
		return actual != nil, fmt.Sprintf("exists(%s)", checkupScalarText(actual))
	case "eq":
		return checkupValuesEqual(actual, expected), fmt.Sprintf("eq(%s, %s)", checkupScalarText(actual), checkupScalarText(expected))
	case "in":
		items, ok := expected.([]any)
		if !ok {
			if ss, ok2 := expected.([]string); ok2 {
				for _, s := range ss {
					if checkupValuesEqual(actual, s) {
						return true, "in(...)"
					}
				}
				return false, fmt.Sprintf("in(%s, %v)", checkupScalarText(actual), expected)
			}
			return false, "in 断言的 value 必须是数组"
		}
		for _, it := range items {
			if checkupValuesEqual(actual, it) {
				return true, "in(...)"
			}
		}
		return false, fmt.Sprintf("in(%s, %v)", checkupScalarText(actual), expected)
	case "gte":
		a, okA := checkupNormNumber(checkupScalarText(actual))
		b, okB := checkupNormNumber(checkupScalarText(expected))
		if !okA || !okB {
			return false, fmt.Sprintf("gte 需要数值: actual=%q expected=%q", checkupScalarText(actual), checkupScalarText(expected))
		}
		return a.Cmp(b) >= 0, fmt.Sprintf("gte(%s, %s)", a.String(), b.String())
	case "contains":
		as, es := checkupScalarText(actual), checkupScalarText(expected)
		return strings.Contains(as, es), fmt.Sprintf("contains(%q, %q)", checkupScalarText(checkupSnippet([]byte(as))), es)
	}
	return false, "未知 op"
}

type checkupCaseStepResult struct {
	Index      int    `json:"index"`
	Kind       string `json:"kind,omitempty"`
	Action     string `json:"action,omitempty"`
	Op         string `json:"op,omitempty"`
	Target     string `json:"target,omitempty"`
	OK         bool   `json:"ok"`
	Skipped    bool   `json:"skipped,omitempty"`
	Actual     any    `json:"actual,omitempty"`
	Expected   any    `json:"expected,omitempty"`
	Detail     string `json:"detail,omitempty"`
	Error      string `json:"error,omitempty"`
	DurationMs int64  `json:"durationMs,omitempty"`
}

// runCheckupCase 执行一条用例,返回 L5 检查项(步骤时间线写 evidence)。
func runCheckupCase(cc *checkupCtx, c checkupCase) CheckupItem {
	it := CheckupItem{
		ID: "L5.case." + c.ID, Layer: "L5", Group: "case", Title: c.Title,
		Target: map[string]any{"kind": "case", "address": c.ID},
	}
	baseEv := map[string]any{"caseId": c.ID, "title": c.Title, "mode": normalizeCheckupCaseMode(c.Mode), "checkedAt": checkupNow()}

	// 只读 run:写用例整体 skip
	if checkupCaseRequiresWrite(c) && (cc == nil || !cc.AllowWrite()) {
		it.Status = CheckupStatusSkip
		it.Conclusion = "write case: 只读体检不执行写用例(需显式 mode=write)"
		baseEv["skipped"] = true
		baseEv["reason"] = "write case"
		it.Evidence = baseEv
		return it
	}

	timeline := make([]checkupCaseStepResult, 0, len(c.Steps))
	vars := map[string]any{}
	passed := true
	failMsg := ""
	for i, st := range c.Steps {
		start := time.Now()
		res := checkupCaseStepResult{Index: i + 1, Kind: strings.ToLower(strings.TrimSpace(st.Kind)), Action: st.Action, Op: st.Op, Target: st.Target}
		if res.Kind == "" {
			res.Kind = "call"
		}
		func() {
			defer func() {
				res.DurationMs = time.Since(start).Milliseconds()
				if r := recover(); r != nil {
					res.OK = false
					res.Error = fmt.Sprintf("panic: %v", r)
				}
			}()
			switch res.Kind {
			case "setup":
				action := strings.ToLower(strings.TrimSpace(st.Action))
				if action == "const" {
					val := checkupCaseResolveVars(st.Value, vars)
					vars[st.As] = val
					res.OK = true
					res.Actual = checkupEvidenceVal(val)
					res.Detail = "变量 " + st.As + " 已赋值"
					return
				}
				if action == "account.forrole" {
					// 写模式账户由 checkup_write.go 注入;此处若已由前置步骤/外部注入变量则直接使用
					if v, ok := vars[st.As]; ok && v != nil {
						res.OK = true
						res.Actual = checkupEvidenceVal(v)
						return
					}
					if checkupCaseAccountRole != nil {
						if addr, ok := checkupCaseAccountRole(cc, st.As); ok && addr != "" {
							vars[st.As] = addr
							res.OK = true
							res.Actual = addr
							res.Detail = "体检专用账户 " + st.As
							return
						}
					}
					res.Error = "account.forRole 需写模式账户上下文(变量未注入)"
					return
				}
				res.Error = "未知 setup action: " + st.Action
			case "call":
				action := strings.ToLower(strings.TrimSpace(st.Action))
				if checkupCaseWriteActions[action] {
					h := checkupCaseWriteHandlers[action]
					if h == nil {
						res.Skipped = true
						res.Detail = "写动作执行器未就绪: " + action
						res.Error = errCheckupCaseActionUnavailable.Error()
						return
					}
					v, err := h(cc, st, vars)
					if err != nil {
						res.Error = checkupSnippet([]byte(err.Error()))
						return
					}
					rejected := false
					rejectMsg := ""
					if m, ok := v.(map[string]any); ok {
						if b, _ := m["rejected"].(bool); b {
							rejected = true
						}
						if msg, ok2 := m["message"].(string); ok2 {
							rejectMsg = msg
						}
					}
					if st.ExpectCode {
						if !rejected {
							res.Error = "期望写调用被拒绝,但执行成功"
							return
						}
						res.OK = true
						res.Actual = checkupEvidenceVal(v)
						if st.As != "" {
							vars[st.As] = v
						}
						return
					}
					if rejected {
						res.Error = "写调用被拒: " + checkupSnippet([]byte(rejectMsg))
						return
					}
					res.OK = true
					res.Actual = checkupEvidenceVal(v)
					if st.As != "" {
						vars[st.As] = v
					}
					return
				}
				switch action {
				case "view.call":
					r := cc.chainReader()
					if r == nil {
						res.Error = "链上客户端不可用"
						return
					}
					args := map[string]any{}
					for k, v := range st.Args {
						args[k] = checkupCaseResolveVars(v, vars)
					}
					v, err := r.CallView(st.App, st.Method, args)
					if err != nil {
						res.Error = "view 调用失败: " + checkupSnippet([]byte(err.Error()))
						return
					}
					if st.ExpectCode {
						if code := checkupViewFailureCode(v); code == 0 && flowViewOK(v) {
							res.Error = "期望链端拒绝,但调用成功"
							return
						}
						res.OK = true
						res.Actual = checkupViewFailureMsg(v)
						if st.As != "" {
							vars[st.As] = v
						}
						return
					}
					if !flowViewOK(v) {
						res.Error = "链端返回失败: " + checkupSnippet([]byte(checkupViewFailureMsg(v)))
						return
					}
					res.OK = true
					res.Actual = checkupEvidenceVal(v)
					if st.As != "" {
						vars[st.As] = v
					}
				case "scan.get":
					q := url.Values{}
					for k, v := range st.Args {
						q.Set(k, checkupScalarText(checkupCaseResolveVars(v, vars)))
					}
					raw, resp := checkupScanGet(cc, st.Path, q)
					if err := checkupScanRespError(resp); err != nil {
						res.Error = "scan 请求失败: " + checkupSnippet([]byte(err.Error()))
						return
					}
					var anyVal any
					dec := json.NewDecoder(strings.NewReader(string(raw)))
					dec.UseNumber()
					if len(raw) > 0 {
						if derr := dec.Decode(&anyVal); derr != nil {
							res.Error = "scan 响应解析失败: " + derr.Error()
							return
						}
					}
					res.OK = true
					res.Actual = checkupEvidenceVal(anyVal)
					if st.As != "" {
						vars[st.As] = anyVal
					}
				case "idl.method":
					key := strings.TrimSpace(st.App) + "." + strings.TrimSpace(st.Method)
					doc := strings.TrimSpace(idlMethodDocs[key])
					argCount := 0
					prefix := key + ":"
					for k := range idlArgDocs {
						if strings.HasPrefix(k, prefix) {
							argCount++
						}
					}
					obj := map[string]any{"app": st.App, "method": st.Method, "documented": doc != "", "doc": doc, "argDocCount": argCount}
					res.OK = true
					res.Actual = checkupEvidenceVal(obj)
					if st.As != "" {
						vars[st.As] = obj
					}
				default:
					res.Error = "未知 action: " + st.Action
				}
			case "assert":
				actual, ok := checkupCaseLookup(vars, st.Target)
				if !ok && strings.ToLower(strings.TrimSpace(st.Op)) != "exists" {
					res.OK = false
					res.Error = "断言目标不存在: " + st.Target
					return
				}
				if !ok {
					actual = nil
				}
				expected := checkupCaseResolveVars(st.Value, vars)
				pass, detail := checkupCaseEvalAssert(st.Op, actual, expected)
				res.OK = pass
				res.Detail = detail
				res.Actual = checkupEvidenceVal(actual)
				res.Expected = checkupEvidenceVal(expected)
				if !pass {
					res.Error = "断言失败: " + detail
				}
			default:
				res.Error = "未知 kind: " + st.Kind
			}
		}()
		timeline = append(timeline, res)
		if !res.OK {
			if res.Skipped {
				// 写动作执行器未就绪 → 整条用例 skip
				it.Status = CheckupStatusSkip
				it.Conclusion = res.Detail
				it.Evidence = map[string]any{"caseId": c.ID, "title": c.Title, "mode": normalizeCheckupCaseMode(c.Mode), "steps": timeline, "skipped": true, "reason": res.Error, "checkedAt": checkupNow()}
				return it
			}
			passed = false
			if res.Error != "" {
				failMsg = res.Error
			} else {
				failMsg = "步骤失败"
			}
			break
		}
	}
	baseEv["steps"] = timeline
	baseEv["passed"] = passed
	if passed {
		it.Status = CheckupStatusPass
		it.Conclusion = fmt.Sprintf("用例通过(%d 步)", len(timeline))
	} else {
		it.Status = CheckupStatusFail
		it.Category = CheckupCatCase
		it.Conclusion = "用例失败: " + failMsg
	}
	it.Evidence = baseEv
	return it
}

// runCheckupL5 跑 data/checkup/cases 下全部用例(首次自动写入内置 5 个)。
func runCheckupL5(cc *checkupCtx) []CheckupItem {
	ensureCheckupSeedCases(checkupDir)
	cases, errs := loadCheckupCases(checkupDir)
	items := make([]CheckupItem, 0, len(cases)+1+len(errs))
	for _, c := range cases {
		items = append(items, runCheckupCase(cc, c))
	}
	for _, e := range errs {
		items = append(items, CheckupItem{
			ID: "L5.case.invalid." + checkupHashShortToken(e), Layer: "L5", Group: "case", Title: "无效用例文件",
			Status: CheckupStatusFail, Category: CheckupCatCase, Conclusion: e,
		})
	}
	if len(items) == 0 {
		items = append(items, CheckupItem{ID: "L5.case.none", Layer: "L5", Group: "case", Title: "无用例", Status: CheckupStatusSkip, Conclusion: "data/checkup/cases 无用例"})
	}
	return items
}

func checkupHashShortToken(s string) string {
	s = strings.TrimSpace(s)
	if len(s) > 24 {
		s = s[:24]
	}
	var b strings.Builder
	for _, r := range s {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
		} else {
			b.WriteByte('_')
		}
	}
	if b.Len() == 0 {
		return "x"
	}
	return b.String()
}

func init() {
	registerCheckupLayer(checkupLayerDef{
		Layer: "L5", Title: "场景用例", DefaultScheduled: true,
		Fn: runCheckupL5,
	})
}

// ---------- REST CRUD ----------

// CheckupCasesList GET /api/checkup/cases
func (h *CheckupHandler) CheckupCasesList(c *gin.Context) {
	ensureCheckupSeedCases(checkupDir)
	cases, errs := loadCheckupCases(checkupDir)
	c.JSON(200, types.SuccessResponse(gin.H{"cases": cases, "count": len(cases), "errors": errs}, "ok"))
}

// CheckupCaseCreate POST /api/checkup/cases
func (h *CheckupHandler) CheckupCaseCreate(c *gin.Context) {
	var cs checkupCase
	if err := c.ShouldBindJSON(&cs); err != nil {
		c.JSON(400, types.ErrorResponse(types.ERR_INVALID_PARAMETER, "invalid request body", err.Error()))
		return
	}
	if err := validateCheckupCase(cs); err != nil {
		c.JSON(400, types.ErrorResponse(types.ERR_INVALID_PARAMETER, err.Error(), nil))
		return
	}
	if _, err := os.Stat(checkupCasePath(checkupDir, cs.ID)); err == nil {
		c.JSON(409, types.ErrorResponse(409, "用例已存在: "+cs.ID, nil))
		return
	}
	ensureCheckupSeedCases(checkupDir)
	if err := writeCheckupCase(checkupDir, cs); err != nil {
		c.JSON(500, types.ErrorResponse(500, "用例保存失败: "+err.Error(), nil))
		return
	}
	c.JSON(200, types.SuccessResponse(cs, "用例已创建"))
}

// CheckupCaseUpdate PUT /api/checkup/cases/:id
func (h *CheckupHandler) CheckupCaseUpdate(c *gin.Context) {
	id := strings.TrimSpace(c.Param("id"))
	if !checkupCaseValidID(id) {
		c.JSON(400, types.ErrorResponse(types.ERR_INVALID_PARAMETER, "用例 id 非法", nil))
		return
	}
	path := checkupCasePath(checkupDir, id)
	if _, err := os.Stat(path); err != nil {
		c.JSON(404, types.ErrorResponse(types.ERR_NOT_FOUND, "用例不存在: "+id, nil))
		return
	}
	var cs checkupCase
	if err := c.ShouldBindJSON(&cs); err != nil {
		c.JSON(400, types.ErrorResponse(types.ERR_INVALID_PARAMETER, "invalid request body", err.Error()))
		return
	}
	if strings.TrimSpace(cs.ID) == "" {
		cs.ID = id
	}
	if cs.ID != id {
		c.JSON(400, types.ErrorResponse(types.ERR_INVALID_PARAMETER, "body.id 必须与路径 id 一致", nil))
		return
	}
	if err := validateCheckupCase(cs); err != nil {
		c.JSON(400, types.ErrorResponse(types.ERR_INVALID_PARAMETER, err.Error(), nil))
		return
	}
	if err := writeCheckupCase(checkupDir, cs); err != nil {
		c.JSON(500, types.ErrorResponse(500, "用例保存失败: "+err.Error(), nil))
		return
	}
	c.JSON(200, types.SuccessResponse(cs, "用例已更新"))
}

// CheckupCaseDelete DELETE /api/checkup/cases/:id
func (h *CheckupHandler) CheckupCaseDelete(c *gin.Context) {
	id := strings.TrimSpace(c.Param("id"))
	if !checkupCaseValidID(id) {
		c.JSON(400, types.ErrorResponse(types.ERR_INVALID_PARAMETER, "用例 id 非法", nil))
		return
	}
	path := checkupCasePath(checkupDir, id)
	if err := os.Remove(path); err != nil {
		if os.IsNotExist(err) {
			c.JSON(404, types.ErrorResponse(types.ERR_NOT_FOUND, "用例不存在: "+id, nil))
			return
		}
		c.JSON(500, types.ErrorResponse(500, "用例删除失败: "+err.Error(), nil))
		return
	}
	c.JSON(200, types.SuccessResponse(gin.H{"id": id}, "用例已删除"))
}

// CheckupCaseRun POST /api/checkup/cases/:id/run {mode?}
func (h *CheckupHandler) CheckupCaseRun(c *gin.Context) {
	id := strings.TrimSpace(c.Param("id"))
	if !checkupCaseValidID(id) {
		c.JSON(400, types.ErrorResponse(types.ERR_INVALID_PARAMETER, "用例 id 非法", nil))
		return
	}
	path := checkupCasePath(checkupDir, id)
	raw, err := os.ReadFile(path)
	if err != nil {
		c.JSON(404, types.ErrorResponse(types.ERR_NOT_FOUND, "用例不存在: "+id, nil))
		return
	}
	var cs checkupCase
	if err := json.Unmarshal(raw, &cs); err != nil {
		c.JSON(400, types.ErrorResponse(types.ERR_INVALID_PARAMETER, "用例 JSON 解析失败: "+err.Error(), nil))
		return
	}
	if err := validateCheckupCase(cs); err != nil {
		c.JSON(400, types.ErrorResponse(types.ERR_INVALID_PARAMETER, err.Error(), nil))
		return
	}
	var req struct {
		Mode string `json:"mode"`
	}
	_ = c.ShouldBindJSON(&req)
	mode := normalizeCheckupCaseMode(req.Mode)
	cc := &checkupCtx{
		Ctx: context.Background(), Mode: mode, RunID: "case-" + cs.ID,
		MC: middleware.ClientFrom(c),
	}
	item := runCheckupCase(cc, cs)
	c.JSON(200, types.SuccessResponse(item, "用例已执行"))
}
