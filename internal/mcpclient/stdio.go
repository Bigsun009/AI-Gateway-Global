package mcpclient

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
)

// RunDevKit starts Gateway itself in its fixed DevKit MCP role.
func RunDevKit(ctx context.Context, executable, name string, args json.RawMessage) (json.RawMessage, bool, error) {
	if err := validateArguments(name, args); err != nil {
		return nil, false, err
	}
	ctx, cancel := context.WithTimeout(ctx, sessionTimeout)
	defer cancel()

	cmd := exec.CommandContext(ctx, executable, "devkit", "mcp")
	cmd.Env = []string{}
	for _, key := range []string{"SystemRoot", "WINDIR", "TEMP", "TMP", "TMPDIR", "LANG"} {
		if value, ok := os.LookupEnv(key); ok {
			cmd.Env = append(cmd.Env, key+"="+value)
		}
	}
	in, err := cmd.StdinPipe()
	if err != nil {
		return nil, false, err
	}
	defer in.Close()
	out, err := cmd.StdoutPipe()
	if err != nil {
		return nil, false, err
	}
	defer out.Close()
	if err := cmd.Start(); err != nil {
		return nil, false, fmt.Errorf("start DevKit MCP: %w", err)
	}
	stop := context.AfterFunc(ctx, func() {
		in.Close()
		out.Close()
	})
	defer stop()

	sc := bufio.NewScanner(out)
	sc.Buffer(make([]byte, 4096), maxBody)
	wire := func(ctx context.Context, b []byte, id int, _ string) (json.RawMessage, error) {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		// DevKit's standalone reader takes one line at a time with a 64 KiB limit.
		if len(b) >= MaxArguments {
			return nil, errors.New("MCP request exceeds the DevKit 64 KiB line limit")
		}
		if _, err := in.Write(append(b, '\n')); err != nil {
			return nil, err
		}
		if id == 0 {
			return nil, nil
		}
		total := 0
		for sc.Scan() {
			total += len(sc.Bytes()) + 1
			if total > maxBody {
				return nil, errors.New("MCP stdio response exceeded size limit")
			}
			raw, err := decodeReply(sc.Bytes(), id)
			if err != nil || raw != nil {
				return raw, err
			}
		}
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if err := sc.Err(); err != nil {
			return nil, err
		}
		return nil, errors.New("DevKit MCP closed stdout before replying")
	}

	raw, toolError, err := (&client{exchange: wire}).run(ctx, name, args)
	if err != nil {
		cancel()
	}
	in.Close()
	out.Close()
	waitErr := cmd.Wait()
	if err != nil {
		return nil, false, err
	}
	if waitErr != nil {
		return nil, false, fmt.Errorf("DevKit MCP exit: %w", waitErr)
	}
	return raw, toolError, nil
}
