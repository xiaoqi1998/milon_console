package main

import (
	"context"
	"fmt"
	"time"

	milon "github.com/milon-labs/milon-go-sdk"
	"github.com/milon-labs/milon-go-sdk/lib"
)

// compatCheck 逐个调用 SDK 的 RPC 方法，报告哪些方法因协议偏差失败。
// 用途：判断节点返回的字节流与 SDK 的 postcard 结构是否一致。
func compatCheck(url string) {
	fmt.Printf("\n########## 协议兼容检查: %s ##########\n", url)

	net := milon.Network{
		Name:    "probe",
		ChainId: lib.GetChainId(),
		RpcUrl:  url,
	}
	client, err := milon.NewClient(net)
	if err != nil {
		fmt.Println("建 client 失败:", err)
		return
	}

	ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
	defer cancel()

	type check struct {
		name string
		run  func() error
	}

	checks := []check{
		{"GetChainHead(1)", func() error {
			_, err := client.GetChainHead(milon.WithContext(ctx))
			return err
		}},
		{"GetNodeCapability(30)", func() error {
			_, err := client.GetNodeCapability(milon.WithContext(ctx))
			return err
		}},
		{"GetBlockByHeight(50)", func() error {
			_, err := client.GetBlockByHeight(1, milon.WithContext(ctx))
			return err
		}},
		{"GetAccount(20)", func() error {
			_, err := client.GetAccount("22KH1nqCPqP5k5A9zYbYqNeJV3nJ9hLcVmfdrC7v6XqP", milon.WithContext(ctx))
			return err
		}},
	}

	for _, c := range checks {
		err := c.run()
		if err != nil {
			fmt.Printf("  ✗ %-24s %v\n", c.name, err)
		} else {
			fmt.Printf("  ✓ %-24s OK\n", c.name)
		}
	}
}
