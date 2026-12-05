// MCP SDK v1.9.0 探针：验证 server/client in-memory 回环真实可用（Phase 1 探索证据）。
// 运行：go run ./probes/mcp-probe
package main

import (
	"context"
	"fmt"
	"os"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type echoIn struct {
	Query string `json:"query" jsonschema:"query text"`
}

type echoOut struct {
	Reply string `json:"reply"`
}

func main() {
	ctx := context.Background()
	server := mcp.NewServer(&mcp.Implementation{Name: "probe-server", Version: "v0.0.1"}, nil)
	mcp.AddTool(server, &mcp.Tool{Name: "echo", Description: "echo query"}, func(ctx context.Context, req *mcp.CallToolRequest, in echoIn) (*mcp.CallToolResult, echoOut, error) {
		return nil, echoOut{Reply: "echo:" + in.Query}, nil
	})

	client := mcp.NewClient(&mcp.Implementation{Name: "probe-client", Version: "v0.0.1"}, nil)
	serverT, clientT := mcp.NewInMemoryTransports()
	go func() { _ = server.Run(ctx, serverT) }() // Run 阻塞直至 transport 关闭，须放后台
	cs, err := client.Connect(ctx, clientT, nil)
	if err != nil {
		fmt.Println("FAIL connect:", err)
		os.Exit(1)
	}
	res, err := cs.CallTool(ctx, &mcp.CallToolParams{Name: "echo", Arguments: map[string]any{"query": "hello"}})
	if err != nil {
		fmt.Println("FAIL call:", err)
		os.Exit(1)
	}
	fmt.Printf("RESULT content=%v\n", res.Content)
	if len(res.Content) > 0 {
		if tc, ok := res.Content[0].(*mcp.TextContent); ok {
			fmt.Println("TEXT:", tc.Text)
		} else {
			fmt.Printf("content type: %T\n", res.Content[0])
		}
	}
}
