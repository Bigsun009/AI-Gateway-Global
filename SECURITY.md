# Security policy

AI Gateway is pre-release software. Do not expose its local API or MCP endpoints to untrusted networks. Keep the listener on loopback unless a separately reviewed deployment requires otherwise. API and MCP keys belong in the application's secure configuration or the client settings, not in prompts, screenshots, issue reports or logs.

## Reporting a vulnerability

Use GitHub's private vulnerability reporting feature if enabled. If it is unavailable, contact the maintainer privately through an established contact channel. Do not publish a working exploit, live credential, personal file or unredacted project data in a public issue. Include the affected commit/version, environment, minimal reproduction and observed impact. No response-time or fix-time guarantee is implied.

## Development constraints

Do not relax admission checks, DPAPI, MCP scope, path validation, archive bounds, cancellation, process ownership or resource limits to make a demonstration succeed. Findings involving those controls require regression tests. Report native Windows, runtime and hardware verification separately from Linux tests and cross-compilation.
