// Extracted from OmniLoom OModel Builder 9.3.6 AI; see UPSTREAM.md.
package modelinspect

import (
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"sort"
	"strings"
)

const maxSafetensorsHeader = 64 << 20

type SafetensorsInfo struct {
	TensorCount int
	TensorNames []string
	Metadata    map[string]string
}

type safetensorHeaderEntry struct {
	DType       string   `json:"dtype"`
	Shape       []uint64 `json:"shape"`
	DataOffsets []uint64 `json:"data_offsets"`
}

// ParseSafetensorsHeader reads only the bounded metadata header. External
// safetensors uses JSON by specification; OmniLoom's own manifest/wire format
// remains line-based and never serializes this JSON internally.
func ParseSafetensorsHeader(path string) (*SafetensorsInfo, error) {
	f, _, err := openPinnedRead(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	var pre [8]byte
	if _, err = io.ReadFull(f, pre[:]); err != nil {
		return nil, fmt.Errorf("safetensors header: %w", err)
	}
	n := binary.LittleEndian.Uint64(pre[:])
	if n == 0 || n > maxSafetensorsHeader {
		return nil, fmt.Errorf("safetensors header length %d outside bounded limit", n)
	}
	b := make([]byte, n)
	if _, err = io.ReadFull(f, b); err != nil {
		return nil, fmt.Errorf("safetensors header body: %w", err)
	}

	var raw map[string]json.RawMessage
	if err = json.Unmarshal(b, &raw); err != nil {
		return nil, fmt.Errorf("safetensors JSON header: %w", err)
	}
	info := &SafetensorsInfo{Metadata: map[string]string{}}
	for k, v := range raw {
		if k == "__metadata__" {
			var meta map[string]string
			if json.Unmarshal(v, &meta) == nil {
				for mk, mv := range meta {
					info.Metadata[mk] = mv
				}
			}
			continue
		}
		var e safetensorHeaderEntry
		if err := json.Unmarshal(v, &e); err != nil {
			return nil, fmt.Errorf("safetensors tensor %q: %w", k, err)
		}
		if len(e.DataOffsets) != 2 || e.DataOffsets[1] < e.DataOffsets[0] {
			return nil, fmt.Errorf("safetensors tensor %q has invalid offsets", k)
		}
		info.TensorNames = append(info.TensorNames, k)
	}
	sort.Strings(info.TensorNames)
	info.TensorCount = len(info.TensorNames)
	return info, nil
}

func safetensorsHasPrefix(info *SafetensorsInfo, prefixes ...string) bool {
	if info == nil {
		return false
	}
	for _, name := range info.TensorNames {
		low := strings.ToLower(name)
		for _, p := range prefixes {
			if strings.HasPrefix(low, strings.ToLower(p)) {
				return true
			}
		}
	}
	return false
}

func safetensorsHasContains(info *SafetensorsInfo, needles ...string) bool {
	if info == nil {
		return false
	}
	for _, name := range info.TensorNames {
		low := strings.ToLower(name)
		for _, n := range needles {
			if strings.Contains(low, strings.ToLower(n)) {
				return true
			}
		}
	}
	return false
}

// safetensorsLooksLikePipelineAdapter detects LoRA/LyCORIS-style adapter
// topology from the bounded Safetensors header. Filenames and directory names
// are deliberately not required: users commonly organize adapters by task
// (outpaint/restore/skin/etc.) and many published files do not contain "lora"
// in their basename.
func safetensorsLooksLikePipelineAdapter(info *SafetensorsInfo) bool {
	if info == nil || len(info.TensorNames) == 0 {
		return false
	}

	var loraA, loraB, loraDown, loraUp bool
	var lycorisA, lycorisB bool
	adapterTensor := false
	for _, name := range info.TensorNames {
		low := strings.ToLower(name)
		switch {
		case strings.Contains(low, ".lora_a.") || strings.Contains(low, ".lora_a_") || strings.HasSuffix(low, ".lora_a.weight"):
			loraA = true
			adapterTensor = true
		case strings.Contains(low, ".lora_b.") || strings.Contains(low, ".lora_b_") || strings.HasSuffix(low, ".lora_b.weight"):
			loraB = true
			adapterTensor = true
		}
		if strings.Contains(low, "lora_down") || strings.Contains(low, "lora.down") {
			loraDown = true
			adapterTensor = true
		}
		if strings.Contains(low, "lora_up") || strings.Contains(low, "lora.up") {
			loraUp = true
			adapterTensor = true
		}
		if strings.HasPrefix(low, "lora_") || strings.Contains(low, ".lora_") || strings.Contains(low, "dora_scale") {
			adapterTensor = true
		}

		if strings.Contains(low, "hada_w1_") || strings.Contains(low, "lokr_w1") || strings.Contains(low, "oft_blocks") {
			lycorisA = true
			adapterTensor = true
		}
		if strings.Contains(low, "hada_w2_") || strings.Contains(low, "lokr_w2") || strings.Contains(low, "oft_diag") {
			lycorisB = true
			adapterTensor = true
		}
	}

	if (loraA && loraB) || (loraDown && loraUp) || (lycorisA && lycorisB) {
		return true
	}

	if adapterTensor {
		for k, v := range info.Metadata {
			meta := strings.ToLower(k + "=" + v)
			if strings.Contains(meta, "lora") || strings.Contains(meta, "lycoris") ||
				strings.Contains(meta, "networks.lora") || strings.Contains(meta, "adapter") {
				return true
			}
		}
	}
	return false
}
