# AI Gateway architecture and status — M3.15.0

AI Gateway is a local orchestrator and controlled developer tool gateway, not a model package builder or a replacement for the external chat interface. Its target platform is Windows 10/11 x64. Control logic is deterministic; it does not run LLMs for its own decisions.

## Responsibilities

```mermaid
flowchart TD
  A[External agent / chat] -->|OpenAI API / MCP| T[Gateway transport]
  T --> C[Core: policy, coordination and resource ownership]
  C --> M[Model Gateway]
  C --> G[Agent Gateway]
  C --> D[SDK and Build Gateway]
  M --> R[Model registry and runtime backends]
  G --> W[Scoped project workspace]
  D --> K[AI DevKit]
```

The diagram shows responsibilities, not separate processes. Native runtime execution and the general external-agent build path remain future implementation work. Core remains the only owner of coordination and resource grants.

## Current implementation

- Model inspection: read-only GGUF and `.omodel` analysis with bounds, cancellation, checksums and component detection; registry, candidate runtime and model identity checks. Alternative sets and common components are separated, with stable-diffusion pipelines kept intact. Scanning detects other formats without claiming complete identification.
- Runtime registry: records candidate families and native executable fingerprints. No inference qualification or managed model loading yet.
- Placement: separate host RAM and per-GPU VRAM pools, manual RAM reserve, conservative 12% physical-capacity headroom. Bounded deterministic wave planning (128 models, 32 profiles/model, 16 GPU pools) with up to 4,096 alternative-profile attempts per plan; no partial executable plan when a required profile is missing or does not fit. No actual measured profiles yet. Indicative CPU estimates are only file plus theoretical F16 KV for eligible GGUF.
- Telemetry: system CPU, RAM, commit and peak; Core CPU, working set, peak working set, private commit, peak commit and handles. GPU probing uses a controlled child mode of the same EXE and NVML, sharing a single owner before and after API restart. Host cache 1s; GPU probe cache 5s; GUI staleness 5s for host and 30s for GPU; placement GPU data max age 5s. No automatic GPU polling. No measurement of model processes yet.
- Agent API: OpenAI-compatible bridge, stable alias, separate read-only metadata MCP and current restricted project scope. Project MCP and DevKit catalog checks do not constitute a full autonomous development environment.
- HMI: Fairy, Segoe UI, original theme and four custom palettes, sidebar navigation, three contour cards, resources and settings. Native Windows visual acceptance remains pending.
- Distribution: portable Windows x64 GUI EXE, verified vendored Go dependencies, no CGO. Go 1.27.4 for builds only. No internal LLM or global drivers. User files and model packages are not modified by identification.

## Intended model execution lifecycle

Discover → identify → verify package and runtime identity → qualify with controlled trial → persist measured model/runtime/machine/profile passport → compute placement → obtain atomic resource grants from Core → load managed runtime → execute agent task → measure and update passport → confirm release or keep within safe residency policy. Unknown or stale observations must not be interpreted as authorization. Sequence models in waves if simultaneous residency is unsafe.

## Outstanding work

Native runtime qualification, measured peak memory and performance passports, integration of tested logical resource reservations into actual execution, managed model lifecycle and residency, Package Driver qualification, external agent build/test tools and end-to-end native Windows verification. Multi-model execution (main + embedding + reranker, for example) is a target, not a current guarantee. Runtime families are registered/recognized, not all executable. No migration to a different architecture is required.

## M3.14.28 resource grant preparation

`ReserveWave` extends the existing manager with atomic logical RAM and per-device VRAM reservations, validated totals, five-second observation freshness and preserved quarantine. The current native execution path does not call it; measured profiles and explicit static limits must precede integration. No physical quota or model residency is claimed.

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
