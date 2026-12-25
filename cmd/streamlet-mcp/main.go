package main

import (
	"context"
	"log"
	"os"
	"os/signal"
	"syscall"

	sdkmcp "github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/use-go/streamlet/mcp"
)

func main() {
	client := mcp.NewBackendClient(
		os.Getenv("STREAMLET_BACKEND_ADDR"),
		os.Getenv("STREAMLET_ADMIN_TOKEN"),
	)
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	// stdout 承载 MCP 协议，日志只能写 stderr。
	if err := mcp.NewServer(client).Run(ctx, &sdkmcp.StdioTransport{}); err != nil {
		log.Fatal(err)
	}
}
