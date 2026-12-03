// probe_stream: 连接 milon 节点 gRPC 块流，判定节点所跟随链的真实最新高度。
// 用法: go run ./tools/probe_stream [addr] [startHeight]
package main

import (
	"context"
	"fmt"
	"os"
	"strconv"
	"time"

	milon "github.com/milon-labs/milon-go-sdk"
)

func main() {
	addr := "8.218.101.239:50051"
	if len(os.Args) > 1 {
		addr = os.Args[1]
	}
	start := uint64(967)
	if len(os.Args) > 2 {
		if v, err := strconv.ParseUint(os.Args[2], 10, 64); err == nil {
			start = v
		}
	}
	fmt.Printf("连接 %s，订阅块流 startHeight=%d …\n", addr, start)

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	bs, err := milon.NewBlockStream(ctx, addr)
	if err != nil {
		fmt.Println("连接失败:", err)
		os.Exit(1)
	}
	if err := bs.Subscribe("zcode-probe", start, 8); err != nil {
		fmt.Println("订阅失败:", err)
		os.Exit(1)
	}

	blocks := 0
	for i := 0; i < 200; i++ {
		frame, err := bs.Next()
		if err != nil {
			fmt.Println("流错误:", err)
			break
		}
		switch frame.Kind {
		case milon.FrameKindBlock:
			blocks++
			fmt.Printf("BLOCK height=%d histories=%d\n", frame.BlockHeight, len(frame.Histories))
			bs.Ack(frame.BlockHeight)
			if blocks >= 10 {
				fmt.Println("(已收 10 块，继续监听 CaughtUp…)")
			}
		case milon.FrameKindCaughtUp:
			fmt.Printf("★ CAUGHT-UP: 节点跟随链的最新高度 = %d\n", frame.CaughtUpHeight)
			return
		case milon.FrameKindPong:
			fmt.Println("PONG")
		default:
			fmt.Printf("未知帧 kind=%d rawlen=%d\n", frame.Kind, frame.BlockRawLen)
		}
	}
	fmt.Println("超时退出（未收到 CaughtUp）")
}
