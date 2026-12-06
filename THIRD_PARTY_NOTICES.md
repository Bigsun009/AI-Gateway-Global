# Third-party notices and provenance

AI Gateway's owner-authored code, including original components adapted from OModel Builder and OmniLoom, is released under Apache-2.0 with the owner's authorization. Separately licensed components retain their original terms. No rights to model weights or third-party executables are granted by this license.

| Component | License and provenance | Retained notices |
| --- | --- | --- |
| Fairy v0.1.35 | MIT; incorporates Zed GPUI (Apache-2.0), Windows Terminal (MIT), and Lucide/Feather (ISC/MIT) material | `vendor/github.com/myparsleycat/fairy/LICENSE`, `NOTICE`, `LICENSES/` |
| golang.org/x/image v0.45.0 | BSD-3-Clause and PATENTS | `vendor/golang.org/x/image/` |
| golang.org/x/sys v0.49.0 | BSD-3-Clause and PATENTS | `vendor/golang.org/x/sys/` |
| BLAKE3, adapted from lukechampine/blake3 v1.3.0 | MIT | `internal/thirdparty/blake3/LICENSE`, `UPSTREAM.md` |
| Go internal/zstd decoder from Go 1.27.4 | BSD-3-Clause and PATENTS | `internal/thirdparty/zstd/LICENSE`, `PATENTS`, `UPSTREAM.md` |
| Model Inspector adapted from OModel Builder 9.3.6 AI | Apache-2.0, owner-authored material | `internal/modelinspect/UPSTREAM.md` |
| Variant grouping adapted from OmniLoom 2.0.1 | Apache-2.0, owner-authored material | `internal/modelinspect/variants.go`, project record |

Fairy's upstream NOTICE refers to `icons/lucide/LICENSE`. The file was absent from the pinned SDK tree. Its upstream ISC/MIT text, retrieved from Fairy v0.1.35, is supplied separately at `LICENSES/Lucide-Feather.txt` to avoid changing the exact vendor integrity fingerprint. Zed GPUI's Apache-2.0 license is included at `LICENSES/Zed-GPUI-Apache-2.0.txt`; its attribution and modification notice are in Fairy's NOTICE. Preserve all licenses, PATENTS and notices in source and binary redistributions.

Model runtimes, SDK binaries and model weights are not bundled in this source snapshot. Each separately distributed component retains its own terms. Compatibility does not imply redistribution rights.
