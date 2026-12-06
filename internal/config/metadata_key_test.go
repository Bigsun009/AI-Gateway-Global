package config

import "testing"

func TestMetadataKeyIsolation(t *testing.T) {
	k := "test-key-for-metadata-only"
	a := MetadataKey(k)
	if len(a) != 64 || a == k || a != MetadataKey(k) || a == MetadataKey(k+"2") || MetadataKey("") != "" {
		t.Fatal("invalid derived metadata key")
	}
}
