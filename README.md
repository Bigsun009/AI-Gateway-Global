# AI-Gateway (Global)

Local AI model orchestration and developer tooling for Windows 10/11 x64.

An independent, maintainer-led open-source personal project. Offline-first, resource-aware and designed for external AI agents.

> **Project status:** development preview, milestone M3.14.27 (0.3.14.27). This repository currently contains the public project documentation. Source publication is pending completion of English localization, source provenance and redistribution review. No executable release is available here yet.

## Purpose

AI Gateway aims to give an external AI agent a single local model endpoint and access to a controlled development toolchain, so the agent can produce and test executable software rather than only generate source code.

- Connect local model directories and identify GGUF and OModel packages without modifying the original files.
- Select suitable models and runtimes for agent tasks; plan RAM and per-device VRAM independently.
- Support multiple specialized models, including a main model, embeddings and reranking, subject to measured resource availability.
- Expose a stable OpenAI-compatible model ID, `AI Gateway`, and scoped MCP tools.
- Connect local SDKs, compilers and testing tools through AI DevKit.
- Keep the Gateway's own control logic deterministic; no internal LLM is required.

## Architecture

| Component | Responsibility |
| --- | --- |
| Core | Request analysis, coordination, resource policy, admission and cancellation |
| Model Gateway | Model identification, runtime catalog, resource planning and API routing |
| Agent Gateway | External agent integration, scoped MCP access and managed workspaces |
| SDK & Build Gateway | Toolchain discovery, validation and controlled execution |

The intended workflow is: user request → external agent → Gateway model orchestration and tool access → source creation → compilation → tests → verified executable.

The desktop application targets Windows 10/11 x64. Linux is a development and cross-compilation host, not a supported desktop distribution.

## Development status

The M3.14.27 development baseline contains model API routing and streaming, local model inspection, runtime registration, preliminary resource budgeting, deterministic placement planning, system telemetry, and a Fairy-based desktop HMI with five themes.

Native runtime qualification, measured model passports, managed model lifecycle, simultaneous model residency and end-to-end external-agent build/test orchestration remain in development. A recognized runtime family or an estimated memory budget does not establish that a model can actually be executed.

The English preview has undergone Go tests and Windows cross-compilation; native Windows and real-agent acceptance remain pending. The complete English source and build instructions will be published after review.

## Documentation

- [Architecture and development status](docs/ARCHITECTURE.md)
- [Roadmap](docs/ROADMAP.md)
- [Contribution guidelines](CONTRIBUTING.md)
- [Security policy](SECURITY.md)
- [Third-party notices](THIRD_PARTY_NOTICES.md)

## License

[Apache License 2.0](LICENSE) applies to material published here under that license. Separately licensed dependencies and model runtimes retain their own terms. No model weights, user packages, private settings or private development history are included.

This is an independently maintained personal project, not an official product of any third-party model, runtime or agent provider.
