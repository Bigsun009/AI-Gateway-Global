package toolchain

import (
	"aigateway/internal/toolpolicy"
	"context"
	"fmt"
)

func supported() bool { return false }
func run(ctx context.Context, p Probe, root, work string, env []string) Result {
	return runWithLimits(ctx, p, root, work, env, toolpolicy.Default())
}
func runWithLimits(ctx context.Context, p Probe, root, work string, env []string, limits toolpolicy.Limits) Result {
	if e := limits.Validate(); e != nil {
		return errorResult(p, e)
	}
	return errorResult(p, fmt.Errorf("Windows required"))
}
