// Package agp describes immutable logical snapshots independently of their
// current residence or transport. A descriptor is not an access token.
package agp

import (
	"aigateway/internal/thirdparty/blake3"
	"encoding/hex"
	"hash/crc32"
	"net/url"
)

// ObjectRef v2 describes the exact UTF-8 bytes observed by the producer. CRC32C is
// source metadata, NOT a receiver acknowledgement or proof of file durability.
// A different version must never be treated as the same immutable object.
type ObjectRef struct {
	Version    int    `json:"version"`
	URI        string `json:"uri"`
	Format     string `json:"format"`
	SchemaRef  string `json:"schema_ref"`
	Layout     string `json:"layout"`
	Size       int64  `json:"size"`
	Generation string `json:"generation_blake3"`
	CRC32C     uint32 `json:"source_crc32c"`
	ReadOnly   bool   `json:"read_only"`
}

type TextSnapshot struct {
	Ref  ObjectRef
	Text string
}

// NewText is called only with a validated project ID and relative path from
// the workspace controller. The URI is logical and carries no host path.
func NewText(projectID, relative, text string) TextSnapshot {
	b := []byte(text)
	digest := blake3.Sum256(b)
	uri := url.URL{Scheme: "workspace", Host: projectID, Path: "/" + relative}
	return TextSnapshot{Ref: ObjectRef{Version: 2, URI: uri.String(), Format: "text/utf-8", SchemaRef: "utf8-text/v1", Layout: "inline-snapshot", Size: int64(len(b)), Generation: hex.EncodeToString(digest[:]), CRC32C: crc32.Checksum(b, table), ReadOnly: true}, Text: text}
}

// Verify verifies bytes against independently supplied trusted metadata. It
// makes no authenticity claim; BLAKE3-256 identifies the logical generation.
func (r ObjectRef) Verify(b []byte) bool {
	if r.Version != 2 || r.Size != int64(len(b)) || r.CRC32C != crc32.Checksum(b, table) {
		return false
	}
	h := blake3.Sum256(b)
	return r.Generation == hex.EncodeToString(h[:])
}
