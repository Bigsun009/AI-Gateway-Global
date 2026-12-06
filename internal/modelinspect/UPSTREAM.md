# Model Inspector provenance

Source: owner-authored OModel Builder 9.3.6 AI, archive SHA-256 `f9cf7ae074823ab776dfd63cc4d54f792bb44429e3317a75e5f3519700d94805`. This is a deterministic recipe snapshot, not an independently reimplemented classifier. Go AST/type information selected declarations reachable from AnalyzeDeterministic, ReplayOModel, ReplayOModelWithExpectedSHA, ParseGGUF and NewApp; corresponding tests selected by dependency, excluding package builder and Advisor. Windows pinned-file/reparse checks preserved. 134 source tests were transferred without changing assertions. Original Builder unchanged.

Local adaptations: package `modelinspect`; removed App.Advisor; replaced console Progress with local payload-byte counting; added InspectLocal and four adapter tests. Input models are read-only. No runtime binaries, models, Builder GUI/CLI, package construction, process launch or network Advisor are included. AdvisorReport fields remain in the analysis contract but no Advisor executes. The root module is an isolated stand.

Generator: `tools/modelinspect-extract/main.go` reconstructs selected declarations/tests from `source/internal/builder`; retain local progress.go, inspect.go, inspect_test.go and UPSTREAM.md adaptations. Generator is not a runtime dependency. Imported code alone does not qualify actual runtime execution. Original parser lacked a general memory/object budget and end-to-end cancellation; untrusted API/MCP integration requires those guarantees. Synthetic tests are not evidence of real model execution.

## M3.14 local adaptations

ZIP/ZIP64 preflight, bounded metadata reading, context cancellation, phased hash-byte counter, bounded directory traversal and compact LocalReport. Integrated only for explicitly selected local GGUF/.omodel through Core. Source generator alone does not reproduce local changes.

M3.14.25: reverified Builder archive SHA-256; bounded directory traversal, composition and limited F16 KV profile. No Advisor or builder.

M3.14.26: alternative and common component grouping adapted from owner-authored OmniLoom 2.0.1, `internal/models/omodel/omodel.go` and `docs/omodel-packaging.md` §8. Native Package Driver not transferred.

The owner confirmed rights to distribute these original contributions under Apache-2.0. Separately licensed dependencies retain their original terms.
