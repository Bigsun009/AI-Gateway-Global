# BLAKE3 — retained implementation

Source: https://github.com/lukechampine/blake3/tree/v1.3.0 (MIT, see LICENSE).
The original cryptographic compression and SIMD operations are retained, not reimplemented.
Local adaptations: internal import path; unused deprecated Bao wrappers removed; unused generator directive removed; CPU dispatch uses the already pinned x/sys/cpu instead of an additional cpuid dependency. Conservative AVX-512 selection also requires BW/VL; AVX2 and generic fallback remain. For Go 1.27 asmdecl compatibility, named argument spelling is aligned and the same SIMD stack-argument loads use an explicit LEAQ with unused R11 (no changes to compression rounds). No automatic goroutine creation in the upstream digest Write path.
Original Git blob identities (checked before adaptation):

- `LICENSE`: `68914e23aa2b81298e523717e59a5342c41f28eb`
- `blake3.go`: `259e12681fa57ec98e4d7a08abdd0d735d015765`
- `guts/node.go`: `b14ab88ce171b7c342be24a7fd0f86bfd3e07167`
- `guts/compress_generic.go`: `65728368a4fd7b79949f7f6c7f8a90ff24ba3914`
- `guts/compress_noasm.go`: `76517cb9be375cfd1b1053249e666a805a0dcd83`
- `guts/compress_amd64.go`: `57b10beee039894aa27845e499111720d88e43d3`
- `guts/compress_amd64.s`: `66c6bb15c85f4f73409f3233b5d5abc05946124f`
