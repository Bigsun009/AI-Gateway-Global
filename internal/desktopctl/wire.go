// Package desktopctl is the Core-owned native GUI control contract. It has no
// Fairy or Windows dependency; presentation owns only editable form drafts.
package desktopctl

import (
	"aigateway/internal/adapter"
	"aigateway/internal/agp"
	"aigateway/internal/components"
	"aigateway/internal/config"
	"aigateway/internal/core"
	"aigateway/internal/devkit"
	"aigateway/internal/diagnostics"
	"aigateway/internal/toolchain"
	"aigateway/internal/workspace"
	"fmt"
	"sort"
	"time"
)

const (
	opStatus uint32 = iota + 1
	opStart
	opStop
	opExit
	opInspect
	opRun
	opRecover
	opProjects
	opGrant
	opRevoke
	opDiscover
	opLaunch
	opSmoke
	opLoad
	opSave
	opDevKit
	opDevKitLocation
	opDevKitCheck
	opDevKitConnection
	opGPUView
	opModelDirectory
	opLocalModels
	opRegisterLocalModel
	opLocalModelPlan
	opLocalRuntimes
	opRegisterLocalRuntime
	opMatchLocalRuntime
	opConfirmOfflineModelIdle
	opProbeLocalRuntimeVersion
)

func putDevKitCheck(e *agp.Encoder, r devkit.CheckReport) {
	e.PutString(r.Root)
	e.PutBool(r.Passed)
	for _, list := range [][]devkit.Criterion{r.Criteria, r.Workflows} {
		e.PutU32(uint32(len(list)))
		for _, v := range list {
			e.PutString(v.ID)
			e.PutString(v.Status)
			e.PutString(v.Message)
		}
	}
	e.PutU32(uint32(len(r.Components)))
	for _, v := range r.Components {
		e.PutString(v.ID)
		e.PutString(v.Version)
		e.PutBool(v.Active)
		e.PutU32(uint32(v.Files))
		e.PutString(v.Issue)
	}
}

func getDevKitCheck(d *agp.Decoder) devkit.CheckReport {
	r := devkit.CheckReport{Root: d.String(devkit.LocationLimit), Passed: d.Bool()}
	for _, list := range []*[]devkit.Criterion{&r.Criteria, &r.Workflows} {
		for range d.Count(16) {
			id, status, message := d.String(64), d.String(32), d.String(devkit.CheckMessageLimit)
			*list = append(*list, devkit.Criterion{ID: id, Status: status, Message: message})
		}
	}
	for range d.Count(devkit.CheckVersionLimit) {
		v := devkit.ComponentCheck{ID: d.String(64), Version: d.String(64), Active: d.Bool(), Files: int(d.U32()), Issue: d.String(devkit.CheckMessageLimit)}
		r.Components = append(r.Components, v)
	}
	return r
}

type Status struct {
	Serial        uint64
	Running, Show bool
	State         core.State
	Health        core.TransportHealth
	Grant         core.GrantStatus
	HasGrant      bool
	Issue         string
	MCPURL        string
	Dashboard     Dashboard
}
type Form struct {
	Exists   bool
	Raw      []byte
	Keys     [4]string
	KeyIssue string
}

func putTime(e *agp.Encoder, t time.Time) { e.PutString(t.Format(time.RFC3339Nano)) }
func getTime(d *agp.Decoder) time.Time {
	t, err := time.Parse(time.RFC3339Nano, d.String(64))
	d.Require(err == nil, "invalid timestamp")
	return t
}
func putStrings(e *agp.Encoder, v []string) {
	e.PutU32(uint32(len(v)))
	for _, s := range v {
		e.PutString(s)
	}
}
func getStrings(d *agp.Decoder, n, max uint32) []string {
	r := make([]string, 0)
	for range d.Count(n) {
		r = append(r, d.String(max))
	}
	return r
}
func putFeatures(e *agp.Encoder, v map[string]bool) {
	ks := make([]string, 0, len(v))
	for k := range v {
		ks = append(ks, k)
	}
	sort.Strings(ks)
	e.PutU32(uint32(len(ks)))
	for _, k := range ks {
		e.PutString(k)
		e.PutBool(v[k])
	}
}
func getFeatures(d *agp.Decoder) map[string]bool {
	r := map[string]bool{}
	for range d.Count(32) {
		k, v := d.String(128), d.Bool()
		_, exists := r[k]
		d.Require(!exists, "duplicate capability")
		r[k] = v
	}
	return r
}
func putRuntime(e *agp.Encoder, r config.Runtime) {
	putConfig(e, r.Config)
	for _, v := range []string{r.UIKey, r.InferenceKey, r.UnslothKey, r.HermesKey} {
		e.PutString(v)
	}
}
func getRuntime(d *agp.Decoder) config.Runtime {
	return config.Runtime{Config: getConfig(d), UIKey: d.String(4096), InferenceKey: d.String(4096), UnslothKey: d.String(4096), HermesKey: d.String(4096)}
}
func checkedRuntime(r config.Runtime) (config.Runtime, error) {
	keys := map[string]string{r.UIKeyEnv: r.UIKey, r.InferenceKeyEnv: r.InferenceKey, r.Unsloth.KeyEnv: r.UnslothKey, r.Hermes.KeyEnv: r.HermesKey}
	if len(keys) != 4 {
		return config.Runtime{}, fmt.Errorf("duplicate key names")
	}
	return config.Validate(r.Config, func(k string) string { return keys[k] })
}
func putForm(e *agp.Encoder, f Form) {
	e.PutBool(f.Exists)
	e.PutBytes(f.Raw)
	for _, v := range f.Keys {
		e.PutString(v)
	}
	e.PutString(f.KeyIssue)
}
func getForm(d *agp.Decoder) Form {
	f := Form{Exists: d.Bool(), Raw: d.Bytes(65536)}
	for i := range f.Keys {
		f.Keys[i] = d.String(4096)
	}
	f.KeyIssue = d.String(32768)
	return f
}
func putProjectResult(e *agp.Encoder, v workspace.Result) {
	putSnapshot(e, v.Catalog)
	e.PutBool(v.Directory != nil)
	if v.Directory != nil {
		putDirectory(e, *v.Directory)
	}
	e.PutString(v.Text)
	e.PutString(v.Folder)
}
func getProjectResult(d *agp.Decoder) workspace.Result {
	v := workspace.Result{Catalog: getSnapshot(d)}
	if d.Bool() {
		x := getDirectory(d)
		v.Directory = &x
	}
	v.Text = d.String(16384)
	v.Folder = d.String(32768)
	return v
}

func putEndpoint(e *agp.Encoder, v config.Endpoint) {
	e.PutString(v.BaseURL)
	e.PutString(v.KeyEnv)
	e.PutString(v.Model)
}
func getEndpoint(d *agp.Decoder) config.Endpoint {
	var v config.Endpoint
	v.BaseURL = d.String(2048)
	v.KeyEnv = d.String(128)
	v.Model = d.String(512)
	return v
}
func putConfig(e *agp.Encoder, v config.Config) {
	e.PutU32(4) // private config wire schema, independent of file version
	e.PutU32(uint32(v.Version))
	e.PutString(v.Listen)
	e.PutString(v.UIKeyEnv)
	e.PutString(v.InferenceKeyEnv)
	putEndpoint(e, v.Unsloth)
	putEndpoint(e, v.Hermes)
	putStrings(e, v.InferenceModels)
	e.PutU32(uint32(v.TimeoutSeconds))
	e.PutString(v.MSYS2Root)
	e.PutString(v.ProtectedKeys)
	e.PutString(v.UnslothLaunch)
	e.PutString(v.HermesLaunch)
	e.PutBool(v.AutoLaunch)
	e.PutBool(v.ToolLimits != nil)
	if v.ToolLimits != nil {
		toolchain.PutLimits(e, *v.ToolLimits)
	}
	e.PutU32(v.HostRAMFloorMiB)
}
func getConfig(d *agp.Decoder) config.Config {
	d.Require(d.U32() == 4, "unsupported config wire schema")
	var v config.Config
	v.Version = int(d.U32())
	v.Listen = d.String(128)
	v.UIKeyEnv = d.String(128)
	v.InferenceKeyEnv = d.String(128)
	v.Unsloth = getEndpoint(d)
	v.Hermes = getEndpoint(d)
	v.InferenceModels = getStrings(d, 32, 512)
	v.TimeoutSeconds = int(d.U32())
	v.MSYS2Root = d.String(32768)
	v.ProtectedKeys = d.String(65536)
	v.UnslothLaunch = d.String(32768)
	v.HermesLaunch = d.String(32768)
	v.AutoLaunch = d.Bool()
	if d.Bool() {
		l := toolchain.GetLimits(d)
		v.ToolLimits = &l
	}
	v.HostRAMFloorMiB = d.U32()
	d.Require(v.HostRAMFloorMiB <= config.MaxHostRAMFloorMiB, "invalid host RAM floor")
	return v
}
func putState(e *agp.Encoder, v core.State) {
	e.PutBool(v.UIActive)
	e.PutBool(v.InferenceActive)
	e.PutBool(v.Uncertain)
	e.PutString(v.Reason)
	e.PutBool(v.StorageFault)
}
func getState(d *agp.Decoder) core.State {
	var v core.State
	v.UIActive = d.Bool()
	v.InferenceActive = d.Bool()
	v.Uncertain = d.Bool()
	v.Reason = d.String(32768)
	v.StorageFault = d.Bool()
	return v
}
func putPathSnapshot(e *agp.Encoder, v adapter.PathSnapshot) {
	e.PutString(v.State)
	e.PutU64(v.Observations)
	e.PutU64(v.Failures)
	e.PutU32(uint32(v.LastHTTPStatus))
	e.PutU64(uint64(v.HeaderLatencyMS))
	e.PutU64(v.ValidatedCompletions)
	e.PutU64(v.RejectedCompletions)
	e.PutU64(v.AmbiguousCompletions)
	e.PutString(v.LastCompletion)
	putTime(e, v.LastObserved)
}
func getPathSnapshot(d *agp.Decoder) adapter.PathSnapshot {
	var v adapter.PathSnapshot
	v.State = d.String(64)
	v.Observations = d.U64()
	v.Failures = d.U64()
	v.LastHTTPStatus = int(d.U32())
	v.HeaderLatencyMS = int64(d.U64())
	v.ValidatedCompletions = d.U64()
	v.RejectedCompletions = d.U64()
	v.AmbiguousCompletions = d.U64()
	v.LastCompletion = d.String(64)
	v.LastObserved = getTime(d)
	return v
}
func putTransportHealth(e *agp.Encoder, v core.TransportHealth) {
	putPathSnapshot(e, v.Unsloth)
	putPathSnapshot(e, v.Hermes)
}
func getTransportHealth(d *agp.Decoder) core.TransportHealth {
	var v core.TransportHealth
	v.Unsloth = getPathSnapshot(d)
	v.Hermes = getPathSnapshot(d)
	return v
}
func putGrantStatus(e *agp.Encoder, v core.GrantStatus) {
	e.PutString(v.ID)
	e.PutString(v.Project)
	e.PutBool(v.Writable)
	e.PutBool(v.Active)
	putTime(e, v.Expires)
	e.PutU32(uint32(v.Calls))
	e.PutU32(uint32(v.OutputBytes))
}
func getGrantStatus(d *agp.Decoder) core.GrantStatus {
	var v core.GrantStatus
	v.ID = d.String(64)
	v.Project = d.String(64)
	v.Writable = d.Bool()
	v.Active = d.Bool()
	v.Expires = getTime(d)
	v.Calls = int(d.U32())
	v.OutputBytes = int(d.U32())
	return v
}
func putStatus(e *agp.Encoder, v Status) {
	e.PutU64(v.Serial)
	e.PutBool(v.Running)
	e.PutBool(v.Show)
	putState(e, v.State)
	putTransportHealth(e, v.Health)
	putGrantStatus(e, v.Grant)
	e.PutBool(v.HasGrant)
	e.PutString(v.Issue)
	e.PutString(v.MCPURL)
	putDashboard(e, v.Dashboard)
}
func getStatus(d *agp.Decoder) Status {
	var v Status
	v.Serial = d.U64()
	v.Running = d.Bool()
	v.Show = d.Bool()
	v.State = getState(d)
	v.Health = getTransportHealth(d)
	v.Grant = getGrantStatus(d)
	v.HasGrant = d.Bool()
	v.Issue = d.String(32768)
	v.MCPURL = d.String(256)
	v.Dashboard = getDashboard(d)
	return v
}
func putCatalog(e *agp.Encoder, v core.Catalog) {
	e.PutBool(v.Available)
	e.PutString(v.Issue)
	putStrings(e, v.Models)
	putStrings(e, v.Missing)
}
func getCatalog(d *agp.Decoder) core.Catalog {
	var v core.Catalog
	v.Available = d.Bool()
	v.Issue = d.String(32768)
	v.Models = getStrings(d, 4096, 512)
	v.Missing = getStrings(d, 32, 512)
	return v
}
func putCapabilities(e *agp.Encoder, v adapter.Capabilities) {
	e.PutString(v.State)
	putFeatures(e, v.Features)
}
func getCapabilities(d *agp.Decoder) adapter.Capabilities {
	var v adapter.Capabilities
	v.State = d.String(64)
	v.Features = getFeatures(d)
	return v
}
func putHandshake(e *agp.Encoder, v core.Handshake) {
	e.PutU32(uint32(v.Version))
	putTime(e, v.ObservedAt)
	e.PutString(v.Unsloth)
	e.PutString(v.Hermes)
	e.PutString(v.HermesChat)
	e.PutBool(v.ExecutionTested)
}
func getHandshake(d *agp.Decoder) core.Handshake {
	var v core.Handshake
	v.Version = int(d.U32())
	v.ObservedAt = getTime(d)
	v.Unsloth = d.String(64)
	v.Hermes = d.String(64)
	v.HermesChat = d.String(64)
	v.ExecutionTested = d.Bool()
	return v
}
func putInspection(e *agp.Encoder, v core.Inspection) {
	putCatalog(e, v.Unsloth)
	putCatalog(e, v.Hermes)
	putCapabilities(e, v.HermesCapabilities)
	e.PutBool(v.CatalogsReady)
	putTransportHealth(e, v.Transport)
	putHandshake(e, v.Handshake)
}
func getInspection(d *agp.Decoder) core.Inspection {
	var v core.Inspection
	v.Unsloth = getCatalog(d)
	v.Hermes = getCatalog(d)
	v.HermesCapabilities = getCapabilities(d)
	v.CatalogsReady = d.Bool()
	v.Transport = getTransportHealth(d)
	v.Handshake = getHandshake(d)
	return v
}
func putRunState(e *agp.Encoder, v adapter.RunState) {
	e.PutString(v.ID)
	e.PutString(v.Status)
	e.PutBool(v.Terminal)
}
func getRunState(d *agp.Decoder) adapter.RunState {
	var v adapter.RunState
	v.ID = d.String(128)
	v.Status = d.String(64)
	v.Terminal = d.Bool()
	return v
}
func putCommand(e *agp.Encoder, v workspace.Command) {
	e.PutString(string(v.Op))
	e.PutString(v.ID)
	e.PutString(v.Name)
	e.PutString(v.Path)
}
func getCommand(d *agp.Decoder) workspace.Command {
	var v workspace.Command
	v.Op = workspace.Operation(d.String(32))
	v.ID = d.String(64)
	v.Name = d.String(1024)
	v.Path = d.String(32768)
	return v
}
func putProject(e *agp.Encoder, v workspace.Project) {
	e.PutString(v.ID)
	e.PutString(v.Name)
	e.PutString(v.Root)
}
func getProject(d *agp.Decoder) workspace.Project {
	var v workspace.Project
	v.ID = d.String(64)
	v.Name = d.String(1024)
	v.Root = d.String(32768)
	return v
}
func putSnapshot(e *agp.Encoder, v workspace.Snapshot) {
	e.PutU32(uint32(v.Version))
	e.PutString(v.Active)
	e.PutU32(uint32(len(v.Projects)))
	for _, x := range v.Projects {
		putProject(e, x)
	}
}
func getSnapshot(d *agp.Decoder) workspace.Snapshot {
	var v workspace.Snapshot
	v.Version = int(d.U32())
	v.Active = d.String(64)
	for range d.Count(128) {
		v.Projects = append(v.Projects, getProject(d))
	}
	return v
}
func putEntry(e *agp.Encoder, v workspace.Entry) { e.PutString(v.Name); e.PutString(v.Kind) }
func getEntry(d *agp.Decoder) workspace.Entry {
	var v workspace.Entry
	v.Name = d.String(32768)
	v.Kind = d.String(64)
	return v
}
func putDirectory(e *agp.Encoder, v workspace.Directory) {
	e.PutString(v.Path)
	e.PutU32(uint32(len(v.Entries)))
	for _, x := range v.Entries {
		putEntry(e, x)
	}
	e.PutBool(v.Truncated)
}
func getDirectory(d *agp.Decoder) workspace.Directory {
	var v workspace.Directory
	v.Path = d.String(32768)
	for range d.Count(200) {
		v.Entries = append(v.Entries, getEntry(d))
	}
	v.Truncated = d.Bool()
	return v
}
func putCandidate(e *agp.Encoder, v components.Candidate) {
	e.PutString(string(v.App))
	e.PutString(v.Target)
	e.PutString(v.Kind)
	e.PutString(v.Source)
	e.PutBool(v.Running)
}
func getCandidate(d *agp.Decoder) components.Candidate {
	var v components.Candidate
	v.App = components.App(d.String(32))
	v.Target = d.String(32768)
	v.Kind = d.String(64)
	v.Source = d.String(32768)
	v.Running = d.Bool()
	return v
}
func putReport(e *agp.Encoder, v components.Report) {
	e.PutU32(uint32(len(v.Candidates)))
	for _, x := range v.Candidates {
		putCandidate(e, x)
	}
	putStrings(e, v.Warnings)
}
func getReport(d *agp.Decoder) components.Report {
	var v components.Report
	for range d.Count(256) {
		v.Candidates = append(v.Candidates, getCandidate(d))
	}
	v.Warnings = getStrings(d, 256, 32768)
	return v
}
func putItem(e *agp.Encoder, v diagnostics.Item) { e.PutString(v.Path); e.PutString(v.State) }
func getItem(d *agp.Decoder) diagnostics.Item {
	var v diagnostics.Item
	v.Path = d.String(32768)
	v.State = d.String(64)
	return v
}
func putInventory(e *agp.Encoder, v diagnostics.Inventory) {
	e.PutString(v.Root)
	e.PutBool(v.Ready)
	e.PutU32(uint32(len(v.Items)))
	for _, x := range v.Items {
		putItem(e, x)
	}
}
func getInventory(d *agp.Decoder) diagnostics.Inventory {
	var v diagnostics.Inventory
	v.Root = d.String(32768)
	v.Ready = d.Bool()
	for range d.Count(32) {
		v.Items = append(v.Items, getItem(d))
	}
	return v
}

// InspectionView is deliberately a presentation projection. Core evaluates
// preparation against the complete catalogs before reducing displayed rows.
type InspectionView struct {
	Report         core.Inspection
	Inventory      diagnostics.Inventory
	InventoryIssue string
	Counts         [2]int
	Prepared       *config.Config
	PrepareIssue   string
}

func putInspectionView(e *agp.Encoder, v InspectionView) {
	putInspection(e, v.Report)
	putInventory(e, v.Inventory)
	e.PutString(v.InventoryIssue)
	for _, n := range v.Counts {
		e.PutU32(uint32(n))
	}
	e.PutBool(v.Prepared != nil)
	if v.Prepared != nil {
		putConfig(e, *v.Prepared)
	}
	e.PutString(v.PrepareIssue)
}
func getInspectionView(d *agp.Decoder) InspectionView {
	v := InspectionView{Report: getInspection(d), Inventory: getInventory(d), InventoryIssue: d.String(32768)}
	for i := range v.Counts {
		v.Counts[i] = int(d.U32())
	}
	if d.Bool() {
		c := getConfig(d)
		v.Prepared = &c
	}
	v.PrepareIssue = d.String(32768)
	return v
}
