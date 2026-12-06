# Development roadmap

The roadmap describes planned engineering work, not a release schedule.

1. Complete remaining English localization of backend messages, diagnostics, code comments and catalog descriptions; retain multilingual recognition and Unicode tests.
2. Maintain the published M3.15.0 source preview, verify native Windows behavior and reproducible offline builds; promote to a fully localized release only after acceptance.
3. Qualify actual model runtimes and record measured memory and performance profiles.
4. Connect the tested M3.14.28 logical wave reservations to qualified profiles and the managed runtime lifecycle.
5. Support multi-model residency and safe sequential execution waves.
6. Qualify read-only access to model package components without unnecessary extraction.
7. Expose accurate model execution metadata to external agents.
8. Complete controlled compilation and testing tools through MCP.
9. Perform native Windows 10/11 and end-to-end agent acceptance tests.

The acceptance criterion for software development tasks is a verified executable, not merely generated source code or a claimed successful build.

No production readiness, schedule or runtime coverage guarantee is implied.

The version probe and advisory CPU preflight are implemented. Next: verify native Windows execution and qualify an actual single model with checked CLI features and measured memory before connecting reservations to loading. Version evidence and preflight are not model qualification.
