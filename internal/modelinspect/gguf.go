// Extracted from OmniLoom OModel Builder 9.3.6 AI; see UPSTREAM.md.
package modelinspect

import (
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"io"
	"math"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

type GGUFInfo struct {
	Version        uint32
	TensorCount    uint64
	KVCount        uint64
	Architecture   string
	Name           string
	Type           string
	VocabCount     uint64
	VocabSHA256    string
	Metadata       map[string]string
	NumericArrays  map[string][]int64
	StringArrays   map[string][]string
	TensorNames    []string
	TensorShapes   map[string][]uint64
	TensorTypes    map[string]uint32
	TensorOffsets  map[string]uint64
	TensorI64Data  map[string][]int64
	TokenizerModel string
	EOGTokenIDs    []int64
}

const (
	ggufUint8   = 0
	ggufInt8    = 1
	ggufUint16  = 2
	ggufInt16   = 3
	ggufUint32  = 4
	ggufInt32   = 5
	ggufFloat32 = 6
	ggufBool    = 7
	ggufString  = 8
	ggufArray   = 9
	ggufUint64  = 10
	ggufInt64   = 11
	ggufFloat64 = 12
)

func ParseGGUF(path string) (*GGUFInfo, error) { return ParseGGUFContext(context.Background(), path) }

// ParseGGUFContext checks cancellation between parser reads/seeks. It cannot
// interrupt a blocking OS file read; not yet a full Inspector cancellation contract.
func ParseGGUFContext(ctx context.Context, path string) (*GGUFInfo, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	f, opened, err := openPinnedRead(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return parseGGUFSeekableContext(ctx, f, uint64(opened.Size))
}

// parseGGUFSeekable parses a GGUF directly from any bounded seekable byte range.
// Existing .omodel replay uses an io.SectionReader over a ZIP/STORE payload, so
// large models do not need to be extracted or copied to a temporary file.
func parseGGUFSeekable(f io.ReadSeeker, fileSize uint64) (*GGUFInfo, error) {
	return parseGGUFSeekableContext(context.Background(), f, fileSize)
}
func parseGGUFSeekableContext(ctx context.Context, f io.ReadSeeker, fileSize uint64) (*GGUFInfo, error) {
	if f == nil || fileSize > math.MaxInt64 {
		return nil, fmt.Errorf("invalid GGUF reader or size")
	}
	f = &boundedGGUFReader{ctx: ctx, reader: f, size: int64(fileSize), remaining: ggufReadBudget}
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return nil, err
	}
	var magic [4]byte
	if _, err := io.ReadFull(f, magic[:]); err != nil {
		return nil, err
	}
	if string(magic[:]) != "GGUF" {
		return nil, fmt.Errorf("не GGUF: неверная сигнатура")
	}
	info := &GGUFInfo{Metadata: map[string]string{}, NumericArrays: map[string][]int64{}, StringArrays: map[string][]string{}, TensorShapes: map[string][]uint64{}, TensorTypes: map[string]uint32{}, TensorOffsets: map[string]uint64{}, TensorI64Data: map[string][]int64{}}
	if err := binary.Read(f, binary.LittleEndian, &info.Version); err != nil {
		return nil, err
	}
	if info.Version < 2 || info.Version > 3 {
		return nil, fmt.Errorf("неподдерживаемая версия GGUF %d", info.Version)
	}
	if err := binary.Read(f, binary.LittleEndian, &info.TensorCount); err != nil {
		return nil, err
	}
	if err := binary.Read(f, binary.LittleEndian, &info.KVCount); err != nil {
		return nil, err
	}
	if info.KVCount > ggufMaxMetadata || info.TensorCount > ggufMaxTensors {
		return nil, ErrGGUFLimit
	}
	seenKeys := make(map[string]struct{})
	for i := uint64(0); i < info.KVCount; i++ {
		key, err := readGGUFString(f)
		if err != nil {
			return nil, fmt.Errorf("metadata key %d: %w", i, err)
		}
		if _, ok := seenKeys[key]; ok {
			return nil, fmt.Errorf("duplicate GGUF metadata key")
		}
		seenKeys[key] = struct{}{}
		var typ uint32
		if err := binary.Read(f, binary.LittleEndian, &typ); err != nil {
			return nil, err
		}
		if typ == ggufArray && ggufKeepNumericArrayValues(key) {
			vals, err := readGGUFIntArray(f, 4096)
			if err != nil {
				return nil, fmt.Errorf("metadata %s: %w", key, err)
			}
			info.NumericArrays[key] = vals
			info.Metadata[key] = fmt.Sprintf("[array:%d]", len(vals))
			continue
		}
		if typ == ggufArray && ggufKeepStringArrayValues(key) {
			vals, err := readGGUFStringArray(f, 65536)
			if err != nil {
				return nil, fmt.Errorf("metadata %s: %w", key, err)
			}
			info.StringArrays[key] = vals
			info.Metadata[key] = fmt.Sprintf("[array:%d]", len(vals))
			continue
		}
		if key == "tokenizer.ggml.tokens" && typ == ggufArray {
			var elem uint32
			if err := binary.Read(f, binary.LittleEndian, &elem); err != nil {
				return nil, err
			}
			var n uint64
			if err := binary.Read(f, binary.LittleEndian, &n); err != nil {
				return nil, err
			}
			if elem != ggufString {
				return nil, fmt.Errorf("tokenizer tokens array is not string")
			}
			if n > ggufMaxArrayItems {
				return nil, ErrGGUFLimit
			}
			h := sha256.New()
			var lb [8]byte
			for j := uint64(0); j < n; j++ {
				tok, e := readGGUFString(f)
				if e != nil {
					return nil, e
				}
				if isGGUFEOGTokenText(tok) {
					if uint64(len(info.EOGTokenIDs)) >= ggufMaxEOG {
						return nil, ErrGGUFLimit
					}
					info.EOGTokenIDs = append(info.EOGTokenIDs, int64(j))
				}
				binary.LittleEndian.PutUint64(lb[:], uint64(len(tok)))
				_, _ = h.Write(lb[:])
				_, _ = h.Write([]byte(tok))
			}
			info.VocabCount = n
			info.VocabSHA256 = hex.EncodeToString(h.Sum(nil))
			continue
		}
		val, arrCount, err := readGGUFValue(f, typ)
		if err != nil {
			return nil, fmt.Errorf("metadata %s: %w", key, err)
		}
		if val != "" {
			info.Metadata[key] = val
		} else if arrCount > 0 {

			info.Metadata[key] = fmt.Sprintf("[array:%d]", arrCount)
		}
		switch key {
		case "general.architecture":
			info.Architecture = val
		case "general.name":
			info.Name = val
		case "general.type":
			info.Type = val
		case "tokenizer.ggml.tokens":
			if arrCount > 0 {
				info.VocabCount = arrCount
			}
		case "tokenizer.ggml.model":
			info.TokenizerModel = val
		}
	}
	for _, key := range []string{
		"tokenizer.ggml.eos_token_id",
		"tokenizer.ggml.eot_token_id",
		"tokenizer.ggml.eom_token_id",
	} {
		raw := strings.TrimSpace(info.Metadata[key])
		if raw == "" {
			continue
		}
		if id, e := strconv.ParseInt(raw, 10, 64); e == nil && id >= 0 {
			info.EOGTokenIDs = appendUniqueInt64(info.EOGTokenIDs, id)
		}
	}
	sort.Slice(info.EOGTokenIDs, func(i, j int) bool { return info.EOGTokenIDs[i] < info.EOGTokenIDs[j] })

	maxNames := info.TensorCount
	if maxNames > 8192 {
		maxNames = 8192
	}
	for i := uint64(0); i < info.TensorCount; i++ {
		name, err := readGGUFString(f)
		if err != nil {
			return nil, fmt.Errorf("tensor name %d: %w", i, err)
		}
		var nd uint32
		if err := binary.Read(f, binary.LittleEndian, &nd); err != nil {
			return nil, err
		}
		if nd > 8 {
			return nil, fmt.Errorf("подозрительное число измерений tensor %s: %d", name, nd)
		}
		dims := make([]uint64, 0, nd)
		for d := uint32(0); d < nd; d++ {
			var dim uint64
			if err := binary.Read(f, binary.LittleEndian, &dim); err != nil {
				return nil, err
			}
			dims = append(dims, dim)
		}
		var typ uint32
		if err := binary.Read(f, binary.LittleEndian, &typ); err != nil {
			return nil, err
		}
		var off uint64
		if err := binary.Read(f, binary.LittleEndian, &off); err != nil {
			return nil, err
		}
		keepTensor := i < maxNames || ggufAlwaysKeepTensorName(name)
		if keepTensor {
			info.TensorNames = append(info.TensorNames, name)
			info.TensorShapes[name] = dims
			info.TensorTypes[name] = typ
			info.TensorOffsets[name] = off
		}
	}

	if err := readGGUFSelectedTensorData(f, info, fileSize); err != nil {
		return nil, err
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return info, nil
}

func isGGUFEOGTokenText(tok string) bool {
	v := strings.ToLower(strings.TrimSpace(tok))
	switch v {
	case "</s>", "<eos>", "<|eos|>",
		"<|end|>", "<|endoftext|>", "<|end_of_text|>",
		"<|im_end|>", "<|eot|>", "<|eot_id|>",
		"<|eom|>", "<|eom_id|>", "<|end_of_turn|>",
		"<end_of_turn>", "<|endofturn|>", "<|end_of_message|>",
		"<|endofmessage|>", "<|end_of_completion|>":
		return true
	default:
		return false
	}
}

func appendUniqueInt64(dst []int64, v int64) []int64 {
	for _, x := range dst {
		if x == v {
			return dst
		}
	}
	return append(dst, v)
}

func readGGUFSelectedTensorData(f io.ReadSeeker, info *GGUFInfo, fileSize uint64) error {
	if f == nil || info == nil {
		return nil
	}
	pos, err := f.Seek(0, io.SeekCurrent)
	if err != nil {
		return err
	}
	alignment := uint64(32)
	if raw := strings.TrimSpace(info.Metadata["general.alignment"]); raw != "" {
		if n, e := strconv.ParseUint(raw, 10, 64); e == nil && n > 0 && n <= 1<<20 {
			alignment = n
		}
	}
	dataBase, ok := alignUint64(uint64(pos), alignment)
	if !ok {
		return fmt.Errorf("GGUF data offset overflow")
	}
	for _, name := range []string{"d2t"} {
		shape, ok := info.TensorShapes[name]
		if !ok || len(shape) != 1 || shape[0] == 0 || shape[0] > 1_000_000 {
			continue
		}
		if info.TensorTypes[name] != ggmlTypeI64 {
			continue
		}
		off, ok := info.TensorOffsets[name]
		if !ok || off > ^uint64(0)-dataBase {
			continue
		}
		start := dataBase + off
		if shape[0] > ^uint64(0)/8 {
			continue
		}
		bytes := shape[0] * 8
		if start > fileSize || bytes > fileSize-start {

			continue
		}
		if _, err := f.Seek(int64(start), io.SeekStart); err != nil {
			return err
		}
		vals := make([]int64, shape[0])
		if err := binary.Read(f, binary.LittleEndian, vals); err != nil {
			return fmt.Errorf("tensor %s data: %w", name, err)
		}
		info.TensorI64Data[name] = vals
	}
	return nil
}

func alignUint64(v, alignment uint64) (uint64, bool) {
	if alignment == 0 {
		return v, true
	}
	rem := v % alignment
	if rem == 0 {
		return v, true
	}
	add := alignment - rem
	if v > ^uint64(0)-add {
		return 0, false
	}
	return v + add, true
}

func readGGUFString(r io.Reader) (string, error) {
	var n uint64
	if err := binary.Read(r, binary.LittleEndian, &n); err != nil {
		return "", err
	}
	if n > 64<<20 {
		return "", fmt.Errorf("слишком длинная строка %d", n)
	}
	if br, ok := r.(*boundedGGUFReader); ok {
		if err := br.allowRead(n); err != nil {
			return "", err
		}
	}
	b := make([]byte, int(n))
	if _, err := io.ReadFull(r, b); err != nil {
		return "", err
	}
	return string(b), nil
}

func ggufKeepNumericArrayValues(key string) bool {
	k := strings.ToLower(strings.TrimSpace(key))
	return k == "audiocpp.embedded_files.offsets" ||
		k == "asr.tdt.durations" ||
		strings.HasSuffix(k, ".target_layers") ||
		strings.HasSuffix(k, ".attention.compress_ratios") ||
		strings.HasSuffix(k, ".expert_feed_forward_length")
}

func ggufKeepStringArrayValues(key string) bool {
	k := strings.ToLower(strings.TrimSpace(key))
	switch k {
	case "audiocpp.embedded_files.names",
		"nemo_speech.components",
		"pnc.punct.labels",
		"pnc.capit.labels",
		"pnc.tokenizer.vocab",
		"magpietts.speaker_names":
		return true
	}
	return false
}

func readGGUFStringArray(r io.Reader, maxItems uint64) ([]string, error) {
	var elem uint32
	if err := binary.Read(r, binary.LittleEndian, &elem); err != nil {
		return nil, err
	}
	var n uint64
	if err := binary.Read(r, binary.LittleEndian, &n); err != nil {
		return nil, err
	}
	if elem != ggufString {
		return nil, fmt.Errorf("ожидался массив строк, найден тип %d", elem)
	}
	if n > maxItems {
		return nil, fmt.Errorf("слишком большой строковый массив %d (предел %d)", n, maxItems)
	}
	vals := make([]string, 0, n)
	var total uint64
	for i := uint64(0); i < n; i++ {
		v, err := readGGUFString(r)
		if err != nil {
			return nil, err
		}
		total += uint64(len(v))
		if total > 64<<20 {
			return nil, fmt.Errorf("строковый массив metadata превышает 64 МиБ")
		}
		vals = append(vals, v)
	}
	return vals, nil
}

func readGGUFIntArray(r io.Reader, maxItems uint64) ([]int64, error) {
	var elem uint32
	if err := binary.Read(r, binary.LittleEndian, &elem); err != nil {
		return nil, err
	}
	var n uint64
	if err := binary.Read(r, binary.LittleEndian, &n); err != nil {
		return nil, err
	}
	if n > maxItems {
		return nil, fmt.Errorf("слишком большой целочисленный массив %d (предел %d)", n, maxItems)
	}
	vals := make([]int64, n)
	for i := uint64(0); i < n; i++ {
		switch elem {
		case ggufUint8:
			var v uint8
			if err := binary.Read(r, binary.LittleEndian, &v); err != nil {
				return nil, err
			}
			vals[i] = int64(v)
		case ggufInt8:
			var v int8
			if err := binary.Read(r, binary.LittleEndian, &v); err != nil {
				return nil, err
			}
			vals[i] = int64(v)
		case ggufUint16:
			var v uint16
			if err := binary.Read(r, binary.LittleEndian, &v); err != nil {
				return nil, err
			}
			vals[i] = int64(v)
		case ggufInt16:
			var v int16
			if err := binary.Read(r, binary.LittleEndian, &v); err != nil {
				return nil, err
			}
			vals[i] = int64(v)
		case ggufUint32:
			var v uint32
			if err := binary.Read(r, binary.LittleEndian, &v); err != nil {
				return nil, err
			}
			vals[i] = int64(v)
		case ggufInt32:
			var v int32
			if err := binary.Read(r, binary.LittleEndian, &v); err != nil {
				return nil, err
			}
			vals[i] = int64(v)
		case ggufUint64:
			var v uint64
			if err := binary.Read(r, binary.LittleEndian, &v); err != nil {
				return nil, err
			}
			if v > uint64(1<<63-1) {
				return nil, fmt.Errorf("значение integer-array[%d]=%d не помещается в int64", i, v)
			}
			vals[i] = int64(v)
		case ggufInt64:
			var v int64
			if err := binary.Read(r, binary.LittleEndian, &v); err != nil {
				return nil, err
			}
			vals[i] = v
		default:
			return nil, fmt.Errorf("ожидался массив целых чисел, найден тип %d", elem)
		}
	}
	return vals, nil
}

func readGGUFValue(r io.Reader, typ uint32) (string, uint64, error) {
	switch typ {
	case ggufUint8:
		var v uint8
		e := binary.Read(r, binary.LittleEndian, &v)
		return fmt.Sprint(v), 0, e
	case ggufInt8:
		var v int8
		e := binary.Read(r, binary.LittleEndian, &v)
		return fmt.Sprint(v), 0, e
	case ggufUint16:
		var v uint16
		e := binary.Read(r, binary.LittleEndian, &v)
		return fmt.Sprint(v), 0, e
	case ggufInt16:
		var v int16
		e := binary.Read(r, binary.LittleEndian, &v)
		return fmt.Sprint(v), 0, e
	case ggufUint32:
		var v uint32
		e := binary.Read(r, binary.LittleEndian, &v)
		return fmt.Sprint(v), 0, e
	case ggufInt32:
		var v int32
		e := binary.Read(r, binary.LittleEndian, &v)
		return fmt.Sprint(v), 0, e
	case ggufFloat32:
		var v float32
		e := binary.Read(r, binary.LittleEndian, &v)
		return fmt.Sprint(v), 0, e
	case ggufBool:
		var v uint8
		e := binary.Read(r, binary.LittleEndian, &v)
		return fmt.Sprint(v != 0), 0, e
	case ggufString:
		s, e := readGGUFString(r)
		return s, 0, e
	case ggufUint64:
		var v uint64
		e := binary.Read(r, binary.LittleEndian, &v)
		return fmt.Sprint(v), 0, e
	case ggufInt64:
		var v int64
		e := binary.Read(r, binary.LittleEndian, &v)
		return fmt.Sprint(v), 0, e
	case ggufFloat64:
		var v float64
		e := binary.Read(r, binary.LittleEndian, &v)
		return fmt.Sprint(v), 0, e
	case ggufArray:
		var elem uint32
		if e := binary.Read(r, binary.LittleEndian, &elem); e != nil {
			return "", 0, e
		}
		var n uint64
		if e := binary.Read(r, binary.LittleEndian, &n); e != nil {
			return "", 0, e
		}
		if n > ggufMaxArrayItems {
			return "", 0, ErrGGUFLimit
		}

		if elem == ggufString {
			for i := uint64(0); i < n; i++ {
				if _, e := readGGUFString(r); e != nil {
					return "", 0, e
				}
			}
			return "", n, nil
		}
		sz := map[uint32]int64{ggufUint8: 1, ggufInt8: 1, ggufBool: 1, ggufUint16: 2, ggufInt16: 2, ggufUint32: 4, ggufInt32: 4, ggufFloat32: 4, ggufUint64: 8, ggufInt64: 8, ggufFloat64: 8}[elem]
		if sz == 0 {
			return "", 0, fmt.Errorf("неизвестный тип элемента массива %d", elem)
		}
		if s, ok := r.(io.Seeker); ok {
			_, e := s.Seek(int64(n)*sz, io.SeekCurrent)
			return "", n, e
		}
		_, e := io.CopyN(io.Discard, r, int64(n)*sz)
		return "", n, e
	default:
		return "", 0, fmt.Errorf("неизвестный GGUF metadata type %d", typ)
	}
}

func IsCrispEmbedCandidate(c Component) bool {
	if c.GGUF == nil {
		return false
	}

	if _, ok := ggufDecisionType(c.GGUF); ok {
		return false
	}

	typ := strings.ToLower(strings.TrimSpace(c.GGUF.Type))
	switch typ {
	case "mmproj", "projector", "adapter", "imatrix", "draft", "dflash", "mtp", "eagle3", "dspark":
		return false
	}
	arch := strings.ToLower(strings.TrimSpace(c.GGUF.Architecture))
	switch arch {
	case "clip", "eagle3", "dflash", "whisper", "qwen3tts", "pockettts", "wavtokenizer-dec":
		return false
	}
	lowRole := strings.ToLower(c.Role)
	if isProjectorRole(lowRole) || isDraftRole(lowRole) {
		return false
	}

	identity := strings.ToLower(c.Name + " " + c.Family + " " + c.GGUF.Name)
	if hasEmbeddingIdentity(identity) || hasRerankerIdentity(identity) {
		return true
	}
	if ggufHasEmbeddingPurposeMetadata(c.GGUF) || ggufHasClassifierTensors(c.GGUF) {
		return true
	}

	switch arch {
	case "bert", "xlm-roberta", "xlm_roberta", "modernbert", "nomic-bert", "nomic_bert", "mpnet", "deberta", "pangu_embed", "pangu-embed", "llama_embed", "llama-embed":
		return true
	}
	return false
}

func hasEmbeddingIdentity(s string) bool {
	s = strings.ToLower(s)
	return strings.Contains(s, "embedding") || strings.Contains(s, "embeddings") ||
		strings.Contains(s, "embedder") || strings.Contains(s, "embed-") || strings.Contains(s, "-embed")
}

func hasRerankerIdentity(s string) bool {
	s = strings.ToLower(s)
	return strings.Contains(s, "reranker") || strings.Contains(s, "rerank") || strings.Contains(s, "re-ranker")
}

func ggufHasEmbeddingPurposeMetadata(info *GGUFInfo) bool {
	if info == nil {
		return false
	}
	for k, v := range info.Metadata {
		lk := strings.ToLower(strings.TrimSpace(k))
		lv := strings.ToLower(strings.TrimSpace(v))

		if strings.Contains(lk, "pooling_type") || strings.Contains(lk, "classifier_activation") ||
			strings.Contains(lk, "sentence_embedding") || strings.Contains(lk, "sentence-transformer") {
			return true
		}
		if strings.Contains(lk, "general.description") || strings.Contains(lk, "general.name") || strings.Contains(lk, "general.basename") {
			if hasEmbeddingIdentity(lv) || hasRerankerIdentity(lv) || strings.Contains(lv, "sentence transformer") {
				return true
			}
		}
	}
	return false
}

func ggufHasClassifierTensors(info *GGUFInfo) bool {
	if info == nil {
		return false
	}
	for _, n := range info.TensorNames {
		l := strings.ToLower(n)
		if strings.Contains(l, "classifier") || strings.Contains(l, "rerank") || strings.Contains(l, "sentence_embedding") || strings.Contains(l, "pooler") {
			return true
		}
	}
	return false
}

func ggufArchitectureUsuallyGenerative(arch string) bool {
	a := strings.ToLower(strings.TrimSpace(arch))
	if a == "" {
		return false
	}
	prefixes := []string{
		"qwen", "llama", "mistral", "mixtral", "ministral", "gemma", "phi", "smollm", "muse-glimmer",
		"deepseek", "exaone", "granite", "command-r", "command_r", "falcon", "olmo", "glm", "chatglm",
		"gpt-oss", "gptoss", "hunyuan", "minicpm", "rwkv", "stablelm", "solar", "yi", "internlm", "baichuan",
	}
	for _, p := range prefixes {
		if strings.HasPrefix(a, p) {
			return true
		}
	}
	return false
}

func ggufLooksLikeReranker(info *GGUFInfo) bool {
	if info == nil {
		return false
	}
	for k, v := range info.Metadata {
		l := strings.ToLower(k + " " + v)
		if strings.Contains(l, "rerank") || strings.Contains(l, "classifier_activation") {
			return true
		}
	}
	for _, n := range info.TensorNames {
		l := strings.ToLower(n)
		if strings.Contains(l, "classifier") || strings.Contains(l, "rerank") {
			return true
		}
	}
	return false
}

var ggufBlockTensorRE = regexp.MustCompile(`(?:^|\.)(?:blk|block|layers?|h)\.(\d+)(?:\.|$)`)

func ggufDeclaredBlockCount(info *GGUFInfo) int {
	if info == nil {
		return -1
	}
	arch := strings.ToLower(strings.TrimSpace(info.Architecture))
	if arch != "" {
		if v := strings.TrimSpace(info.Metadata[arch+".block_count"]); v != "" {
			if n, err := strconv.Atoi(v); err == nil && n > 0 {
				return n
			}
		}
	}
	best := -1
	for k, v := range info.Metadata {
		lk := strings.ToLower(strings.TrimSpace(k))
		if !strings.HasSuffix(lk, ".block_count") || strings.Contains(lk, "mtp") || strings.Contains(lk, "draft") || strings.Contains(lk, "next") {
			continue
		}
		if n, err := strconv.Atoi(strings.TrimSpace(v)); err == nil && n > best {
			best = n
		}
	}
	return best
}

func ggufObservedBlockStats(info *GGUFInfo) (maxIndex int, unique int) {
	maxIndex = -1
	seen := map[int]bool{}
	if info == nil {
		return -1, 0
	}
	for _, name := range info.TensorNames {
		m := ggufBlockTensorRE.FindStringSubmatch(strings.ToLower(name))
		if len(m) != 2 {
			continue
		}
		n, err := strconv.Atoi(m[1])
		if err != nil {
			continue
		}
		seen[n] = true
		if n > maxIndex {
			maxIndex = n
		}
	}
	return maxIndex, len(seen)
}

func ggufLooksLikeFullBackbone(info *GGUFInfo) bool {
	if info == nil || !ggufArchitectureUsuallyGenerative(strings.ToLower(strings.TrimSpace(info.Architecture))) {
		return false
	}
	declared := ggufDeclaredBlockCount(info)
	maxIndex, unique := ggufObservedBlockStats(info)
	if declared > 0 && maxIndex >= declared-1 && unique >= 4 {
		return true
	}
	if unique >= 8 && (info.VocabCount > 0 || info.TokenizerModel != "") {
		return true
	}
	return false
}

func ggufHasIntegratedMTP(info *GGUFInfo, filename string) bool {
	if info == nil {
		return false
	}
	typ := strings.ToLower(strings.TrimSpace(info.Type))
	if typ == "mtp" || typ == "draft" || typ == "dflash" {
		return false
	}
	arch := strings.ToLower(strings.TrimSpace(info.Architecture))

	if strings.HasPrefix(arch, "gemma4") {
		return false
	}
	if !ggufArchitectureUsuallyGenerative(arch) {
		return false
	}
	declared := ggufDeclaredBlockCount(info)
	maxIndex, _ := ggufObservedBlockStats(info)

	if declared > 0 && maxIndex >= declared {
		return true
	}
	for _, n := range info.TensorNames {
		l := strings.ToLower(n)
		if strings.Contains(l, "mtp") || strings.Contains(l, "nextn") || strings.Contains(l, "next_n") || strings.Contains(l, "next-token") {
			if ggufLooksLikeFullBackbone(info) {
				return true
			}
		}
	}
	identity := strings.ToLower(filename + " " + info.Name + " " + info.Metadata["general.basename"] + " " + info.Metadata["general.description"])
	base := strings.ToLower(filename)
	externalPrefix := strings.HasPrefix(base, "mtp-") || strings.HasPrefix(base, "mtp_") || strings.HasPrefix(base, "draft-") || strings.HasPrefix(base, "draft_")
	if !externalPrefix && strings.Contains(identity, "mtp") && ggufLooksLikeFullBackbone(info) {
		return true
	}
	return false
}

// ggufSpeculativeKind identifies a GGUF speculative sidecar by structural
// metadata/tensors first and by filename only as a weak legacy fallback.
func ggufSpeculativeKind(info *GGUFInfo, filename string) string {
	if info == nil {
		return ""
	}
	typ := strings.ToLower(strings.TrimSpace(info.Type))
	arch := strings.ToLower(strings.TrimSpace(info.Architecture))
	identity := strings.ToLower(filename + " " + info.Name + " " + info.Metadata["general.basename"] + " " + info.Metadata["general.description"])

	if arch == "gemma4-assistant" || arch == "gemma4_assistant" {
		return "draft-mtp"
	}
	if arch == "eagle3" {
		return "draft-eagle3"
	}
	if arch == "dflash" {
		if ggufLooksLikeDSpark(info, identity) {
			return "draft-dspark"
		}
		return "draft-dflash"
	}
	switch typ {
	case "mtp":
		return "draft-mtp"
	case "dflash":
		if ggufLooksLikeDSpark(info, identity) {
			return "draft-dspark"
		}
		return "draft-dflash"
	case "draft":
		return "draft-simple"
	}

	if ggufHasMetaSuffix(info, ".target_layers") && ggufHasMetaSuffix(info, ".target_hidden_size") && ggufHasTensorLike(info, "fc.weight") {
		return "draft-eagle3"
	}

	if !ggufLooksLikeFullBackbone(info) {
		switch {
		case strings.Contains(identity, "eagle3") || strings.Contains(identity, "eagle-3"):
			return "draft-eagle3"
		case strings.Contains(identity, "dspark") || strings.Contains(identity, "deep spec"):
			return "draft-dspark"
		case strings.Contains(identity, "dflash"):
			return "draft-dflash"
		case strings.HasPrefix(strings.ToLower(filename), "mtp-") || strings.HasPrefix(strings.ToLower(filename), "mtp_"):
			return "draft-mtp"
		case strings.Contains(identity, "draft") || strings.Contains(identity, "speculator") || strings.Contains(identity, "speculative"):
			return "draft-simple"
		}
	}
	return ""
}

func ggufLooksLikeDSpark(info *GGUFInfo, identity string) bool {
	if info == nil {
		return false
	}
	identity = strings.ToLower(identity)
	if strings.Contains(identity, "dspark") || strings.Contains(identity, "deep spec") {
		return true
	}
	for _, n := range info.TensorNames {
		l := strings.ToLower(n)
		if strings.Contains(l, "markov") || strings.Contains(l, "dspark") || strings.Contains(l, "conf_proj") || strings.Contains(l, "confidence") {
			return true
		}
	}
	return false
}

func ggufHasMetaSuffix(info *GGUFInfo, suffix string) bool {
	if info == nil {
		return false
	}
	suffix = strings.ToLower(suffix)
	for k := range info.Metadata {
		if strings.HasSuffix(strings.ToLower(k), suffix) {
			return true
		}
	}
	return false
}

func ggufAlwaysKeepTensorName(name string) bool {
	l := strings.ToLower(strings.TrimSpace(name))
	switch l {
	case "d2t", "fc.weight", "token_embd.weight", "output.weight", "output_norm.weight",
		"enc.output_norm.weight", "markov_w1.weight", "markov_w2.weight", "conf_proj.weight", "conf_proj.bias":
		return true
	}
	return strings.Contains(l, "mtp") || strings.Contains(l, "nextn") ||
		strings.Contains(l, "next_n") || strings.Contains(l, "markov") ||
		strings.Contains(l, "conf_proj") || strings.Contains(l, "confidence") ||
		strings.Contains(l, "selector_predecessor") || strings.Contains(l, "selector_successor") ||
		strings.Contains(l, "selector_hidden") || strings.Contains(l, "attn_conv_base") ||
		strings.Contains(l, "attn_conv_proj") || strings.Contains(l, "ffn_conv_base") ||
		strings.Contains(l, "ffn_conv_proj") || strings.Contains(l, "lilicorr.") ||
		strings.Contains(l, "hc_") || strings.Contains(l, "output_hc_") ||
		strings.Contains(l, "attn_q_a") || strings.Contains(l, "attn_q_b") ||
		strings.Contains(l, "attn_kv") || strings.Contains(l, "attn_sinks") ||
		strings.Contains(l, "attn_output_a") || strings.Contains(l, "attn_output_b") ||
		strings.Contains(l, "ffn_gate_inp") || strings.Contains(l, "exp_probs_b") ||
		strings.Contains(l, "ffn_gate_exps") || strings.Contains(l, "ffn_down_exps") ||
		strings.Contains(l, "ffn_up_exps") || strings.Contains(l, "ffn_gate_shexp") ||
		strings.Contains(l, "ffn_down_shexp") || strings.Contains(l, "ffn_up_shexp")
}

func ggufHasTensorLike(info *GGUFInfo, needle string) bool {
	if info == nil {
		return false
	}
	needle = strings.ToLower(needle)
	for _, n := range info.TensorNames {
		if strings.Contains(strings.ToLower(n), needle) {
			return true
		}
	}
	return false
}

func ggufTensorShape(info *GGUFInfo, name string) ([]uint64, bool) {
	if info == nil {
		return nil, false
	}
	for n, dims := range info.TensorShapes {
		if strings.EqualFold(strings.TrimSpace(n), strings.TrimSpace(name)) {
			return dims, true
		}
	}
	return nil, false
}

// ggmlTypeI64 is pinned to the embedded llama.cpp v0.7.0 runtime
// (commit 620d2225cc436ab0b001e3200e590e3b286ef9ab). The GGUF tensor
// descriptor stores enum ggml_type, where I64 is 27 in that runtime.
const ggmlTypeI64 uint32 = 27

func ggufTensorType(info *GGUFInfo, name string) (uint32, bool) {
	if info == nil {
		return 0, false
	}
	for n, typ := range info.TensorTypes {
		if strings.EqualFold(strings.TrimSpace(n), strings.TrimSpace(name)) {
			return typ, true
		}
	}
	return 0, false
}

func ggufMetaExact(info *GGUFInfo, key string) (string, bool) {
	if info == nil {
		return "", false
	}
	for k, v := range info.Metadata {
		if strings.EqualFold(strings.TrimSpace(k), strings.TrimSpace(key)) {
			return strings.TrimSpace(v), true
		}
	}
	return "", false
}

func ggufMetaUintExact(info *GGUFInfo, key string) (uint64, bool) {
	v, ok := ggufMetaExact(info, key)
	if !ok || strings.HasPrefix(v, "[array:") {
		return 0, false
	}
	n, err := strconv.ParseUint(strings.TrimSpace(v), 10, 64)
	if err != nil {
		return 0, false
	}
	return n, true
}

func ggufMetaBoolExact(info *GGUFInfo, key string) (bool, bool) {
	v, ok := ggufMetaExact(info, key)
	if !ok {
		return false, false
	}
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "true", "1":
		return true, true
	case "false", "0":
		return false, true
	default:
		return false, false
	}
}

func ggufHasMetaPrefix(info *GGUFInfo, prefix string) bool {
	if info == nil {
		return false
	}
	prefix = strings.ToLower(strings.TrimSpace(prefix))
	for k := range info.Metadata {
		if strings.HasPrefix(strings.ToLower(strings.TrimSpace(k)), prefix) {
			return true
		}
	}
	return false
}

func ggufMetaBySuffix(info *GGUFInfo, suffix string) (string, bool) {
	if info == nil {
		return "", false
	}
	suffix = strings.ToLower(strings.TrimSpace(suffix))
	for k, v := range info.Metadata {
		if strings.HasSuffix(strings.ToLower(strings.TrimSpace(k)), suffix) {
			return strings.TrimSpace(v), true
		}
	}
	return "", false
}

func ggufMetaUintBySuffix(info *GGUFInfo, suffix string) (uint64, bool) {
	v, ok := ggufMetaBySuffix(info, suffix)
	if !ok || strings.HasPrefix(v, "[array:") {
		return 0, false
	}
	n, err := strconv.ParseUint(strings.TrimSpace(v), 10, 64)
	if err != nil {
		return 0, false
	}
	return n, true
}

func ggufMetaArrayCountBySuffix(info *GGUFInfo, suffix string) (uint64, bool) {
	v, ok := ggufMetaBySuffix(info, suffix)
	if !ok || !strings.HasPrefix(v, "[array:") || !strings.HasSuffix(v, "]") {
		return 0, false
	}
	n, err := strconv.ParseUint(strings.TrimSuffix(strings.TrimPrefix(v, "[array:"), "]"), 10, 64)
	if err != nil {
		return 0, false
	}
	return n, true
}

func ggufMetaIntArrayBySuffix(info *GGUFInfo, suffix string) ([]int64, bool) {
	if info == nil {
		return nil, false
	}
	suffix = strings.ToLower(strings.TrimSpace(suffix))
	for k, v := range info.NumericArrays {
		if strings.HasSuffix(strings.ToLower(strings.TrimSpace(k)), suffix) {
			out := append([]int64(nil), v...)
			return out, true
		}
	}
	return nil, false
}

func ggufSpeculativeVocabPolicy(info *GGUFInfo, kind string) string {
	switch kind {
	case "draft-eagle3", "draft-dflash", "draft-dspark":
		if _, ok := ggufTensorShape(info, "d2t"); ok {
			return "target-mapped"
		}
	}
	return "shared-tokenizer"
}
