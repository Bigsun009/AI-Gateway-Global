# Connecting an external agent — M3.15.0 Global preview

The Windows x64 executable has been cross-compiled. Native Windows and real Unsloth Desktop acceptance tests are still pending. The current build routes through a separate, running model backend; native model launch from the local registry is not implemented.

## AI Gateway

1. Start the EXE. Open **Settings**. A new v2 profile may disable Hermes. For an existing v1 profile, stop the API and use **Migrate to v2**; clear the Hermes URL and autostart target if no longer needed. Migration preserves existing fields and keys.
2. Open **Models and runtimes**. Enter the actual independent model backend's `/v1` address and key. Do not point the backend at AI Gateway itself or at a chat-only client. Use **Check catalog**, select the exact backend model ID, review **Allowed inference IDs**, then **Save** and **Start**.
3. Open **Connection** and **Show keys for copying**. Copy the model API Base URL and access key, and the separate read-only metadata MCP details if needed. Do not put keys in a prompt.

## Unsloth Desktop

1. In Settings → Connections, add a compatible external model provider (for example llama.cpp), enter the Gateway's Base URL and API key, then load the model catalog and select `AI Gateway`. Exact third-party button labels vary by version and have not been verified on a native desktop.
2. For metadata, add a custom Streamable HTTP MCP server using the URL displayed under **MCP · model metadata (read-only)**. Use the provided Authorization value (`Bearer …`), or the token alone if the client supplies the Bearer prefix. Do not reuse the model API key.
3. Verify that `model_routes` is available. The tool reports the configured target and passive catalog observations; it does not prove which native runtime has loaded a model.

The separate project/build MCP currently requires a scoped `gateway-hermes` request. It is not a general external-agent build interface in this milestone.

## Local models

Stop the API, open **Models and runtimes**, then **Local model catalog** → **Select folder…** → **Connect**. If admission is blocked, confirm completion only after actually verifying that previous external tasks and processes have ended. Use **Identify** beside a GGUF or `.omodel` file. Select registered models, set the context and click **Estimate selected set**. File sizes and partial KV estimates are not a loading authorization. Under **Local runtimes**, register and match an installed runtime; matching verifies identity and family, not native execution.

## API contract

- `GET /v1/models`: stable public alias `AI Gateway`; `display_name` includes configured ID. `gateway-chat` is accepted only as a hidden compatibility input; both IDs are reserved and cannot be physical model IDs.
- `GET /v1/gateway/model-routes`: requires the `/v1` key, returns configured and observed route data, not execution history.
- `X-Gateway-Route`: unpadded base64url UTF-8 JSON, chosen target for a request. Chat completions retain the backend model field; Responses uses the public alias. This header does not prove completion or physical loading.
- `POST /mcp/metadata`: separate derived key; JSON-RPC `initialize`, `ping`, `tools/list`, `tools/call` with `model_routes`. No file or command access. Changing the `/v1` key rotates the derived key.
- Catalog observations older than 60 seconds are marked stale. Native runtime/path information remains unconfirmed.

## Resource monitoring

Open **Overview**. CPU, RAM, system commit and Core-process counters refresh through the existing polling path. Use **Measure GPU / VRAM** for the separate NVML probe. Unknown and stale observations are displayed explicitly. Compare OS counters with their correct semantics; commit is not pagefile size. Current planning uses RAM and per-device VRAM separately, with a manual RAM reserve and peak headroom. It does not grant model loading.

## Acceptance and migration details

With Go 1.27.4, run the full tests and cross/native build; verify GUI creation of a v2 profile without Hermes, DPAPI save/reload, v1-to-v2 migration, ordinary and SSE replies, model catalog, MCP and mutual rejection of the two keys. Then test a real Unsloth Desktop connection through the GUI, public alias selection, responses from an independent backend, model name display and `model_routes`. The project/build workflow requires a separate controlled external-agent grant that is not implemented yet. See the [Unsloth MCP documentation](https://github.com/unslothai/unsloth/blob/main/studio/MCP.md).

The read-only metadata channel exposes `role`, `catalog_state`, `catalog_observed_at` when observed, and `execution_qualification`. The configured backend diagnostic is passive, not generation. Responses and route metadata use the public alias; chat/completions retains the backend's original `model`. Physical model paths and native runtimes are not established (`runtime_state: unknown`); a provider ID can itself contain a path if configured that way. Do not copy secrets into chats.

In M3.14.23, select an ID through Diagnostics → Refresh check → Select this ID, then Settings → Save → Start. Recheck if the backend address or key changed. M3.14.24 moved model settings into Models and runtimes; Check catalog → Select → Save avoids hand editing configuration.

For the M3.14.25 local catalog, stop API before connecting the folder. If previous work is unresolved, actually verify all former tasks/processes ended before confirming recovery. No external API configuration is required just to inspect the catalog. In Local runtimes choose the family and full executable path, register it, then choose the model/runtime pair and match them. Matching does not launch the runtime.

For M3.14.26 residency planning, refresh catalog and re-identify stale entries before selecting models/context. The display includes available RAM with manual reserve and peak headroom, per-device GPU pools when NVML is available, package alternatives and conditional CPU waves for a limited class of GGUF. Missing measured profiles is expected until qualification. The plan does not load real models; do not alter working API configuration or unpack packages manually.

For M3.14.27 telemetry, Core process peaks exclude external models and the GUI child. The GPU probe can run while API is stopped. Separate readings include GPU load, used/free VRAM and memory-controller utilization. Stale or unavailable observations are explicit. Compare native results with Windows Task Manager using matching semantics and time intervals: commit and working set measure different things.

## Resource planning (M3.14.28)

The connection workflow and UI are unchanged. Alternative-profile search and atomic reservation preparation are implemented in Core's resource subsystem; actual model loading through the new profiles is not wired up. Do not treat an indicative plan as proof of execution.

## Local llama.cpp version probe (M3.14.29)

1. Stop the API and finish previous tasks. If a prior outcome is uncertain, verify that managed processes stopped before recovering admission.
2. In Models and runtimes → Local runtimes, register an existing trusted Windows x64 executable under the llama.cpp family. Gateway does not download the runtime.
3. Select it, choose “Probe startup and version…”, review the SHA-256 and trust the binary and all its DLLs, then choose “Trust and run probe”. Cancellation uses the existing operation controls.
4. Review the historical result, exit code, recognized version, elapsed time and observed job commit when available. No model path is supplied; this is not inference qualification. Job Objects cap CPU, job commit and process count, not VRAM, filesystem access or network access.
5. On rejection check fresh available RAM, manual reserve, tool limits and the runtime DLL set. Do not bypass identity or Core admission checks. If termination is uncertain, confirm it before recovery.

The external agent cannot invoke this probe through HTTP or MCP. The public model ID remains `AI Gateway`. Evidence is stored separately in `gateway-state/runtime-probes.v1.json`; existing runtime registration format is unchanged. Native Windows acceptance is pending.

## GGUF / llama-cli CPU probe preflight

1. Stop the API and finish existing tasks. Recover admission through the existing operator workflow if required.
2. In Models and runtimes, register a GGUF and a trusted Windows x64 `llama-cli.exe`. Run the runtime version probe as described above.
3. Select the model and runtime, then choose the model/runtime matching action. After the fingerprint checks, the CPU probe preflight panel shows the status, reference context of 512 tokens, file size and F16 KV reference, job commit limit and RAM observation when available.
4. Review the reason for rejection without bypassing admission or automatically increasing limits. A positive reference does not authorize model loading. Large or composite models require separate qualification.

Appearance defaults to Porcelain when no saved preference exists. The original theme is now Sandstone; its old `default` ID remains valid.
