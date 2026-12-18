package client

import (
	milon "github.com/milon-labs/milon-go-sdk"
)

// DevNetChainId is the chain id of the development cluster.
//
// The SDK used to export this constant together with the direct-node list
// (milon.DevNodes / milon.DevNetChainId). Its network.go was rewritten
// upstream and both symbols were dropped, so the endpoint table now lives
// here. The value is identical to milon.DevNet.ChainId — the SDK still
// ships the proxied devNet endpoint with that chain id, and every endpoint
// in this file belongs to that same cluster.
//
// The chain id is mixed into every transaction, instruction and
// authorization hash, so it must match the chain actually being talked to.
const DevNetChainId uint64 = 10010

// DevNodes are the development cluster nodes reachable directly, bypassing
// the proxy. Each serves the same chain (same chain id, same block height),
// so they are interchangeable endpoints of one cluster and can be switched
// between to work around a single node's outage.
//
// The HTTP RPC listens on 6280; the block stream speaks plaintext gRPC
// (h2c) on 50051.
func DevNodes() []milon.Network {
	return []milon.Network{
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
}
