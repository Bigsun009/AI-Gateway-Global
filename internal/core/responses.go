package core

import (
	"aigateway/internal/adapter/canonical"
	"aigateway/internal/config"
	"context"
	"fmt"
)

// ExecuteResponses uses the existing chat admission and checkpoint. It never
// grants MCP access or starts an agent on behalf of the client.
func (c *Core) ExecuteResponses(ctx context.Context, body []byte) (*Reply, canonical.Request, error) {
	r, err := canonical.DecodeResponses(body)
	if err != nil {
		return nil, r, fmt.Errorf("%w: %s", ErrInput, canonical.ErrorCode(err))
	}
	if !config.IsChatAlias(r.Model) {
		return nil, r, ErrModel
	}
	r.Model = config.ChatAlias
	reply, err := c.executeCanonical(ctx, false, r)
	return reply, r, err
}
