// Command tether is the local-first memory service entry point.
package main

import (
	"context"
	"fmt"
	"log"
	"os"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"tether/internal/mcp"
	"tether/internal/store"
)

func main() {
	if len(os.Args) < 2 || os.Args[1] != "mcp" {
		fmt.Fprintln(os.Stderr, "usage: tether mcp")
		os.Exit(2)
	}
	path, err := store.DefaultPath()
	if err != nil {
		log.Fatalf("db path: %v", err)
	}
	ctx := context.Background()
	st, err := store.Open(ctx, path)
	if err != nil {
		log.Fatalf("open store: %v", err)
	}
	defer st.Close()
	srv := mcp.NewServer(st)
	if err := srv.Run(ctx, &sdk.StdioTransport{}); err != nil {
		log.Fatalf("run mcp: %v", err)
	}
}
