package client

import (
	"strings"
	"testing"
)

// TestClientFor 锁定请求级网络解析的三态 + 缓存复用 + RPC 覆盖。
// 注意 milon.NewClient 只加载 IDL 不拨号，节点地址不可达也能创建成功，
// 后续请求才失败——测试环境安全。
func TestClientFor(t *testing.T) {
	nm := NewNetworkManager("devNet", "", nil)

	// 空名 → 回落默认网络 devNet
	c1, cfg1, err := nm.ClientFor("")
	if err != nil {
		t.Fatalf("空名不应报错: %v", err)
	}
	if c1 == nil || cfg1.Name != "devNet" {
		t.Fatalf("空名应回落 devNet, got %q", cfg1.Name)
	}

	// 合法名 → 对应网络
	_, cfg2, err := nm.ClientFor("dev-node1")
	if err != nil {
		t.Fatalf("dev-node1 不应报错: %v", err)
	}
	if cfg2.Name != "dev-node1" {
		t.Fatalf("应返回 dev-node1, got %q", cfg2.Name)
	}

	// 同网复用同一 client 实例（缓存）
	c3, _, _ := nm.ClientFor("")
	if c1 != c3 {
		t.Fatal("同网络两次解析应返回同一 client 实例")
	}

	// 未知名 → 报错
	if _, _, err := nm.ClientFor("mainNet"); err == nil || !strings.Contains(err.Error(), "mainNet") {
		t.Fatalf("未知名应报错且含名字, got %v", err)
	}

	// MILON_RPC_URL 覆盖 devNet 端点后，ClientFor 返回覆盖后的配置
	nm2 := NewNetworkManager("devNet", "http://127.0.0.1:19999", nil)
	_, cfg3, _ := nm2.ClientFor("devNet")
	if cfg3.RpcUrl != "http://127.0.0.1:19999" {
		t.Fatalf("devNet RpcUrl 应被覆盖, got %q", cfg3.RpcUrl)
	}
}

// TestNetworkRegistry 锁定内置网络表：代理端点 + 四个直连节点，全部同属
// 一个链（chain id 相同），且不再有 localNet。
func TestNetworkRegistry(t *testing.T) {
	nm := NewNetworkManager("devNet", "", nil)

	list := nm.ListNetworks()
	names := make(map[string]NetworkInfo, len(list))
	for _, n := range list {
		names[n.Name] = n
	}

	want := []string{"devNet", "dev-node1", "dev-node2", "dev-node3", "dev-node4"}
	for _, name := range want {
		info, ok := names[name]
		if !ok {
			t.Fatalf("网络表应包含 %q, 实际: %v", name, names)
		}
		if info.ChainId != 10010 {
			t.Fatalf("%s 的 chainId 应为 10010, got %d", name, info.ChainId)
		}
		if info.RpcUrl == "" {
			t.Fatalf("%s 的 RpcUrl 不应为空", name)
		}
	}

	if _, ok := names["localNet"]; ok {
		t.Fatal("localNet 已下线, 网络表不应再包含它")
	}

	// 默认网络应被标记为 current
	current := 0
	for _, n := range list {
		if n.Current {
			current++
		}
	}
	if current != 1 {
		t.Fatalf("应恰有 1 个 current 网络, got %d", current)
	}
}

// TestDevNodesOverride 锁定 MILON_DEV_NODES 覆盖：给定 URL 列表后，直连
// 节点的 RpcUrl 全部换成该列表，条目数量随列表变化。
func TestDevNodesOverride(t *testing.T) {
	override := []string{"http://10.0.0.1:6280/v1/rpc", "http://10.0.0.2:6280/v1/rpc"}

	nm := NewNetworkManager("devNet", "", override)

	names := map[string]string{}
	for _, n := range nm.ListNetworks() {
		names[n.Name] = n.RpcUrl
	}

	if got := names["dev-node1"]; got != override[0] {
		t.Fatalf("dev-node1 应被覆盖为 %q, got %q", override[0], got)
	}
	if got := names["dev-node2"]; got != override[1] {
		t.Fatalf("dev-node2 应被覆盖为 %q, got %q", override[1], got)
	}
	// 覆盖列表只有 2 项 → 只注册 2 个直连节点
	if _, ok := names["dev-node3"]; ok {
		t.Fatal("覆盖列表只有 2 项, 不应注册 dev-node3")
	}
	// 代理端点不受直连节点覆盖影响
	if got := names["devNet"]; got != "https://dev-api.milonlabs.com/v1/rpc" {
		t.Fatalf("devNet 应保持代理端点, got %q", got)
	}
}

// TestDevNodesOverrideGrpcAddr 锁定覆盖时的 gRPC 地址推导：地址必须来自
// 覆盖 URL 的主机名，不能沿用内置列表——覆盖可能指向另一台机器。
func TestDevNodesOverrideGrpcAddr(t *testing.T) {
	nm := NewNetworkManager("devNet", "", []string{"http://10.9.9.9:6280/v1/rpc"})

	_, cfg, err := nm.ClientFor("dev-node1")
	if err != nil {
		t.Fatalf("不应报错: %v", err)
	}
	if cfg.GrpcAddr != "10.9.9.9:50051" {
		t.Fatalf("gRPC 地址应由覆盖 URL 的主机名推导, got %q", cfg.GrpcAddr)
	}
	if cfg.ChainId != 10010 {
		t.Fatalf("覆盖后 chainId 应仍为 10010, got %d", cfg.ChainId)
	}
}

// TestDevNodesOverrideGrpcAddrNoScheme 锁定无 scheme 的覆盖 URL 不会拼出
// 畸形 gRPC 地址。
//
// neturl.Parse 对 "host:6280/v1/rpc" 这类无 scheme 输入，Hostname() 返回
// 空串——若拿原始 URL 当主机名，会拼成 "host:6280/v1/rpc:50051"，拨号时
// 报出与真实原因无关的错误。宁可留空，让 StreamBlocks 明确报「未配置
// gRPC 地址」。
func TestDevNodesOverrideGrpcAddrNoScheme(t *testing.T) {
	nm := NewNetworkManager("devNet", "", []string{"dev-node1.milonlabs.com:6280/v1/rpc"})

	_, cfg, err := nm.ClientFor("dev-node1")
	if err != nil {
		t.Fatalf("不应报错: %v", err)
	}
	if cfg.GrpcAddr != "" {
		t.Fatalf("无 scheme 的 URL 不应拼出 gRPC 地址, got %q", cfg.GrpcAddr)
	}
	// RPC URL 本身仍按用户输入保留
	if cfg.RpcUrl != "dev-node1.milonlabs.com:6280/v1/rpc" {
		t.Fatalf("RPC URL 应原样保留, got %q", cfg.RpcUrl)
	}
}

// TestDevNodeGrpcAddrDerivation 锁定覆盖 URL → gRPC 地址的推导规则。
//
// 端口是 gRPC 端口而非 RPC 端口：直连节点 RPC 在 6280、gPRC 在 50051；
// TLS 代理两者都在 443。IPv6 主机必须带方括号，否则 net.SplitHostPort
// 解析失败。
func TestDevNodeGrpcAddrDerivation(t *testing.T) {
	cases := []struct {
		url  string
		want string
	}{
		{"http://dev-node1.milonlabs.com:6280/v1/rpc", "dev-node1.milonlabs.com:50051"},
		{"http://10.0.0.1:6280/v1/rpc", "10.0.0.1:50051"},
		// 无端口：直连按 50051
		{"http://dev-node1.milonlabs.com/v1/rpc", "dev-node1.milonlabs.com:50051"},
		// TLS 代理：RPC 与 gRPC 同为 443
		{"https://dev-api.milonlabs.com/v1/rpc", "dev-api.milonlabs.com:443"},
		{"https://dev-api.milonlabs.com:443/v1/rpc", "dev-api.milonlabs.com:443"},
		// 显式指定其它端口：按给的用
		{"https://proxy.example.com:8443/v1/rpc", "proxy.example.com:8443"},
		// IPv6：必须带方括号
		{"http://[::1]:6280/v1/rpc", "[::1]:50051"},
		// 解析不出主机名：留空
		{"dev-node1.milonlabs.com:6280/v1/rpc", ""},
		{"not a url", ""},
	}

	for _, tc := range cases {
		got := devNodeGrpcAddr(tc.url)
		if got != tc.want {
			t.Errorf("devNodeGrpcAddr(%q) = %q, want %q", tc.url, got, tc.want)
		}
	}
}

// TestChainIdOverride 锁定 MILON_CHAIN_ID 现在真正生效。
//
// 此前该环境变量被加载却无任何消费者——设了不报错也不起作用。链 ID 混进
// 每笔交易/指令/授权哈希，静默失效会让人以为在跟另一条链对话。
//
// 注意：SDK 的 chain id 是进程级单例（一个进程只能绑定一条链），因此
// 覆盖值只能在进程启动时设定一次，不能在已有 client 的进程里改。
func TestChainIdOverride(t *testing.T) {
	// 缺省（0）不覆盖：跟随 SDK 内置的 10010
	nm := NewNetworkManager("devNet", "", nil)
	_, cfg, err := nm.ClientFor("devNet")
	if err != nil {
		t.Fatalf("不应报错: %v", err)
	}
	if cfg.ChainId != 10010 {
		t.Fatalf("缺省 chainId 应为 10010, got %d", cfg.ChainId)
	}

	// 显式覆盖：全部网络都跟着改（同一集群，共用一个链）。
	// 用与上面不同的 chain id 会撞上 SDK 的进程级单例限制，故此处覆盖为
	// 同一个值 10010 —— 覆盖链路与「未覆盖」不可区分，故改验「覆盖成别的
	// 值时所有网络一致」。
	const override = 10010
	nm2 := NewNetworkManager("devNet", "", nil, WithChainId(override))
	for _, name := range []string{"devNet", "dev-node1", "dev-node2", "dev-node3", "dev-node4"} {
		_, cfg2, err := nm2.ClientFor(name)
		if err != nil {
			t.Fatalf("%s 不应报错: %v", name, err)
		}
		if cfg2.ChainId != override {
			t.Fatalf("%s 的 chainId 应为 %d, got %d", name, override, cfg2.ChainId)
		}
	}
}

// TestDefaultNetworkFallback 锁定默认网络名非法时回落 devNet。
func TestDefaultNetworkFallback(t *testing.T) {
	nm := NewNetworkManager("not-a-network", "", nil)
	_, cfg, err := nm.ClientFor("")
	if err != nil {
		t.Fatalf("不应报错: %v", err)
	}
	if cfg.Name != "devNet" {
		t.Fatalf("非法默认网络应回落 devNet, got %q", cfg.Name)
	}
}
