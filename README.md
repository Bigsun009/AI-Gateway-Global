# AI-Gateway (Global)

**Local AI model orchestration and developer tooling for Windows 10/11 x64.**

Development baseline: `0.3.14.27` (M3.14.27). This is an English localization preview, a public source preview, not a production release. Native Windows acceptance and remaining backend localization are outstanding.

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
- Windows desktop HMI built with Fairy. Five themes: original Default, Porcelain, Silver Mist, Graphite and Nordic Slate. The original icon geometry is retained.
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
