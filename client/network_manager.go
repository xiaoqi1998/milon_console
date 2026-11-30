package client

import (
	"fmt"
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
//
// devNodeUrls is variadic so callers that do not override the node list keep
// the two-argument form.
func NewNetworkManager(defaultNetwork string, rpcUrl string, devNodeUrls ...string) *NetworkManager {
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

	if _, ok := nm.networks[defaultNetwork]; !ok {
		defaultNetwork = milon.DevNet.Name
	}
	nm.currentNetwork = defaultNetwork

	if _, err := nm.createClient(defaultNetwork); err != nil {
		panic(fmt.Sprintf("failed to create client for default network %s: %v", defaultNetwork, err))
	}

	return nm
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

// devNodeGrpcAddr derives the block stream address for an overridden node
// URL. The host is always taken from the URL: the override may point at a
// different host than the built-in node of the same index, and reusing the
// built-in gRPC address would send the block stream to the wrong machine.
func devNodeGrpcAddr(url string) string {
	host := url
	if parsed, err := neturl.Parse(url); err == nil && parsed.Hostname() != "" {
		host = parsed.Hostname()
	}
	return host + ":50051"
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
