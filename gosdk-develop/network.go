package milon

// Network describes a chain endpoint. ChainId and RpcUrl are required: the
// chain id is mixed into every transaction, instruction and auth hash, so the
// SDK deliberately ships no default for it.
type Network struct {
	Name     string
	ChainId  uint64 // required: mixed into tx / ix / auth hashes
	RpcUrl   string
	GrpcAddr string // block stream gRPC address, host:port, used by StreamBlocks / NewBlockStream
}

// DevNetChainId is the chain id of the development cluster. Every endpoint
// below belongs to that one cluster, so they all share it.
const DevNetChainId uint64 = 100_10

// DevNet is the development cluster reached through the public proxy: HTTP RPC
// over TLS, block stream over TLS + HTTP/2 on port 443.
var DevNet = Network{
	Name:     "devNet",
	ChainId:  DevNetChainId,
	RpcUrl:   "https://dev-api.milonlabs.com/v1/rpc",
	GrpcAddr: "dev-api-grpc.milonlabs.com:443",
}

// DevNodes are the development cluster nodes reachable directly, bypassing the
// proxy. Each serves the same chain (same chain id, same block height), so they
// are interchangeable endpoints of one cluster and can be switched between to
// work around a single node's outage.
//
// The HTTP RPC listens on 6280; the block stream speaks plaintext gRPC (h2c)
// on 50051.
var DevNodes = []Network{
	{
		Name:     "dev-node1",
		ChainId:  DevNetChainId,
		RpcUrl:   "http://dev-node1.milonlabs.com:6280/v1/rpc",
		GrpcAddr: "dev-node1.milonlabs.com:50051",
	},
	{
		Name:     "dev-node2",
		ChainId:  DevNetChainId,
		RpcUrl:   "http://dev-node2.milonlabs.com:6280/v1/rpc",
		GrpcAddr: "dev-node2.milonlabs.com:50051",
	},
	{
		Name:     "dev-node3",
		ChainId:  DevNetChainId,
		RpcUrl:   "http://dev-node3.milonlabs.com:6280/v1/rpc",
		GrpcAddr: "dev-node3.milonlabs.com:50051",
	},
	{
		Name:     "dev-node4",
		ChainId:  DevNetChainId,
		RpcUrl:   "http://dev-node4.milonlabs.com:6280/v1/rpc",
		GrpcAddr: "dev-node4.milonlabs.com:50051",
	},
}
