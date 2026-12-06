# Contributing to AI-Gateway (Global)

This independent personal project prioritizes correctness, reliability, architecture, performance, usability and then speed. There is no guaranteed response time or release schedule.

## Engineering principles

- Keep Core, controllers, executors, transport and storage responsibilities separate. Core owns coordination and resource admission.
- Preserve portable, self-contained, offline-first deployment. Avoid global services, startup downloads, unbounded logs and unmanaged processes.
- Do not use internal LLMs for Gateway control decisions.
- Preserve the public model ID `AI Gateway`, API and MCP compatibility, and safe migration and rollback.
- Treat measured resource observations and synthetic tests as evidence only for their actual scope.
- Use English for public documentation, interface text, diagnostics and explanatory comments. Preserve multilingual recognition, Unicode fixtures, stable identifiers and upstream notices.

## Contributions

Until source publication, issues may be used for design feedback and documentation corrections. Once source is available, submit small, reviewable patches with tests and an explanation of compatibility and security implications. Discuss major architecture changes first.

Contribute only material that you authored or are authorized to distribute under the applicable license. Retain original copyright and attribution notices. Never submit model weights, user data, credentials, private paths or unpublished third-party code.

Functional improvements and localization are reviewed separately to keep the project maintainable.
