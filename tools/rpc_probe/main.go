// rpc_probe: 探测 milon 各候选 RPC 端点的可用性（HTTP RPC + gRPC 块流）。
//
// 用法:
//
//	go run ./tools/rpc_probe              # 探测 SDK 内置的全部端点
//	go run ./tools/rpc_probe -grpc        # 额外探测 gRPC 块流端点
//	go run ./tools/rpc_probe -url <rpc>   # 探测单个自定义 RPC URL
//	go run ./tools/rpc_probe -compat      # 逐 RPC 方法做协议兼容检查
//
// 端点表来自 SDK 的 network.go（milon.DevNet）与 client 包的直连节点表
// （client.DevNodes），随内置端点变动自动同步，不在此处硬编码。
//
// 说明：SDK 的 chain id 是进程级单例（lib.SetChainId），一个进程只能绑定
// 一个 chain id，因此本探针只用一个 chain id（默认 10010，devNet）。
package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"time"

	"milon-api-server/client"

	milon "github.com/milon-labs/milon-go-sdk"
	"github.com/milon-labs/milon-go-sdk/lib"
)

type endpoint struct {
	label string
	url   string
	// grpcAddr 非空时，尝试建立 gRPC 块流订阅。
	grpcAddr string
}

// builtinEndpoints 从 SDK 内置网络表构造探针目标：代理端点 + 直连节点。
func builtinEndpoints() []endpoint {
	targets := []endpoint{
		{label: milon.DevNet.Name, url: milon.DevNet.RpcUrl, grpcAddr: milon.DevNet.GrpcAddr},
	}
	for _, node := range client.DevNodes() {
		targets = append(targets, endpoint{
			label:    node.Name,
			url:      node.RpcUrl,
			grpcAddr: node.GrpcAddr,
		})
	}
	return targets
}

func main() {
	var (
		withGrpc  = flag.Bool("grpc", false, "同时探测 gRPC 块流端点")
		customURL = flag.String("url", "", "只探测这一个 RPC URL")
		chainID   = flag.Uint64("chain-id", 10010, "绑定到进程的 chain id")
		compat    = flag.Bool("compat", false, "只做协议兼容检查（逐方法调用）")
	)
	flag.Parse()

	if err := lib.SetChainId(*chainID); err != nil {
		fmt.Println("设置 chain id 失败:", err)
		os.Exit(1)
	}

	targets := builtinEndpoints()
	if *customURL != "" {
		targets = []endpoint{{label: "custom", url: *customURL}}
	}

	if *compat {
		for _, ep := range targets {
			if ep.url != "" {
				compatCheck(ep.url)
			}
		}
		return
	}

	for _, ep := range targets {
		probe(ep, *withGrpc)
	}
}

// probe 对单个端点做 HTTP RPC 探测；withGrpc 为真时再探 gRPC 块流。
//
// head 由本端点的 HTTP 探测得到，供 gRPC 订阅选起始高度——不从别的端点
// 沿用，避免某个端点失败后用陈旧高度订阅，导致块流从很早的高度回放而超时。
func probe(ep endpoint, withGrpc bool) {
	fmt.Printf("\n===== %s =====\n", ep.label)
	if ep.url != "" {
		fmt.Printf("  url  = %s\n", ep.url)
	}
	if ep.grpcAddr != "" {
		fmt.Printf("  grpc = %s\n", ep.grpcAddr)
	}

	var head uint64
	if ep.url != "" {
		head = probeHTTP(ep.url)
	}
	if withGrpc && ep.grpcAddr != "" {
		probeGRPC(ep.grpcAddr, head)
	}
}

// probeHTTP 用 SDK 的 JSON RPC 通道拉 chain head 与节点能力视图，
// 返回读到的链头高度（0 表示未读到）。
func probeHTTP(url string) uint64 {
	net := milon.Network{
		Name:     "probe",
		ChainId:  lib.GetChainId(),
		RpcUrl:   url,
		GrpcAddr: "",
	}

	// NewClient 会再次调用 reserveChainID，同一 chain id 允许重复绑定。
	client, err := milon.NewClient(net)
	if err != nil {
		fmt.Printf("  [chain-head] 建 client 失败: %v\n", err)
		return 0
	}

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	var head uint64
	res, err := client.GetChainHead(milon.WithContext(ctx))
	if err != nil {
		fmt.Printf("  [chain-head] 失败: %v\n", err)
	} else {
		ch := res.BodyChainHead
		head = ch.BlockHeight
		fmt.Printf("  [chain-head] chainId=%d height=%d ts=%d hash=%x\n",
			ch.ChainId, ch.BlockHeight, ch.TimestampMsecs, ch.BlockHash[:8])
	}

	cap, err := client.GetNodeCapability(milon.WithContext(ctx))
	if err != nil {
		fmt.Printf("  [capability] 失败: %v\n", err)
	} else {
		c := cap.BodyNodeCapability
		if head == 0 {
			head = c.Height
		}
		fmt.Printf("  [capability] height=%d features=%d supportsAll=%v binaryDigest=%v\n",
			c.Height, len(c.Features), c.SupportsAll, c.BinaryDigest != nil)
	}
	return head
}

// probeGRPC 建立块流订阅，确认能收到块帧即判定 gRPC 可用。
//
// startHeight 取链头高度附近：从 0 开始会回放整条链，探针必然超时。
func probeGRPC(addr string, startHeight uint64) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	bs, err := milon.NewBlockStream(ctx, addr)
	if err != nil {
		fmt.Printf("  [grpc] 连接失败: %v\n", err)
		return
	}
	defer bs.Close()

	if err := bs.Subscribe("zcode-rpc-probe", startHeight, 8); err != nil {
		fmt.Printf("  [grpc] 订阅失败: %v\n", err)
		return
	}

	blocks := 0
	for i := 0; i < 100; i++ {
		frame, err := bs.Next()
		if err != nil {
			fmt.Printf("  [grpc] 流错误: %v\n", err)
			return
		}
		switch frame.Kind {
		case milon.FrameKindBlock:
			blocks++
			bs.Ack(frame.BlockHeight)
		case milon.FrameKindCaughtUp:
			fmt.Printf("  [grpc] 可用 ✓ 已追平高度=%d (收到 %d 个块帧)\n", frame.CaughtUpHeight, blocks)
			return
		case milon.FrameKindPong:
			fmt.Printf("  [grpc] 可用 ✓ PONG 心跳\n")
			return
		}
	}
	fmt.Printf("  [grpc] 超时（收到 %d 个块帧，未见 CaughtUp/Pong）\n", blocks)
}
