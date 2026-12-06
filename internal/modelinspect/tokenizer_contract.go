// Extracted from OmniLoom OModel Builder 9.3.6 AI; see UPSTREAM.md.
package modelinspect

import (
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"hash"
	"strconv"
	"strings"
)

const speculativeTargetFingerprintSchema = "omodel-target-v1"

type tokenizerRuntimeContract struct {
	Known     bool
	Model     string
	Pre       string
	VocabType string
	AddBOS    bool
	AddEOS    bool
	BOSID     int64
	EOSID     int64
}

func tokenizerRuntimeContractFromGGUF(info *GGUFInfo) tokenizerRuntimeContract {
	c := tokenizerRuntimeContract{BOSID: -1, EOSID: -1}
	if info == nil {
		return c
	}
	model := strings.ToLower(strings.TrimSpace(info.TokenizerModel))
	if model == "" {
		if v, ok := ggufMetaExact(info, "tokenizer.ggml.model"); ok {
			model = strings.ToLower(strings.TrimSpace(v))
		}
	}
	pre := ""
	if v, ok := ggufMetaExact(info, "tokenizer.ggml.pre"); ok {
		pre = strings.ToLower(strings.TrimSpace(v))
	}
	c.Model = model
	c.Pre = pre

	var bos, eos int64
	var vocabType string
	switch model {
	case "no_vocab", "none":
		vocabType, bos, eos = "none", -1, -1
	case "llama":
		vocabType, bos, eos = "spm", 1, 2
	case "bert":
		vocabType, bos, eos = "wpm", 101, -1
	case "gpt2", "hybriddna", "whitespace":
		vocabType, bos, eos = "bpe", 11, 11
	case "t5":
		vocabType, bos, eos = "ugm", -1, 1
	case "rwkv":
		vocabType, bos, eos = "rwkv", -1, -1
	case "test":
		vocabType, bos, eos = "test", -1, -1
	case "plamo2":
		vocabType, bos, eos = "plamo2", 1, 2
	case "plamo3":
		vocabType, bos, eos = "plamo3", 1, 2
	case "gemma4":
		vocabType, bos, eos = "bpe", -1, -1
		if pre == "" {
			pre = "gemma4"
			c.Pre = pre
		}
	default:
		return c
	}
	c.VocabType = vocabType
	c.Known = true

	if vocabType == "bpe" && tokenizerPreDefaultsAddBOS(pre) {
		c.AddBOS = true
	}
	if v, ok := ggufMetaBoolExact(info, "tokenizer.ggml.add_bos_token"); ok {
		c.AddBOS = v
	}
	if v, ok := ggufMetaBoolExact(info, "tokenizer.ggml.add_eos_token"); ok {
		c.AddEOS = v
	}

	if tokenizerPreIsGemma4(pre) && !c.AddBOS {
		c.AddBOS = true
	}

	bos = clampSpecialIDToVocab(bos, info.VocabCount)
	eos = clampSpecialIDToVocab(eos, info.VocabCount)
	if v, ok := ggufMetaUintExact(info, "tokenizer.ggml.bos_token_id"); ok {
		if info.VocabCount > 0 && v < info.VocabCount {
			bos = int64(v)
		}
	}
	if v, ok := ggufMetaUintExact(info, "tokenizer.ggml.eos_token_id"); ok {
		if info.VocabCount > 0 && v < info.VocabCount {
			eos = int64(v)
		}
	}
	c.BOSID = bos
	c.EOSID = eos
	return c
}

func tokenizerPreDefaultsAddBOS(pre string) bool {
	switch strings.ToLower(strings.TrimSpace(pre)) {
	case "llama3", "llama-v3", "llama-bpe", "falcon3", "falcon-h1", "pixtral", "midm-2.0", "lfm2", "jina-v5-nano":
		return true
	default:
		return false
	}
}

func tokenizerPreIsGemma4(pre string) bool {
	switch strings.ToLower(strings.TrimSpace(pre)) {
	case "gemma4", "granite-embed-multi-311m":
		return true
	default:
		return false
	}
}

func clampSpecialIDToVocab(id int64, vocab uint64) int64 {
	if id < 0 {
		return -1
	}
	if vocab == 0 || uint64(id) >= vocab {
		return -1
	}
	return id
}

func speculativeTargetFingerprint(info *GGUFInfo) string {
	if info == nil {
		return ""
	}
	h := sha256.New()
	hashField(h, "schema", speculativeTargetFingerprintSchema)
	hashField(h, "architecture", strings.ToLower(strings.TrimSpace(info.Architecture)))
	hashField(h, "block_count", strconv.Itoa(ggufDeclaredBlockCount(info)))
	if hidden, ok := ggufMetaUintBySuffix(info, ".embedding_length"); ok {
		hashField(h, "embedding_length", strconv.FormatUint(hidden, 10))
	} else {
		hashField(h, "embedding_length", "")
	}
	hashField(h, "vocab_count", strconv.FormatUint(info.VocabCount, 10))
	hashField(h, "vocab_tokens_sha256", strings.ToLower(strings.TrimSpace(info.VocabSHA256)))

	tok := tokenizerRuntimeContractFromGGUF(info)
	hashField(h, "tokenizer_model", tok.Model)
	hashField(h, "tokenizer_pre", tok.Pre)
	hashField(h, "vocab_type", tok.VocabType)
	if tok.Known {
		hashField(h, "add_bos", strconv.FormatBool(tok.AddBOS))
		hashField(h, "bos_id", strconv.FormatInt(tok.BOSID, 10))
		hashField(h, "add_eos", strconv.FormatBool(tok.AddEOS))
		hashField(h, "eos_id", strconv.FormatInt(tok.EOSID, 10))
	} else {
		hashField(h, "add_bos", "")
		hashField(h, "bos_id", "")
		hashField(h, "add_eos", "")
		hashField(h, "eos_id", "")
	}

	for _, key := range []string{
		"tokenizer.ggml.eot_token_id",
		"tokenizer.ggml.eom_token_id",
		"tokenizer.ggml.unknown_token_id",
		"tokenizer.ggml.seperator_token_id",
		"tokenizer.ggml.padding_token_id",
		"tokenizer.ggml.mask_token_id",
		"tokenizer.ggml.fim_pre_token_id",
		"tokenizer.ggml.fim_suf_token_id",
		"tokenizer.ggml.fim_mid_token_id",
		"tokenizer.ggml.fim_pad_token_id",
		"tokenizer.ggml.fim_rep_token_id",
		"tokenizer.ggml.fim_sep_token_id",
		"tokenizer.ggml.add_sep_token",
	} {
		v, _ := ggufMetaExact(info, key)
		hashField(h, key, v)
	}
	return hex.EncodeToString(h.Sum(nil))
}

func hashField(h hash.Hash, key, value string) {
	var b [8]byte
	binary.LittleEndian.PutUint64(b[:], uint64(len(key)))
	_, _ = h.Write(b[:])
	_, _ = h.Write([]byte(key))
	binary.LittleEndian.PutUint64(b[:], uint64(len(value)))
	_, _ = h.Write(b[:])
	_, _ = h.Write([]byte(value))
}

func describeSpecialTokenContract(c tokenizerRuntimeContract) string {
	if !c.Known {
		return "unproven"
	}
	return fmt.Sprintf("type=%s add_bos=%t bos=%d add_eos=%t eos=%d", c.VocabType, c.AddBOS, c.BOSID, c.AddEOS, c.EOSID)
}
