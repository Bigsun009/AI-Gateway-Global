# AI-Gateway (Global)

**Local AI model orchestration and developer tooling for Windows 10/11 x64.**

Development baseline: `0.3.15.0` (M3.15.0). This is an English localization preview, a public source preview, not a production release. Native Windows acceptance and remaining backend localization are outstanding.

AI Gateway is a personal, independently maintained engineering project. Its goal is to let external AI agents use a single local model endpoint and a controlled software development toolchain, rather than merely generating source code. The public model ID is `AI Gateway`.

## Design

| Component | Responsibility |
| --- | --- |
| Core | Deterministic request analysis, coordination, resource policy, admission and cancellation |
| Model Gateway | Model identification, runtime catalog, resource planning and model API routing |
| Agent Gateway | External agent integration, scoped MCP access and managed workspaces |
| SDK & Build Gateway | Discovery and validation of AI DevKit components and controlled tool execution |

The target workflow is: user request → external agent → Gateway model orchestration and tool access → source creation → compilation → tests → verified executable. The last part of this workflow is not yet available end to end.

## Current capabilities

- OpenAI-compatible API and SSE streaming through configured model backends, optional agent backend, and separate authenticated read-only MCP metadata.
- Stable public model alias `AI Gateway`; `gateway-chat` remains a hidden compatibility input. Passive route observations are not evidence of physical model execution.
- Windows desktop HMI built with Fairy. Five themes: Porcelain (default), Sandstone (original palette), Silver Mist, Graphite and Nordic Slate. The original icon geometry is retained.
- Local model folder registration, bounded directory scan, GGUF and `.omodel` identification, component metadata and alternative package sets. No package building, extraction or model file modification.
- Runtime registration and identity verification; registration does not qualify execution. Native managed model launch is not yet implemented.
- Preliminary, separate RAM and per-GPU VRAM budgets, manual RAM reserve, peak headroom and deterministic wave planning. Actual residency admission requires measured profiles, which are not yet produced.
- System CPU/RAM, commit, Core process memory and handles, on-demand NVML GPU/VRAM observations. Unknown and stale measurements remain explicit; model process consumption is not attributed to Core.
- Local AI DevKit catalog, component checks, scoped project access and managed file locations. External agent build/test orchestration is not yet complete.

No internal LLM is required by the Gateway's control logic. The application does not download components at startup. Target distribution is Windows x64 only; Linux is a development/test host.

## Build and test

Requirements for building (not for running the packaged Gateway): Go 1.27.4 and the retained, verified Fairy vendor tree. No automatic dependency downloads or toolchain substitution are required.

From the source root, in Windows PowerShell 5.1:

```powershell
.\build.ps1 -GoExe 'C:\SDK\Go\bin\go.exe'
```

On a Linux x64 build host with Go 1.27.4:

```sh
export GOTOOLCHAIN=local GOPROXY=off GOSUMDB=off GOWORK=off CGO_ENABLED=0
go test -mod=vendor -count=1 ./...
GOOS=windows GOARCH=amd64 go vet -mod=vendor ./...
GO_EXE=/path/to/go sh build.sh
```

The Windows target is `dist/AI Gateway.exe`. The packaged application does not require the Go SDK. Model runtime binaries and AI DevKit are separate, explicitly attached components; they are not silently installed.

## Documentation

- [Project Record](<docs/Project Record.md>)
- [Technology Stack](<docs/Technology Stack.html>)
- [AI DevKit consolidated target stack](<docs/AI DevKit. Consolidated Target Stack.html>)
- [Functional Concept](<docs/AI Gateway. Functional Concept (IBM Carbon style).html>) (target state)
- [Overall workflow diagram](<docs/Overall Workflow.png>)

- [Agent connection](<docs/Agent Connection.md>)
- [Architecture and current status](<docs/Architecture and Status.md>)
- [English edition development workflow](<docs/Parallel Development.md>)
- [Contribution guidelines](CONTRIBUTING.md)
- [Security policy](SECURITY.md)
- [Third-party notices and publication gates](THIRD_PARTY_NOTICES.md)

## Verification and roadmap

The English preview has passed Go tests on Linux x64, Windows-target Go Vet, Fairy SDK verification and Windows x64 cross-compilation. The native Windows HMI, DPI and runtime behavior have not been tested in this environment. The full English translation of backend reports, diagnostics, documentation and tooling is not complete. The five approved supporting documents are available in English. Multilingual classifier inputs and Unicode test fixtures are intentionally retained.

Next engineering priorities: qualify actual model runtimes, record measured model/runtime passports, integrate atomic resource grants and managed lifecycle, support multi-model residency and waves, then complete external-agent build/test tools and acceptance tests.

## License

License for owner-authored AI Gateway code: Apache License, Version 2.0 (SPDX: `Apache-2.0`). Existing third-party licenses and notices remain in effect. The owner confirmed rights to the imported original components; see [THIRD_PARTY_NOTICES.md](THIRD_PARTY_NOTICES.md). The license does not grant rights to third-party model weights or runtimes.

## M3.14.28 — alternative profiles and atomic memory reservations

- `resource.BuildWaves`: model order and profile preference are preserved. When the current wave cannot fit another model, the planner tries alternative profiles within that wave before opening the next one. Search is bounded to 4,096 attempts per plan. If exhausted, a valid greedy plan remains; `search_steps` and `search_limited` expose search effort. Global optimality is not guaranteed. A required model without a fitting profile prevents a partial executable plan.
- `resource.Manager.ReserveWave`: atomic logical reservation preparation for an entire wave in the existing Core resource manager, without a second controller. RAM totals, per-device VRAM, known static limits, unique model IDs in a wave, consistent totals and arithmetic bounds are checked. Rejection leaves state unchanged. Manual RAM reserve and 12% headroom are unchanged. Until physical consumption is reconciled, all outstanding leases are conservatively subtracted from available memory; resident allocations may be counted twice.
- RAM/GPU observations older than 5 seconds, future timestamps or inconsistent pools cannot authorize a reservation. Dispatch checks the original observation expiry; it is not automatically extended. Expiry never frees a running or unconfirmed task. Existing Settle / explicit quarantine recovery handles release; lease snapshots expose device-specific VRAM. A generic VRAM request cannot bypass device accounting; new generic RAM requests are blocked while a wave lease is held.
- **Implementation boundary:** verified with synthetic profiles only; the new reservation path is not yet wired to actual model loading. Core retains its previous admission policy (unknown RAM/VRAM limits fail closed), and unqualified model plans remain preliminary. Qualification passports and hardware enforcement are not fabricated. No new dependencies, processes, internal LLMs, storage formats, GUI or configuration changes.
- **Verified:** Go 1.27.4, full uncached Go test suite, Linux/Windows x64 vet, verification of all 283 Fairy files and Windows GUI cross-compilation without CGO in both editions. Race detector for `resource` and `core` in RU; the shared modified code is identical in both editions. New tests cover alternative selection, determinism, search bound, distinct GPUs, concurrent reservation, stale/forged observations, inconsistent totals, quarantine and expiry before dispatch. Native Windows execution and actual model runtime measurements were not performed.
- Next: a controlled llama.cpp probe and measured passport bound to model, runtime, configuration and hardware; then connect these qualified profiles and reservations to Core's actual execution lifecycle. Native acceptance and real Unsloth testing remain pending.

## M3.14.29 — controlled llama.cpp startup and version probe

- Local operator-only version probe for a registered Windows x64 `llama.cpp` executable. In Models and runtimes → Local runtimes, select the registered executable, choose “Probe startup and version…”, review its SHA-256 and trust the executable and its DLLs, then choose “Trust and run probe”. Stop the API first. The operation is not accessible to an external HTTP/MCP client.
- AGP carries the registration ID, confirmed SHA-256 and explicit trust confirmation. The existing pinned read-only file handle is held during the operation, and the complete binary SHA-256 is checked before and after the probe. No model path or arbitrary command-line arguments are passed. This does not authenticate the publisher or bind all dependent DLLs.
- Reuse of the existing Windows Job Object diagnostic executor: fixed `--version` argument, no shell; current tool limits (CPU 1–25%, job commit 128–2048 MiB, 1–8 processes); 20-second execution timeout followed by bounded shutdown and output collection; at most 16 KiB retained output. Fresh physical RAM must cover the selected job memory limit after the manual reserve and 12% headroom. The controlled `gateway-work/runtime-probe-*` workspace permits no more than three retained probe directories; enumeration is bounded to 4096 entries. An uncertain terminal outcome preserves the workspace and invokes the existing Core recovery protection. Job Objects are not a sandbox and do not limit VRAM, filesystem access, disk activity or networking.
- The separate canonical `gateway-state/runtime-probes.v1.json` catalog stores at most 32 historical observations, bounded to 256 KiB with a SHA-256 checksum and existing atomic persistence. Evidence is associated with the exact registration and binary fingerprint. It records the probe revision and time, status, narrowly recognized self-reported version, exit code, output truncation, duration, available observed peak job commit and applied limits. Arbitrary output is not persisted. Re-registration or a changed fingerprint invalidates old evidence; missing metrics are not fabricated. Corrupt evidence fails closed without deleting data. The original `runtimes.v1.json` schema is unchanged; older builds ignore the separate evidence file. Before rollback, finish tasks, stop Gateway and back up gateway-state.
- **Scope:** runtime qualification remains `not_tested`; model loading and inference are not authorized. No measured model RAM/VRAM footprint, GPU qualification, server launch or live multimodel residency is claimed. Next step: controlled measurement with a single actual model. No new dependencies, global services, internal LLMs or HMI theme changes.
- **Verification:** Go 1.27.4, full Linux Go tests (26 tested packages in both editions), Linux/Windows vet, 283-file Fairy SDK validation and Windows GUI x64 cross-compilation without CGO. Regression tests cover the fingerprint guard, cancellation, separate evidence persistence, version/exit handling, memory admission and AGP contract. A native Windows test executable containing a controlled child fixture was compiled, not run; real llama.cpp and the native Windows UI remain untested. Race detector did not complete within the call limit.

## M3.15.0 — default appearance and CPU model-probe preflight

- Start the next milestone series; the last version index must not exceed 20. Application version: 0.3.15.0. Porcelain is the default when no saved preference is available; the original palette is now named Sandstone. All five palettes and icon geometry are unchanged. Existing explicit selections are preserved. The historic `default` ID continues to select Sandstone and preserves rollback compatibility. No configuration or registry schema migration is required.
- The existing Core now provides deterministic ProbePreflight after model/runtime matching and complete fingerprint revalidation. The existing RuntimeMatch response carries an optional `probe_preflight` object over AGP and CLI. No additional controller, process or internal LLM is introduced, and no catalog entry is modified by this assessment.
- Narrow diagnostic reference: a GGUF / `llama-cli.exe` pair for Windows x64, matching successful historical runtime version evidence, and known F16 KV geometry. The fixed reference context is 512 tokens. Composite models, unsupported roles, unknown geometry and overflow are excluded. The executable name and metadata do not establish CLI feature support or absence of sharding. No model is executed.
- A single Core function provides the file-size-plus-KV reference for both preflight and placement planning. Compare that reference with the configured diagnostic job commit limit, then separately compare the entire job limit with available physical RAM after the manual reserve and 12% headroom. Unknown RAM is not shown as a zero measurement. The positive result `reference_fits_unqualified` is not a measured footprint, an admission grant or a guarantee of inference. The current diagnostic commit limit remains 128–2048 MiB; limits are not automatically raised. This reference omits working buffers, GPU placement, runtime overhead and actual mmap behavior.
- Verification: full Linux Go tests (26 tested packages in each edition), Linux and Windows vet, validation of 283 Fairy files and Go 1.27.4 Windows GUI x64 cross-compilation without CGO in both editions. Regression checks cover default appearance, legacy ID and palette, file identity, version evidence, unsupported metadata, overflow, unknown RAM and budget exhaustion. Native Windows GUI, actual llama.cpp inference, measured model RAM/VRAM, live multi-model residency and real Unsloth Desktop integration remain unverified.
- Next: a bounded real-model CPU trial with explicit trust, CLI feature verification, component identity and actual measurements; then model passports, execution admission and lifecycle integration. Do not equate advisory placement or preflight with permission to load models.
