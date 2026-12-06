package main

import (
	"aigateway/internal/mcpclient"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"os/signal"
)

func runMCPClient(args []string) error {
	if len(args) != 2 && len(args) != 4 ||
		len(args) == 2 && args[0] != "list" ||
		len(args) == 4 && (args[0] != "call" || args[2] == "") {
		return errors.New("usage: mcp-client list URL|devkit; mcp-client call URL|devkit TOOL ARGUMENTS.json")
	}
	var tool string
	var input json.RawMessage
	if len(args) == 4 {
		tool = args[2]
		f, err := os.Open(args[3])
		if err != nil {
			return err
		}
		defer f.Close()
		input, err = io.ReadAll(io.LimitReader(f, mcpclient.MaxArguments+1))
		if err != nil {
			return err
		}
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	var raw json.RawMessage
	var toolError bool
	var err error
	if args[1] == "devkit" {
		exe, lookupErr := os.Executable()
		if lookupErr != nil {
			return lookupErr
		}
		raw, toolError, err = mcpclient.RunDevKit(ctx, exe, tool, input)
	} else {
		raw, toolError, err = mcpclient.Run(ctx, args[1], os.Getenv("AI_GATEWAY_MCP_TOKEN"), tool, input)
	}
	if err != nil {
		return err
	}
	if err := printJSON(raw); err != nil {
		return err
	}
	if toolError {
		return errors.New("MCP tool reported isError")
	}
	return nil
}
