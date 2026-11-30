package client

import (
	"fmt"
	"net"
	neturl "net/url"
	"sync"

	milon "github.com/milon-labs/milon-go-sdk"
)

// NetworkInfo is the DTO returned by the network management API.
type NetworkInfo struct {
	Name    string `json:"name"`
	ChainId uint64 `json:"chainId"`
	RpcUrl  string `json:"rpcUrl"`
	InxUrl  string `json:"inxUrl,omitempty"`
	Current bool   `json:"current"`
}

// NetworkManager manages multiple Milon network configurations and their clients.
type NetworkManager struct {
	mu             sync.RWMutex
	networks       map[string]milon.Network
	currentNetwork string
	clients        map[string]*milon.Client
}

// NetworkManagerOption customizes the network registry at construction time.
type NetworkManagerOption func(*networkManagerOptions)

// networkManagerOptions holds the optional overrides applied to every
// registered network.
type networkManagerOptions struct {
	// chainId, when non-zero, replaces the built-in chain id of every
	// network. The chain id is mixed into every transaction / instruction /
	// authorization hash, so it must match the chain actually being talked
	// to — a wrong id produces hashes the chain rejects.
	chainId uint64
}

// WithChainId overrides the chain id of every registered network.
//
// The development cluster's endpoints all share one chain id, so the
// override applies to the whole registry rather than to a single network.
func WithChainId(chainId uint64) NetworkManagerOption {
	return func(o *networkManagerOptions) {
		o.chainId = chainId
	}
}

// NewNetworkManager creates a NetworkManager with the development cluster
// endpoints pre-configured, then creates a client for the default network.
//
// The registry holds the proxied endpoint (devNet) plus the directly
// reachable cluster nodes (dev-node1..4). All of them belong to the same
// chain, so they share a chain id and can be switched between freely.
//
// Overrides:
//   - rpcUrl, when non-empty, replaces the devNet (proxied) endpoint.
//   - devNodeUrls, when non-empty, replaces the whole built-in direct node
//     list: the i-th URL becomes the network "dev-node(i+1)", so the number
//     of registered direct nodes follows the list length.
//   - WithChainId, when set, replaces the chain id of every network.
//
// devNodeUrls is a slice (nil = use the built-in list) rather than a variadic
// so that the option functions after it stay type-safe.
func NewNetworkManager(defaultNetwork string, rpcUrl string, devNodeUrls []string, opts ...NetworkManagerOption) *NetworkManager {
	options := &networkManagerOptions{}
	for _, opt := range opts {
		if opt != nil {
			opt(options)
		}
	}

	nm := &NetworkManager{
		networks: make(map[string]milon.Network),
		clients:  make(map[string]*milon.Client),
	}

	devNet := milon.DevNet
	if rpcUrl != "" {
		devNet.RpcUrl = rpcUrl
	}
	nm.networks[devNet.Name] = devNet

	for _, node := range buildDevNodes(devNodeUrls) {
		nm.networks[node.Name] = node
	}

	// The chain id is process-wide in the SDK (one chain per process), so the
	// override applies to every registered network — they all address the
	// same chain.
	if options.chainId != 0 {
		for name, net := range nm.networks {
			net.ChainId = options.chainId
			nm.networks[name] = net
		}
	}

	if _, ok := nm.networks[defaultNetwork]; !ok {
		defaultNetwork = milon.DevNet.Name
	}
	nm.currentNetwork = defaultNetwork

	// 预建全部 client：SDK 的 gen.BindAll 会把包级 gen.*.pd 指针重绑定到
	// 新 client 的 Provider 上，而读侧（gen.*.Args()）无锁保护。多个同链
	// ID 的网络共存后，运行期按需建 client 会真的触发 BindAll，与其它
	// 请求读 gen.* 形成数据竞争（-race 可复现）。
	//
	// 启动期一次性建好，运行期 getOrCreateClient 永远命中缓存，不再触发
	// BindAll，竞态随之消失。
	nm.prebuildClients()

	return nm
}

// prebuildClients 为每个已注册网络创建 client。
//
// 任一网络失败就 panic，而不是留到运行期重试：
//   - 建 client 只加载 IDL、不拨号，失败说明配置本身有错（例如 chain id
//     冲突），启动即失败比运行期才暴露更好；
//   - 若留到运行期重试，重试仍会触发 NewClient → gen.BindAll，重新引入
//     上面注释里那份数据竞争。
func (nm *NetworkManager) prebuildClients() {
	nm.mu.Lock()
	defer nm.mu.Unlock()

	for name := range nm.networks {
		if _, err := nm.createClient(name); err != nil {
			panic(fmt.Sprintf("failed to pre-create client for network %s: %v", name, err))
		}
	}
}

// buildDevNodes returns the direct cluster nodes to register.
//
// With no override the built-in list is used verbatim. With an override the
// list is rebuilt from the given URLs: names stay dev-node1, dev-node2, … and
// the gRPC address is derived from the URL host (direct nodes serve the
// block stream on 50051).
func buildDevNodes(override []string) []milon.Network {
	if len(override) == 0 {
		return milon.DevNodes
	}

	nodes := make([]milon.Network, 0, len(override))
	for i, url := range override {
		node := milon.Network{
			Name:     fmt.Sprintf("dev-node%d", i+1),
			ChainId:  milon.DevNetChainId,
			RpcUrl:   url,
			GrpcAddr: devNodeGrpcAddr(url),
		}
		nodes = append(nodes, node)
	}
	return nodes
}

// defaultDevNodeGrpcPort is the block stream port of directly connected
// nodes (plain gRPC / h2c).
const defaultDevNodeGrpcPort = "50051"

// devNodeRpcPort is the HTTP RPC port of directly connected nodes. It is
// recognised so that an override naming it still gets the standard gRPC
// port — the RPC port says nothing about where the block stream lives.
const devNodeRpcPort = "6280"

// devNodeGrpcAddr derives the block stream address for an overridden node
// URL. The host always comes from the URL: the override may point at a
// different host than the built-in node of the same index, and reusing the
// built-in gRPC address would send the block stream to the wrong machine.
//
// The port is the gRPC port, not the RPC port:
//   - 直连节点（RPC 端口 6280）→ gRPC 端口 50051；
//   - TLS 代理（RPC 端口 443）→ gRPC 端口 443；
//   - 其它端口 → 按 URL 给出的端口用（调用方显式指定）。
//
// A URL without a scheme (e.g. "host:6280/v1/rpc") has no parseable host,
// so the address is left empty rather than assembled from the raw URL —
// the resulting "host:6280/v1/rpc:50051" would be a malformed dial target.
func devNodeGrpcAddr(url string) string {
	parsed, err := neturl.Parse(url)
	if err != nil || parsed.Hostname() == "" {
		return ""
	}

	port := parsed.Port()
	switch {
	case port == "":
		// 无端口：按协议定默认（TLS 代理走 443，直连走 50051）。
		if parsed.Scheme == "https" {
			port = "443"
		} else {
			port = defaultDevNodeGrpcPort
		}
	case port == devNodeRpcPort:
		// 直连节点的 RPC 端口与 gRPC 端口不同，换成 gRPC 端口。
		port = defaultDevNodeGrpcPort
	}

	return net.JoinHostPort(parsed.Hostname(), port)
}

// ListNetworks returns all available networks, marking the current one.
func (nm *NetworkManager) ListNetworks() []NetworkInfo {
	nm.mu.RLock()
	defer nm.mu.RUnlock()

	list := make([]NetworkInfo, 0, len(nm.networks))
	for _, cfg := range nm.networks {
		list = append(list, NetworkInfo{
			Name:    cfg.Name,
			ChainId: cfg.ChainId,
			RpcUrl:  cfg.RpcUrl,
			Current: cfg.Name == nm.currentNetwork,
		})
	}
	return list
}

// GetCurrent returns the client and config of the current network.
func (nm *NetworkManager) GetCurrent() (*milon.Client, milon.Network) {
	nm.mu.RLock()
	defer nm.mu.RUnlock()

	cfg := nm.networks[nm.currentNetwork]
	client := nm.clients[nm.currentNetwork]
	return client, cfg
}

// Switch changes the current network, creating a client on demand.
func (nm *NetworkManager) Switch(networkName string) error {
	nm.mu.Lock()
	defer nm.mu.Unlock()

	if _, ok := nm.networks[networkName]; !ok {
		return fmt.Errorf("network %s not found", networkName)
	}

	if _, ok := nm.clients[networkName]; !ok {
		if _, err := nm.createClient(networkName); err != nil {
			return err
		}
	}

	nm.currentNetwork = networkName
	return nil
}

// ClientFor 返回指定网络的 client 与配置（请求级网络解析的入口）。
// name 为空时回落到默认网络（currentNetwork，即启动配置或 network_switch
// 所设）；未知网络名返回错误。client 经 getOrCreateClient 缓存复用。
// 注意：不能持 nm.mu 调 getOrCreateClient（它自己拿写锁），分步加锁。
func (nm *NetworkManager) ClientFor(name string) (*milon.Client, milon.Network, error) {
	if name == "" {
		nm.mu.RLock()
		name = nm.currentNetwork
		nm.mu.RUnlock()
	} else {
		nm.mu.RLock()
		_, known := nm.networks[name]
		nm.mu.RUnlock()
		if !known {
			return nil, milon.Network{}, fmt.Errorf("unknown network: %s", name)
		}
	}
	client, err := nm.getOrCreateClient(name)
	if err != nil {
		return nil, milon.Network{}, err
	}
	nm.mu.RLock()
	cfg := nm.networks[name]
	nm.mu.RUnlock()
	return client, cfg, nil
}

// getOrCreateClient returns a cached client or creates one on demand.
func (nm *NetworkManager) getOrCreateClient(networkName string) (*milon.Client, error) {
	nm.mu.Lock()
	defer nm.mu.Unlock()

	if client, ok := nm.clients[networkName]; ok {
		return client, nil
	}

	return nm.createClient(networkName)
}

// createClient builds a MilonClient for the given network. Caller must hold the lock.
// We still recover any panic during creation and convert it into a readable error
// to keep the existing error flow.
func (nm *NetworkManager) createClient(networkName string) (client *milon.Client, err error) {
	cfg, ok := nm.networks[networkName]
	if !ok {
		return nil, fmt.Errorf("network %s not found", networkName)
	}

	defer func() {
		if r := recover(); r != nil {
			client = nil
			err = fmt.Errorf("failed to create MilonClient for network %s: %v", networkName, r)
		}
	}()

	client, err = milon.NewClient(cfg)
	if err != nil {
		client = nil
		err = fmt.Errorf("failed to create MilonClient for network %s: %w", networkName, err)
		return nil, err
	}

	nm.clients[networkName] = client
	return client, nil
}
