# Architecture and development status

Baseline: M3.15.0. The full source snapshot is published as an English localization preview; native Windows acceptance remains outstanding.

AI-Gateway (Global) is intended to orchestrate local models and provide controlled development tools to external agents. It is not a model package builder, nor a replacement for the external chat interface.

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

These blocks describe functional responsibilities, not separate processes.

## Design constraints

- Windows 10/11 x64 desktop target, Go-based Core, deterministic control logic and no internal LLM.
- Read-only model inspection and user-controlled directories.
- Separate RAM and per-device VRAM budgets; explicit manual reserves and bounded scheduling.
- Unknown or stale telemetry does not authorize loading.
- Stable API identity: `AI Gateway`.
- Controlled tool execution, scoped workspace access and safe cancellation.
- No global drivers or unrequested startup downloads.

## Implemented in the development baseline

The baseline includes OpenAI-compatible routing and streaming, runtime registration, GGUF and OModel inspection, alternative package component analysis, preliminary RAM/VRAM budgeting, deterministic wave planning, system and Core process telemetry, and a desktop HMI with five themes.

M3.14.28 adds bounded alternative-profile search within each wave and tested atomic logical RAM/per-device VRAM reservation preparation in the existing resource manager. The new reservation path is not yet connected to actual model loading; measured profiles and explicit limits are required. No physical quota or live residency is claimed.

Runtime registration is not native execution qualification. Model process consumption must not be attributed to Core. Native Windows acceptance and real multi-model execution remain outstanding.

## Intended execution lifecycle

Discover → identify → verify package and runtime identity → qualify through controlled trials → record measured model/runtime profiles → plan placement → obtain Core resource grants → load a managed runtime → execute the agent task → measure and update the profile → retain or release resources under a safe policy.

If a complete model set cannot fit safely, schedule sequential waves with confirmed resource release between them.

For the detailed engineering record, see [Project Record](<Project Record.md>) and [Technology Stack](<Technology Stack.html>).

M3.14.29 adds an operator-only, bounded llama.cpp version probe through the existing offline model admission path and Windows Job Object executor. Historical evidence is recorded separately from runtime registration. No model-loading authorization is derived from the probe. Native execution acceptance remains outstanding.

The existing Core also provides advisory CPU probe preflight for a freshly matched GGUF/llama-cli pair, using the same metadata reference as the placement planner. It does not start a process, record measured model footprints or issue a resource grant.
