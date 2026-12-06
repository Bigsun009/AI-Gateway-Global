// Extracted from OmniLoom OModel Builder 9.3.6 AI; see UPSTREAM.md.
package modelinspect

import (
	"testing"
)

func TestPaddleOCRVL16RequiresPaddleOCRArchitecture(t *testing.T) {
	c := Component{
		Name:    "PaddleOCR-VL-1.6-GGUF.gguf",
		Rel:     "PaddleOCR-VL-1.6-GGUF.gguf",
		Family:  "PaddleOCR-VL-1.6-GGUF",
		Format:  "gguf",
		Role:    RoleMainModel,
		Runtime: "llama.cpp",
		GGUF:    &GGUFInfo{Name: "PaddleOCR-VL-1.6-GGUF", Architecture: "qwen35"},
	}
	if looksLikePaddleOCRVL16Main(c) {
		t.Fatal("filename alone must not identify PaddleOCR-VL-1.6 when GGUF architecture is not paddleocr")
	}
}
