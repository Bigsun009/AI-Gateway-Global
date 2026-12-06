# Contributing to AI Gateway

AI Gateway is an independently maintained personal open-source project in active development. Contributions are welcome. There is no guaranteed response time or release schedule.

## Engineering principles

Correctness, reliability, architecture, performance, usability, then speed. Prefer small, reviewable changes with reproducible tests. Do not replace working components merely for aesthetic reasons.

- Keep the existing Core, controller, executor, transport and storage boundaries. Core owns coordination and resource admission.
- Preserve the portable, self-contained, offline-first deployment model. Do not introduce global services, drivers, startup downloads, unbounded logs or uncontrolled processes.
- Do not use an internal LLM for the Gateway's own control decisions. Models serve external-agent tasks.
- Keep the public model ID `AI Gateway`. Preserve API/MCP compatibility, safe migration and rollback.
- Treat resource observations and synthetic tests as evidence only for their measured scope. Do not label an unqualified runtime or a hypothetical model budget as an execution grant.
- Use English for public documentation, interface text, diagnostics and explanatory comments. Preserve multilingual input recognition, Unicode fixtures, stable machine-readable identifiers and upstream source notices.
- Do not include private paths, credentials, actual model files, user projects, build caches or unpublished code from other projects.

## Pull requests

Discuss major architectural changes before implementation. Explain the problem, the chosen approach, compatibility and security implications, and tests performed. Include regression tests for bug fixes. Keep generated files and unrelated formatting changes out of a focused patch. Use the pinned Go toolchain and verified dependencies. Do not enable hosted CI workflows or publish a release as part of an unrelated change.

All contributions must be authored by the contributor or otherwise lawfully licensed for submission under the project's applicable license. Retain all original copyright and attribution notices. A contribution does not authorize redistribution of unrelated third-party material.
