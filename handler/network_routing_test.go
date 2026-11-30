package handler

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"milon-api-server/client"
	"milon-api-server/middleware"

	"github.com/gin-gonic/gin"
	"github.com/milon-labs/milon-go-sdk/api"
	"github.com/milon-labs/milon-go-sdk/postcard"
)

// TestNetworkHeaderRouting 是方案 A 的核心证明：fake RPC 后端充当 devNet
// 端点，同一 REST 端点带不同 X-Milon-Network 头，请求必须落到对应网络。
//
// 用两个 fake：devNet 端点与 dev-node1 端点各一。正向证明「devNet 头打到
// devNet fake」，反向证明「dev-node1 头打到 dev-node1 fake、且没打到
// devNet fake」——两者都计数，才能证明是真的按头分流。
//
// 早先这里用 localNet（127.0.0.1:6280，测试环境无服务）做反向证明，
// 但 localNet 已下线——请求在 ResolveNetwork 就被 400 拦掉，测试仍通过
// 却已不验证原命题。
func TestNetworkHeaderRouting(t *testing.T) {
	var devNetHits int64
	var otherHits int64

	// newFake 造一个 chain_head 假后端，命中计数记到 hits。
	newFake := func(hits *int64) *httptest.Server {
		return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			atomic.AddInt64(hits, 1)
			// SDK 线协议（application/x-milon+json）：请求 {"method":N,"request_id":X,"body":[...]}；
			// 响应须回显 request_id、status=0，body 为 postcard 编码的 ChainHead（[]byte 走 base64）。
			var rpcReq struct {
				RequestID uint64 `json:"request_id"`
			}
			_ = json.NewDecoder(r.Body).Decode(&rpcReq)

			ch := api.ChainHead{ChainId: 10010, BlockHeight: 42, TimestampMsecs: 1}
			ser := postcard.NewSerializerWithCap(64)
			if err := ch.MarshalPostcard(ser); err != nil {
				w.WriteHeader(http.StatusInternalServerError)
				return
			}
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusOK)
			_ = json.NewEncoder(w).Encode(struct {
				RequestID uint64 `json:"request_id"`
				Status    uint8  `json:"status"`
				Body      []byte `json:"body"`
			}{RequestID: rpcReq.RequestID, Status: 0, Body: ser.Bytes()})
		}))
	}

	fake := newFake(&devNetHits)
	t.Cleanup(fake.Close)
	otherFake := newFake(&otherHits)
	t.Cleanup(otherFake.Close)

	gin.SetMode(gin.TestMode)
	// MILON_RPC_URL 覆盖 devNet 端点；MILON_DEV_NODES 覆盖直连节点列表，
	// 让 dev-node1 指向另一个 fake。
	nm := client.NewNetworkManager("devNet", fake.URL, []string{otherFake.URL})
	r := gin.New()
	api := r.Group("/api", middleware.ResolveNetwork(nm))
	api.GET("/chain-head", NewSystemHandler(nm).GetChainHead)

	// 不带头（默认=devNet）→ 落 fake
	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/chain-head", nil))
	if w.Code != http.StatusOK {
		t.Fatalf("默认网络请求失败: http %d: %s", w.Code, w.Body.String())
	}
	if atomic.LoadInt64(&devNetHits) == 0 {
		t.Fatal("默认网络(缺省头)应路由到 devNet fake 后端")
	}

	// 带 devNet 头 → 落 fake
	before := atomic.LoadInt64(&devNetHits)
	w = httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/api/chain-head", nil)
	req.Header.Set(middleware.NetworkHeader, "devNet")
	r.ServeHTTP(w, req)
	if atomic.LoadInt64(&devNetHits) <= before {
		t.Fatal("X-Milon-Network: devNet 应路由到 devNet fake 后端")
	}

	// 带 dev-node1 头 → 路由到 dev-node1 的端点（另一个 fake），
	// 不落 devNet 的 fake。反向证明「请求真的按头分流」，而不是所有请求
	// 都打到 devNet。
	//
	// 早先这里用 localNet（127.0.0.1:6280，测试环境无服务）做反向证明，
	// 但 localNet 已下线——请求在 ResolveNetwork 就被 400 拦掉，测试仍
	// 通过却已不验证原命题。
	before = atomic.LoadInt64(&devNetHits)
	otherHitsBefore := atomic.LoadInt64(&otherHits)
	w = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodGet, "/api/chain-head", nil)
	req.Header.Set(middleware.NetworkHeader, "dev-node1")
	r.ServeHTTP(w, req)
	if atomic.LoadInt64(&devNetHits) != before {
		t.Fatal("X-Milon-Network: dev-node1 不应路由到 devNet fake 后端")
	}
	if atomic.LoadInt64(&otherHits) <= otherHitsBefore {
		t.Fatal("X-Milon-Network: dev-node1 应路由到 dev-node1 fake 后端")
	}
	if w.Code != http.StatusOK {
		t.Fatalf("dev-node1 请求应成功, got %d: %s", w.Code, w.Body.String())
	}

	// 未知网络 → 400
	w = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodGet, "/api/chain-head", nil)
	req.Header.Set(middleware.NetworkHeader, "nope")
	r.ServeHTTP(w, req)
	if w.Code != http.StatusBadRequest {
		t.Fatalf("未知网络应 400, got %d", w.Code)
	}
}
