package handler

import (
	"fmt"
	"net/http"
	"sort"
	"strings"

	"milon-api-server/client"
	"milon-api-server/middleware"
	"milon-api-server/types"

	"github.com/gin-gonic/gin"
	"github.com/milon-labs/milon-go-sdk/provider"
)

// IDLHandler 暴露 IDL 元数据端点，供前端动态发现 app/方法/参数 schema。
type IDLHandler struct {
	nm *client.NetworkManager
}

// NewIDLHandler 创建绑定到 NetworkManager 的 IDLHandler。
func NewIDLHandler(nm *client.NetworkManager) *IDLHandler {
	return &IDLHandler{nm: nm}
}

// idlAppMeta 描述一个 IDL app 的元数据。
type idlAppMeta struct {
	AppID        uint8                `json:"appId"`
	Name         string               `json:"name"`
	Description  string               `json:"description"`
	Instructions []idlInstructionMeta `json:"instructions"`
	Types        []idlTypeMeta        `json:"types,omitempty"`
	Constants    []idlConstantMeta    `json:"constants,omitempty"`
	Errors       []idlErrorMeta       `json:"errors,omitempty"`
}

// idlInstructionMeta 描述一个 IDL 方法（指令）的元数据。
type idlInstructionMeta struct {
	Name          string                         `json:"name"`
	Kind          string                         `json:"kind"` // "entry" | "view"
	Handler       string                         `json:"handler"`
	Discriminator uint16                         `json:"discriminator"`
	Description   string                         `json:"description"` // 方法中文说明
	Args          []idlArgMeta                   `json:"args"`
	ExampleArgs   map[string]any                 `json:"exampleArgs,omitempty"`   // 按 args 生成的调用模板（AI 可直接填空，2026-10 提速）
	Returns       *idlReturnMeta                 `json:"returns,omitempty"`       // view 必有
	Sponsor       bool                           `json:"sponsor,omitempty"`       // entry 可有
	SignerLookups map[string]idlSignerLookupMeta `json:"signerLookups,omitempty"` // entry 可有，签名者角色 -> 参数映射
}

// exampleValueForType 按 IDL 类型串生成示例值（exampleArgs 模板用）：
// 数值 0 / bool false / 字符串与地址给占位符 / vec 单元素数组 / option null
// / map 单键值 / 其他给类型占位。模板只求"形状可填"，具体值由调用方替换。
func exampleValueForType(typ string) any {
	t := typ
	// 去掉具名引用前缀（如 "milon::types::Address" 形态，若出现）
	if i := indexByteOutsideGeneric(t, ':'); i >= 0 {
		t = t[i+1:]
	}
	switch {
	case t == "u8" || t == "u16" || t == "u32" || t == "u64" || t == "u128" ||
		t == "i8" || t == "i16" || t == "i32" || t == "i64" || t == "i128":
		return float64(0)
	case t == "bool":
		return false
	case t == "String" || t == "string":
		return "<字符串>"
	case t == "Address":
		return "<base58地址>"
	}
	if inner, ok := unwrapGeneric(t, "vec"); ok {
		return []any{exampleValueForType(inner)}
	}
	if _, ok := unwrapGeneric(t, "option"); ok {
		return nil // 可选参数：模板给 null，调用方可直接删该键
	}
	if kv, ok := unwrapGeneric(t, "map"); ok {
		if i := indexByteOutsideGeneric(kv, ','); i > 0 {
			return map[string]any{"<key>": exampleValueForType(trimSpace(kv[i+1:]))}
		}
		return map[string]any{}
	}
	return "<" + t + ">"
}

// unwrapGeneric 解开 "T<inner>" 形态（vec<u64> → u64）；不匹配返回 false。
func unwrapGeneric(t, name string) (string, bool) {
	if len(t) <= len(name)+2 || t[:len(name)] != name || t[len(name)] != '<' || t[len(t)-1] != '>' {
		return "", false
	}
	return t[len(name)+1 : len(t)-1], true
}

// indexByteOutsideGeneric 找泛型尖括号外第一个目标字节（map 的逗号、具名的
// 冒号），找不到返回 -1。
func indexByteOutsideGeneric(t string, target byte) int {
	depth := 0
	for i := 0; i < len(t); i++ {
		switch t[i] {
		case '<':
			depth++
		case '>':
			depth--
		case target:
			if depth == 0 {
				return i
			}
		}
	}
	return -1
}

func trimSpace(s string) string {
	for len(s) > 0 && (s[0] == ' ' || s[0] == '\t') {
		s = s[1:]
	}
	for len(s) > 0 && (s[len(s)-1] == ' ' || s[len(s)-1] == '\t') {
		s = s[:len(s)-1]
	}
	return s
}

// idlArgMeta 描述一个方法参数。
type idlArgMeta struct {
	Name        string `json:"name"`
	Type        string `json:"type"`        // 原始 IDL 类型字符串，如 "vec<PublicKey>"
	Role        string `json:"role"`        // "input" | "signer" | "any_signer"
	Description string `json:"description"` // 参数中文说明
}

// idlReturnMeta 描述 view 方法的返回值类型。
type idlReturnMeta struct {
	Type string `json:"type"`
}

// idlTypeMeta 描述一个自定义类型（struct/enum/builtin/tuple/unit）。
type idlTypeMeta struct {
	Name     string               `json:"name"`
	Kind     string               `json:"kind"` // struct | enum | builtin | tuple | unit
	Fields   []idlStructFieldMeta `json:"fields,omitempty"`
	Variants []idlEnumVariantMeta `json:"variants,omitempty"`
}

// idlStructFieldMeta 描述 struct 的一个字段。
type idlStructFieldMeta struct {
	Name string `json:"name"`
	Type string `json:"type"`
}

// idlEnumVariantMeta 描述 enum 的一个变体。
type idlEnumVariantMeta struct {
	Name   string               `json:"name"`
	Kind   string               `json:"kind"`
	Fields []idlStructFieldMeta `json:"fields,omitempty"`
}

// idlConstantMeta 描述 IDL 中的一个常量。
type idlConstantMeta struct {
	Name  string `json:"name"`
	Type  string `json:"type"`
	Value any    `json:"value,omitempty"`
}

// idlErrorMeta 描述 IDL 中定义的一个错误。
type idlErrorMeta struct {
	Code    int    `json:"code"`
	Name    string `json:"name"`
	Message string `json:"message"`
}

// idlSignerLookupMeta 描述单个签名者的查找配置。
type idlSignerLookupMeta struct {
	Arg  string `json:"arg"`
	Type string `json:"type"`
	Res  uint8  `json:"res"`
}

// GetIDLMetadata handles GET /api/idl/metadata
// 返回所有已加载 IDL app 的元数据（app 列表 + 每个方法名/类型/参数/角色）。
func (h *IDLHandler) GetIDLMetadata(c *gin.Context) {
	mc := middleware.ClientFrom(c)
	if mc == nil {
		c.JSON(http.StatusInternalServerError, types.ErrorResponse(types.ERR_SDK_ERROR, "no active network client", nil))
		return
	}

	allPd := mc.GetAllPd()

	// apps 过滤（2026-10 AI 提速）：全量约 200KB，AI 只需一两个 app 时按需取。
	// 未知名以 400 报出名字与全部可用清单，一轮自纠。
	if appsParam := strings.TrimSpace(c.Query("apps")); appsParam != "" {
		wanted := strings.Split(appsParam, ",")
		var unknown []string
		apps := make([]idlAppMeta, 0, len(wanted))
		for _, w := range wanted {
			name := strings.TrimSpace(w)
			pd, ok := allPd[name]
			if !ok {
				unknown = append(unknown, name)
				continue
			}
			apps = append(apps, buildAppMeta(name, pd))
		}
		if len(unknown) > 0 {
			available := make([]string, 0, len(allPd))
			for name := range allPd {
				available = append(available, name)
			}
			sort.Strings(available)
			c.JSON(http.StatusBadRequest, types.ErrorResponse(types.ERR_INVALID_PARAMETER,
				fmt.Sprintf("unknown apps: %v；可用: %v", unknown, available), nil))
			return
		}
		sort.Slice(apps, func(i, j int) bool { return apps[i].AppID < apps[j].AppID })
		c.JSON(http.StatusOK, types.SuccessResponse(apps, "ok"))
		return
	}

	apps := make([]idlAppMeta, 0, len(allPd))
	for name, pd := range allPd {
		apps = append(apps, buildAppMeta(name, pd))
	}

	// 按 app_id 升序排序，保证返回顺序稳定
	sort.Slice(apps, func(i, j int) bool {
		return apps[i].AppID < apps[j].AppID
	})

	c.JSON(http.StatusOK, types.SuccessResponse(apps, "ok"))
}

// buildAppMeta 从 Provider 构建单个 app 的元数据。
func buildAppMeta(name string, pd *provider.Provider) idlAppMeta {
	idl := pd.IDL
	instructions := make([]idlInstructionMeta, 0, len(idl.Instructions))

	for _, ix := range idl.Instructions {
		args := make([]idlArgMeta, 0, len(ix.Args))
		for _, a := range ix.Args {
			args = append(args, idlArgMeta{
				Name:        a.Name,
				Type:        a.Type,
				Role:        a.Role,
				Description: idlArgDoc(name, ix.Name, a.Name, a.Role),
			})
		}

		ixDesc := idlMethodDoc(name, ix.Name, ix.Handler, ix.Kind)

		exampleArgs := make(map[string]any, len(ix.Args))
		for _, a := range ix.Args {
			exampleArgs[a.Name] = exampleValueForType(a.Type)
		}

		meta := idlInstructionMeta{
			Name:          ix.Name,
			Kind:          ix.Kind,
			Handler:       ix.Handler,
			Discriminator: ix.Discriminator,
			Description:   ixDesc,
			Args:          args,
			ExampleArgs:   exampleArgs,
			Sponsor:       ix.Sponsor,
		}

		if ix.Returns.Type != "" {
			meta.Returns = &idlReturnMeta{Type: ix.Returns.Type}
		}

		if len(ix.SignerLookups) > 0 {
			lookups := make(map[string]idlSignerLookupMeta, len(ix.SignerLookups))
			for role, sl := range ix.SignerLookups {
				lookups[role] = idlSignerLookupMeta{
					Arg:  sl.Path.Arg,
					Type: sl.Path.Type,
					Res:  sl.Res,
				}
			}
			meta.SignerLookups = lookups
		}

		instructions = append(instructions, meta)
	}

	// 构建自定义类型、常量、错误元数据
	types := make([]idlTypeMeta, 0, len(idl.Types))
	for _, t := range idl.Types {
		tm := idlTypeMeta{Name: t.Name, Kind: t.Kind}
		if len(t.Fields) > 0 {
			tm.Fields = make([]idlStructFieldMeta, 0, len(t.Fields))
			for _, f := range t.Fields {
				tm.Fields = append(tm.Fields, idlStructFieldMeta{Name: f.Name, Type: f.Type})
			}
		}
		if len(t.Variants) > 0 {
			tm.Variants = make([]idlEnumVariantMeta, 0, len(t.Variants))
			for _, v := range t.Variants {
				vm := idlEnumVariantMeta{Name: v.Name, Kind: v.Kind}
				if len(v.Fields) > 0 {
					vm.Fields = make([]idlStructFieldMeta, 0, len(v.Fields))
					for _, f := range v.Fields {
						vm.Fields = append(vm.Fields, idlStructFieldMeta{Name: f.Name, Type: f.Type})
					}
				}
				tm.Variants = append(tm.Variants, vm)
			}
		}
		types = append(types, tm)
	}

	constants := make([]idlConstantMeta, 0, len(idl.Constants))
	for _, c := range idl.Constants {
		constants = append(constants, idlConstantMeta{Name: c.Name, Type: c.Type, Value: c.Value})
	}

	errors := make([]idlErrorMeta, 0, len(idl.Errors))
	for _, e := range idl.Errors {
		errors = append(errors, idlErrorMeta{Code: e.Code, Name: e.Name, Message: e.Message})
	}

	return idlAppMeta{
		AppID:        idl.Metadata.AppID,
		Name:         name,
		Description:  idl.Metadata.Description,
		Instructions: instructions,
		Types:        types,
		Constants:    constants,
		Errors:       errors,
	}
}

// idlMethodDoc 优先取人工整理的方法文档（idl_method_docs.go），缺省回退到启发式 describeInstruction。
func idlMethodDoc(app, name, handler, kind string) string {
	if d, ok := idlMethodDocs[app+"."+name]; ok && d != "" {
		return d
	}
	return describeInstruction(app, name, handler, kind)
}

// idlArgDoc 优先取参数文档映射，缺省回退到启发式 describeArg。
func idlArgDoc(app, method, argName, role string) string {
	if d, ok := idlArgDocs[app+"."+method+":"+argName]; ok && d != "" {
		return d
	}
	return describeArg(argName, role)
}

// describeInstruction 根据 app/方法名/handler/kind 推断方法的中文说明。
func describeInstruction(app, name, handler, kind string) string {
	h := handler
	verb := ""
	switch {
	case hasPrefix(h, "create"):
		verb = "创建"
	case hasPrefix(h, "mint"):
		verb = "铸造/增发"
	case hasPrefix(h, "burn"):
		verb = "销毁"
	case hasPrefix(h, "transfer"):
		verb = "转账"
	case hasPrefix(h, "freeze"):
		verb = "冻结"
	case hasPrefix(h, "unfreeze"):
		verb = "解冻"
	case hasPrefix(h, "approve"):
		verb = "授权"
	case hasPrefix(h, "revoke"):
		verb = "撤销授权"
	case hasPrefix(h, "set"):
		verb = "设置"
	case hasPrefix(h, "update"):
		verb = "更新"
	case hasPrefix(h, "add"):
		verb = "添加"
	case hasPrefix(h, "remove"):
		verb = "移除"
	case hasPrefix(h, "open"):
		verb = "开启/创建"
	case hasPrefix(h, "close"):
		verb = "关闭"
	case hasPrefix(h, "init"):
		verb = "初始化"
	case hasPrefix(h, "pause"):
		verb = "暂停"
	case hasPrefix(h, "unpause"):
		verb = "恢复"
	case hasPrefix(h, "upgrade"):
		verb = "升级"
	case hasPrefix(h, "claim"):
		verb = "领取"
	case hasPrefix(h, "deposit"):
		verb = "存入"
	case hasPrefix(h, "withdraw"):
		verb = "取出"
	case hasPrefix(h, "batch"):
		verb = "批量处理"
	case hasPrefixAny(h, "get_", "query_", "list_", "fetch_", "of", "balance", "total"):
		verb = "查询"
	case hasPrefix(h, "disclose"):
		verb = "披露"
	case hasPrefix(h, "register"):
		verb = "注册"
	case hasPrefix(h, "submit"):
		verb = "提交"
	case hasPrefix(h, "vote"):
		verb = "投票"
	case hasPrefix(h, "delegate"):
		verb = "委托"
	case hasPrefix(h, "lock"):
		verb = "锁定"
	case hasPrefix(h, "unlock"):
		verb = "解锁"
	case hasPrefix(h, "echo"):
		verb = "回显"
	}

	obj := appNameCN(app) + "对象"
	switch app {
	case "system":
		obj = "系统"
	case "account":
		obj = "账户"
	case "token":
		obj = "代币"
	case "staking":
		obj = "质押"
	case "identity":
		obj = "身份（DID）"
	case "sftoken":
		obj = "半同质化代币（SFT）"
	case "social":
		obj = "社交"
	case "randomness":
		obj = "随机数（VRF）信标"
	case "demo":
		obj = "示例/demo"
	}

	if verb != "" {
		if kind == "view" {
			return "（只读查询）" + verb + obj + "相关信息。"
		}
		return verb + obj + "（handler: " + h + "）。"
	}
	return "调用 " + obj + " 的 " + name + " 方法（handler: " + h + "）。"
}

// describeArg 根据参数名/角色推断中文含义。
func describeArg(name, role string) string {
	switch role {
	case "signer":
		return "签名者（发起方账户，需签名授权）"
	case "any_signer":
		return "任意签名者"
	}
	switch name {
	case "token":
		return "代币地址"
	case "account", "owner", "holder", "subject", "to", "from", "recipient", "payer", "operator", "claimer", "spender", "issuer", "validator", "delegator", "collection", "pool", "dex", "signer", "mint", "addr", "address":
		return "地址"
	case "amount", "value", "balance", "score", "cap", "threshold", "royalty", "max_supply", "total":
		return "数量（u64）"
	case "amounts":
		return "数量列表（vec<u64>）"
	case "metadata":
		return "元数据"
	case "key", "keys":
		return "密钥"
	case "epoch":
		return "纪元（epoch）编号"
	case "nonce":
		return "随机数 nonce"
	case "seq", "sequence":
		return "序列号"
	case "name":
		return "名称"
	case "id":
		return "编号/ID"
	case "label":
		return "标签"
	case "doc", "input":
		return "内容/输入数据"
	case "hash", "credential_hash", "genesis_hash", "parent_block_hash", "seed", "entropy":
		return "哈希/种子值"
	case "uri", "avatar_uri", "icon_url":
		return "URI 地址"
	case "data", "payload", "proof", "signature", "issuer_signature":
		return "数据/签名"
	case "attributes", "properties":
		return "属性/特性"
	case "config", "initial_config":
		return "配置"
	}
	return ""
}

func appNameCN(app string) string {
	m := map[string]string{
		"system":     "系统",
		"account":    "账户",
		"token":      "代币",
		"staking":    "质押",
		"identity":   "身份",
		"sftoken":    "SFT",
		"social":     "社交",
		"randomness": "随机数",
		"demo":       "示例",
	}
	if v, ok := m[app]; ok {
		return v
	}
	return app
}

func hasPrefix(s, prefix string) bool {
	return len(s) >= len(prefix) && s[:len(prefix)] == prefix
}

func hasPrefixAny(s string, prefixes ...string) bool {
	for _, p := range prefixes {
		if hasPrefix(s, p) {
			return true
		}
	}
	return false
}

// idlAppBrief 是 ListApps 的轻量清单条目——不带 instructions 明细，
// 供 AI 分页发现（idl_metadata 一次约 200KB 会撑爆上下文）。
type idlAppBrief struct {
	AppID            uint8  `json:"appId"`
	Name             string `json:"name"`
	Description      string `json:"description"`
	InstructionCount int    `json:"instructionCount"`
}

// ListApps handles GET /api/idl/apps
// 返回全部 app 的轻量清单（id/名称/简介/方法数），按 appId 升序。
func (h *IDLHandler) ListApps(c *gin.Context) {
	mc := middleware.ClientFrom(c)
	if mc == nil {
		c.JSON(http.StatusInternalServerError, types.ErrorResponse(types.ERR_SDK_ERROR, "no active network client", nil))
		return
	}
	allPd := mc.GetAllPd()
	apps := make([]idlAppBrief, 0, len(allPd))
	for name, pd := range allPd {
		apps = append(apps, idlAppBrief{
			AppID:            pd.IDL.Metadata.AppID,
			Name:             name,
			Description:      pd.IDL.Metadata.Description,
			InstructionCount: len(pd.IDL.Instructions),
		})
	}
	sort.Slice(apps, func(i, j int) bool { return apps[i].AppID < apps[j].AppID })
	c.JSON(http.StatusOK, types.SuccessResponse(apps, "ok"))
}

// AppMethods handles GET /api/idl/apps/:appName/methods
// 返回单个 app 的全量方法元数据（含参数/返回值/signer 角色明细）。
// ?method= 单方法过滤（2026-11 六刀刀3a）：只返回该方法的明细，大小写宽容
// （与 contract_write 的方法名解析一致）；未知名 400 报出全部可用方法名。
func (h *IDLHandler) AppMethods(c *gin.Context) {
	appName := c.Param("appName")
	mc := middleware.ClientFrom(c)
	if mc == nil {
		c.JSON(http.StatusInternalServerError, types.ErrorResponse(types.ERR_SDK_ERROR, "no active network client", nil))
		return
	}
	pd, ok := mc.GetAllPd()[appName]
	if !ok {
		c.JSON(http.StatusBadRequest, types.ErrorResponse(types.ERR_INVALID_PARAMETER, "unknown app: "+appName, nil))
		return
	}
	meta := buildAppMeta(appName, pd)
	if method := strings.TrimSpace(c.Query("method")); method != "" {
		kept := filterInstructions(meta.Instructions, method)
		if len(kept) == 0 {
			available := make([]string, 0, len(meta.Instructions))
			for _, m := range meta.Instructions {
				available = append(available, m.Name)
			}
			c.JSON(http.StatusBadRequest, types.ErrorResponse(types.ERR_INVALID_PARAMETER,
				fmt.Sprintf("unknown method %q in app %s；可用: %v", method, appName, available), nil))
			return
		}
		meta.Instructions = kept
		// 2026-11-30 批三：单方法查询默认裁掉 types/constants/errors。
		// 评测实测单方法响应 8~18KB 而方法本身仅占 2~5%，其余是整 app 的
		// 辅助定义，AI 查一个方法根本用不上。需要时用 include= 显式点名。
		applyIncludeFilter(&meta, c.Query("include"))
	}
	c.JSON(http.StatusOK, types.SuccessResponse(meta, "ok"))
}
