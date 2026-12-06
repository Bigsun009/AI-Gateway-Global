package devkit

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// VersionReport is a separate, read-only view. The existing active inventory
// and AGP contract remain unchanged. No activation or materialization occurs.
type VersionInfo struct {
	ID             string    `json:"id"`
	Version        string    `json:"version"`
	Active         bool      `json:"active"`
	Representation string    `json:"representation"`
	State          string    `json:"state"`
	ArchiveBytes   uint64    `json:"archive_bytes,omitempty"`
	ExpandedBytes  uint64    `json:"expanded_bytes,omitempty"`
	Manifest       *Manifest `json:"manifest,omitempty"`
	Error          string    `json:"error,omitempty"`
}
type VersionReport struct {
	Versions    []VersionInfo `json:"versions"`
	Diagnostics []string      `json:"diagnostics"`
}

const maxVersionEntries = 128
const maxTotalVersions = 1024

func Versions(ctx context.Context, root string) (VersionReport, error) {
	r := VersionReport{Versions: []VersionInfo{}, Diagnostics: []string{}}
	if e := dir(root); e != nil {
		return r, e
	}
	ids, e := componentIDs(root)
	if e != nil {
		return r, e
	}
	sort.Strings(ids)
	for _, id := range ids {
		if e = ctx.Err(); e != nil {
			return r, e
		}
		base, e := componentDir(root, id)
		if e != nil {
			return r, e
		}
		active := ""
		if b, err := read(filepath.Join(base, "active.txt"), 128); err == nil {
			active = strings.TrimSpace(string(b))
			if !valid(active) {
				r.Diagnostics = append(r.Diagnostics, id+": invalid active selector")
				active = ""
			}
		} else if !os.IsNotExist(err) {
			r.Diagnostics = append(r.Diagnostics, id+": unreadable active selector")
		}
		f, err := os.Open(base)
		if err != nil {
			return r, err
		}
		entries, err := f.ReadDir(maxVersionEntries + 1)
		closeErr := f.Close()
		if err != nil && err != io.EOF {
			return r, err
		}
		if closeErr != nil {
			return r, closeErr
		}
		if len(entries) > maxVersionEntries {
			return r, fmt.Errorf("%s: version directory entry limit", id)
		}
		names := map[string]bool{}
		for _, entry := range entries {
			n := entry.Name()
			if n == "active.txt" {
				continue
			}
			if strings.HasSuffix(n, ".pack.json") {
				n = strings.TrimSuffix(n, ".pack.json")
			} else if !entry.IsDir() && entry.Type()&os.ModeSymlink == 0 {
				continue
			}
			if valid(n) {
				names[n] = true
			} else {
				r.Diagnostics = append(r.Diagnostics, id+": invalid version entry")
			}
		}
		if active != "" {
			names[active] = true
		}
		ordered := make([]string, 0, len(names))
		for n := range names {
			ordered = append(ordered, n)
		}
		sort.Strings(ordered)
		folded := map[string]int{}
		for _, v := range ordered {
			folded[strings.ToLower(v)]++
		}
		for _, v := range ordered {
			if e = ctx.Err(); e != nil {
				return r, e
			}
			if len(r.Versions) >= maxTotalVersions {
				return r, fmt.Errorf("total version limit")
			}
			x := VersionInfo{ID: id, Version: v, Active: v == active, Representation: "unknown", State: "invalid"}
			if folded[strings.ToLower(v)] > 1 {
				x.Error = "case-colliding versions"
				r.Versions = append(r.Versions, x)
				continue
			}
			p, err := directoryPath(root, id, v)
			if err == nil {
				x.Representation = "directory"
				var m Manifest
				m, _, err = manifestAt(root, id, v, p)
				if err == nil {
					x.Manifest = &m
				}
			}
			if err != nil {
				x.Error = err.Error()
			} else {
				x.State = "declared_present_unverified"
			}
			r.Versions = append(r.Versions, x)
		}
	}
	return r, nil
}
