# AI Gateway — consolidated project record

**Normative record · 0.3.15.0 · December 6, 2026**

**Current milestone M3.15.0:** the original source, Windows x64 EXE and supporting documentation are aligned. Historical results below are supplemented by the latest checks at the end of this record. Native Windows acceptance is outstanding. See [Agent Connection](<Agent Connection.md>). The Global edition is a separate English localization preview; its cross-compilation is not native acceptance.

AI Gateway connects a user client, local model runtime, external agent runtime and development tools. Core decides whether work may start, which route and permissions apply, and what evidence establishes completion. DevKit provides tools, component versions and stack recommendations. The owner selects projects, connections and permissions.

| Parameter | Current value |
|---|---|
| AI Gateway | 0.3.15.0 |
| AI DevKit | 0.6.0 P03, P03-R1 registry |
| Distribution target | Windows 10/11 x64 |
| Gateway status | Windows x64 build, full Linux Go tests and Linux/Windows vet passed on the development stand; native HMI, actual local runtimes and Unsloth not verified. |
| DevKit status | Static inspection of the full package passed; native SDK execution not tested in this milestone. |
| End-to-end partner workflow | Tested with simulators; real Unsloth Desktop and Hermes on Windows require a separate run. |

**Implemented** means the mechanism exists in code. **Stand-tested** means the specified scenario passed in the stated environment. **Requires verification** marks the limit of current evidence. Open decisions are in Section 15.

| Section | Contents |
|---|---|
| 01 | Capabilities |
| 02 | Manifest and decisions |
| 03 | Architecture and component responsibilities |
| 04 | Operating model: tasks, admission and resources |
| 05 | Request lifecycle and completion |
| 06 | External protocols and contracts |
| 07 | Agent session and authorization scope |
| 08 | Workspaces and data integrity |
| 09 | Models, runtimes and recommendations |
| 10 | DevKit suitability checks |
| 11 | Main process, panel and failures |
| 12 | Operation: installation, verification and recovery |
| 13 | Distribution, reproducibility and evidence |
| 14 | Limits and glossary |
| 15 | Milestones, open questions and acceptance criteria |

## 01 · Capabilities

| Capability | Contract and status |
|---|---|
| Model request | `AI Gateway` calls a configured local model runtime. Chat Completions, a separate inference route and a restricted Responses API passed stand tests. |
| Agent task | `gateway-hermes` calls an agent runtime. Callback inference can be tied to a task and sequence number; binding passed stand tests. |
| Project work | Gateway grants temporary MCP access to a selected project and dedicated results directory. Reading, new-file writes and revocation were tested with a test agent. |
| Tool access | Common MCP provides DevKit information and file verification. DevKit stdio and local MCP servers can be accessed through the Gateway client. |
| DevKit inventory and validation | Panel and CLI display component versions, verify files and static prerequisites for Go builds and TypeScript checks. The complete 25-component package was checked. |
| Models and resources | Gateway reads GGUF and `.omodel` metadata, maintains local model/runtime registries and displays available resource observations. Execution of a specific file, runtime and machine requires evidence. |

## 02 · Manifest and decisions

**Purpose.** One controlled entry point for models, agents and development tools. Tasks remain bound to the selected project and permissions regardless of the client or runtime.

**Priorities.** State and file integrity, permission boundaries, predictable recovery and integration usability. Performance is evaluated within these limits.

1. Windows x64 is the distribution target; Linux is a development, cross-build and reproducible test host.
2. The main process owns Core, task state and admission. The panel sends owner commands through AGP.
3. Model Gateway, Agent Gateway and SDK & Build Gateway are the three domains; Core establishes their common policies.
4. In the baseline, the user explicitly selects the model or agent route; request analysis and stack recommendations provide advice.
5. Explicit owner instructions and approved project decisions override recommendations. Architecture changes require a separate decision.
6. Model requests, agent tasks and file access have distinct permissions. Write permission is issued separately for the selected workspace.
7. Persist intent before sending an external operation. Hold protective state after an uncertain result until recovery is confirmed.
8. The agent obtains tools through a Gateway MCP entry point; grouping is logical, not an additional service. Trusted children use binary AGP. The later read-only metadata MCP has separate credentials.
9. DevKit is separately distributed and versioned, with its own manifests. Gateway attaches, verifies and starts SDKs. Core is built in Go with the verified `vendor/` tree.
10. Readiness is evidence-based: compilation proves buildability, a stand proves its specific scenario, and native execution proves behavior on the target platform.

Contract violations include retrying an uncertain task, writing outside a grant, delivering an unverified result, extending permissions based on advice, and claiming native readiness from cross-compilation alone. Describe implemented behavior from code and tests, label unknowns and proposals, and record decisions only after approval.

## 03 · Architecture and component responsibilities

**Target Model Gateway decomposition.** The approved Overall Workflow.png diagram supplements the operational transport diagram below. Core remains the single owner of decisions and resources. The model management subsystem comprises Model Inspector, Model Registry, Resource Budget, Runtime Qualifier, Model Balancer, Relay Planner, Runtime Controller and Package Reader. The user's model directory is read without altering the original GGUF and `.omodel` files. Model executors include LLM, embedding, reranker, Vision, Audio and other qualified families. The current implementation includes identification, registries, separate memory budgeting, wave planning, logical reservations, a controlled runtime version probe and advisory CPU model-pair preflight. Measured model passports, inference admission, loading/unloading and direct runtime access to package components remain unqualified. AI DevKit and the agent domain remain part of the overall architecture.

```text
Windows panel ── AGP ──► Main Gateway process / Core
                                     │
OpenAI-compatible client ── HTTP /v1 ► admission, task state and resources
                                     │
                ┌────────────────────┼────────────────────────┐
                ▼                    ▼                        ▼
          Model Gateway         Agent Gateway           SDK & Build Gateway
                │                    │                        │
           Model runtime        Agent runtime            DevKit and profiles
                ▲                    │                  inventory in Gateway
                └── callback ────────┘                     MCP stdio
                    inference        │
                                /mcp ▼
                            Project and results
```

| Component | Responsibility | Inputs |
|---|---|---|
| Core | Admission, state, cancellation, agent session binding, project grants, resource accounting | Normalized request and adapter observations |
| Model Gateway | Calls the selected model runtime and validates responses | Authorized model ID, parameters, cancellation scope |
| Agent Gateway | Calls external agent and ties work to callback inference and workspace | Admitted task, temporary permissions and agent response |
| SDK & Build Gateway | SDK inventory, profile selection, tool access | Component list, version manifests, owner intent |
| AI DevKit | SDKs, libraries, manifests and development profiles | Selected directory |
| Panel | State display and owner commands | Verified snapshots, diagnostics and action status |

Gateway reads DevKit manifests and sends inventory results to the panel via AGP. For MCP it launches its own `devkit mcp` mode. Builds are available through separate modes with an explicitly selected project; unified build scheduling is an open task in Section 15.

## 04 · Operating model: tasks, admission and resources

A request becomes a task after admission. The JSON input describes the action. Core associates it with a domain, task, deadline and available resources. Bound callbacks retain the parent task ID.

Known busy state ends when work completes; uncertainty means an external operation may have started but Gateway has insufficient evidence of the outcome. A new start must wait for owner verification in that state.

Admission and cancellation operate locally. Admission reserves permission to execute a specific operation. Cancellation interrupts local waiting and associated local work. Actual partner termination requires separate evidence.

Resource observation and admission are different stages. CPU, RAM and available GPU observations describe measured state. A configured RAM threshold may refuse a direct model request before dispatch. GPU observation alone cannot establish that a model will load or run at the required speed.

Request analysis extracts task signals and explicit instructions. Core binds them to task context and DevKit proposes profiles. The result remains advisory until an owner decision.

## 05 · Request lifecycle and completion

1. Receive: transport validates the route, key, size, allowed parameters and agent-session proof where applicable.
2. Admit: Core checks protective state, busy state, model and resource limits. A direct model request may use `X-Gateway-Queue: 1` for FIFO admission: at most four waiters, up to 30 seconds.
3. Persist intent: a running server records state before external dispatch. A persistence failure blocks dispatch.
4. Execute: adapter calls the selected runtime. Agent start and callback inference are outside the direct-model FIFO.
5. Verify and finish: Core confirms a terminal response or explicit refusal. Disconnection after possible dispatch or ambiguous outcome retains protective state and blocks repeat work until recovery.

| Observation | Action |
|---|---|
| `429`, not admitted | Wait for resources; direct-model clients can explicitly opt into the queue. |
| `503`, no dispatch | Check the stated file, RAM or connection issue; retry only after resolution. |
| `409`, uncertain state | Verify the external task before confirming recovery. |
| Timeout/disconnection/failure after possible dispatch | Check partner logs or known Run ID. |
| Local cancellation | Check task status and verify actual partner completion. |

Protective state remains until recovery confirmation can be safely recorded. Only the owner confirms recovery after external operations are known to have ended.

## 06 · External protocols and contracts

| Boundary | Contract |
|---|---|
| `GET /v1/models` | Available aliases based on enabled providers |
| `POST /v1/chat/completions` | Explicit alias `AI Gateway` or `gateway-hermes`; route-specific field normalization |
| `POST /v1/responses` | `AI Gateway` bridge, requires `store: false`; client supplies context; validates declared function calls and results |
| `/inference/v1` | Separate inference key and allowed model IDs; strict mode uses the callback route |
| `POST /callback/v1/chat/completions` | Strict callback with token and next sequence number |
| `/v1/gateway/*` | Passive snapshots of state, resources, capabilities and projects, plus explicit owner operations such as cancellation and recovery |
| `POST /mcp` | Inbound workspace and attached DevKit MCP |
| Outbound MCP | Streamable HTTP on a specified loopback IP, or stdio for DevKit; owner requests catalog and one named action |
| Internal AGP | Versioned binary protocol with bounded frames; panel session authenticated at child launch |

The agent lists tools with `tools/list` and calls with `tools/call` on `/mcp`. Gateway supplies names, purposes and argument schemas. Each action is checked against task permissions; read-only grants expose only reading and verification.

| DevKit tool | Action |
|---|---|
| `devkit_inventory` | Components, version and catalog revision |
| `devkit_component` | Information and relative paths by component ID |
| `devkit_verify` | Compare selected active component files with manifest |

After changing the attached directory, the next request uses the new set. Selectors and package manifests determine active versions. `DevKit.catalog.json` adds human-readable names, purposes and variants; older sets are read from version manifests.

`/v1/gateway/capabilities` reports route capabilities and observed provider state. A specific runtime's qualification requires a separate run. SSE streams are checked against the route and required terminal event.

## 07 · Agent session and authorization scope

**Strict binding.** The owner can issue one pending ticket via `POST /v1/gateway/agent-ticket`. The start token lasts five minutes. After successful start, callback authorization lasts up to 30 minutes and 64 sequential calls. Use `X-Gateway-Agent-Ticket` for start, `X-Gateway-Callback-Token` and `X-Gateway-Callback-Sequence` for callbacks. The controlling client explicitly passes permissions to the partner.

**File grant.** The owner selects project and read-only or read-plus-create-results mode. A grant is activated for an admitted agent task and revoked on completion, cancellation, expiry or relevant state change. An API key alone gives no write rights.

**Proof isolation.** A sequence number is consumed on callback admission. Expired tokens, wrong sequence and ended parent tasks block callbacks. Gateway task IDs and partner Run IDs are distinct accounting systems; their correlation requires integration evidence.

**Cancellation.** Gateway stops local waiting, cancels associated callbacks and revokes grants. External execution ends only on a verified response or separate partner check.

## 08 · Workspaces and data integrity

Register a project and select a managed root in **Projects**. Files are organized by ID:

```text
<managed root>/Projects/<project ID>/
├── Attachments/<attachment ID>/<filename>
└── Results/gateway-<grant ID>/<result name>
```

| Action | Rule |
|---|---|
| `workspace_info` | Storage mode and result directory for current grant |
| `list_files` | Visible files within granted scope; `@managed` exposes attachments and results |
| `read_text` | Regular UTF-8 file, relative path, at most 16 KiB |
| `write_result` | New text result, at most 64 KiB, one name; duplicate names rejected |
| Manual import | Copy selected local file up to 64 MiB into attachments |
| Root change | Revoke old grant; inaccessible configured root stops file operations |

For managed attachments and results, use staged writing, independent reread and CRC32C/BLAKE3 verification before publishing a new name through a hard link. The original project remains an independent tree. External agent actions outside Gateway MCP are governed by that agent and OS, not this grant mechanism.

## 09 · Models, runtimes and recommendations

The CLI inspects local GGUF and `.omodel` structures and calculates fingerprints. The registry stores user-selected entries and observations; rechecking compares content with the recorded fingerprint.

Runtimes are separately registered by family and local executable. Model/runtime matching checks identity and declared family. Loading compatibility, memory usage and response quality require actual machine-specific tests.

P03-R1 lists target components and profiles. DevKit distinguishes the target from the observed local package. `stack_task_context` carries engineering context; `stack_recommendations` proposes profiles. Installation, SDK activation and project changes require owner action.

See [AI DevKit consolidated target stack](<AI DevKit. Consolidated Target Stack.html>) for development tools and [Technology Stack](<Technology Stack.html>) for the Gateway implementation.

## 10 · DevKit suitability checks

Gateway searches for an extracted `DevKit` directory one level above the directory containing `AI Gateway.exe`. The owner may choose a different directory in the tools/AI DevKit section. The catalog is checked before saving `devkit-location.txt`; selecting either DevKit or its parent is allowed. A failed new attachment retains the previous set. The panel displays the path and agent access state.

`devkit-check` and the panel's DevKit check read the extracted distribution without running the tools.

| Criterion | Passing condition |
|---|---|
| Manifest and platform | Accessible catalog, supported `DevKit.json` schema/version and Windows x64 target |
| SDK ownership | Commands run through `AI Gateway.exe`; a legacy `AI DevKit.exe` is a warning |
| Catalog and active set | Selectors readable; declared active components present; replacement or addition is reported as a warning |
| Versions and files | Exact file set and SHA-256 checked for each discovered version, including inactive versions; executable headers checked |
| Task suitability | Verified active Go SDK entry point for Go builds; verified active Node.js and TypeScript for type checks |

Corruption reports name the criterion or component version. CLI prints JSON and returns 1 for failed/interrupted checks. Subsequent file changes require new verification. Publisher authenticity and native execution are separate checks.

Inventory and advice are published through `devkit mcp`. Go builds, TypeScript checks and static site packaging are separate modes with explicitly selected projects. Static validation alone grants no execution authority.

## 11 · Main process, panel and failures

| Part | State owner | Failure behavior |
|---|---|---|
| HTTP server and Core | Main process | Stop admitting new requests on shutdown; reconcile local state as far as possible |
| Journal and workspace | Core and storage controllers | Mandatory persistence failure blocks action and records cause |
| Panel and tray | Managed GUI child | Core access remains through AGP; disconnecting GUI does not stop API |
| Partner runtime | External process | Show observed state and verifiable signals; uncertain result enters recovery |
| DevKit | Attached directory, processed by Gateway | Missing, unreadable or incompatible manifests are reported; validation never silently repairs a package |

Overview shows API and admission; Settings controls endpoints and keys; Diagnostics shows provider availability and resource observations; AI DevKit shows attachment, components and agent access; Projects controls project access.

Desktop configuration keys are protected by Windows DPAPI for the current user. CLI uses configured environment variables where supported. The execution journal serves state and recovery; requests and keys must not be copied into support reports or logs.

Opening the panel without API or reading empty catalogs does not create `gateway-state`. The state directory is needed for API locking and admission journal and for saved projects/models/runtimes. A clean v2 setup does not require a v1 journal backup. `gateway.cfg` is written when saving settings; `devkit-location.txt` when choosing a folder; `gateway-startup.log` on launch failure. Build distribution includes `Licenses`.

Windows GUI processes receive the user profile and an existing temporary directory. The source of a previously observed `NVIDIA Corporation` directory must be confirmed by native file-operation tracing, not assumed.

## 12 · Operation: installation, verification and recovery

Use sibling directories:

```text
Working directory/
├── AI Gateway/
│   ├── AI Gateway.exe
│   └── Licenses/
└── DevKit/
    ├── DevKit.json
    └── SDK/
```

For DevKit on another drive use **AI DevKit → Attach folder** in the panel. CLI: `devkit-location ABSOLUTE_PATH`; `devkit-status` displays attachment and directory; `devkit-check` validates files.

Start Gateway API, select a project and grant access in **Projects**. In the agent MCP client enter the active API address with `/mcp` and issued token (`Authorization: Bearer <token>`). List tools with `tools/list` and call after task start. Compiler execution remains governed by explicit owner modes.

On first start set real local addresses, keys and provider IDs in Settings. `gateway.example.cfg` contains placeholders. v2 permits disabling a provider. Check connections in Diagnostics before the first task. See the [agent guide](<Agent Connection.md>) for the latest GUI connection and model-catalog steps.

PowerShell verification:

```powershell
$p = Start-Process -FilePath '.\AI Gateway.exe' -ArgumentList 'devkit-check' -Wait -PassThru
$p.ExitCode
```

Manual DevKit MCP: `mcp-client list devkit` and `mcp-client call devkit NAME ARGUMENTS.json`. For external MCP clients use the configuration from `AI Gateway.exe devkit mcp-config`, targeting `AI Gateway.exe devkit mcp`. For Streamable HTTP substitute a loopback-IP URL for `devkit`; pass its token through `AI_GATEWAY_MCP_TOKEN`.

For recovery, verify completion in model and agent runtimes; query a known Run ID when available. Confirm recovery only after external checks. On journal failure retain diagnostics and check state-directory access.

Before update/rollback, finish tasks, exit normally and back up the EXE, `gateway.cfg`, `gateway-state` and `devkit-location.txt` if present. Use compatible state formats and DevKit layout. v2-to-v1 journal rollback uses `rollback-checkpoint … --confirmed-idle` only under its checked conditions.

For an already extracted legacy DevKit retain SDK directories and manifests. A legacy `AI DevKit.exe` can be moved outside the set; `devkit-deploy` verifies the old EXE checksum and excludes it from a new deployment.

The historical P03 multi-volume distribution uses 17 parts and `SHA256.txt`. Open `.001` with a ZIP/Zstandard-compatible archiver, or concatenate volumes in numerical order and verify the assembled ZIP. Manual deployment is supported, or place the verified archive in Gateway's parent as `AI-DevKit-0.6.0-Full.zip` and run `devkit-deploy SHA256`.

```powershell
$parts = 1..17 | ForEach-Object { 'AI-DevKit-0.6.0-P03.zip.{0:D3}' -f $_ }
foreach ($part in $parts) {
    if (!(Test-Path -LiteralPath $part -PathType Leaf)) { throw "Missing volume $part" }
}
$out = [IO.File]::Open((Join-Path $PWD 'AI-DevKit-0.6.0-P03.zip'), [IO.FileMode]::CreateNew)
try {
    foreach ($part in $parts) {
        $in = [IO.File]::OpenRead((Join-Path $PWD $part))
        try { $in.CopyTo($out) } finally { $in.Dispose() }
    }
} finally { $out.Dispose() }
(Get-FileHash -LiteralPath 'AI-DevKit-0.6.0-P03.zip' -Algorithm SHA256).Hash
```

## 13 · Distribution, reproducibility and evidence

| Historical distribution record (M3.14.20) | Contents |
|---|---|
| Gateway | Full source, then-three supporting documents, and Windows x64 build in separate ZIPs (later expanded to five documents) |
| DevKit | 17 volumes, first 16 at 128 MiB; assembled ZIP 2,220,391,496 bytes |
| SHA-256 of historical `AI Gateway.exe` | `9d5f67dcf718348efcfd28c2e9d3e3d986e1d07730c070673a811b5b8fc418e1` |
| SHA-256 of assembled `AI-DevKit-0.6.0-P03.zip` | `98ed324368ef32d64722f7a5e528ac8cbe8814c38791df9afb90c28511fb22ea` |

Build with Go 1.27.4. `build.cmd` on Windows or `sh ./build.sh` on Linux; later `build.ps1` provides offline Windows tests, build and packaging. The standard build verifies the pinned 283-file vendor tree and creates an EXE in `dist/`. Rebuilding 0.3.14.20 from its archive produced an identical EXE. The historical hash above is not a Global build hash.

| Evidence | What it establishes | Reproduction |
|---|---|---|
| Go tests, race detector and vet | Tested branches, contracts and detectable races | `go test -mod=vendor -race ./...`, `go vet -mod=vendor ./...` |
| Gateway process stand | Local HTTP, model/agent routing with simulators, callback binding and recovery | `tools/process_stand.py` |
| MCP client stand | Catalog, manual calls and local MCP failure handling | `tools/mcp_client_process_stand.py` |
| DevKit checks | Deployment, 25 components/50,392 files against manifests, compatibility, tampering detection and panel reporting | `devkit-check`, `internal/devkit/qualification_test.go`, `internal/desktopctl` tests |
| DevKit process stand | Inventory, MCP, mode selection and static-site packaging | `tools/devkit_process_stand.py` |
| Multi-volume integrity | Reassembled ZIP matches verified distribution | Assembled SHA-256 and per-volume hashes |
| Windows cross-build | Reproducible executable compilation | `build.sh`, EXE hash |

Native GUI, Windows SDK execution and real Unsloth Desktop/Hermes two-channel integration remain to be tested on Windows.

## 14 · Limits and glossary

| Limit (0.3.14.20 baseline) | Value |
|---|---|
| Main HTTP request body | 2 MiB |
| Provider response body | 16 MiB |
| Single AGP payload | 1 MiB |
| Direct-model FIFO | Four waiters, 30 seconds |
| Task MCP | Grant up to 30 minutes, 64 calls, 1 MiB total text results; DevKit call up to 30 seconds |
| Managed import | 64 MiB per file |
| Outbound MCP | 20 seconds, catalog up to 256 tools |

OpenAI-compatible routes implement their stated fields and bounds; exact client compatibility depends on version and route. Direct, agent and bound callback admission differ. Automatic route selection and automatic execution of model-proposed MCP calls are outside the baseline. File authority covers Gateway MCP, not direct filesystem access by external processes. DevKit includes active components of its selected distribution; additional registry targets require separate availability checks. A checksum proves identity against a manifest, not runtime readiness or publisher trust.

| Term | Meaning |
|---|---|
| Core | Admission and state-transition owner |
| Model / Agent / SDK & Build Gateway | Three domains of one system |
| Task Context | Admitted route, deadline, IDs and bindings |
| Grant | Scoped permission for active workspace operations |
| Ticket | One-time start authorization and separate callback token |
| Checkpoint / journal | Persisted state identifying unfinished or ambiguous execution |
| Lease | Resource accounting for a task or protective hold until recovery |
| AGP | Authenticated binary protocol with trusted children |
| MCP | JSON-RPC discovery and tool calls |
| Workspace | Selected project and authorized read/write scope |
| Managed root | Directory for imported attachments and results |
| P03-R1 | Target stack registry revision |

## 15 · Milestones, open questions and acceptance criteria

| Stage | Completion evidence | Status |
|---|---|---|
| Local model/agent routing | Both routes, bounds and errors | Simulators passed |
| Controlled callback and recovery | Parent binding, repeated sequence rejection, uncertain-outcome refusal and recovery | Stand-tested |
| Managed storage/outbound MCP | Temporary project, scoped result, revocation and manual local-tool call | Linux stands passed |
| DevKit selection/static validation | External directory, inventory, 25-component verification, tampering errors | Stand and cross-build passed |
| Native Gateway and DevKit | Windows panel, attach and verify DevKit, agreed trial actions | Pending |
| Unsloth Desktop/Gateway/Hermes end-to-end | Real request, callback, authorized MCP action and grant closure | Pending |

Open questions: exact Unsloth version support for a custom OpenAI endpoint and alias selection; transfer of temporary strict callback and MCP authorization to Hermes; which actual model/runtime combinations fit the target PC and their measured memory budget; which Windows DevKit operations to qualify first and integrate into unified scheduling.

Nearest acceptance: on Windows x64 verify the panel and DevKit folder selection, then run `devkit-check`. Use a separate test project containing known text for an end-to-end request, authorized MCP read and new result; verify text, destination and grant revocation. Record component versions and results here.

## Milestone M3.14.21 — agent connection and metadata

External agents can learn where Core routes a request without taking over model runtimes. Distinguish configured target ID, observed execution evidence and unknown physical runtime. Preserve stable aliases; bind route metadata to a specific HTTP response; read-only MCP returns public route configuration, not other requests' history.

- New GUI v2 profile with optional Hermes and no preconfigured executor; Connection page with copyable fields and deliberate key reveal. v1-to-v2 migration does not silently change addresses or keys.
- Separate metadata MCP: HMAC-derived key, loopback, existing size/concurrency bounds, read-only. Project MCP scope remains distinct.
- Managed runtime lifecycle, verified file binding, third-party GUI telemetry and a separate external-agent work grant remained open.
- Formatting, isolated key separation and config tests on a compatible temporary Go 1.23.2 copy passed. Full build/integration was blocked by the required Go 1.27.4 and `os.Root`; no SDK or security workaround was introduced.

## Milestone M3.14.22 — public model ID and build restoration

- Exact public ID `AI Gateway`; hidden input alias `gateway-chat` retained only for old `/v1` clients. Hermes profile unchanged. Public/legacy/agent IDs reserved and disallowed as physical model IDs.
- Preserve executor `model` in Chat Completions JSON/SSE; Responses and route metadata use the public ID. No manual configuration changes needed solely for renaming.
- Route role, catalog observation state/time and execution qualification added using Core's existing 60-second observation TTL. No new queries/background jobs or loaded-runtime guarantees.
- Connection page displays exact ID, configured-target status and passive backend API check. Real Unsloth GUI connection and metadata display still require native verification.
- Regression tests for migration, reserved IDs, Responses and metadata TTL added. Config/canonical tests passed on a temporary Go 1.23.2 copy; target go.mod unchanged. SDK check verified 283 files. Initial full build blocked by Go 1.27.4 availability and DNS; Core/Transport and Windows GUI tests incomplete at that stage.
- `build.ps1` for Windows PowerShell 5.1: local Go 1.27.4 x64, vendor validation, tests/vet, build packaging with licenses and SHA256. Native execution of this script was not tested.
- Source, successful Build only, and the five approved support documents form the distribution. Never substitute an old EXE for a new milestone.
- Build stand restored using only a Go 1.27.4 Linux x64 toolchain supplied separately; Gateway source and vendor preserved. Full Linux `go test -mod=vendor -count=1 ./...`, Linux/Windows vet and `tools/process_stand.py` with actual Linux test binary and simulated executors passed. The catalog publishes `AI Gateway`.
- Windows x64 PE32+ GUI EXE built without CGO. Distribution is only for Windows 10/11 x64; Linux remains a test/cross-build host. Native DPAPI, HMI, Unsloth and Windows packaging still need verification. External ZIP names use ASCII and dots; internal names and approved documents are retained in the Russian edition.
- Next: independently managed runtime qualification, measured physical model evidence and controlled external-agent DevKit MCP without weakening isolation.

## Milestone M3.14.23 — GUI themes and explicit model selection

- Historical palette step: four IBM Carbon palettes (White, Gray 10, Gray 90, Gray 100) and original Default. See https://www.carbondesignsystem.com/building-blocks/foundations/color/overview. Adapted colors only, not Carbon web components. Superseded by M3.14.24.
- Central roles in `internal/desktop/theme.go` cover windows, surfaces, text, navigation, fields, selection and focus. Original icon geometry, size and original 32×32 colors retained. Window/tray colors change with theme; old owned HICON handles released.
- `appearance.v1` is a bounded local preference, atomically saved with `durable.ReplaceFile`; no changes to gateway.cfg, DPAPI, Core or running tasks. Unknown/read error uses Default and a message in Appearance.
- Diagnostics can select a declared backend ID while Gateway is stopped, provided the endpoint/key fingerprint matches and ID is in the checked catalog. Reserved IDs forbidden. Preserve prior allowed IDs; cap at 32; remove placeholder; require explicit Save.
- Linux tests, Linux/Windows vet, Windows desktop test compilation, GUI EXE cross-build without CGO, color contrast (key pairs at least 4.5:1), icon geometry, persistence/error and ID selection tests passed. SDK verified 283 files. Native Windows 10/11 caption/scaling/tray and real Unsloth pending.
- Acceptance: switch all five themes while Gateway runs, check controls/icons/minimize/restore/restart, return to Default. Refresh catalog, choose ID, save/start and see `AI Gateway` in the client. Next: expose model/runtime registries through the controller, then qualify actual execution and orchestration. External-agent build MCP remains open.

## Milestone M3.14.24 — approved themes and new HMI

- Replace the IBM palettes with Porcelain, Silver Mist, Graphite and Nordic Slate. Preserve exact original palette and icon geometry. Two derived hover colors were adjusted for contrast; approved main colors unchanged. Old white/gray10/gray90/gray100 IDs map to new themes; persist a new ID only on owner selection.
- HMI: 1040×680 logical units, minimum 780×520; nine sidebar sections with pictograms and active indicator; three domain cards, CPU/RAM/VRAM panel, key actions and status line. Preserve every section and exit/recovery confirmation; Components, Projects and AI DevKit accessible. Independent scrolling. Navigation pictograms do not replace window/tray icons.
- Models and runtimes combines backend API, key, ID, allowed models and catalog check using the existing Core/controller, draft and authorization checks. Native GGUF/OModel loading not implemented. Catalog check from overview/model page; catalog is not execution proof; observations older than 60 seconds are stale.
- CPU/RAM: existing Core telemetry through local AGP Status, also when stopped via the same collector type. CPU needs two observations, no fabricated values. Existing one-second polling; update visible overview only; no new background service.
- Historical VRAM implementation: explicit bounded NVML probe while running; aggregate only complete valid data, report time/unknown values; no automatic child GPU polling. Bars are observations, not limits. M3.14.27 supersedes aggregate display with per-device measurements.
- Go 1.27.4 full uncached Linux tests, Linux/Windows vet, desktop/desktopctl test EXE compilation, sdkcheck (283 files), contrast/geometry/migration/persistence tests, telemetry/AGP tests and simulator process stand passed. Windows PE32+ GUI EXE built without CGO; no Linux EXE in the distribution; public ID, vendor, go.mod and go.sum unchanged.
- Native DPI/geometry, tray recoloring, actual VRAM and real Unsloth untested. Acceptance: exit, back up prior folder, extract separately or replace EXE only with Gateway closed; preserve state/keys/projects. Check CPU/RAM, start Gateway, measure VRAM, switch themes, verify 100/125/150% DPI, minimum size, tray and preference restoration. Roll back EXE and appearance.v1 if necessary.

## Milestone M3.14.25 — local models and runtimes

- Model Inspector source: OModel Builder 9.3.6 AI, archive SHA-256 `f9cf7ae074823ab776dfd63cc4d54f792bb44429e3317a75e5f3519700d94805`, matches original extraction. Do not include Builder, packaging or Advisor. No LLM for internal Gateway work; models serve agent tasks.
- Models and runtimes GUI: select/save directory, bounded recursive scan (128 candidates, 8192 objects, depth 16), cancellation and pagination. User files unchanged. GGUF and .omodel identified; other extensions discovered, not fully qualified for standalone identification.
- Read .omodel composition without extraction: roles, projectors, confirmed vision/audio signs, integrated/external MTP, draft, embedding and reranker. Generic mmproj alone is not vision proof. Preserve previous records; re-identify for new data.
- Preliminary selected-set plan: file-size sum, available RAM after reserve, partial theoretical F16 KV from confirmed attention geometry. Unknown values explicit. No physical placement forecast or loading admission; no RAM/VRAM pooling.
- Register Builder families llama.cpp, stable-diffusion.cpp, onnxruntime, pytorch, audio.cpp, moss-tts.cpp and nemo-speech.cpp; preserve ctranslate2 registration. Matching by identity/family is not execution qualification. Builder archive did not contain complete runtime binaries; Advisor CPU bundle not transferred.
- Use existing Core/AGP with API stopped. First registration possible without gateway.cfg; outstanding work requires standard recovery confirmation. Public ID unchanged.
- Full Linux Go tests, Linux/Windows vet, synthetic GGUF/.omodel, registry migration, first start without config, AGP and Windows GUI cross-build (Go 1.27.4, no CGO) passed. Native Windows, real model/runtime and Unsloth tests outstanding. External model API remains required until native lifecycle is implemented.

## Milestone M3.14.26 — OmniLoom analysis and residency plan

Source: OmniLoom 2.0.1 archive SHA-256 `bc2de2293893a59c9c5630c32ae733f37a2120779ebbd10b76366ff07ebf1c24`. Original project unchanged. Preserve Gateway Core, three domains, AGP, Fairy, five approved themes, public ID `AI Gateway`, Windows 10/11 x64 and no internal LLM.

### Confirmed source findings

| OmniLoom source | Finding / Gateway decision |
|---|---|
| `docs/svod.md`, model admission rules 04–10, 15 | Three levels: header/integrity, budget, trial execution; passport tied to model and machine. Do not claim a passport before actual trial. |
| `docs/svod.md`, memory 01–09/19, balancing 01–15, assimilation 01–09 | Separate memory, residency, waves, relay plan, retention of active models, switch cost. Mostly normative description; no complete executable planner found in reviewed tree. |
| `internal/models/omodel/omodel.go` (`modelVariants`, `Payloads`, `Choices`, `parsePlan`), `select.go`, `docs/omodel-packaging.md` §8 | Adapted alternative/common component grouping and primary/fallback order. Trial-based candidate selection not implemented in Gateway. |
| `internal/models/hangar/{hangar,assemble}.go`, `internal/models/launch/{launch,llama,roles}.go` | Valuable header/dimension/vocabulary/evidence assembly rules. Do not replace existing Builder inspector. Further role and companion compatibility checks; architecture list is not a certificate for another binary. |
| `internal/models/modelfolder/modelfolder.go` | OmniLoom copies models; Gateway directly reads selected user folder without copying/moving/building packages. |
| `internal/models/omodel/driver.go`, `native/pkgdrv/src/*`, `native/pkgdrv/test/*` | In-process C/C++ STORE ZIP component reader with file API interception; Windows IAT, not system driver. Needs ABI, pinned files, long paths, mapping/closing, runtime conflict qualification before integration. Not connected/executed. |
| `probes/llama/probe.c`, `internal/machine`, `internal/procmem`, `probes/internal/proctree` | Loading/generation trials, process and hardware measurements for future qualification. Retain Gateway Job Objects and protected NVML. No complete runtime binaries found. |
| `internal/modelmap`, `internal/swarm/forecast` | Explainable choice maps, precedents, deterministic statistics for optimization. Do not import swarm, oracle, RISE, internal roles or foreign transport wholesale. |

### Implementation

- `internal/core/subengine/resource/placement.go`: integer-byte arithmetic, separate RAM and per-GPU pools; measured free memory minus existing manual RAM reserve and peak headroom of 12% of physical capacity (new conservative policy based on the source memory rule; separate VRAM application). Unknown does not become zero; no pooling across RAM/VRAM/devices.
- `BuildWaves`: bounded deterministic greedy planner in selected-model order; 128 models, 32 profiles/model, 16 GPUs. Preferred-profile search, joint residency or sequential waves; missing/unfittable mandatory profile prevents an executable partial plan. Confirm resource release between waves. This is planning, not loading, eviction, enforcement or exhaustive optimization. Profiles must include peaks in both memories, KV, projectors and work buffers. Actual measured profiles not produced (`profiles_missing`).
- Core/AGP/HMI Estimate selected set: RAM snapshot and protected separate NVML probe while API stopped, per-device budgets, reason actual plan is missing and conditional CPU waves (file + theoretical F16 KV) only for limited single text GGUF models with known metadata. CPU reference excludes working buffers and is not actual consumption forecast/admission/recommended placement. Embedding/reranker/complex packages remain unknown. No new permanent processes.
- `modelinspect/variants.go`: group only manifest `model` declarations; shared components counted once in every alternative; primary → fallback → manifest order; unambiguous shortened prefix before hyphen recognized; ambiguous plans remain qualified by a warning. stable-diffusion.cpp or packages without `model` are one pipeline. Report payload byte range, not RAM. Retain structural/SHA-256/CRC checks; read-only. Optional registry summary; old entries retained, re-identification needed, GUI shows stale records; no execution variant selection.
- Go 1.27.4 full Linux tests, Linux/Windows vet, budget/overflow/unknown/reserve, wave/alternative/device/no-fit/missing-profile tests, synthetic GGUF/.omodel and AGP passed. Windows GUI cross-build without CGO. Actual Windows/NVML, real models, residency and Unsloth untested.
- Next: qualify real llama.cpp using model/runtime/machine/mode identity, controlled probe, RAM/VRAM peaks, speed and confirmed exit; feed measured profiles into planning, atomic Core grants, executor lifecycle and main/embedding/reranker routing. Qualify Package Driver separately; no global driver, architecture change, required internal LLM or RISE mode.

## Milestone M3.14.27 — telemetry and observation validity

Reviewed OmniLoom 2.0.1 files `internal/machine/{machine,sensors,machine_windows}.go`, `internal/procmem/procmem_windows.go`, `internal/sensor/system.go`, `probes/internal/proctree/proctree_windows.go`, `probes/internal/sysmem`. Adapt engineering principles only; no foreign transport, holons or GUI. Preserve themes, icons, HMI and functions; extend resource panel only.

| Source principle | Gateway application |
|---|---|
| Fast system counters, deltas and absent-on-error (`machine/sensors.go`) | Existing Core telemetry, 1 s cache, no additional loop/process. Separate system CPU and Core CPU. |
| Process-held vs resident memory (`procmem_windows.go`, `proctree_windows.go`) | `PROCESS_MEMORY_COUNTERS_EX`: Working Set, peak Working Set, PrivateUsage, PeakPagefileUsage. Last two are commit, not actual pagefile size. GetProcessHandleCount. Core only, excluding GUI/models/SDK executors. |
| Allocation vs physical memory (`machine_windows.go`) | System-wide GetPerformanceInfo commit used/limit/peak since OS boot. Do not show guessed pagefile occupancy as a measurement. |
| Isolate slow sensors (`sensor/system.go`) | Existing protected same-EXE NVML child probe; one owner, 5 s cache, no repeat while previous exit unconfirmed. Shared by Core and GUI before/after API start; passive observation works while stopped. |
| Executor tree accounting | Retain Job Object and peak counters for owned SDK jobs; do not enumerate unrelated PIDs. Future owned model Job Objects and GPU qualification. |
| Role-based disk sensors, slow polling, deadbands | Accepted for later work; bounded local/network volume measurements without blocking HMI or unbounded goroutines. No new disk sensors, persistent metrics history or network accounting yet. |

### Implementation and safety

- `telemetry`: optional `system_commit` and `process_metrics` in authorized `/v1/gateway/telemetry`, additive v1 schema. Core CPU normalized by available logical CPUs over interval; first sample or reset unknown. Reject bad sizes and arithmetic overflow. OS process peaks, not model-size estimates. Linux VmHWM on test host is not substituted for Windows commit. Admission's fast RAM check uses dedicated RAM-only reading.
- `desktopctl/dashboard.go`: private AGP up to 16 GPUs, explicit metric presence; unknown is not zero. Bounds, totals and truncation checks. Both AGP sides in one EXE; replace complete executable. Separate per-device load, used/total/free VRAM and memory-controller utilization, no aggregate budget. Partial data do not hide a valid GPU. Measure GPU / VRAM explicitly; no automatic NVML launch. CPU/RAM/Core one-second polling. HMI stale thresholds: 5 s CPU/RAM, 30 s GPU; reject future timestamps.
- `Core.PlanModelsObserved`: GPU pools only if timestamp exists, not future and no older than 5 s. Stale pools omitted, status `stale`. Preliminary plan is not allocation proof. Measured model passports and atomic admission integration remain unfinished; manual RAM reserve and 12% headroom retained. API restart does not clear NVML guard after an unconfirmed probe exit.
- No new dependencies, internal LLMs, global services/drivers, permanent extra processes or metric logs. Model files not moved or extracted.

### Verification

Development baseline: Go 1.27.4 Linux x64 full `go test -mod=vendor -count=1 ./...`, Linux and Windows-target vet passed. CPU delta/reset, commit overflow, absent/zero metrics, cache copies, truncated AGP, partial GPUs, freshness and shared observation source tests passed. Windows ABI/counter test compiled, not run; Windows x64 GUI EXE built without CGO. Native HMI, actual Windows/NVML hardware readings, llama.cpp qualification, model passports, multi-model residency and Unsloth software build remain unverified.

Next: bind measurements to actual owned runtimes (Job Object, fingerprint, machine/run configuration, peak RAM/VRAM, confirmed exit), run llama.cpp qualification trials and feed measured profiles into planning. Add disk/network sensors only at bounded cost and with real data. Telemetry must not become fictitious admission.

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

### M3.14.29 supporting documentation control

- Review all five permanent documents at every milestone: project record, technology stack, AI DevKit target stack, functional concept and overall workflow.
- Correct outdated content within the existing layout; preserve styles, fonts, filenames and formats. Compare the workflow diagram against the owner-approved reference. Maintain corresponding RU and Global language editions.
- Distinguish the target state from implemented and verified functionality. Preserve historical records as historical records. An unchanged DevKit stack or inventory must not be presented as newly qualified.

## M3.15.0 — default appearance and CPU model-probe preflight

- Start the next milestone series; the last version index must not exceed 20. Application version: 0.3.15.0. Porcelain is the default when no saved preference is available; the original palette is now named Sandstone. All five palettes and icon geometry are unchanged. Existing explicit selections are preserved. The historic `default` ID continues to select Sandstone and preserves rollback compatibility. No configuration or registry schema migration is required.
- The existing Core now provides deterministic ProbePreflight after model/runtime matching and complete fingerprint revalidation. The existing RuntimeMatch response carries an optional `probe_preflight` object over AGP and CLI. No additional controller, process or internal LLM is introduced, and no catalog entry is modified by this assessment.
- Narrow diagnostic reference: a GGUF / `llama-cli.exe` pair for Windows x64, matching successful historical runtime version evidence, and known F16 KV geometry. The fixed reference context is 512 tokens. Composite models, unsupported roles, unknown geometry and overflow are excluded. The executable name and metadata do not establish CLI feature support or absence of sharding. No model is executed.
- A single Core function provides the file-size-plus-KV reference for both preflight and placement planning. Compare that reference with the configured diagnostic job commit limit, then separately compare the entire job limit with available physical RAM after the manual reserve and 12% headroom. Unknown RAM is not shown as a zero measurement. The positive result `reference_fits_unqualified` is not a measured footprint, an admission grant or a guarantee of inference. The current diagnostic commit limit remains 128–2048 MiB; limits are not automatically raised. This reference omits working buffers, GPU placement, runtime overhead and actual mmap behavior.
- Verification: full Linux Go tests (26 tested packages in each edition), Linux and Windows vet, validation of 283 Fairy files and Go 1.27.4 Windows GUI x64 cross-compilation without CGO in both editions. Regression checks cover default appearance, legacy ID and palette, file identity, version evidence, unsupported metadata, overflow, unknown RAM and budget exhaustion. Native Windows GUI, actual llama.cpp inference, measured model RAM/VRAM, live multi-model residency and real Unsloth Desktop integration remain unverified.
- Next: a bounded real-model CPU trial with explicit trust, CLI feature verification, component identity and actual measurements; then model passports, execution admission and lifecycle integration. Do not equate advisory placement or preflight with permission to load models.
