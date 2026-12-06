package desktopctl

import (
	"aigateway/internal/agp"
	"aigateway/internal/core"
	"aigateway/internal/core/subengine/telemetry"
	"aigateway/internal/modelinspect"
	"aigateway/internal/modelregistry"
	"aigateway/internal/service"
	"context"
	"encoding/json"
	"fmt"
	"time"
)

const modelViewLimit = 900 << 10

func modelEncode(e *agp.Encoder, v any) error {
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	if len(b) > modelViewLimit {
		return fmt.Errorf("каталог превышает лимит отображения")
	}
	e.PutBytes(b)
	return nil
}
func modelDecode(d *agp.Decoder, v any) {
	err := json.Unmarshal(d.Bytes(modelViewLimit), v)
	d.Require(err == nil, "invalid local model view")
}
func (c *Client) ModelDirectory(ctx context.Context, path string) (modelinspect.DirectoryCatalog, error) {
	var r modelinspect.DirectoryCatalog
	e := c.call(ctx, opModelDirectory, func(e *agp.Encoder) { e.PutString(path) }, func(d *agp.Decoder) { modelDecode(d, &r) }, nil)
	return r, e
}
func (c *Client) LocalModels() (service.ModelCatalog, error) {
	var r service.ModelCatalog
	e := c.short(opLocalModels, nil, func(d *agp.Decoder) { modelDecode(d, &r) })
	return r, e
}
func (c *Client) RegisterLocalModel(ctx context.Context, path string, progress func(int, int, string)) (modelregistry.Entry, error) {
	var r modelregistry.Entry
	e := c.call(ctx, opRegisterLocalModel, func(e *agp.Encoder) { e.PutString(path) }, func(d *agp.Decoder) { modelDecode(d, &r) }, progress)
	return r, e
}
func (c *Client) LocalModelPlan(ids []string, contextTokens uint64) (core.ModelPlan, error) {
	var r core.ModelPlan
	e := c.short(opLocalModelPlan, func(e *agp.Encoder) {
		e.PutU64(contextTokens)
		e.PutU32(uint32(len(ids)))
		for _, id := range ids {
			e.PutString(id)
		}
	}, func(d *agp.Decoder) { modelDecode(d, &r) })
	return r, e
}
func (c *Client) LocalRuntimes() (service.RuntimeCatalog, error) {
	var r service.RuntimeCatalog
	err := c.short(opLocalRuntimes, nil, func(d *agp.Decoder) { modelDecode(d, &r) })
	return r, err
}
func (c *Client) RegisterLocalRuntime(ctx context.Context, path, family string, progress func(int, int, string)) (modelregistry.RuntimeEntry, error) {
	var r modelregistry.RuntimeEntry
	err := c.call(ctx, opRegisterLocalRuntime, func(e *agp.Encoder) { e.PutString(path); e.PutString(family) }, func(d *agp.Decoder) { modelDecode(d, &r) }, progress)
	return r, err
}
func (c *Client) MatchLocalRuntime(ctx context.Context, modelID, runtimeID string, progress func(int, int, string)) (service.RuntimeMatch, error) {
	var r service.RuntimeMatch
	err := c.call(ctx, opMatchLocalRuntime, func(e *agp.Encoder) { e.PutString(modelID); e.PutString(runtimeID) }, func(d *agp.Decoder) { modelDecode(d, &r) }, progress)
	return r, err
}
func (c *Client) ProbeLocalRuntimeVersion(ctx context.Context, runtimeID, expectedSHA string, confirmed bool, progress func(int, int, string)) (modelregistry.VersionEvidence, error) {
	var r modelregistry.VersionEvidence
	err := c.call(ctx, opProbeLocalRuntimeVersion, func(e *agp.Encoder) { e.PutString(runtimeID); e.PutString(expectedSHA); e.PutBool(confirmed) }, func(d *agp.Decoder) { modelDecode(d, &r) }, progress)
	return r, err
}
func modelProgress(progress func(int, int, string)) func(modelinspect.InspectionProgress) {
	last := time.Time{}
	sent := 0
	versionSent := false
	return func(p modelinspect.InspectionProgress) {
		if p.Phase == "runtime_version" {
			if progress != nil && !versionSent {
				versionSent = true
				progress(0, 100, p.Phase)
			}
			return
		}
		if progress == nil || p.Total <= 0 || p.Bytes < 0 || sent >= 24 || time.Since(last) < 3*time.Second {
			return
		}
		last = time.Now()
		sent++
		progress(min(100, int(100*float64(p.Bytes)/float64(p.Total))), 100, p.Phase)
	}
}
func (c *Client) ConfirmOfflineModelIdle() error { return c.short(opConfirmOfflineModelIdle, nil, nil) }
func (o *Owner) executeModel(ctx context.Context, op uint32, d *agp.Decoder, e *agp.Encoder, progress func(int, int, string)) error {
	if o.current() != nil {
		return fmt.Errorf("остановите API перед операцией с локальным каталогом")
	}
	switch op {
	case opModelDirectory:
		path := d.String(4096)
		if err := d.End(); err != nil {
			return err
		}
		r, err := service.ModelDirectory(ctx, o.path, path)
		if err != nil {
			return err
		}
		return modelEncode(e, r)
	case opLocalModels:
		if err := d.End(); err != nil {
			return err
		}
		r, err := service.ListModels(o.path)
		if err != nil {
			return err
		}
		return modelEncode(e, r)
	case opRegisterLocalModel:
		path := d.String(4096)
		if err := d.End(); err != nil {
			return err
		}
		r, err := service.RegisterModel(ctx, o.path, path, "", modelProgress(progress))
		if err != nil {
			return err
		}
		return modelEncode(e, r)
	case opLocalRuntimes:
		if err := d.End(); err != nil {
			return err
		}
		r, err := service.ListRuntimes(o.path)
		if err != nil {
			return err
		}
		return modelEncode(e, r)
	case opRegisterLocalRuntime:
		path, family := d.String(4096), d.String(64)
		if err := d.End(); err != nil {
			return err
		}
		r, err := service.RegisterRuntime(ctx, o.path, path, family, "", modelProgress(progress))
		if err != nil {
			return err
		}
		return modelEncode(e, r)
	case opMatchLocalRuntime:
		modelID, runtimeID := d.String(32), d.String(32)
		if err := d.End(); err != nil {
			return err
		}
		r, err := service.MatchRuntime(ctx, o.path, modelID, runtimeID, modelProgress(progress))
		if err != nil {
			return err
		}
		return modelEncode(e, r)
	case opProbeLocalRuntimeVersion:
		id, expectedSHA, confirmed := d.String(32), d.String(64), d.Bool()
		if err := d.End(); err != nil {
			return err
		}
		r, err := service.ProbeRuntimeVersion(ctx, o.path, id, expectedSHA, confirmed, modelProgress(progress))
		if err != nil {
			return err
		}
		return modelEncode(e, r)
	case opConfirmOfflineModelIdle:
		if err := d.End(); err != nil {
			return err
		}
		return service.ConfirmOfflineModelIdle(o.path)
	case opLocalModelPlan:
		contextTokens := d.U64()
		ids := []string{}
		for range d.Count(modelregistry.MaxModels) {
			ids = append(ids, d.String(32))
		}
		if err := d.End(); err != nil {
			return err
		}
		q, cancel := context.WithTimeout(ctx, 8*time.Second)
		gv := o.idleGPU.Sample(q)
		cancel()
		if err := ctx.Err(); err != nil {
			return err
		}
		plan, err := service.PlanLocalModelsObserved(o.path, ids, telemetry.ReadHostMemory(), gv, contextTokens)
		if err != nil {
			return err
		}
		return modelEncode(e, plan)
	}
	return fmt.Errorf("unknown model operation")
}
