package config

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
)

// MetadataKey is a domain-separated read-only credential. A client given it
// cannot use it as an inference, UI or workspace credential. No new secret
// needs to be stored; changing the UI key also changes this key.
func MetadataKey(uiKey string) string {
	if uiKey == "" {
		return ""
	}
	h := hmac.New(sha256.New, []byte(uiKey))
	h.Write([]byte("AI Gateway /mcp/metadata v1"))
	return hex.EncodeToString(h.Sum(nil))
}
