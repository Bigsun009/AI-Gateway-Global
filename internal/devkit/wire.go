package devkit

import (
	"aigateway/internal/agp"
	"context"
	"os"
	"path/filepath"
)

func Put(e *agp.Encoder, r Report) {
	e.PutU32(r.Contract)
	e.PutString(r.DevKitVersion)
	e.PutBool(r.ExecutionEnabled)
	e.PutU32(uint32(len(r.Components)))
	for _, c := range r.Components {
		e.PutString(c.ID)
		e.PutString(c.Version)
		e.PutString(c.Kind)
		e.PutString(c.Platform)
		e.PutString(c.Entry)
		e.PutString(c.State)
	}
}
func Get(d *agp.Decoder) Report {
	r := Report{Contract: d.U32(), DevKitVersion: d.String(64), ExecutionEnabled: d.Bool(), Components: []Component{}}
	d.Require(r.Contract == Contract && valid(r.DevKitVersion) && !r.ExecutionEnabled, "unsupported DevKit contract")
	seen := map[string]bool{}
	for range d.Count(maxComponents) {
		c := Component{d.String(64), d.String(64), d.String(64), d.String(64), d.String(4096), d.String(64)}
		d.Require(valid(c.ID) && valid(c.Version) && valid(c.Kind) && c.Platform == "windows-amd64" && safeRel(c.Entry) && c.State == "declared_present_unverified" && !seen[c.ID], "invalid component record")
		seen[c.ID] = true
		r.Components = append(r.Components, c)
	}
	return r
}
func Root() (string, error) {
	p, e := os.Executable()
	if e != nil {
		return "", e
	}
	return filepath.Dir(p), nil
}

// Query reads the selected data kit inside Gateway. It does not launch a tool.
func Query(ctx context.Context) (Report, error) {
	root, err := Location()
	if err != nil {
		return Report{}, err
	}
	r, err := inventory(ctx, root)
	if err != nil {
		return r, err
	}
	registry, err := CompareRegistry(root, &r)
	if err != nil {
		return r, err
	}
	r.Registry = &registry
	return r, ctx.Err()
}
