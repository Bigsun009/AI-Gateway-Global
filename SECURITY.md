# Security policy

AI-Gateway (Global) is pre-release software. Keep local API and MCP listeners on loopback unless a deployment has undergone a separate security review. Do not put keys in prompts, screenshots, issue reports or logs.

## Reporting vulnerabilities

Use GitHub private vulnerability reporting if enabled. Otherwise contact the maintainer privately through an established channel. Include the affected version, environment, minimal reproduction and observed impact. Do not publish live credentials, private user data or a working exploit in a public issue.

## Engineering requirements

Do not relax admission checks, secret protection, MCP scope, path validation, archive bounds, cancellation, process ownership or resource limits to make a demonstration succeed. Security fixes should include regression tests. Report native Windows, runtime and hardware verification separately from Linux tests and cross-compilation.

No supported production release or response-time commitment is currently offered.
