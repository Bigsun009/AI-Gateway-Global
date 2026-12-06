# AI Gateway architecture and status — M3.14.28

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
