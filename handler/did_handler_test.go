package handler

import (
	"fmt"

	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"milon-api-server/client"
	"milon-api-server/middleware"

	"github.com/gin-gonic/gin"
	"github.com/milon-labs/milon-go-sdk/crypto"
)

// newDidMutateRouter 组装挂了 ResolveNetwork 的测试路由（不可达 RPC 也无妨：
// 本测试不真正发链上请求，只验证 fail 出口的消息加工）。
func newDidMutateRouter(t *testing.T) (*gin.Engine, *gin.RouterGroup, *DidHandler) {
	t.Helper()
	gin.SetMode(gin.TestMode)
	nm := client.NewNetworkManager("devNet", "http://127.0.0.1:1", nil)
	r := gin.New()
	api := r.Group("/api", middleware.ResolveNetwork(nm))
	return r, api, NewDidHandler(nm)
}

// TestDidFailCarriesIDLCrossRef：fail 统一出口的错误消息应带链端错误对照
// （2026-11 六刀刀1b：全部 DID 细粒度端点的 SDK 错误经 withChainErrorHintFor）。
func TestDidFailCarriesIDLCrossRef(t *testing.T) {
	engine, api, h := newDidMutateRouter(t)
	api.GET("/__fail", func(c *gin.Context) {
		// 2026-12-23 SDK 同步：原样例错误名 DidDeactivated 已随新版 identity IDL 下线，
		// 换用新版仍存在的 identity 错误名 VcExpiryRejected（1082）。
		h.fail(c, "TestEndpoint", fmt.Errorf("identity rejected: VcExpiryRejected"))
	})

	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/api/__fail", nil)
	engine.ServeHTTP(w, req)

	body := w.Body.String()
	if w.Code != http.StatusInternalServerError {
		t.Fatalf("fail 出口应 500, got %d: %s", w.Code, body)
	}
	if !strings.Contains(body, "VcExpiryRejected") {
		t.Errorf("错误消息应含原始错误名: %s", body)
	}
	if !strings.Contains(body, "链端错误对照") {
		t.Errorf("错误消息应含 IDL 对照提示: %s", body)
	}
}

// ==================== buildDidDocInput ====================

// TestBuildDidDocInput 校验 DidDocumentInput wire map 组装。
func TestBuildDidDocInput(t *testing.T) {
	doc := buildDidDocInput("Organization", "alice", []didServiceSpec{
		{Label: "website", Endpoint: "https://example.com"},
	}, "https://a.b/c.png")

	if doc["alias"] != "alice" {
		t.Fatal("missing alias")
	}
	if doc["did_type"] != "Organization" {
		t.Errorf("did_type = %v, want Organization", doc["did_type"])
	}
	if doc["avatar_uri"] != "https://a.b/c.png" {
		t.Errorf("avatar_uri = %v", doc["avatar_uri"])
	}
	// 2026-12-23 SDK 同步：DidDocumentInput 使用 {alias, did_type, key_label, services, avatar_uri}，
	// 首把公钥不再放 doc.keys（改由 Create/CreateWithAlias 的 any_signer 槽 key 传入）。
	if doc["key_label"] != "primary" {
		t.Errorf("key_label = %v, want primary", doc["key_label"])
	}
	if _, hasKeys := doc["keys"]; hasKeys {
		t.Errorf("新版 DidDocumentInput 不应再含 keys 字段: %v", doc["keys"])
	}
	services, ok := doc["services"].([]any)
	if !ok || len(services) != 1 {
		t.Fatalf("services = %v, want 1 个元素", doc["services"])
	}
	svc0, ok := services[0].(map[string]any)
	if !ok || svc0["label"] != "website" || svc0["service_endpoint"] != "https://example.com" {
		t.Errorf("services[0] = %v, want {label: website, service_endpoint: https://example.com}", services[0])
	}
}

// TestBuildDidDocInputEmptyServices 空 services 必须编码为空数组(非 nil),
// 与 vcFlowEnsureDID 现有行为一致。
func TestBuildDidDocInputEmptyServices(t *testing.T) {
	doc := buildDidDocInput("Personal", "pub", nil, "https://a.b/c.png")
	services, ok := doc["services"].([]any)
	if !ok || len(services) != 0 {
		t.Errorf("services = %v(%T), want 空数组", doc["services"], doc["services"])
	}
}

// ==================== normalize / validate ====================

// TestNormalizeDidCreateRequest 空缺省值填充与裁剪。
func TestNormalizeDidCreateRequest(t *testing.T) {
	req := normalizeDidCreateRequest(didCreateRequest{SubjectType: "  ", Services: []didServiceSpec{{Label: " x ", Endpoint: " https://a.b "}}})
	if req.SubjectType != "Personal" {
		t.Errorf("subjectType = %q, want Personal(缺省)", req.SubjectType)
	}
	if req.Services[0].Label != "x" || req.Services[0].Endpoint != "https://a.b" {
		t.Errorf("services 未裁剪: %+v", req.Services[0])
	}
}

// TestValidateDidCreateRequest 覆盖必填与格式约束。
func TestValidateDidCreateRequest(t *testing.T) {
	base := didCreateRequest{PrivateKey: "sk", Address: "addr", SubjectType: "Personal"}

	cases := []struct {
		name    string
		mutate  func(r *didCreateRequest)
		wantSub string // 期望错误信息包含的子串
	}{
		{"缺私钥", func(r *didCreateRequest) { r.PrivateKey = "" }, "privateKey is required"},
		{"缺地址", func(r *didCreateRequest) { r.Address = "" }, "address is required"},
		{"非法主体类型", func(r *didCreateRequest) { r.SubjectType = "Company" }, "subjectType"},
		{"服务缺 label", func(r *didCreateRequest) { r.Services = []didServiceSpec{{Label: " ", Endpoint: "https://a.b"}} }, "label"},
		{"服务缺 endpoint", func(r *didCreateRequest) { r.Services = []didServiceSpec{{Label: "x", Endpoint: "  "}} }, "serviceEndpoint"},
		{"endpoint 非绝对 URI", func(r *didCreateRequest) { r.Services = []didServiceSpec{{Label: "x", Endpoint: "foo/bar"}} }, "absolute"},
	}
	for _, tc := range cases {
		req := base
		tc.mutate(&req)
		err := validateDidCreateRequest(req)
		if err == nil {
			t.Errorf("%s: 期望报错", tc.name)
			continue
		}
		if !strings.Contains(err.Error(), tc.wantSub) {
			t.Errorf("%s: 错误 %q 未包含 %q", tc.name, err.Error(), tc.wantSub)
		}
	}

	// 合法请求(含组织类型 + 显式 suffix)应通过
	req := base
	req.SubjectType = "Organization"
	req.Services = []didServiceSpec{{Label: "api", Endpoint: "https://api.example.com/v1"}}
	if err := validateDidCreateRequest(req); err != nil {
		t.Errorf("合法请求报错: %v", err)
	}
}

// ==================== planDidBackfill(幂等补齐差异) ====================

// didTestDoc 构造 Document view 解码形态的链上文档。
func didTestDoc(alias any, services []map[string]any, avatar string) map[string]any {
	if services == nil {
		services = []map[string]any{}
	}
	arr := make([]any, 0, len(services))
	for _, s := range services {
		arr = append(arr, s)
	}
	return map[string]any{
		"subject":     map[string]any{"subject_type": "Personal", "address": "addrX"},
		"controller":  "addrX",
		"keys":        []any{},
		"services":    arr,
		"alias":       alias,
		"avatar_uri":  avatar,
		"deactivated": false,
	}
}

// TestPlanBackfillNotCreated 链上无文档(nil) → 走创建。
func TestPlanBackfillNotCreated(t *testing.T) {
	plan := planDidBackfill(nil, didCreateRequest{Alias: "alice"})
	if !plan.NeedCreate {
		t.Errorf("链上无文档应 NeedCreate=true, got %+v", plan)
	}
}

// TestPlanBackfillFullMatch 请求全部已满足 → 无需任何补齐。
func TestPlanBackfillFullMatch(t *testing.T) {
	doc := didTestDoc(
		map[string]any{"alias": "alice", "suffix": uint32(1234)},
		[]map[string]any{{"id": uint8(0), "label": "s1", "service_endpoint": "https://s1"}},
		"https://a.b/c.png",
	)
	req := didCreateRequest{
		Alias:     "alice",
		Services:  []didServiceSpec{{Label: "s1", Endpoint: "https://s1"}},
		AvatarURI: "https://a.b/c.png",
	}
	plan := planDidBackfill(doc, req)
	if plan.NeedCreate || plan.SetAlias || plan.SetAvatar || len(plan.AddServices) != 0 {
		t.Errorf("全部已满足,期望零补齐, got %+v", plan)
	}
}

// TestPlanBackfillAliasDifference 别名差异触发 SetAlias。
func TestPlanBackfillAliasDifference(t *testing.T) {
	cases := []struct {
		name    string
		chain   any
		req     string
		wantSet bool
	}{
		{"链上无别名,请求 alice", nil, "alice", true},
		{"链上 bob,请求 alice", map[string]any{"alias": "bob", "suffix": uint32(1)}, "alice", true},
		{"链上 alice(后缀不同),请求 alice", map[string]any{"alias": "alice", "suffix": uint32(9)}, "alice", false},
	}
	for _, tc := range cases {
		plan := planDidBackfill(didTestDoc(tc.chain, nil, "https://a.b"), didCreateRequest{Alias: tc.req})
		if plan.SetAlias != tc.wantSet {
			t.Errorf("%s: SetAlias = %v, want %v (plan=%+v)", tc.name, plan.SetAlias, tc.wantSet, plan)
		}
	}
}

// TestPlanBackfillServiceDifference 缺失的 service 进补齐列表,已有(同 label+endpoint)不重复加。
func TestPlanBackfillServiceDifference(t *testing.T) {
	doc := didTestDoc(nil, []map[string]any{
		{"id": uint8(0), "label": "s1", "service_endpoint": "https://s1"},
	}, "https://a.b")
	req := didCreateRequest{Services: []didServiceSpec{
		{Label: "s1", Endpoint: "https://s1"},    // 已存在
		{Label: "s2", Endpoint: "https://s2"},    // 缺失
		{Label: "s1", Endpoint: "https://other"}, // 同 label 不同 endpoint → 缺失
	}}
	plan := planDidBackfill(doc, req)
	if len(plan.AddServices) != 2 {
		t.Fatalf("AddServices = %+v, want 2 项", plan.AddServices)
	}
	if plan.AddServices[0].Label != "s2" || plan.AddServices[1].Label != "s1" {
		t.Errorf("AddServices 顺序/内容不符: %+v", plan.AddServices)
	}
}

// TestPlanBackfillAvatar 显式传入且与链上不同才 SetAvatar;
// 未传(空)绝不覆盖链上已有头像。
func TestPlanBackfillAvatar(t *testing.T) {
	doc := didTestDoc(nil, nil, "https://chain/avatar.png")

	if plan := planDidBackfill(doc, didCreateRequest{}); plan.SetAvatar {
		t.Errorf("未传 avatarUri 不应覆盖链上头像")
	}
	if plan := planDidBackfill(doc, didCreateRequest{AvatarURI: "https://chain/avatar.png"}); plan.SetAvatar {
		t.Errorf("与链上相同不应 SetAvatar")
	}
	if plan := planDidBackfill(doc, didCreateRequest{AvatarURI: "https://new/avatar.png"}); !plan.SetAvatar {
		t.Errorf("与链上不同应 SetAvatar")
	}
}

// ==================== 链上值解析辅助 ====================

// TestDidDocumentAliasName 从 Document view 值提取当前别名字符串。
func TestDidDocumentAliasName(t *testing.T) {
	if got := didDocumentAliasName(didTestDoc(nil, nil, "")); got != "" {
		t.Errorf("无别名应返回空串, got %q", got)
	}
	if got := didDocumentAliasName(didTestDoc(map[string]any{"alias": "alice", "suffix": uint32(7)}, nil, "")); got != "alice" {
		t.Errorf("alias = %q, want alice", got)
	}
}

// TestDidDocumentFullName 从 Document view 值提取「alias-后缀」完整名。
// 链上 DID 别名是 DidName{alias,suffix} 结构,而 scan 索引暴露的是拼接后的
// 完整名(如 seed-admin-3001)。对账时必须还原完整名,否则会因丢后缀误判脏数据。
func TestDidDocumentFullName(t *testing.T) {
	if got := didDocumentFullName(didTestDoc(nil, nil, "")); got != "" {
		t.Errorf("无别名应返回空串, got %q", got)
	}
	if got := didDocumentFullName(didTestDoc(map[string]any{"alias": "alice", "suffix": uint32(7)}, nil, "")); got != "alice-7" {
		t.Errorf("完整名 = %q, want alice-7", got)
	}
	// suffix 为 0 → 只返回 alias 主体(后缀 0 不构成有效后缀名)
	if got := didDocumentFullName(didTestDoc(map[string]any{"alias": "alice", "suffix": uint32(0)}, nil, "")); got != "alice" {
		t.Errorf("suffix=0 完整名 = %q, want alice", got)
	}
	// alias 为空 → 无有效名
	if got := didDocumentFullName(didTestDoc(map[string]any{"alias": "", "suffix": uint32(7)}, nil, "")); got != "" {
		t.Errorf("alias 为空应返回空串, got %q", got)
	}
}

// TestIsDidNotFoundErr document 查询端点对「未创建」的判定。
func TestIsDidNotFoundErr(t *testing.T) {
	if isDidNotFoundErr("view identity.Document failed: DidAlreadyExists") {
		t.Errorf("DidAlreadyExists 不应命中")
	}
	if !isDidNotFoundErr("identity.Document: DidNotFound (1025): subject") {
		t.Errorf("DidNotFound 应命中")
	}
	if !isDidNotFoundErr("code 1025 something") {
		t.Errorf("1025 应命中")
	}
	if isDidNotFoundErr("some other error") {
		t.Errorf("其他错误不应命中")
	}
}

// ==================== vc-flow 透传 ====================

// TestNormalizeVcFlowDidOptions vc-flow 的 issuerDid/userDid 选项归一化。
func TestNormalizeVcFlowDidOptions(t *testing.T) {
	opts := normalizeVcFlowDidOptions(&vcFlowDidOptions{
		Alias:    "  alice  ",
		Services: []didServiceSpec{{Label: " x ", Endpoint: " https://a.b "}},
	})
	if opts.Alias != "alice" || opts.Services[0].Label != "x" || opts.Services[0].Endpoint != "https://a.b" {
		t.Errorf("归一化失败: %+v", opts)
	}
}

// TestVcFlowEnsureDIDStepSummary 多步补齐结果汇总成单个 flowStep。
func TestVcFlowEnsureDIDStepSummary(t *testing.T) {
	// 全部 skipped → Skipped=true
	all := didEnsureResult{
		Create: flowStep{Skipped: true, Detail: "exists"},
		Alias:  &flowStep{Skipped: true, Detail: "same"},
	}
	summary := summarizeDidEnsure(all)
	if !summary.Skipped || summary.TxHash != "" {
		t.Errorf("全 skipped 汇总错误: %+v", summary)
	}

	// 有实际交易 → TxHash 取创建步,Skipped=false;创建步的 detail(如 created with alias)须保留
	mixed := didEnsureResult{
		Created: true,
		Create:  flowStep{TxHash: "0xcreate", Detail: "created with alias"},
		Alias:   &flowStep{TxHash: "0xalias"},
	}
	summary = summarizeDidEnsure(mixed)
	if summary.Skipped || summary.TxHash != "0xcreate" {
		t.Errorf("混合结果汇总错误: %+v", summary)
	}
	if !strings.Contains(summary.Detail, "created with alias") || !strings.Contains(summary.Detail, "alias set") {
		t.Errorf("summary.Detail 丢失创建细节: %q", summary.Detail)
	}
}

// TestDidServiceSpecFromRequest services JSON 数组转 spec(校验在 validate 层)。
func TestDidServiceSpecFromRequest(t *testing.T) {
	in := []didServiceSpec{{Label: "a", Endpoint: "https://a"}, {Label: "b", Endpoint: "https://b"}}
	specs := append([]didServiceSpec{}, in...)
	if len(specs) != 2 || specs[1].Endpoint != "https://b" {
		t.Errorf("拷贝失真: %+v", specs)
	}
}

// TestAutoDidAlias 自动别名规则:角色前缀 + 地址 base58 前 8 位,纯字母数字。
func TestAutoDidAlias(t *testing.T) {
	_, _, _, _, _, userAddr := vcFlowTestKeys(t)
	alias := autoDidAlias("user", *userAddr)
	if !strings.HasPrefix(alias, "user") {
		t.Errorf("user 角色别名应以 user 开头: %q", alias)
	}
	if strings.Contains(alias, "-") {
		t.Errorf("别名主体不应含连字符(避开链端 alias-数字分隔歧义): %q", alias)
	}
	orgAlias := autoDidAlias("org", *userAddr)
	if !strings.HasPrefix(orgAlias, "org") {
		t.Errorf("org 角色别名应以 org 开头: %q", orgAlias)
	}
	if len(alias) != len("user")+8 {
		t.Errorf("别名长度 = %d, want %d(前缀+8位地址片段)", len(alias), len("user")+8)
	}
}

// TestResolveVcFlowDidAlias 未传选项或未指定别名时默认自动生成;
// 显式 alias 覆盖自动值;autoAlias=false 且未给别名时不绑定。
func TestResolveVcFlowDidAlias(t *testing.T) {
	_, _, _, _, _, userAddr := vcFlowTestKeys(t)

	// 未传 → 自动生成
	alias, bind := resolveVcFlowDidAlias(nil, "user", *userAddr)
	if !bind || alias == "" {
		t.Errorf("未传选项应自动生成别名: %q bind=%v", alias, bind)
	}

	// 显式 alias → 覆盖
	opts := &vcFlowDidOptions{Alias: "myname"}
	alias, bind = resolveVcFlowDidAlias(opts, "user", *userAddr)
	if !bind || alias != "myname" {
		t.Errorf("显式别名应生效: %q bind=%v", alias, bind)
	}

	// autoAlias=false → 不绑定
	opts = &vcFlowDidOptions{AutoAlias: new(bool)}
	alias, bind = resolveVcFlowDidAlias(opts, "user", *userAddr)
	if bind || alias != "" {
		t.Errorf("autoAlias=false 应不绑定: %q bind=%v", alias, bind)
	}
}

// TestParseDidNameString name-binding 查询的 name 参数拆分。
func TestParseDidNameString(t *testing.T) {
	alias, suffix, err := parseDidNameString("alice-1024")
	if err != nil || alias != "alice" || suffix != 1024 {
		t.Errorf("alice-1024 → (%q, %d, %v), want (alice, 1024, nil)", alias, suffix, err)
	}
	if _, _, err := parseDidNameString("no-suffix-here"); err == nil {
		t.Errorf("多段名称应报错")
	}
	if _, _, err := parseDidNameString("alice-65536"); err == nil {
		t.Fatal("suffix exceeds u16")
	}
	if _, _, err := parseDidNameString("alice-abc"); err == nil {
		t.Errorf("非数字 suffix 应报错")
	}
	if _, _, err := parseDidNameString("alice"); err == nil {
		t.Errorf("缺 suffix 应报错")
	}
	// 别名本身可含数字,以最后一个 '-' 分隔
	alias, suffix, err = parseDidNameString("user2-77")
	if err != nil || alias != "user2" || suffix != 77 {
		t.Errorf("user2-77 → (%q, %d, %v), want (user2, 77, nil)", alias, suffix, err)
	}
}

func TestDidCreateRejectsExplicitSuffix(t *testing.T) {
	suffix := uint32(1)
	_, err := didEnsureDocument(nil, crypto.Address{}, nil, nil, "Personal", &vcFlowDidOptions{Suffix: &suffix})
	if err == nil || !strings.Contains(err.Error(), "suffix") {
		t.Fatalf("expected suffix error, got %v", err)
	}
}
