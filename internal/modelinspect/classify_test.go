// Extracted from OmniLoom OModel Builder 9.3.6 AI; see UPSTREAM.md.
package modelinspect

import (
	"archive/zip"
	"encoding/binary"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func writeStr(t *testing.T, f *os.File, s string) {
	t.Helper()
	_ = binary.Write(f, binary.LittleEndian, uint64(len(s)))
	_, _ = f.Write([]byte(s))
}

func fakeGGUF(t *testing.T, path, name, arch string, vocab int) {
	t.Helper()
	f, e := os.Create(path)
	if e != nil {
		t.Fatal(e)
	}
	defer f.Close()
	_, _ = f.Write([]byte("GGUF"))
	_ = binary.Write(f, binary.LittleEndian, uint32(3))
	_ = binary.Write(f, binary.LittleEndian, uint64(0))
	kv := uint64(3)
	_ = binary.Write(f, binary.LittleEndian, kv)
	writeStr(t, f, "general.architecture")
	_ = binary.Write(f, binary.LittleEndian, uint32(ggufString))
	writeStr(t, f, arch)
	writeStr(t, f, "general.name")
	_ = binary.Write(f, binary.LittleEndian, uint32(ggufString))
	writeStr(t, f, name)
	writeStr(t, f, "tokenizer.ggml.tokens")
	_ = binary.Write(f, binary.LittleEndian, uint32(ggufArray))
	_ = binary.Write(f, binary.LittleEndian, uint32(ggufString))
	_ = binary.Write(f, binary.LittleEndian, uint64(vocab))
	for i := 0; i < vocab; i++ {
		writeStr(t, f, "x")
	}
}

func fakeGGUFToken(t *testing.T, path, name, arch string, tokens []string) {
	t.Helper()
	f, e := os.Create(path)
	if e != nil {
		t.Fatal(e)
	}
	defer f.Close()
	_, _ = f.Write([]byte("GGUF"))
	_ = binary.Write(f, binary.LittleEndian, uint32(3))
	_ = binary.Write(f, binary.LittleEndian, uint64(0))
	_ = binary.Write(f, binary.LittleEndian, uint64(3))
	writeStr(t, f, "general.architecture")
	_ = binary.Write(f, binary.LittleEndian, uint32(ggufString))
	writeStr(t, f, arch)
	writeStr(t, f, "general.name")
	_ = binary.Write(f, binary.LittleEndian, uint32(ggufString))
	writeStr(t, f, name)
	writeStr(t, f, "tokenizer.ggml.tokens")
	_ = binary.Write(f, binary.LittleEndian, uint32(ggufArray))
	_ = binary.Write(f, binary.LittleEndian, uint32(ggufString))
	_ = binary.Write(f, binary.LittleEndian, uint64(len(tokens)))
	for _, tok := range tokens {
		writeStr(t, f, tok)
	}
}

func fakeONNX(t *testing.T, path string) {
	t.Helper()
	if e := os.WriteFile(path, []byte{0x08, 0x08, 0x3a, 0x00}, 0644); e != nil {
		t.Fatal(e)
	}
}

func fakeTorch(t *testing.T, path string) {
	t.Helper()
	f, e := os.Create(path)
	if e != nil {
		t.Fatal(e)
	}
	z := zip.NewWriter(f)
	w, _ := z.Create("archive/code/test.py")
	_, _ = w.Write([]byte("x"))
	w, _ = z.Create("archive/constants.pkl")
	_, _ = w.Write([]byte{0x80, 0x02})
	w, _ = z.Create("archive/version")
	_, _ = w.Write([]byte("3"))
	_ = z.Close()
	_ = f.Close()
}

func TestPPOCRv6CurrentNeutralFilenames(t *testing.T) {
	d := filepath.Join(t.TempDir(), "PP-OCRv6-MAX-RU-EN")
	_ = os.MkdirAll(d, 0755)
	fixtures := []struct{ dir, file, cfg string }{
		{"det-medium", "inference.onnx", "model_type: det\nalgorithm: DB\nmodel_name: PP-OCRv6_medium_det\nPostProcess:\n  name: DBPostProcess\n"},
		{"rec-multi", "inference.onnx", "model_type: rec\nmodel_name: PP-OCRv6_medium_rec\ncharacter_dict_path: ppocrv6_dict.txt\nPostProcess:\n  name: CTCLabelDecode\n"},
		{"rec-ru", "model.onnx", "model_type: rec\nlanguage: russian cyrillic\ncharacter_dict_path: ppocrv5_cyrillic_dict.txt\nPostProcess:\n  name: CTCLabelDecode\n"},
	}
	for _, x := range fixtures {
		dir := filepath.Join(d, x.dir)
		_ = os.MkdirAll(dir, 0755)
		fakeONNX(t, filepath.Join(dir, x.file))
		_ = os.WriteFile(filepath.Join(dir, "inference.yml"), []byte(x.cfg), 0644)
	}
	_ = os.WriteFile(filepath.Join(d, "det-medium", "inference.json"), []byte(`{"model_type":"det","algorithm":"DB"}`), 0644)
	_ = os.WriteFile(filepath.Join(d, "rec-multi", "inference.json"), []byte(`{"model_type":"rec","model_name":"PP-OCRv6_medium_rec"}`), 0644)
	_ = os.WriteFile(filepath.Join(d, "rec-ru", "ppocrv5_cyrillic_dict.txt"), []byte("а\nб\nв\nг\nд\nе\nж\nз\nи\nй\nк\nл\n"), 0644)
	_ = os.WriteFile(filepath.Join(d, "rec-ru", "rec_keys.txt"), []byte("а\nб\nв\nг\nд\nе\nж\nз\nи\nй\nк\nл\n"), 0644)
	a := NewApp()
	an, e := a.AnalyzeDeterministic(d)
	if e != nil {
		t.Fatal(e)
	}
	if !an.Valid || an.Kind != "pp-ocrv6-max-ru-en" {
		t.Fatalf("current PP-OCRv6 layout must pass semantically: valid=%v kind=%s findings=%+v comps=%+v", an.Valid, an.Kind, an.Findings, an.Components)
	}
	roles := map[string]int{}
	for _, c := range an.Components {
		roles[c.Role]++
	}
	if roles["detector"] != 1 || roles["recognizer-ru"] != 1 || roles["recognizer-multi"] != 1 || roles["dictionary"] < 2 {
		t.Fatalf("semantic roles wrong: %+v", roles)
	}
}

func TestPPOCRv6IgnoresNeutralModelFilenames(t *testing.T) {
	d := filepath.Join(t.TempDir(), "bundle")
	_ = os.MkdirAll(d, 0755)
	parts := []struct{ dir, cfg string }{
		{"vision-front", "model_type: det\nalgorithm: DB\nPostProcess:\n  name: DBPostProcess\n"},
		{"latin-stack", "model_type: rec\nmodel_name: PP-OCRv6_medium_rec\ncharacter_dict_path: unified.txt\nPostProcess:\n  name: CTCLabelDecode\n"},
		{"cyr-stack", "model_type: rec\nlanguage: russian cyrillic\ncharacter_dict_path: letters.txt\nPostProcess:\n  name: CTCLabelDecode\n"},
	}
	for _, x := range parts {
		dir := filepath.Join(d, x.dir)
		_ = os.MkdirAll(dir, 0755)
		fakeONNX(t, filepath.Join(dir, "weights.onnx"))
		_ = os.WriteFile(filepath.Join(dir, "settings.yml"), []byte(x.cfg), 0644)
	}
	_ = os.WriteFile(filepath.Join(d, "cyr-stack", "letters.txt"), []byte("а\nб\nв\nг\nд\nе\nж\nз\nи\nй\n"), 0644)
	a := NewApp()
	an, e := a.AnalyzeDeterministic(d)
	if e != nil {
		t.Fatal(e)
	}
	if !an.Valid || an.Kind != "pp-ocrv6-max-ru-en" {
		t.Fatalf("semantic PP-OCR inference should not require canonical names: valid=%v kind=%s findings=%+v", an.Valid, an.Kind, an.Findings)
	}
}

func fakeGGUFBackboneWithType(t *testing.T, path, name, arch, typ string, blockCount int, tensorBlocks []int, vocab int) {
	t.Helper()
	f, e := os.Create(path)
	if e != nil {
		t.Fatal(e)
	}
	defer f.Close()
	_, _ = f.Write([]byte("GGUF"))
	_ = binary.Write(f, binary.LittleEndian, uint32(3))
	tensorNames := []string{"token_embd.weight", "output_norm.weight", "output.weight"}
	for _, b := range tensorBlocks {
		tensorNames = append(tensorNames, fmt.Sprintf("blk.%d.attn_q.weight", b))
	}
	_ = binary.Write(f, binary.LittleEndian, uint64(len(tensorNames)))
	_ = binary.Write(f, binary.LittleEndian, uint64(5))
	writeStr(t, f, "general.architecture")
	_ = binary.Write(f, binary.LittleEndian, uint32(ggufString))
	writeStr(t, f, arch)
	writeStr(t, f, "general.name")
	_ = binary.Write(f, binary.LittleEndian, uint32(ggufString))
	writeStr(t, f, name)
	writeStr(t, f, "general.type")
	_ = binary.Write(f, binary.LittleEndian, uint32(ggufString))
	writeStr(t, f, typ)
	writeStr(t, f, arch+".block_count")
	_ = binary.Write(f, binary.LittleEndian, uint32(ggufUint32))
	_ = binary.Write(f, binary.LittleEndian, uint32(blockCount))
	writeStr(t, f, "tokenizer.ggml.tokens")
	_ = binary.Write(f, binary.LittleEndian, uint32(ggufArray))
	_ = binary.Write(f, binary.LittleEndian, uint32(ggufString))
	_ = binary.Write(f, binary.LittleEndian, uint64(vocab))
	for i := 0; i < vocab; i++ {
		writeStr(t, f, fmt.Sprintf("tok%d", i))
	}
	for _, tn := range tensorNames {
		writeStr(t, f, tn)
		_ = binary.Write(f, binary.LittleEndian, uint32(1))
		_ = binary.Write(f, binary.LittleEndian, uint64(1))
		_ = binary.Write(f, binary.LittleEndian, uint32(0))
		_ = binary.Write(f, binary.LittleEndian, uint64(0))
	}
}

func fakeGGUFWithType(t *testing.T, path, name, arch, typ string, vocab int) {
	t.Helper()
	f, e := os.Create(path)
	if e != nil {
		t.Fatal(e)
	}
	defer f.Close()
	_, _ = f.Write([]byte("GGUF"))
	_ = binary.Write(f, binary.LittleEndian, uint32(3))
	_ = binary.Write(f, binary.LittleEndian, uint64(0))
	_ = binary.Write(f, binary.LittleEndian, uint64(4))
	writeStr(t, f, "general.architecture")
	_ = binary.Write(f, binary.LittleEndian, uint32(ggufString))
	writeStr(t, f, arch)
	writeStr(t, f, "general.name")
	_ = binary.Write(f, binary.LittleEndian, uint32(ggufString))
	writeStr(t, f, name)
	writeStr(t, f, "general.type")
	_ = binary.Write(f, binary.LittleEndian, uint32(ggufString))
	writeStr(t, f, typ)
	writeStr(t, f, "tokenizer.ggml.tokens")
	_ = binary.Write(f, binary.LittleEndian, uint32(ggufArray))
	_ = binary.Write(f, binary.LittleEndian, uint32(ggufString))
	_ = binary.Write(f, binary.LittleEndian, uint64(vocab))
	for i := 0; i < vocab; i++ {
		writeStr(t, f, fmt.Sprintf("tok%d", i))
	}
}

func fakeSpeculativeGGUF(t *testing.T, path, name, arch, typ string, vocab int, targetLayerCount int, targetHidden uint64, d2tRows int, dspark bool) {
	t.Helper()
	layers := make([]int32, targetLayerCount)
	for i := range layers {
		layers[i] = int32(i + 1)
	}
	fakeSpeculativeGGUFWithLayers(t, path, name, arch, typ, vocab, layers, targetHidden, d2tRows, dspark)
}

func fakeSpeculativeGGUFWithLayers(t *testing.T, path, name, arch, typ string, vocab int, targetLayers []int32, targetHidden uint64, d2tRows int, dspark bool) {
	t.Helper()
	draftHidden := targetHidden
	if draftHidden == 0 {
		draftHidden = 8
	}
	fakeSpeculativeGGUFWithContract(t, path, name, arch, typ, vocab, targetLayers, targetHidden, d2tRows, dspark, speculativeFixtureOptions{
		DraftHidden: draftHidden,
	})
}

type speculativeFixtureOptions struct {
	DraftHidden    uint64
	FCShape        []uint64
	D2TType        uint32
	OmitFC         bool
	OmitOutput     bool
	OmitMarkov     bool
	TokenShape     []uint64
	OutputShape    []uint64
	MarkovW1       []uint64
	MarkovW2       []uint64
	D2TValues      []int64
	TokenizerModel string
	TokenizerPre   string
	AddBOS         *bool
	AddEOS         *bool
	BOSID          *uint32
	EOSID          *uint32
	MaskID         *uint32
}

func fakeSpeculativeGGUFWithContract(t *testing.T, path, name, arch, typ string, vocab int, targetLayers []int32, targetHidden uint64, d2tRows int, dspark bool, opt speculativeFixtureOptions) {
	t.Helper()
	f, e := os.Create(path)
	if e != nil {
		t.Fatal(e)
	}
	defer f.Close()
	_, _ = f.Write([]byte("GGUF"))
	_ = binary.Write(f, binary.LittleEndian, uint32(3))

	draftHidden := opt.DraftHidden
	if draftHidden == 0 {
		draftHidden = targetHidden
	}
	if draftHidden == 0 {
		draftHidden = 8
	}

	type fakeTensor struct {
		name  string
		shape []uint64
		typ   uint32
	}
	var tensors []fakeTensor
	if !opt.OmitFC && len(targetLayers) > 0 {
		shape := opt.FCShape
		if len(shape) == 0 {
			fusionHidden := draftHidden
			if strings.EqualFold(arch, "eagle3") && targetHidden > 0 {
				fusionHidden = targetHidden
			}
			shape = []uint64{uint64(len(targetLayers)) * fusionHidden, draftHidden}
		}
		tensors = append(tensors, fakeTensor{name: "fc.weight", shape: shape, typ: 0})
	}
	if d2tRows > 0 {
		typ := opt.D2TType
		if typ == 0 {
			typ = ggmlTypeI64
		}
		tensors = append(tensors, fakeTensor{name: "d2t", shape: []uint64{uint64(d2tRows)}, typ: typ})
	}
	if len(opt.TokenShape) > 0 {
		tensors = append(tensors, fakeTensor{name: "token_embd.weight", shape: opt.TokenShape, typ: 0})
	}
	if !opt.OmitOutput && d2tRows > 0 {
		shape := opt.OutputShape
		if len(shape) == 0 {
			shape = []uint64{draftHidden, uint64(d2tRows)}
		}
		tensors = append(tensors, fakeTensor{name: "output.weight", shape: shape, typ: 0})
	} else if len(opt.OutputShape) > 0 {
		tensors = append(tensors, fakeTensor{name: "output.weight", shape: opt.OutputShape, typ: 0})
	}
	if dspark && !opt.OmitMarkov {
		w1 := opt.MarkovW1
		w2 := opt.MarkovW2
		rank := uint64(4)
		vocabRows := uint64(vocab)
		if vocabRows == 0 {
			vocabRows = 1
		}
		outRows := vocabRows
		if d2tRows > 0 {
			outRows = uint64(d2tRows)
		}
		if len(w1) == 0 {
			w1 = []uint64{rank, vocabRows}
		}
		if len(w2) == 0 {
			w2 = []uint64{rank, outRows}
		}
		tensors = append(tensors,
			fakeTensor{name: "markov_w1.weight", shape: w1, typ: 0},
			fakeTensor{name: "markov_w2.weight", shape: w2, typ: 0},
		)
	}

	_ = binary.Write(f, binary.LittleEndian, uint64(len(tensors)))
	kv := uint64(5)
	if opt.TokenizerModel != "" {
		kv++
	}
	if opt.TokenizerPre != "" {
		kv++
	}
	if opt.AddBOS != nil {
		kv++
	}
	if opt.AddEOS != nil {
		kv++
	}
	if opt.BOSID != nil {
		kv++
	}
	if opt.EOSID != nil {
		kv++
	}
	if opt.MaskID != nil {
		kv++
	}
	if len(targetLayers) > 0 {
		kv++
	}
	if targetHidden > 0 {
		kv++
	}
	if dspark {
		kv++
	}
	_ = binary.Write(f, binary.LittleEndian, kv)
	writeStr(t, f, "general.architecture")
	_ = binary.Write(f, binary.LittleEndian, uint32(ggufString))
	writeStr(t, f, arch)
	writeStr(t, f, "general.name")
	_ = binary.Write(f, binary.LittleEndian, uint32(ggufString))
	writeStr(t, f, name)
	writeStr(t, f, "general.type")
	_ = binary.Write(f, binary.LittleEndian, uint32(ggufString))
	writeStr(t, f, typ)
	writeStr(t, f, arch+".embedding_length")
	_ = binary.Write(f, binary.LittleEndian, uint32(ggufUint32))
	_ = binary.Write(f, binary.LittleEndian, uint32(draftHidden))
	if opt.TokenizerModel != "" {
		writeStr(t, f, "tokenizer.ggml.model")
		_ = binary.Write(f, binary.LittleEndian, uint32(ggufString))
		writeStr(t, f, opt.TokenizerModel)
	}
	if opt.TokenizerPre != "" {
		writeStr(t, f, "tokenizer.ggml.pre")
		_ = binary.Write(f, binary.LittleEndian, uint32(ggufString))
		writeStr(t, f, opt.TokenizerPre)
	}
	if opt.AddBOS != nil {
		writeStr(t, f, "tokenizer.ggml.add_bos_token")
		_ = binary.Write(f, binary.LittleEndian, uint32(ggufBool))
		if *opt.AddBOS {
			_ = binary.Write(f, binary.LittleEndian, uint8(1))
		} else {
			_ = binary.Write(f, binary.LittleEndian, uint8(0))
		}
	}
	if opt.AddEOS != nil {
		writeStr(t, f, "tokenizer.ggml.add_eos_token")
		_ = binary.Write(f, binary.LittleEndian, uint32(ggufBool))
		if *opt.AddEOS {
			_ = binary.Write(f, binary.LittleEndian, uint8(1))
		} else {
			_ = binary.Write(f, binary.LittleEndian, uint8(0))
		}
	}
	if opt.BOSID != nil {
		writeStr(t, f, "tokenizer.ggml.bos_token_id")
		_ = binary.Write(f, binary.LittleEndian, uint32(ggufUint32))
		_ = binary.Write(f, binary.LittleEndian, *opt.BOSID)
	}
	if opt.EOSID != nil {
		writeStr(t, f, "tokenizer.ggml.eos_token_id")
		_ = binary.Write(f, binary.LittleEndian, uint32(ggufUint32))
		_ = binary.Write(f, binary.LittleEndian, *opt.EOSID)
	}
	if opt.MaskID != nil {
		writeStr(t, f, "tokenizer.ggml.mask_token_id")
		_ = binary.Write(f, binary.LittleEndian, uint32(ggufUint32))
		_ = binary.Write(f, binary.LittleEndian, *opt.MaskID)
	}
	if len(targetLayers) > 0 {
		writeStr(t, f, arch+".target_layers")
		_ = binary.Write(f, binary.LittleEndian, uint32(ggufArray))
		_ = binary.Write(f, binary.LittleEndian, uint32(ggufInt32))
		_ = binary.Write(f, binary.LittleEndian, uint64(len(targetLayers)))
		for _, id := range targetLayers {
			_ = binary.Write(f, binary.LittleEndian, id)
		}
	}
	if targetHidden > 0 {
		writeStr(t, f, arch+".target_hidden_size")
		_ = binary.Write(f, binary.LittleEndian, uint32(ggufUint32))
		_ = binary.Write(f, binary.LittleEndian, uint32(targetHidden))
	}
	if dspark {
		writeStr(t, f, "dflash.block_size")
		_ = binary.Write(f, binary.LittleEndian, uint32(ggufUint32))
		_ = binary.Write(f, binary.LittleEndian, uint32(16))
	}
	writeStr(t, f, "tokenizer.ggml.tokens")
	_ = binary.Write(f, binary.LittleEndian, uint32(ggufArray))
	_ = binary.Write(f, binary.LittleEndian, uint32(ggufString))
	_ = binary.Write(f, binary.LittleEndian, uint64(vocab))
	for i := 0; i < vocab; i++ {
		writeStr(t, f, fmt.Sprintf("tok%d", i))
	}
	for _, tn := range tensors {
		writeStr(t, f, tn.name)
		_ = binary.Write(f, binary.LittleEndian, uint32(len(tn.shape)))
		for _, dim := range tn.shape {
			_ = binary.Write(f, binary.LittleEndian, dim)
		}
		_ = binary.Write(f, binary.LittleEndian, tn.typ)
		_ = binary.Write(f, binary.LittleEndian, uint64(0))
	}
	if len(opt.D2TValues) > 0 {
		pos, _ := f.Seek(0, io.SeekCurrent)
		pad := (32 - (pos % 32)) % 32
		if pad > 0 {
			_, _ = f.Write(make([]byte, pad))
		}
		for _, id := range opt.D2TValues {
			_ = binary.Write(f, binary.LittleEndian, id)
		}
	}
}

func TestMuseGlimmerSemanticComposition(t *testing.T) {
	d := filepath.Join(t.TempDir(), "Muse-Glimmer-30B")
	if err := os.MkdirAll(d, 0755); err != nil {
		t.Fatal(err)
	}
	fakeGGUFWithType(t, filepath.Join(d, "Muse-Glimmer-30B-UD-Q4_K_XL.gguf"), "Muse-Glimmer-30B", "muse-glimmer", "model", 8)
	fakeGGUFWithType(t, filepath.Join(d, "mmproj-Muse-Glimmer-30B-Q8_0.gguf"), "Muse-Glimmer-30B perception projector", "clip", "mmproj", 0)
	fakeGGUFWithType(t, filepath.Join(d, "mmproj-kquant.gguf"), "perception projector", "clip", "mmproj", 0)
	fakeSpeculativeGGUF(t, filepath.Join(d, "dflash-kquant.gguf"), "Muse-Glimmer DFlash", "dflash", "draft", 0, 2, 0, 0, false)

	a := NewApp()
	an, err := a.AnalyzeDeterministic(d)
	if err != nil {
		t.Fatal(err)
	}
	if !an.Valid || an.NeedsResolution {
		t.Fatalf("Muse-Glimmer package must be structurally valid: valid=%v unresolved=%v findings=%+v comps=%+v", an.Valid, an.NeedsResolution, an.Findings, an.Components)
	}
	roles := map[string]int{}
	selected := map[string]bool{}
	for _, c := range an.Components {
		roles[c.Role]++
		if c.Selected {
			selected[c.Name] = true
		}
		if isProjectorRole(c.Role) && c.Runtime != "llama.cpp" {
			t.Fatalf("projector must never become CrispEmbed: %+v", c)
		}
	}
	if roles[RoleMainModel] != 1 || roles[RoleVisionProjector] != 2 || roles[RoleDFlashDraft] != 1 {
		t.Fatalf("wrong role taxonomy: %+v", roles)
	}
	if !selected["Muse-Glimmer-30B-UD-Q4_K_XL.gguf"] || !selected["mmproj-Muse-Glimmer-30B-Q8_0.gguf"] || !selected["dflash-kquant.gguf"] {
		t.Fatalf("required Muse-Glimmer parts not selected: %+v", selected)
	}
	if selected["mmproj-kquant.gguf"] {
		t.Fatalf("lower-priority alternative projector must not be included: %+v", selected)
	}
	if detectQuant("Muse-Glimmer-30B-UD-Q4_K_XL.gguf") != "q4_k_xl" {
		t.Fatalf("Q4_K_XL quant not parsed")
	}
}

func TestCrispEmbedNeverClaimsMmprojClip(t *testing.T) {
	d := t.TempDir()
	p := filepath.Join(d, "mmproj-kquant.gguf")
	fakeGGUFWithType(t, p, "perception projector", "clip", "mmproj", 0)
	a := NewApp()
	c, findings, err := a.inspectComponent(p, filepath.Base(p))
	if err != nil {
		t.Fatal(err)
	}
	if !isProjectorRole(c.Role) || c.Role != RoleVisionProjector {
		t.Fatalf("mmproj/clip must be vision-projector: %+v", c)
	}
	if c.Runtime != "llama.cpp" {
		t.Fatalf("mmproj/clip must not use CrispEmbed: %+v findings=%+v", c, findings)
	}
	for _, f := range findings {
		if f.Code == "EMBEDDING_GGUF" {
			t.Fatalf("false CrispEmbed finding: %+v", findings)
		}
	}
}

func fakeGGUFWithMetadata(t *testing.T, path, name, arch, typ string, vocab int, meta map[string]string) {
	t.Helper()
	f, e := os.Create(path)
	if e != nil {
		t.Fatal(e)
	}
	defer f.Close()
	_, _ = f.Write([]byte("GGUF"))
	_ = binary.Write(f, binary.LittleEndian, uint32(3))
	_ = binary.Write(f, binary.LittleEndian, uint64(0))
	_ = binary.Write(f, binary.LittleEndian, uint64(4+len(meta)))
	writeStr(t, f, "general.architecture")
	_ = binary.Write(f, binary.LittleEndian, uint32(ggufString))
	writeStr(t, f, arch)
	writeStr(t, f, "general.name")
	_ = binary.Write(f, binary.LittleEndian, uint32(ggufString))
	writeStr(t, f, name)
	writeStr(t, f, "general.type")
	_ = binary.Write(f, binary.LittleEndian, uint32(ggufString))
	writeStr(t, f, typ)
	for k, v := range meta {
		writeStr(t, f, k)
		_ = binary.Write(f, binary.LittleEndian, uint32(ggufString))
		writeStr(t, f, v)
	}
	writeStr(t, f, "tokenizer.ggml.tokens")
	_ = binary.Write(f, binary.LittleEndian, uint32(ggufArray))
	_ = binary.Write(f, binary.LittleEndian, uint32(ggufString))
	_ = binary.Write(f, binary.LittleEndian, uint64(vocab))
	for i := 0; i < vocab; i++ {
		writeStr(t, f, fmt.Sprintf("tok%d", i))
	}
}

// Regression for the real MiMo failure: ordinary Qwen/Qwen3.5 causal models
// expose architecture dimensions such as *.embedding_length.  That metadata
// must never be interpreted as proof that the whole model is an embedding model.
func TestMiMoQwen35GenerativeNotCrispEmbed(t *testing.T) {
	d := filepath.Join(t.TempDir(), "MiMo-V2.6-Distill-Qwen-9B")
	if err := os.MkdirAll(d, 0755); err != nil {
		t.Fatal(err)
	}
	main := filepath.Join(d, "MiMo-V2.6-Distill-Qwen-9B-Q6_K_L.gguf")
	fakeGGUFWithMetadata(t, main, "MiMo-V2.6-Distill-Qwen-9B", "qwen35", "model", 16, map[string]string{
		"qwen35.embedding_length": "4096",
		"general.description":     "MiMo V2.6 Distill Qwen 9B multimodal generative model",
	})
	fakeGGUFWithType(t, filepath.Join(d, "mmproj-MiMo-V2.6-Distill-Qwen-9B-bf16.gguf"), "MiMo V2.6 vision projector", "clip", "mmproj", 0)

	a := NewApp()
	an, err := a.AnalyzeDeterministic(d)
	if err != nil {
		t.Fatal(err)
	}
	if !an.Valid || an.Kind != "multimodal" || an.Runtime != "llama.cpp" {
		t.Fatalf("MiMo must be a generative multimodal llama.cpp package: valid=%v kind=%s runtime=%s findings=%+v comps=%+v", an.Valid, an.Kind, an.Runtime, an.Findings, an.Components)
	}
	mainSeen, projSeen := false, false
	for _, c := range an.Components {
		if c.Name == filepath.Base(main) {
			mainSeen = true
			if c.Role != RoleMainModel || c.Runtime != "llama.cpp" || IsCrispEmbedCandidate(c) {
				t.Fatalf("MiMo main misclassified: %+v", c)
			}
		}
		if strings.HasPrefix(strings.ToLower(c.Name), "mmproj-") {
			projSeen = true
			if c.Role != RoleVisionProjector || c.Runtime != "llama.cpp" {
				t.Fatalf("MiMo projector misclassified: %+v", c)
			}
		}
	}
	if !mainSeen || !projSeen {
		t.Fatalf("MiMo parts not seen: main=%v projector=%v", mainSeen, projSeen)
	}
	for _, f := range an.Findings {
		if f.Code == "EMBEDDING_GGUF" {
			t.Fatalf("false CrispEmbed finding for MiMo: %+v", an.Findings)
		}
	}
}

func TestEmbeddingLengthMetadataAloneIsNotEmbeddingEvidence(t *testing.T) {
	c := Component{Name: "Any-Qwen35-Instruct-Q6_K.gguf", Family: "Any Qwen35 Instruct", Role: RoleMainModel, Runtime: "llama.cpp", GGUF: &GGUFInfo{
		Architecture: "qwen35", Type: "model", Name: "Any Qwen35 Instruct", VocabCount: 32000,
		Metadata: map[string]string{"qwen35.embedding_length": "4096"},
	}}
	if IsCrispEmbedCandidate(c) {
		t.Fatalf("*.embedding_length is a dimension, not model purpose")
	}
}

func TestExplicitEmbeddingIdentityStillUsesCrispEmbed(t *testing.T) {
	c := Component{Name: "Qwen3-Embedding-0.6B-Q8_0.gguf", Family: "Qwen3 Embedding", Role: RoleMainModel, GGUF: &GGUFInfo{
		Architecture: "qwen3", Type: "model", Name: "Qwen3 Embedding 0.6B", Metadata: map[string]string{"qwen3.embedding_length": "1024"},
	}}
	if !IsCrispEmbedCandidate(c) {
		t.Fatalf("explicit embedding identity must remain a CrispEmbed candidate")
	}
}

func TestASRFolderNameAloneDoesNotForceONNXPipeline(t *testing.T) {
	d := filepath.Join(t.TempDir(), "Future-ASR-Model")
	if err := os.MkdirAll(d, 0755); err != nil {
		t.Fatal(err)
	}
	fakeGGUFWithType(t, filepath.Join(d, "Future-7B-Q4_K_M.gguf"), "Future Speech Model", "qwen3", "model", 16)
	a := NewApp()
	an, err := a.AnalyzeDeterministic(d)
	if err != nil {
		t.Fatal(err)
	}
	if an.Runtime == "onnxruntime" || strings.Contains(an.Kind, "onnx") {
		t.Fatalf("folder/task name must not override actual GGUF runtime: kind=%s runtime=%s findings=%+v", an.Kind, an.Runtime, an.Findings)
	}
}

func TestWhisperFolderNameAloneDoesNotForceONNXProfile(t *testing.T) {
	d := filepath.Join(t.TempDir(), "Whisper-GGUF")
	if err := os.MkdirAll(d, 0755); err != nil {
		t.Fatal(err)
	}
	fakeGGUFWithType(t, filepath.Join(d, "Whisper-Future-Q4_K_M.gguf"), "Whisper Future", "qwen3", "model", 16)
	a := NewApp()
	an, err := a.AnalyzeDeterministic(d)
	if err != nil {
		t.Fatal(err)
	}
	if an.Runtime == "onnxruntime" || strings.Contains(an.Kind, "whisper-large-v3") {
		t.Fatalf("Whisper name must not force ONNX profile without ONNX graphs: kind=%s runtime=%s findings=%+v", an.Kind, an.Runtime, an.Findings)
	}
}

func TestIntegratedMTPMainWinsOverExternalMTP(t *testing.T) {
	d := filepath.Join(t.TempDir(), "Qwen3.8-27B-Coder390")
	if err := os.MkdirAll(d, 0755); err != nil {
		t.Fatal(err)
	}
	mainPath := filepath.Join(d, "Qwen3.8-27B-Coder390-EfficientThink-Q3LynnStyle-Q8MTP.gguf")
	fakeGGUFBackboneWithType(t, mainPath, "Qwen3.8-27B-Coder390 EfficientThink Q3 LynnStyle Q8MTP", "qwen35", "model", 64, []int{0, 1, 2, 3, 4, 5, 6, 7, 63, 64}, 8)
	fakeGGUFWithType(t, filepath.Join(d, "mmproj-Qwen3.8-27B-Q8_0.gguf"), "Qwen3.8-27B projector", "clip", "mmproj", 0)
	fakeGGUFWithType(t, filepath.Join(d, "mtp-Qwen3.8-27B-Coder390-EfficientThink-Q8_0.gguf"), "Qwen3.8-27B external MTP", "qwen35", "mtp", 8)

	a := NewApp()
	an, err := a.AnalyzeDeterministic(d)
	if err != nil {
		t.Fatal(err)
	}
	if !an.Valid || an.NeedsResolution {
		t.Fatalf("integrated MTP package must be valid: %+v", an.Findings)
	}
	if an.Kind != "multimodal-integrated-mtp" {
		t.Fatalf("unexpected kind: %s", an.Kind)
	}
	mainOK, extExcluded := false, false
	for _, c := range an.Components {
		if c.Name == filepath.Base(mainPath) {
			mainOK = c.Role == RoleMainModel && c.IntegratedMTP && c.Selected
		}
		if strings.HasPrefix(strings.ToLower(c.Name), "mtp-") {
			extExcluded = c.Role == RoleMTPHead && !c.Selected && strings.Contains(strings.ToLower(c.SelectionReason), "встроенная mtp")
		}
	}
	if !mainOK {
		t.Fatalf("integrated MTP main misclassified: %+v", an.Components)
	}
	if !extExcluded {
		t.Fatalf("external MTP was not excluded: %+v", an.Components)
	}
}

func TestEagle3DraftRecognizedAsSpeculativeSidecar(t *testing.T) {
	d := filepath.Join(t.TempDir(), "gpt-oss-20b")
	_ = os.MkdirAll(d, 0755)
	fakeGGUFWithMetadata(t, filepath.Join(d, "gpt-oss-20b-MXFP4.gguf"), "gpt-oss-20b", "gpt-oss", "model", 32, map[string]string{"gpt-oss.embedding_length": "2880"})

	fakeSpeculativeGGUF(t, filepath.Join(d, "eagle3-gpt-oss-20b-Q8_0.gguf"), "EAGLE3 gpt-oss-20b draft", "eagle3", "model", 32, 3, 2880, 16, false)

	a := NewApp()
	an, err := a.AnalyzeDeterministic(d)
	if err != nil {
		t.Fatal(err)
	}
	if !an.Valid || an.NeedsResolution {
		t.Fatalf("EAGLE-3 package must be valid: kind=%s findings=%+v", an.Kind, an.Findings)
	}
	if an.Kind != "model+draft-eagle3" {
		t.Fatalf("unexpected kind: %s", an.Kind)
	}
	mainOK, eagleOK := false, false
	for _, c := range an.Components {
		switch c.Name {
		case "gpt-oss-20b-MXFP4.gguf":
			mainOK = c.Role == RoleMainModel && c.Selected && c.Quant == "mxfp4"
		case "eagle3-gpt-oss-20b-Q8_0.gguf":
			eagleOK = c.Role == RoleEagle3Draft && c.SpeculativeType == "draft-eagle3" && c.Selected
		}
	}
	if !mainOK || !eagleOK {
		t.Fatalf("roles not recognized: %+v", an.Components)
	}
}

func TestDSparkDraftRecognizedSeparatelyFromDFlash(t *testing.T) {
	d := filepath.Join(t.TempDir(), "Qwen3-4B")
	_ = os.MkdirAll(d, 0755)
	fakeGGUFWithType(t, filepath.Join(d, "Qwen3-4B-Q8_0.gguf"), "Qwen3-4B", "qwen3", "model", 24)

	fakeSpeculativeGGUF(t, filepath.Join(d, "Qwen3-4B-DSpark-Q8_0.gguf"), "Qwen3-4B DSpark", "dflash", "model", 24, 3, 0, 12, true)
	a := NewApp()
	an, err := a.AnalyzeDeterministic(d)
	if err != nil {
		t.Fatal(err)
	}
	if !an.Valid {
		t.Fatalf("DSpark package invalid: %+v", an.Findings)
	}
	found := false
	for _, c := range an.Components {
		if strings.Contains(strings.ToLower(c.Name), "dspark") {
			found = c.Role == RoleDSparkDraft && c.SpeculativeType == "draft-dspark"
		}
	}
	if !found {
		t.Fatalf("DSpark role not recognized: %+v", an.Components)
	}
}

func TestSpeculativeAlternativeSelectionUsesTargetBinding(t *testing.T) {
	d := filepath.Join(t.TempDir(), "gpt-oss-20b")
	_ = os.MkdirAll(d, 0755)
	fakeGGUFWithMetadata(t, filepath.Join(d, "gpt-oss-20b-MXFP4.gguf"), "gpt-oss-20b", "gpt-oss", "model", 32, map[string]string{"gpt-oss.embedding_length": "2880"})
	fakeSpeculativeGGUF(t, filepath.Join(d, "eagle3-gpt-oss-20b-wrong-Q8_0.gguf"), "EAGLE3 gpt-oss-20b wrong", "eagle3", "model", 32, 3, 4096, 16, false)
	fakeSpeculativeGGUF(t, filepath.Join(d, "eagle3-gpt-oss-20b-right-Q8_0.gguf"), "EAGLE3 gpt-oss-20b right", "eagle3", "model", 32, 3, 2880, 16, false)
	a := NewApp()
	an, err := a.AnalyzeDeterministic(d)
	if err != nil {
		t.Fatal(err)
	}
	if !an.Valid || an.NeedsResolution {
		t.Fatalf("target-aware alternative selection must resolve the correct draft: findings=%+v comps=%+v", an.Findings, an.Components)
	}
	selected := ""
	for _, c := range an.Components {
		if isDraftRole(c.Role) && c.Selected {
			selected = c.Name
		}
	}
	if selected != "eagle3-gpt-oss-20b-right-Q8_0.gguf" {
		t.Fatalf("wrong speculative alternative selected: %s", selected)
	}
}

func TestEquivalentSpeculativeAlternativesRemainAmbiguous(t *testing.T) {
	d := filepath.Join(t.TempDir(), "gpt-oss-20b")
	_ = os.MkdirAll(d, 0755)
	fakeGGUFWithMetadata(t, filepath.Join(d, "gpt-oss-20b-MXFP4.gguf"), "gpt-oss-20b", "gpt-oss", "model", 32, map[string]string{"gpt-oss.embedding_length": "2880"})
	fakeSpeculativeGGUF(t, filepath.Join(d, "eagle3-gpt-oss-20b-a-Q8_0.gguf"), "EAGLE3 gpt-oss-20b", "eagle3", "model", 32, 3, 2880, 16, false)
	fakeSpeculativeGGUF(t, filepath.Join(d, "eagle3-gpt-oss-20b-b-Q8_0.gguf"), "EAGLE3 gpt-oss-20b", "eagle3", "model", 32, 3, 2880, 16, false)
	a := NewApp()
	an, err := a.AnalyzeDeterministic(d)
	if err != nil {
		t.Fatal(err)
	}
	if an.Valid || !an.NeedsResolution {
		t.Fatalf("equivalent speculative alternatives must fail closed: %+v", an)
	}
	found := false
	for _, f := range an.Findings {
		if f.Code == "ALT_AMBIGUOUS" {
			found = true
		}
	}
	if !found {
		t.Fatalf("missing ALT_AMBIGUOUS: %+v", an.Findings)
	}
}

func TestEagle3TokenizerMismatchWithoutD2TIsRejected(t *testing.T) {
	d := filepath.Join(t.TempDir(), "gpt-oss-20b")
	_ = os.MkdirAll(d, 0755)
	fakeGGUFWithMetadata(t, filepath.Join(d, "gpt-oss-20b-MXFP4.gguf"), "gpt-oss-20b", "gpt-oss", "model", 32, map[string]string{"gpt-oss.embedding_length": "2880"})
	fakeSpeculativeGGUF(t, filepath.Join(d, "eagle3-gpt-oss-20b-Q8_0.gguf"), "EAGLE3 gpt-oss-20b draft", "eagle3", "model", 16, 3, 2880, 0, false)
	a := NewApp()
	an, err := a.AnalyzeDeterministic(d)
	if err != nil {
		t.Fatal(err)
	}
	if an.Valid {
		t.Fatalf("EAGLE-3 tokenizer different from target must be rejected: %+v", an)
	}
	found := false
	for _, f := range an.Findings {
		if f.Code == "SPEC_TARGET_TOKENIZER_VOCAB" || f.Code == "SPEC_TARGET_TOKENIZER_HASH" {
			found = true
		}
	}
	if !found {
		t.Fatalf("expected target tokenizer mismatch: %+v", an.Findings)
	}
}

func TestEagle3TargetHiddenMismatchIsRejected(t *testing.T) {
	d := filepath.Join(t.TempDir(), "gpt-oss-20b")
	_ = os.MkdirAll(d, 0755)
	fakeGGUFWithMetadata(t, filepath.Join(d, "gpt-oss-20b-MXFP4.gguf"), "gpt-oss-20b", "gpt-oss", "model", 32, map[string]string{"gpt-oss.embedding_length": "2880"})
	fakeSpeculativeGGUF(t, filepath.Join(d, "eagle3-gpt-oss-20b-Q8_0.gguf"), "EAGLE3 gpt-oss-20b draft", "eagle3", "model", 32, 3, 4096, 16, false)
	a := NewApp()
	an, err := a.AnalyzeDeterministic(d)
	if err != nil {
		t.Fatal(err)
	}
	if an.Valid {
		t.Fatalf("target_hidden_size mismatch must be rejected: %+v", an)
	}
	found := false
	for _, f := range an.Findings {
		if f.Code == "SPEC_TARGET_HIDDEN_MISMATCH" {
			found = true
		}
	}
	if !found {
		t.Fatalf("missing target hidden mismatch finding: %+v", an.Findings)
	}
}

func TestDFlashTokenizerMismatchRejected(t *testing.T) {
	d := filepath.Join(t.TempDir(), "Qwen3-4B")
	_ = os.MkdirAll(d, 0755)
	fakeGGUFWithType(t, filepath.Join(d, "Qwen3-4B-Q8_0.gguf"), "Qwen3-4B", "qwen3", "model", 24)
	fakeSpeculativeGGUF(t, filepath.Join(d, "Qwen3-4B-DFlash-Q8_0.gguf"), "Qwen3-4B DFlash", "dflash", "draft", 12, 3, 0, 0, false)
	a := NewApp()
	an, err := a.AnalyzeDeterministic(d)
	if err != nil {
		t.Fatal(err)
	}
	if an.Valid || !hasFinding(an.Findings, "SPEC_TARGET_TOKENIZER_VOCAB") {
		t.Fatalf("DFlash tokenizer different from target must be rejected: %+v", an)
	}
}

func TestSingleEagle3IsNotStandaloneModel(t *testing.T) {
	d := t.TempDir()
	p := filepath.Join(d, "eagle3-gpt-oss-20b-Q8_0.gguf")
	fakeGGUFWithType(t, p, "EAGLE3 gpt-oss-20b draft", "eagle3", "model", 16)
	a := NewApp()
	an, err := a.AnalyzeDeterministic(p)
	if err != nil {
		t.Fatal(err)
	}
	if an.Valid || an.Components[0].Role != RoleEagle3Draft {
		t.Fatalf("standalone EAGLE-3 sidecar must not be accepted as a complete model: %+v", an)
	}
}

func TestEagle3TargetLayerTopologyOutOfRangeRejected(t *testing.T) {
	d := filepath.Join(t.TempDir(), "gpt-oss-20b")
	_ = os.MkdirAll(d, 0755)
	fakeGGUFWithMetadata(t, filepath.Join(d, "gpt-oss-20b-MXFP4.gguf"), "gpt-oss-20b", "gpt-oss", "model", 32, map[string]string{
		"gpt-oss.embedding_length": "2880",
		"gpt-oss.block_count":      "24",
	})
	fakeSpeculativeGGUFWithLayers(t, filepath.Join(d, "eagle3-gpt-oss-20b-Q8_0.gguf"),
		"EAGLE3 gpt-oss-20b draft", "eagle3", "model", 32, []int32{2, 12, 25}, 2880, 16, false)

	a := NewApp()
	an, err := a.AnalyzeDeterministic(d)
	if err != nil {
		t.Fatal(err)
	}
	if an.Valid {
		t.Fatalf("EAGLE-3 target layer beyond block_count must be rejected: %+v", an)
	}
	if !hasFinding(an.Findings, "SPEC_TARGET_LAYER_RANGE") {
		t.Fatalf("missing target layer range error: %+v", an.Findings)
	}
}

func TestEagle3TargetLayerNextNBoundaryAllowed(t *testing.T) {
	d := filepath.Join(t.TempDir(), "gpt-oss-20b")
	_ = os.MkdirAll(d, 0755)
	fakeGGUFWithMetadata(t, filepath.Join(d, "gpt-oss-20b-MXFP4.gguf"), "gpt-oss-20b", "gpt-oss", "model", 32, map[string]string{
		"gpt-oss.embedding_length": "2880",
		"gpt-oss.block_count":      "24",
	})
	fakeSpeculativeGGUFWithLayers(t, filepath.Join(d, "eagle3-gpt-oss-20b-Q8_0.gguf"),
		"EAGLE3 gpt-oss-20b draft", "eagle3", "model", 32, []int32{2, 12, 24}, 2880, 16, false)

	a := NewApp()
	an, err := a.AnalyzeDeterministic(d)
	if err != nil {
		t.Fatal(err)
	}
	if !an.Valid {
		t.Fatalf("EAGLE-3 id == block_count is a valid nextn source: %+v", an.Findings)
	}
	found := false
	for _, c := range an.Components {
		if c.Role == RoleEagle3Draft && c.Selected {
			found = c.SpeculativeTargetTopology == "verified" &&
				c.SpeculativeTargetBlocks == 24 &&
				reflect.DeepEqual(c.SpeculativeTargetLayers, []int64{2, 12, 24})
		}
	}
	if !found {
		t.Fatalf("verified EAGLE-3 topology not retained: %+v", an.Components)
	}
}

func TestDFlashTargetLayerBoundaryRejected(t *testing.T) {
	d := filepath.Join(t.TempDir(), "Qwen3-4B")
	_ = os.MkdirAll(d, 0755)
	fakeGGUFWithMetadata(t, filepath.Join(d, "Qwen3-4B-Q8_0.gguf"), "Qwen3-4B", "qwen3", "model", 24, map[string]string{
		"qwen3.block_count": "24",
	})
	fakeSpeculativeGGUFWithLayers(t, filepath.Join(d, "Qwen3-4B-DFlash-Q8_0.gguf"),
		"Qwen3-4B DFlash", "dflash", "draft", 24, []int32{1, 12, 24}, 0, 12, false)

	a := NewApp()
	an, err := a.AnalyzeDeterministic(d)
	if err != nil {
		t.Fatal(err)
	}
	if an.Valid {
		t.Fatalf("DFlash id == block_count must be rejected: %+v", an)
	}
	if !hasFinding(an.Findings, "SPEC_TARGET_LAYER_RANGE") {
		t.Fatalf("missing DFlash target layer range error: %+v", an.Findings)
	}
}

func TestSpeculativeNegativeTargetLayerRejected(t *testing.T) {
	d := filepath.Join(t.TempDir(), "gpt-oss-20b")
	_ = os.MkdirAll(d, 0755)
	fakeGGUFWithMetadata(t, filepath.Join(d, "gpt-oss-20b-MXFP4.gguf"), "gpt-oss-20b", "gpt-oss", "model", 32, map[string]string{
		"gpt-oss.embedding_length": "2880",
		"gpt-oss.block_count":      "24",
	})
	fakeSpeculativeGGUFWithLayers(t, filepath.Join(d, "eagle3-gpt-oss-20b-Q8_0.gguf"),
		"EAGLE3 gpt-oss-20b draft", "eagle3", "model", 32, []int32{2, -1, 21}, 2880, 16, false)

	a := NewApp()
	an, err := a.AnalyzeDeterministic(d)
	if err != nil {
		t.Fatal(err)
	}
	if an.Valid {
		t.Fatalf("negative target layer id must be rejected: %+v", an)
	}
	if !hasFinding(an.Findings, "SPEC_TARGET_LAYER_NEGATIVE") {
		t.Fatalf("missing negative target layer error: %+v", an.Findings)
	}
}

func TestDuplicateTargetLayerWarnsButDoesNotInventRuntimeFailure(t *testing.T) {
	d := filepath.Join(t.TempDir(), "gpt-oss-20b")
	_ = os.MkdirAll(d, 0755)
	fakeGGUFWithMetadata(t, filepath.Join(d, "gpt-oss-20b-MXFP4.gguf"), "gpt-oss-20b", "gpt-oss", "model", 32, map[string]string{
		"gpt-oss.embedding_length": "2880",
		"gpt-oss.block_count":      "24",
	})
	fakeSpeculativeGGUFWithLayers(t, filepath.Join(d, "eagle3-gpt-oss-20b-Q8_0.gguf"),
		"EAGLE3 gpt-oss-20b draft", "eagle3", "model", 32, []int32{2, 2, 21}, 2880, 16, false)

	a := NewApp()
	an, err := a.AnalyzeDeterministic(d)
	if err != nil {
		t.Fatal(err)
	}
	if !an.Valid {
		t.Fatalf("duplicate target layer is unusual but not a proven runtime-invalid format: %+v", an.Findings)
	}
	if !hasFinding(an.Findings, "SPEC_TARGET_LAYER_DUPLICATE") {
		t.Fatalf("missing duplicate target layer warning: %+v", an.Findings)
	}
}

func TestSpeculativeAlternativeSelectionUsesTargetLayerTopology(t *testing.T) {
	d := filepath.Join(t.TempDir(), "gpt-oss-20b")
	_ = os.MkdirAll(d, 0755)
	fakeGGUFWithMetadata(t, filepath.Join(d, "gpt-oss-20b-MXFP4.gguf"), "gpt-oss-20b", "gpt-oss", "model", 32, map[string]string{
		"gpt-oss.embedding_length": "2880",
		"gpt-oss.block_count":      "24",
	})
	fakeSpeculativeGGUFWithLayers(t, filepath.Join(d, "eagle3-gpt-oss-20b-bad-Q8_0.gguf"),
		"EAGLE3 gpt-oss-20b draft", "eagle3", "model", 32, []int32{2, 12, 25}, 2880, 16, false)
	fakeSpeculativeGGUFWithLayers(t, filepath.Join(d, "eagle3-gpt-oss-20b-good-Q8_0.gguf"),
		"EAGLE3 gpt-oss-20b draft", "eagle3", "model", 32, []int32{2, 12, 21}, 2880, 16, false)

	a := NewApp()
	an, err := a.AnalyzeDeterministic(d)
	if err != nil {
		t.Fatal(err)
	}
	if !an.Valid || an.NeedsResolution {
		t.Fatalf("topology-aware selection must choose the compatible sidecar: %+v", an)
	}
	selected := ""
	for _, c := range an.Components {
		if c.Selected && c.Role == RoleEagle3Draft {
			selected = c.Name
		}
	}
	if selected != "eagle3-gpt-oss-20b-good-Q8_0.gguf" {
		t.Fatalf("topology-aware selection chose %q", selected)
	}
}

func TestDFlashTargetHiddenMismatchRejectedByTensorContract(t *testing.T) {
	d := filepath.Join(t.TempDir(), "Qwen3-4B")
	_ = os.MkdirAll(d, 0755)
	fakeGGUFWithMetadata(t, filepath.Join(d, "Qwen3-4B-Q8_0.gguf"), "Qwen3-4B", "qwen3", "model", 24, map[string]string{
		"qwen3.embedding_length": "4096",
		"qwen3.block_count":      "24",
	})
	fakeSpeculativeGGUFWithContract(t, filepath.Join(d, "Qwen3-4B-DFlash-Q8_0.gguf"),
		"Qwen3-4B DFlash", "dflash", "draft", 24, []int32{2, 12}, 0, 0, false,
		speculativeFixtureOptions{DraftHidden: 2048})

	a := NewApp()
	an, err := a.AnalyzeDeterministic(d)
	if err != nil {
		t.Fatal(err)
	}
	if an.Valid || !hasFinding(an.Findings, "DFLASH_TARGET_WIDTH_MISMATCH") {
		t.Fatalf("DFlash target/draft hidden mismatch must fail closed: valid=%v findings=%+v", an.Valid, an.Findings)
	}
}

func TestEagle3FusionFCShapeMismatchRejected(t *testing.T) {
	d := filepath.Join(t.TempDir(), "gpt-oss-20b")
	_ = os.MkdirAll(d, 0755)
	fakeGGUFWithMetadata(t, filepath.Join(d, "gpt-oss-20b-MXFP4.gguf"), "gpt-oss-20b", "gpt-oss", "model", 32, map[string]string{
		"gpt-oss.embedding_length": "2880",
		"gpt-oss.block_count":      "24",
	})
	fakeSpeculativeGGUFWithContract(t, filepath.Join(d, "eagle3-gpt-oss-20b-Q8_0.gguf"),
		"EAGLE3 gpt-oss-20b draft", "eagle3", "model", 32, []int32{2, 12, 24}, 2880, 16, false,
		speculativeFixtureOptions{DraftHidden: 2880, FCShape: []uint64{8639, 2880}})

	a := NewApp()
	an, err := a.AnalyzeDeterministic(d)
	if err != nil {
		t.Fatal(err)
	}
	if an.Valid || !hasFinding(an.Findings, "SPEC_FUSION_FC_SHAPE") {
		t.Fatalf("wrong EAGLE-3 fusion tensor must be rejected: valid=%v findings=%+v", an.Valid, an.Findings)
	}
}

func TestSpeculativeD2TMustBeI64(t *testing.T) {
	d := filepath.Join(t.TempDir(), "gpt-oss-20b")
	_ = os.MkdirAll(d, 0755)
	fakeGGUFWithMetadata(t, filepath.Join(d, "gpt-oss-20b-MXFP4.gguf"), "gpt-oss-20b", "gpt-oss", "model", 32, map[string]string{
		"gpt-oss.embedding_length": "2880",
		"gpt-oss.block_count":      "24",
	})
	fakeSpeculativeGGUFWithContract(t, filepath.Join(d, "eagle3-gpt-oss-20b-Q8_0.gguf"),
		"EAGLE3 gpt-oss-20b draft", "eagle3", "model", 32, []int32{2, 12, 24}, 2880, 16, false,
		speculativeFixtureOptions{DraftHidden: 2880, D2TType: 1})

	a := NewApp()
	an, err := a.AnalyzeDeterministic(d)
	if err != nil {
		t.Fatal(err)
	}
	if an.Valid || !hasFinding(an.Findings, "SPEC_D2T_TYPE") {
		t.Fatalf("floating-point d2t must be rejected before runtime: valid=%v findings=%+v", an.Valid, an.Findings)
	}
}

func TestReducedVocabSpeculatorNeedsOwnOutputProjection(t *testing.T) {
	d := filepath.Join(t.TempDir(), "gpt-oss-20b")
	_ = os.MkdirAll(d, 0755)
	fakeGGUFWithMetadata(t, filepath.Join(d, "gpt-oss-20b-MXFP4.gguf"), "gpt-oss-20b", "gpt-oss", "model", 32, map[string]string{
		"gpt-oss.embedding_length": "2880",
		"gpt-oss.block_count":      "24",
	})
	fakeSpeculativeGGUFWithContract(t, filepath.Join(d, "eagle3-gpt-oss-20b-Q8_0.gguf"),
		"EAGLE3 gpt-oss-20b draft", "eagle3", "model", 32, []int32{2, 12, 24}, 2880, 16, false,
		speculativeFixtureOptions{DraftHidden: 2880, OmitOutput: true})

	a := NewApp()
	an, err := a.AnalyzeDeterministic(d)
	if err != nil {
		t.Fatal(err)
	}
	if an.Valid || !hasFinding(an.Findings, "SPEC_REDUCED_OUTPUT_MISSING") {
		t.Fatalf("reduced-vocab speculator cannot inherit target lm_head: valid=%v findings=%+v", an.Valid, an.Findings)
	}
}

func TestDSparkMarkovTensorContractRejected(t *testing.T) {
	d := filepath.Join(t.TempDir(), "Qwen3-4B")
	_ = os.MkdirAll(d, 0755)
	fakeGGUFWithMetadata(t, filepath.Join(d, "Qwen3-4B-Q8_0.gguf"), "Qwen3-4B", "qwen3", "model", 24, map[string]string{
		"qwen3.embedding_length": "8",
		"qwen3.block_count":      "24",
	})
	fakeSpeculativeGGUFWithContract(t, filepath.Join(d, "Qwen3-4B-DSpark-Q8_0.gguf"),
		"Qwen3-4B DSpark", "dflash", "model", 24, []int32{2, 12, 20}, 0, 0, true,
		speculativeFixtureOptions{DraftHidden: 8, MarkovW1: []uint64{4, 24}, MarkovW2: []uint64{5, 24}})

	a := NewApp()
	an, err := a.AnalyzeDeterministic(d)
	if err != nil {
		t.Fatal(err)
	}
	if an.Valid || !hasFinding(an.Findings, "DSPARK_MARKOV_CONTRACT") {
		t.Fatalf("DSpark Markov rank mismatch must be rejected: valid=%v findings=%+v", an.Valid, an.Findings)
	}
}

func TestSpeculativeAlternativeSelectionUsesTensorContract(t *testing.T) {
	d := filepath.Join(t.TempDir(), "Qwen3-4B")
	_ = os.MkdirAll(d, 0755)

	fakeSpeculativeGGUFWithContract(t, filepath.Join(d, "Qwen3-4B-Q8_0.gguf"),
		"Qwen3-4B", "qwen3", "model", 24, nil, 0, 0, false,
		speculativeFixtureOptions{DraftHidden: 8})
	fakeSpeculativeGGUFWithContract(t, filepath.Join(d, "Qwen3-4B-DFlash-bad-Q8_0.gguf"),
		"Qwen3-4B DFlash", "dflash", "draft", 24, []int32{2, 12}, 0, 0, false,
		speculativeFixtureOptions{DraftHidden: 16})
	fakeSpeculativeGGUFWithContract(t, filepath.Join(d, "Qwen3-4B-DFlash-good-Q8_0.gguf"),
		"Qwen3-4B DFlash", "dflash", "draft", 24, []int32{2, 12}, 0, 0, false,
		speculativeFixtureOptions{DraftHidden: 8})

	a := NewApp()
	an, err := a.AnalyzeDeterministic(d)
	if err != nil {
		t.Fatal(err)
	}
	if !an.Valid || an.NeedsResolution {
		t.Fatalf("tensor-contract-aware selection should resolve the valid sidecar: %+v", an)
	}
	selected := ""
	for _, c := range an.Components {
		if c.Selected && c.Role == RoleDFlashDraft {
			selected = c.Name
		}
	}
	if selected != "Qwen3-4B-DFlash-good-Q8_0.gguf" {
		t.Fatalf("tensor-contract-aware selection chose %q", selected)
	}
}

func TestDFlashConvCanUseRuntimeDefaultBlockSize(t *testing.T) {
	info := &GGUFInfo{VocabCount: 32, Metadata: map[string]string{
		"dflash.embedding_length": "64",
		"dflash.block_count":      "1",
		"dflash.conv_kernel_size": "3",
		"dflash.conv_group_size":  "8",
	}, TensorShapes: map[string][]uint64{
		"blk.0.attn_conv_base":        {64, 3, 2},
		"blk.0.attn_conv_proj.weight": {64, 48},
		"blk.0.ffn_conv_base":         {64, 3, 2},
		"blk.0.ffn_conv_proj.weight":  {64, 48},
	}}
	r := checkSpeculativeProtocolContract(Component{Name: "dflash-conv.gguf", SpeculativeType: "draft-dflash", GGUF: info})
	if r.State != "verified" || r.Variant != "dflash-conv" || r.BlockSize != 16 || r.BlockSizeSource != "runtime-default" {
		t.Fatalf("dflash-conv must retain runtime default block size: %+v", r)
	}
}

func TestDFlash2ProtocolContractVerified(t *testing.T) {
	info := &GGUFInfo{
		VocabCount: 32,
		Metadata: map[string]string{
			"dflash.embedding_length": "64",
			"dflash.block_count":      "2",
			"dflash.block_size":       "8",
			"dflash.conv_kernel_size": "3",
			"dflash.conv_group_size":  "8",
			"dflash.selector_rank":    "4",
			"dflash.selector_top_k":   "4",
		},
		TensorShapes: map[string][]uint64{
			"selector_hidden.weight":      {64, 4},
			"selector_predecessor.weight": {4, 32},
			"selector_successor.weight":   {4, 32},
		},
	}
	for i := 0; i < 2; i++ {
		info.TensorShapes[fmt.Sprintf("blk.%d.attn_conv_base", i)] = []uint64{64, 3, 2}
		info.TensorShapes[fmt.Sprintf("blk.%d.attn_conv_proj.weight", i)] = []uint64{64, 48}
		info.TensorShapes[fmt.Sprintf("blk.%d.ffn_conv_base", i)] = []uint64{64, 3, 2}
		info.TensorShapes[fmt.Sprintf("blk.%d.ffn_conv_proj.weight", i)] = []uint64{64, 48}
	}
	c := Component{Name: "DFlash2.gguf", SpeculativeType: "draft-dflash", GGUF: info}
	r := checkSpeculativeProtocolContract(c)
	if r.State != "verified" || r.Variant != "dflash2" || r.BlockSize != 8 || r.SelectorTopK != 4 {
		t.Fatalf("DFlash2 protocol contract not verified: %+v", r)
	}
}

func TestDFlash2ConvGroupMismatchRejected(t *testing.T) {
	info := &GGUFInfo{VocabCount: 32, Metadata: map[string]string{
		"dflash.embedding_length": "63",
		"dflash.block_size":       "8",
		"dflash.conv_kernel_size": "3",
		"dflash.conv_group_size":  "8",
		"dflash.selector_rank":    "4",
		"dflash.selector_top_k":   "4",
	}, TensorShapes: map[string][]uint64{
		"selector_hidden.weight":      {63, 4},
		"selector_predecessor.weight": {4, 32},
		"selector_successor.weight":   {4, 32},
	}}
	r := checkSpeculativeProtocolContract(Component{Name: "bad-dflash2.gguf", SpeculativeType: "draft-dflash", GGUF: info})
	if r.State != "invalid" || !hasFinding(r.Findings, "DFLASH_CONV_GROUP_DIVISIBILITY") {
		t.Fatalf("conv group mismatch must fail closed: %+v", r)
	}
}

func TestLiLiCorrProtocolContractVerified(t *testing.T) {
	info := &GGUFInfo{VocabCount: 32, Metadata: map[string]string{
		"dflash.embedding_length":  "64",
		"dflash.block_count":       "4",
		"dflash.block_size":        "8",
		"lilicorr.hidden_size":     "32",
		"lilicorr.candidate_topk":  "4",
		"lilicorr.num_heads":       "4",
		"lilicorr.num_layers":      "2",
		"lilicorr.factor_dim":      "16",
		"lilicorr.mlp_hidden_size": "48",
	}, TensorShapes: map[string][]uint64{
		"lilicorr.token_proj.weight":        {64, 32},
		"lilicorr.token_proj.bias":          {32},
		"lilicorr.pass_hidden_proj.weight":  {64, 32},
		"lilicorr.pass_hidden_proj.bias":    {32},
		"lilicorr.slot_embedding.weight":    {32, 7},
		"lilicorr.rank_embedding.weight":    {32, 4},
		"lilicorr.attention_bias.bias":      {28, 28, 4},
		"lilicorr.context_proj.weight":      {64, 32},
		"lilicorr.context_proj.bias":        {32},
		"lilicorr.output_norm.weight":       {32},
		"lilicorr.anchor_norm.weight":       {32},
		"lilicorr.factor_input_proj.weight": {96, 32},
		"lilicorr.factor_input_proj.bias":   {32},
		"lilicorr.out_head.weight":          {32, 16},
		"lilicorr.out_head.bias":            {16},
		"lilicorr.in_head.weight":           {32, 16},
		"lilicorr.in_head.bias":             {16},
		"lilicorr.anchor_out_head.weight":   {32, 16},
		"lilicorr.anchor_out_head.bias":     {16},
	}}
	blocks, layers, hidden, mlp := 4, 2, uint64(32), uint64(48)
	featureBid := blocks + layers
	info.TensorShapes[fmt.Sprintf("blk.%d.ffn_norm.weight", featureBid)] = []uint64{5}
	info.TensorShapes[fmt.Sprintf("blk.%d.ffn_norm.bias", featureBid)] = []uint64{5}
	info.TensorShapes[fmt.Sprintf("blk.%d.ffn_up.weight", featureBid)] = []uint64{5, hidden}
	info.TensorShapes[fmt.Sprintf("blk.%d.ffn_up.bias", featureBid)] = []uint64{hidden}
	info.TensorShapes[fmt.Sprintf("blk.%d.ffn_down.weight", featureBid)] = []uint64{hidden, hidden}
	info.TensorShapes[fmt.Sprintf("blk.%d.ffn_down.bias", featureBid)] = []uint64{hidden}
	for i := 0; i < layers; i++ {
		bid := blocks + i
		info.TensorShapes[fmt.Sprintf("blk.%d.attn_norm.weight", bid)] = []uint64{hidden}
		info.TensorShapes[fmt.Sprintf("blk.%d.ffn_norm.weight", bid)] = []uint64{hidden}
		info.TensorShapes[fmt.Sprintf("lilicorr.layers.%d.attn.in_proj.weight", i)] = []uint64{hidden, 3 * hidden}
		info.TensorShapes[fmt.Sprintf("lilicorr.layers.%d.attn.in_proj.bias", i)] = []uint64{3 * hidden}
		info.TensorShapes[fmt.Sprintf("blk.%d.attn_output.weight", bid)] = []uint64{hidden, hidden}
		info.TensorShapes[fmt.Sprintf("blk.%d.attn_output.bias", bid)] = []uint64{hidden}
		info.TensorShapes[fmt.Sprintf("blk.%d.ffn_up.weight", bid)] = []uint64{hidden, mlp}
		info.TensorShapes[fmt.Sprintf("blk.%d.ffn_up.bias", bid)] = []uint64{mlp}
		info.TensorShapes[fmt.Sprintf("blk.%d.ffn_down.weight", bid)] = []uint64{mlp, hidden}
		info.TensorShapes[fmt.Sprintf("blk.%d.ffn_down.bias", bid)] = []uint64{hidden}
	}
	r := checkSpeculativeProtocolContract(Component{Name: "lilicorr.gguf", SpeculativeType: "draft-dflash", GGUF: info})
	if r.State != "verified" || r.Variant != "lilicorr" || r.Topology != "verified" {
		t.Fatalf("LiLiCorr protocol contract not verified: %+v", r)
	}
}

func TestLiLiCorrMissingPerLayerTensorRejected(t *testing.T) {
	info := validLiLiCorrInfoForTopologyTest()
	delete(info.TensorShapes, "lilicorr.layers.1.attn.in_proj.bias")
	r := checkSpeculativeProtocolContract(Component{Name: "lilicorr-missing.gguf", SpeculativeType: "draft-dflash", GGUF: info})
	if r.State != "invalid" || !hasFinding(r.Findings, "LILICORR_LAYER_TOPOLOGY") {
		t.Fatalf("missing LiLiCorr per-layer tensor must fail closed: %+v", r)
	}
}

func validLiLiCorrInfoForTopologyTest() *GGUFInfo {
	info := &GGUFInfo{VocabCount: 32, Metadata: map[string]string{
		"dflash.embedding_length":  "64",
		"dflash.block_count":       "4",
		"dflash.block_size":        "8",
		"lilicorr.hidden_size":     "32",
		"lilicorr.candidate_topk":  "4",
		"lilicorr.num_heads":       "4",
		"lilicorr.num_layers":      "2",
		"lilicorr.factor_dim":      "16",
		"lilicorr.mlp_hidden_size": "48",
	}, TensorShapes: map[string][]uint64{
		"lilicorr.token_proj.weight":        {64, 32},
		"lilicorr.token_proj.bias":          {32},
		"lilicorr.pass_hidden_proj.weight":  {64, 32},
		"lilicorr.pass_hidden_proj.bias":    {32},
		"lilicorr.slot_embedding.weight":    {32, 7},
		"lilicorr.rank_embedding.weight":    {32, 4},
		"lilicorr.attention_bias.bias":      {28, 28, 4},
		"lilicorr.context_proj.weight":      {64, 32},
		"lilicorr.context_proj.bias":        {32},
		"lilicorr.output_norm.weight":       {32},
		"lilicorr.anchor_norm.weight":       {32},
		"lilicorr.factor_input_proj.weight": {96, 32},
		"lilicorr.factor_input_proj.bias":   {32},
		"lilicorr.out_head.weight":          {32, 16},
		"lilicorr.out_head.bias":            {16},
		"lilicorr.in_head.weight":           {32, 16},
		"lilicorr.in_head.bias":             {16},
		"lilicorr.anchor_out_head.weight":   {32, 16},
		"lilicorr.anchor_out_head.bias":     {16},
	}}
	blocks, layers, hidden, mlp := 4, 2, uint64(32), uint64(48)
	featureBid := blocks + layers
	info.TensorShapes[fmt.Sprintf("blk.%d.ffn_norm.weight", featureBid)] = []uint64{5}
	info.TensorShapes[fmt.Sprintf("blk.%d.ffn_norm.bias", featureBid)] = []uint64{5}
	info.TensorShapes[fmt.Sprintf("blk.%d.ffn_up.weight", featureBid)] = []uint64{5, hidden}
	info.TensorShapes[fmt.Sprintf("blk.%d.ffn_up.bias", featureBid)] = []uint64{hidden}
	info.TensorShapes[fmt.Sprintf("blk.%d.ffn_down.weight", featureBid)] = []uint64{hidden, hidden}
	info.TensorShapes[fmt.Sprintf("blk.%d.ffn_down.bias", featureBid)] = []uint64{hidden}
	for i := 0; i < layers; i++ {
		bid := blocks + i
		info.TensorShapes[fmt.Sprintf("blk.%d.attn_norm.weight", bid)] = []uint64{hidden}
		info.TensorShapes[fmt.Sprintf("blk.%d.ffn_norm.weight", bid)] = []uint64{hidden}
		info.TensorShapes[fmt.Sprintf("lilicorr.layers.%d.attn.in_proj.weight", i)] = []uint64{hidden, 3 * hidden}
		info.TensorShapes[fmt.Sprintf("lilicorr.layers.%d.attn.in_proj.bias", i)] = []uint64{3 * hidden}
		info.TensorShapes[fmt.Sprintf("blk.%d.attn_output.weight", bid)] = []uint64{hidden, hidden}
		info.TensorShapes[fmt.Sprintf("blk.%d.attn_output.bias", bid)] = []uint64{hidden}
		info.TensorShapes[fmt.Sprintf("blk.%d.ffn_up.weight", bid)] = []uint64{hidden, mlp}
		info.TensorShapes[fmt.Sprintf("blk.%d.ffn_up.bias", bid)] = []uint64{mlp}
		info.TensorShapes[fmt.Sprintf("blk.%d.ffn_down.weight", bid)] = []uint64{mlp, hidden}
		info.TensorShapes[fmt.Sprintf("blk.%d.ffn_down.bias", bid)] = []uint64{hidden}
	}
	return info
}

func TestLiLiCorrAndDFlash2CollisionRejected(t *testing.T) {
	info := &GGUFInfo{VocabCount: 32, Metadata: map[string]string{
		"dflash.embedding_length": "64",
		"dflash.block_size":       "8",
		"dflash.conv_kernel_size": "3",
		"dflash.conv_group_size":  "8",
		"dflash.selector_rank":    "4",
		"dflash.selector_top_k":   "4",
		"lilicorr.hidden_size":    "32",
	}, TensorShapes: map[string][]uint64{
		"selector_hidden.weight":      {64, 4},
		"selector_predecessor.weight": {4, 32},
		"selector_successor.weight":   {4, 32},
	}}
	r := checkSpeculativeProtocolContract(Component{Name: "collision.gguf", SpeculativeType: "draft-dflash", GGUF: info})
	if r.State != "invalid" || !hasFinding(r.Findings, "DFLASH_SELECTOR_LILICORR_COLLISION") {
		t.Fatalf("DFlash2/LiLiCorr collision must fail closed: %+v", r)
	}
}

func TestDSparkProtocolRequiresExplicitBlockSize(t *testing.T) {
	info := &GGUFInfo{VocabCount: 32, Metadata: map[string]string{
		"dflash.embedding_length": "64",
	}, TensorShapes: map[string][]uint64{
		"markov_w1.weight": {4, 32},
		"markov_w2.weight": {4, 32},
	}}
	r := checkSpeculativeProtocolContract(Component{Name: "dspark.gguf", SpeculativeType: "draft-dspark", GGUF: info})
	if r.State != "invalid" || !hasFinding(r.Findings, "DFLASH_BLOCK_SIZE_MISSING") {
		t.Fatalf("DSpark without block_size must fail closed: %+v", r)
	}
}

func TestDSparkConfidenceClaimMismatchRejected(t *testing.T) {
	info := &GGUFInfo{VocabCount: 32, Metadata: map[string]string{
		"dflash.embedding_length":    "64",
		"dflash.block_size":          "8",
		"dflash.has_confidence_head": "true",
	}, TensorShapes: map[string][]uint64{
		"markov_w1.weight": {4, 32},
		"markov_w2.weight": {4, 32},
	}}
	r := checkSpeculativeProtocolContract(Component{Name: "dspark.gguf", SpeculativeType: "draft-dspark", GGUF: info})
	if r.State != "invalid" || !hasFinding(r.Findings, "DSPARK_CONFIDENCE_CLAIM_MISMATCH") {
		t.Fatalf("confidence metadata/tensor mismatch must fail closed: %+v", r)
	}
}

func TestDSparkDSV4TopologyVerified(t *testing.T) {
	info := validDSparkDSV4InfoForTopologyTest()
	r := checkSpeculativeProtocolContract(Component{Name: "deepseek-v4-dspark.gguf", SpeculativeType: "draft-dspark", GGUF: info})
	if r.State != "verified" || r.Variant != "dspark-dsv4" || r.Topology != "verified" {
		t.Fatalf("DSV4 DSpark topology must verify: %+v", r)
	}
	if r.HCCount != 2 || r.SlidingWindow != 16 || r.OutputGroups != 2 || r.OutputLoraRank != 2 {
		t.Fatalf("DSV4 evidence not preserved: %+v", r)
	}
}

func TestDSparkDSV4CompressedAttentionRejected(t *testing.T) {
	info := validDSparkDSV4InfoForTopologyTest()
	info.NumericArrays["dflash.attention.compress_ratios"] = []int64{0, 4}
	r := checkSpeculativeProtocolContract(Component{Name: "deepseek-v4-dspark.gguf", SpeculativeType: "draft-dspark", GGUF: info})
	if r.State != "invalid" || !hasFinding(r.Findings, "DSV4_COMPRESSED_ATTENTION_FORBIDDEN") {
		t.Fatalf("non-zero DSV4 compress ratio must fail closed: %+v", r)
	}
}

func TestDSparkDSV4MissingPerLayerTensorRejected(t *testing.T) {
	info := validDSparkDSV4InfoForTopologyTest()
	delete(info.TensorShapes, "blk.1.hc_ffn_scale.weight")
	r := checkSpeculativeProtocolContract(Component{Name: "deepseek-v4-dspark.gguf", SpeculativeType: "draft-dspark", GGUF: info})
	if r.State != "invalid" || !hasFinding(r.Findings, "DSV4_TENSOR_SHAPE") {
		t.Fatalf("missing DSV4 per-layer tensor must fail closed: %+v", r)
	}
}

func TestDSparkDSV4WrongGatingRejected(t *testing.T) {
	info := validDSparkDSV4InfoForTopologyTest()
	info.Metadata["dflash.expert_gating_func"] = "2"
	r := checkSpeculativeProtocolContract(Component{Name: "deepseek-v4-dspark.gguf", SpeculativeType: "draft-dspark", GGUF: info})
	if r.State != "invalid" || !hasFinding(r.Findings, "DSV4_GATING_FUNC") {
		t.Fatalf("DSV4 non-sqrtsoftplus gating must fail closed: %+v", r)
	}
}

func validDSparkDSV4InfoForTopologyTest() *GGUFInfo {
	const (
		hidden    = uint64(8)
		blocks    = 2
		hc        = uint64(2)
		qLora     = uint64(4)
		headCount = uint64(2)
		headDim   = uint64(4)
		nExpert   = uint64(3)
		nShared   = uint64(1)
		nFF       = uint64(6)
		oGroups   = uint64(2)
		oRank     = uint64(2)
	)
	info := &GGUFInfo{
		VocabCount: 32,
		Metadata: map[string]string{
			"dflash.embedding_length":                     "8",
			"dflash.block_count":                          "2",
			"dflash.block_size":                           "8",
			"dflash.hyper_connection.count":               "2",
			"dflash.hyper_connection.sinkhorn_iterations": "2",
			"dflash.hyper_connection.epsilon":             "0.001",
			"dflash.attention.q_lora_rank":                "4",
			"dflash.attention.sliding_window":             "16",
			"dflash.attention.head_count":                 "2",
			"dflash.attention.key_length":                 "4",
			"dflash.attention.output_group_count":         "2",
			"dflash.attention.output_lora_rank":           "2",
			"dflash.attention.compress_ratios":            "[array:2]",
			"dflash.expert_count":                         "3",
			"dflash.expert_shared_count":                  "1",
			"dflash.expert_feed_forward_length":           "[array:2]",
			"dflash.expert_weights_scale":                 "1",
			"dflash.expert_weights_norm":                  "true",
			"dflash.expert_gating_func":                   "4",
			"dflash.swiglu_clamp_exp":                     "[array:2]",
		},
		NumericArrays: map[string][]int64{
			"dflash.attention.compress_ratios":  {0, 0},
			"dflash.expert_feed_forward_length": {6, 6},
		},
		TensorShapes: map[string][]uint64{
			"output_hc_fn.weight":    {hc * hidden, hc},
			"output_hc_base.weight":  {hc},
			"output_hc_scale.weight": {1},
			"markov_w1.weight":       {4, 32},
			"markov_w2.weight":       {4, 32},
		},
	}
	hcDim := hc * hidden
	hcMix := (2 + hc) * hc
	attnWidth := headCount * headDim
	outBRows := oGroups * oRank
	sharedFF := nFF * nShared
	for i := 0; i < blocks; i++ {
		p := fmt.Sprintf("blk.%d.", i)
		info.TensorShapes[p+"attn_norm.weight"] = []uint64{hidden}
		info.TensorShapes[p+"attn_sinks.weight"] = []uint64{headCount}
		info.TensorShapes[p+"attn_q_a.weight"] = []uint64{hidden, qLora}
		info.TensorShapes[p+"attn_q_a_norm.weight"] = []uint64{qLora}
		info.TensorShapes[p+"attn_q_b.weight"] = []uint64{qLora, attnWidth}
		info.TensorShapes[p+"attn_kv.weight"] = []uint64{hidden, headDim}
		info.TensorShapes[p+"attn_kv_a_norm.weight"] = []uint64{headDim}
		info.TensorShapes[p+"attn_output_a.weight"] = []uint64{attnWidth / oGroups, oRank, oGroups}
		info.TensorShapes[p+"attn_output_b.weight"] = []uint64{outBRows, hidden}
		info.TensorShapes[p+"hc_attn_fn.weight"] = []uint64{hcDim, hcMix}
		info.TensorShapes[p+"hc_attn_base.weight"] = []uint64{hcMix}
		info.TensorShapes[p+"hc_attn_scale.weight"] = []uint64{3}
		info.TensorShapes[p+"hc_ffn_fn.weight"] = []uint64{hcDim, hcMix}
		info.TensorShapes[p+"hc_ffn_base.weight"] = []uint64{hcMix}
		info.TensorShapes[p+"hc_ffn_scale.weight"] = []uint64{3}
		info.TensorShapes[p+"ffn_gate_inp.weight"] = []uint64{hidden, nExpert}
		info.TensorShapes[p+"exp_probs_b.bias"] = []uint64{nExpert}
		info.TensorShapes[p+"ffn_norm.weight"] = []uint64{hidden}
		info.TensorShapes[p+"ffn_gate_exps.weight"] = []uint64{hidden, nFF, nExpert}
		info.TensorShapes[p+"ffn_down_exps.weight"] = []uint64{nFF, hidden, nExpert}
		info.TensorShapes[p+"ffn_up_exps.weight"] = []uint64{hidden, nFF, nExpert}
		info.TensorShapes[p+"ffn_gate_shexp.weight"] = []uint64{hidden, sharedFF}
		info.TensorShapes[p+"ffn_down_shexp.weight"] = []uint64{sharedFF, hidden}
		info.TensorShapes[p+"ffn_up_shexp.weight"] = []uint64{hidden, sharedFF}
	}
	return info
}

func TestGGUFParsesDSV4NumericArrays(t *testing.T) {
	path := filepath.Join(t.TempDir(), "dsv4-arrays.gguf")
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = f.Write([]byte("GGUF"))
	_ = binary.Write(f, binary.LittleEndian, uint32(3))
	_ = binary.Write(f, binary.LittleEndian, uint64(0))
	_ = binary.Write(f, binary.LittleEndian, uint64(3))

	writeStr(t, f, "general.architecture")
	_ = binary.Write(f, binary.LittleEndian, uint32(ggufString))
	writeStr(t, f, "dflash")

	writeStr(t, f, "dflash.attention.compress_ratios")
	_ = binary.Write(f, binary.LittleEndian, uint32(ggufArray))
	_ = binary.Write(f, binary.LittleEndian, uint32(ggufUint32))
	_ = binary.Write(f, binary.LittleEndian, uint64(3))
	for _, v := range []uint32{0, 0, 0} {
		_ = binary.Write(f, binary.LittleEndian, v)
	}

	writeStr(t, f, "dflash.expert_feed_forward_length")
	_ = binary.Write(f, binary.LittleEndian, uint32(ggufArray))
	_ = binary.Write(f, binary.LittleEndian, uint32(ggufUint32))
	_ = binary.Write(f, binary.LittleEndian, uint64(3))
	for _, v := range []uint32{64, 64, 64} {
		_ = binary.Write(f, binary.LittleEndian, v)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}

	info, err := ParseGGUF(path)
	if err != nil {
		t.Fatal(err)
	}
	got, ok := ggufMetaIntArrayBySuffix(info, ".attention.compress_ratios")
	if !ok || !reflect.DeepEqual(got, []int64{0, 0, 0}) {
		t.Fatalf("compress ratios not preserved: ok=%v got=%v", ok, got)
	}
	ff, ok := ggufMetaIntArrayBySuffix(info, ".expert_feed_forward_length")
	if !ok || !reflect.DeepEqual(ff, []int64{64, 64, 64}) {
		t.Fatalf("expert ff array not preserved: ok=%v got=%v", ok, ff)
	}
}

func TestProtocolTensorNamesAlwaysRetained(t *testing.T) {
	for _, name := range []string{
		"selector_hidden.weight",
		"selector_predecessor.weight",
		"blk.127.attn_conv_proj.weight",
		"blk.127.ffn_conv_base",
		"lilicorr.anchor_out_head.weight",
		"output_hc_fn.weight",
		"blk.127.hc_ffn_scale.weight",
		"blk.127.ffn_gate_exps.weight",
	} {
		if !ggufAlwaysKeepTensorName(name) {
			t.Fatalf("protocol tensor must survive bounded tensor-directory scan: %s", name)
		}
	}
}

func hasFinding(findings []Finding, code string) bool {
	for _, f := range findings {
		if f.Code == code {
			return true
		}
	}
	return false
}

func TestSpecializedDraftD2TDoesNotReduceTokenizer(t *testing.T) {
	d := filepath.Join(t.TempDir(), "gpt-oss-20b")
	_ = os.MkdirAll(d, 0755)
	fakeGGUFWithMetadata(t, filepath.Join(d, "gpt-oss-20b-MXFP4.gguf"), "gpt-oss-20b", "gpt-oss", "model", 32, map[string]string{
		"gpt-oss.embedding_length": "2880",
		"gpt-oss.block_count":      "24",
	})
	fakeSpeculativeGGUFWithContract(t, filepath.Join(d, "eagle3-gpt-oss-20b-Q8_0.gguf"),
		"EAGLE3 gpt-oss-20b draft", "eagle3", "model", 16, []int32{2, 12, 24}, 2880, 16, false,
		speculativeFixtureOptions{DraftHidden: 2880, D2TValues: []int64{0, 1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15}})

	a := NewApp()
	an, err := a.AnalyzeDeterministic(d)
	if err != nil {
		t.Fatal(err)
	}
	if an.Valid || !hasFinding(an.Findings, "SPEC_TARGET_TOKENIZER_VOCAB") {
		t.Fatalf("d2t must not make a smaller tokenizer compatible: valid=%v findings=%+v", an.Valid, an.Findings)
	}
}

func TestD2TTargetIDsVerifiedFromTensorData(t *testing.T) {
	d := filepath.Join(t.TempDir(), "gpt-oss-20b")
	_ = os.MkdirAll(d, 0755)
	fakeGGUFWithMetadata(t, filepath.Join(d, "gpt-oss-20b-MXFP4.gguf"), "gpt-oss-20b", "gpt-oss", "model", 32, map[string]string{
		"gpt-oss.embedding_length": "2880",
		"gpt-oss.block_count":      "24",
	})
	vals := []int64{0, 2, 4, 6, 8, 10, 12, 14}
	fakeSpeculativeGGUFWithContract(t, filepath.Join(d, "eagle3-gpt-oss-20b-Q8_0.gguf"),
		"EAGLE3 gpt-oss-20b draft", "eagle3", "model", 32, []int32{2, 12, 24}, 2880, len(vals), false,
		speculativeFixtureOptions{DraftHidden: 2880, D2TValues: vals})

	a := NewApp()
	an, err := a.AnalyzeDeterministic(d)
	if err != nil {
		t.Fatal(err)
	}
	if !an.Valid {
		t.Fatalf("verified d2t mapping should be valid: %+v", an.Findings)
	}
	found := false
	for _, c := range an.Components {
		if c.Selected && c.Role == RoleEagle3Draft {
			found = c.SpeculativeTargetIdentity == "verified" &&
				c.SpeculativeTokenizerBinding == "verified" &&
				c.SpeculativeTargetVocab == 32 &&
				c.SpeculativeD2TMapping == "verified" &&
				c.SpeculativeD2TMinTargetID == 0 && c.SpeculativeD2TMaxTargetID == 14
		}
	}
	if !found {
		t.Fatalf("cross-model d2t proof not retained: %+v", an.Components)
	}
	if !hasFinding(an.Findings, "SPEC_TARGET_IDENTITY_VERIFIED") {
		t.Fatalf("missing target identity proof: %+v", an.Findings)
	}
}

func TestD2TTargetIDOutOfRangeRejected(t *testing.T) {
	d := filepath.Join(t.TempDir(), "gpt-oss-20b")
	_ = os.MkdirAll(d, 0755)
	fakeGGUFWithMetadata(t, filepath.Join(d, "gpt-oss-20b-MXFP4.gguf"), "gpt-oss-20b", "gpt-oss", "model", 32, map[string]string{
		"gpt-oss.embedding_length": "2880",
		"gpt-oss.block_count":      "24",
	})
	fakeSpeculativeGGUFWithContract(t, filepath.Join(d, "eagle3-gpt-oss-20b-Q8_0.gguf"),
		"EAGLE3 gpt-oss-20b draft", "eagle3", "model", 32, []int32{2, 12, 24}, 2880, 4, false,
		speculativeFixtureOptions{DraftHidden: 2880, D2TValues: []int64{0, 1, 31, 32}})

	a := NewApp()
	an, err := a.AnalyzeDeterministic(d)
	if err != nil {
		t.Fatal(err)
	}
	if an.Valid || !hasFinding(an.Findings, "SPEC_D2T_TARGET_RANGE") {
		t.Fatalf("out-of-range d2t target id must fail closed: valid=%v findings=%+v", an.Valid, an.Findings)
	}
}

func TestD2TDuplicateTargetIDWarns(t *testing.T) {
	d := filepath.Join(t.TempDir(), "gpt-oss-20b")
	_ = os.MkdirAll(d, 0755)
	fakeGGUFWithMetadata(t, filepath.Join(d, "gpt-oss-20b-MXFP4.gguf"), "gpt-oss-20b", "gpt-oss", "model", 32, map[string]string{
		"gpt-oss.embedding_length": "2880",
		"gpt-oss.block_count":      "24",
	})
	fakeSpeculativeGGUFWithContract(t, filepath.Join(d, "eagle3-gpt-oss-20b-Q8_0.gguf"),
		"EAGLE3 gpt-oss-20b draft", "eagle3", "model", 32, []int32{2, 12, 24}, 2880, 4, false,
		speculativeFixtureOptions{DraftHidden: 2880, D2TValues: []int64{0, 1, 1, 2}})

	a := NewApp()
	an, err := a.AnalyzeDeterministic(d)
	if err != nil {
		t.Fatal(err)
	}
	if !an.Valid || !hasFinding(an.Findings, "SPEC_D2T_DUPLICATE_TARGET") {
		t.Fatalf("duplicate d2t IDs are unusual but not proven runtime-invalid: valid=%v findings=%+v", an.Valid, an.Findings)
	}
}

func TestSpeculativeAlternativeSelectionUsesTargetIdentity(t *testing.T) {
	d := filepath.Join(t.TempDir(), "gpt-oss-20b")
	_ = os.MkdirAll(d, 0755)
	fakeGGUFWithMetadata(t, filepath.Join(d, "gpt-oss-20b-MXFP4.gguf"), "gpt-oss-20b", "gpt-oss", "model", 32, map[string]string{
		"gpt-oss.embedding_length": "2880",
		"gpt-oss.block_count":      "24",
	})
	fakeSpeculativeGGUFWithContract(t, filepath.Join(d, "eagle3-gpt-oss-20b-bad-Q8_0.gguf"),
		"EAGLE3 gpt-oss-20b draft", "eagle3", "model", 32, []int32{2, 12, 24}, 2880, 4, false,
		speculativeFixtureOptions{DraftHidden: 2880, D2TValues: []int64{0, 1, 2, 32}})
	fakeSpeculativeGGUFWithContract(t, filepath.Join(d, "eagle3-gpt-oss-20b-good-Q8_0.gguf"),
		"EAGLE3 gpt-oss-20b draft", "eagle3", "model", 32, []int32{2, 12, 24}, 2880, 4, false,
		speculativeFixtureOptions{DraftHidden: 2880, D2TValues: []int64{0, 1, 2, 3}})

	a := NewApp()
	an, err := a.AnalyzeDeterministic(d)
	if err != nil {
		t.Fatal(err)
	}
	if !an.Valid || an.NeedsResolution {
		t.Fatalf("target-identity ranking must select the compatible sidecar: %+v", an)
	}
	selected := ""
	for _, c := range an.Components {
		if c.Selected && c.Role == RoleEagle3Draft {
			selected = c.Name
		}
	}
	if selected != "eagle3-gpt-oss-20b-good-Q8_0.gguf" {
		t.Fatalf("target-identity-aware selection chose %q", selected)
	}
}

type tokenizerFixtureOptions struct {
	Model  string
	Pre    string
	AddBOS *bool
	AddEOS *bool
	BOSID  *uint32
	EOSID  *uint32
	MaskID *uint32
}

func boolFixture(v bool) *bool { return &v }

func u32Fixture(v uint32) *uint32 { return &v }

func fakeMainGGUFWithTokenizerContract(t *testing.T, path, name, arch string, vocab int, hidden, blocks uint32, opt tokenizerFixtureOptions) {
	t.Helper()
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	_, _ = f.Write([]byte("GGUF"))
	_ = binary.Write(f, binary.LittleEndian, uint32(3))
	_ = binary.Write(f, binary.LittleEndian, uint64(0))
	kv := uint64(6)
	if opt.Model != "" {
		kv++
	}
	if opt.Pre != "" {
		kv++
	}
	if opt.AddBOS != nil {
		kv++
	}
	if opt.AddEOS != nil {
		kv++
	}
	if opt.BOSID != nil {
		kv++
	}
	if opt.EOSID != nil {
		kv++
	}
	if opt.MaskID != nil {
		kv++
	}
	_ = binary.Write(f, binary.LittleEndian, kv)

	writeStr(t, f, "general.architecture")
	_ = binary.Write(f, binary.LittleEndian, uint32(ggufString))
	writeStr(t, f, arch)
	writeStr(t, f, "general.name")
	_ = binary.Write(f, binary.LittleEndian, uint32(ggufString))
	writeStr(t, f, name)
	writeStr(t, f, "general.type")
	_ = binary.Write(f, binary.LittleEndian, uint32(ggufString))
	writeStr(t, f, "model")
	writeStr(t, f, arch+".embedding_length")
	_ = binary.Write(f, binary.LittleEndian, uint32(ggufUint32))
	_ = binary.Write(f, binary.LittleEndian, hidden)
	writeStr(t, f, arch+".block_count")
	_ = binary.Write(f, binary.LittleEndian, uint32(ggufUint32))
	_ = binary.Write(f, binary.LittleEndian, blocks)
	if opt.Model != "" {
		writeStr(t, f, "tokenizer.ggml.model")
		_ = binary.Write(f, binary.LittleEndian, uint32(ggufString))
		writeStr(t, f, opt.Model)
	}
	if opt.Pre != "" {
		writeStr(t, f, "tokenizer.ggml.pre")
		_ = binary.Write(f, binary.LittleEndian, uint32(ggufString))
		writeStr(t, f, opt.Pre)
	}
	if opt.AddBOS != nil {
		writeStr(t, f, "tokenizer.ggml.add_bos_token")
		_ = binary.Write(f, binary.LittleEndian, uint32(ggufBool))
		if *opt.AddBOS {
			_ = binary.Write(f, binary.LittleEndian, uint8(1))
		} else {
			_ = binary.Write(f, binary.LittleEndian, uint8(0))
		}
	}
	if opt.AddEOS != nil {
		writeStr(t, f, "tokenizer.ggml.add_eos_token")
		_ = binary.Write(f, binary.LittleEndian, uint32(ggufBool))
		if *opt.AddEOS {
			_ = binary.Write(f, binary.LittleEndian, uint8(1))
		} else {
			_ = binary.Write(f, binary.LittleEndian, uint8(0))
		}
	}
	if opt.BOSID != nil {
		writeStr(t, f, "tokenizer.ggml.bos_token_id")
		_ = binary.Write(f, binary.LittleEndian, uint32(ggufUint32))
		_ = binary.Write(f, binary.LittleEndian, *opt.BOSID)
	}
	if opt.EOSID != nil {
		writeStr(t, f, "tokenizer.ggml.eos_token_id")
		_ = binary.Write(f, binary.LittleEndian, uint32(ggufUint32))
		_ = binary.Write(f, binary.LittleEndian, *opt.EOSID)
	}
	if opt.MaskID != nil {
		writeStr(t, f, "tokenizer.ggml.mask_token_id")
		_ = binary.Write(f, binary.LittleEndian, uint32(ggufUint32))
		_ = binary.Write(f, binary.LittleEndian, *opt.MaskID)
	}
	writeStr(t, f, "tokenizer.ggml.tokens")
	_ = binary.Write(f, binary.LittleEndian, uint32(ggufArray))
	_ = binary.Write(f, binary.LittleEndian, uint32(ggufString))
	_ = binary.Write(f, binary.LittleEndian, uint64(vocab))
	for i := 0; i < vocab; i++ {
		writeStr(t, f, fmt.Sprintf("tok%d", i))
	}
}

func TestSpeculativeRuntimeVocabTypeMismatchRejected(t *testing.T) {
	d := filepath.Join(t.TempDir(), "gpt-oss-20b")
	_ = os.MkdirAll(d, 0755)
	fakeMainGGUFWithTokenizerContract(t, filepath.Join(d, "gpt-oss-20b.gguf"), "gpt-oss-20b", "gpt-oss", 32, 2880, 24,
		tokenizerFixtureOptions{Model: "gpt2"})
	fakeSpeculativeGGUFWithContract(t, filepath.Join(d, "eagle3-gpt-oss-20b.gguf"),
		"EAGLE3 gpt-oss-20b draft", "eagle3", "model", 32, []int32{2, 12, 24}, 2880, 0, false,
		speculativeFixtureOptions{DraftHidden: 2880, TokenizerModel: "llama"})

	an, err := NewApp().AnalyzeDeterministic(d)
	if err != nil {
		t.Fatal(err)
	}
	if an.Valid || !hasFinding(an.Findings, "SPEC_TARGET_VOCAB_TYPE") {
		t.Fatalf("runtime vocab-type mismatch must fail closed: valid=%v findings=%+v", an.Valid, an.Findings)
	}
}

func TestSpeculativeAddBOSMismatchRejected(t *testing.T) {
	d := filepath.Join(t.TempDir(), "gpt-oss-20b")
	_ = os.MkdirAll(d, 0755)
	fakeMainGGUFWithTokenizerContract(t, filepath.Join(d, "gpt-oss-20b.gguf"), "gpt-oss-20b", "gpt-oss", 32, 2880, 24,
		tokenizerFixtureOptions{Model: "gpt2", AddBOS: boolFixture(true), BOSID: u32Fixture(1)})
	fakeSpeculativeGGUFWithContract(t, filepath.Join(d, "eagle3-gpt-oss-20b.gguf"),
		"EAGLE3 gpt-oss-20b draft", "eagle3", "model", 32, []int32{2, 12, 24}, 2880, 0, false,
		speculativeFixtureOptions{DraftHidden: 2880, TokenizerModel: "gpt2", AddBOS: boolFixture(false), BOSID: u32Fixture(1)})

	an, err := NewApp().AnalyzeDeterministic(d)
	if err != nil {
		t.Fatal(err)
	}
	if an.Valid || !hasFinding(an.Findings, "SPEC_TARGET_ADD_BOS") {
		t.Fatalf("add_bos mismatch must fail closed: valid=%v findings=%+v", an.Valid, an.Findings)
	}
}

func TestSpeculativeEOSIDMismatchRejectedWhenEnabled(t *testing.T) {
	d := filepath.Join(t.TempDir(), "gpt-oss-20b")
	_ = os.MkdirAll(d, 0755)
	fakeMainGGUFWithTokenizerContract(t, filepath.Join(d, "gpt-oss-20b.gguf"), "gpt-oss-20b", "gpt-oss", 32, 2880, 24,
		tokenizerFixtureOptions{Model: "gpt2", AddEOS: boolFixture(true), EOSID: u32Fixture(2)})
	fakeSpeculativeGGUFWithContract(t, filepath.Join(d, "eagle3-gpt-oss-20b.gguf"),
		"EAGLE3 gpt-oss-20b draft", "eagle3", "model", 32, []int32{2, 12, 24}, 2880, 0, false,
		speculativeFixtureOptions{DraftHidden: 2880, TokenizerModel: "gpt2", AddEOS: boolFixture(true), EOSID: u32Fixture(3)})

	an, err := NewApp().AnalyzeDeterministic(d)
	if err != nil {
		t.Fatal(err)
	}
	if an.Valid || !hasFinding(an.Findings, "SPEC_TARGET_EOS_ID") {
		t.Fatalf("EOS mismatch must fail when add_eos=true: valid=%v findings=%+v", an.Valid, an.Findings)
	}
}

func TestSpeculativeMaskTokenDifferenceIsEvidenceOnly(t *testing.T) {
	d := filepath.Join(t.TempDir(), "gpt-oss-20b")
	_ = os.MkdirAll(d, 0755)
	fakeMainGGUFWithTokenizerContract(t, filepath.Join(d, "gpt-oss-20b.gguf"), "gpt-oss-20b", "gpt-oss", 32, 2880, 24,
		tokenizerFixtureOptions{Model: "gpt2", MaskID: u32Fixture(5)})
	fakeSpeculativeGGUFWithContract(t, filepath.Join(d, "eagle3-gpt-oss-20b.gguf"),
		"EAGLE3 gpt-oss-20b draft", "eagle3", "model", 32, []int32{2, 12, 24}, 2880, 0, false,
		speculativeFixtureOptions{DraftHidden: 2880, TokenizerModel: "gpt2", MaskID: u32Fixture(6)})

	an, err := NewApp().AnalyzeDeterministic(d)
	if err != nil {
		t.Fatal(err)
	}
	if !an.Valid {
		t.Fatalf("mask_token_id is not part of pinned speculative compatibility: %+v", an.Findings)
	}
	for _, c := range an.Components {
		if c.Selected && c.Role == RoleEagle3Draft && c.SpeculativeSpecialTokenBinding != "verified" {
			t.Fatalf("BOS/EOS contract should remain verified despite mask difference: %+v", c)
		}
	}
}

func TestSpeculativeAlternativeSelectionUsesSpecialTokenContract(t *testing.T) {
	d := filepath.Join(t.TempDir(), "gpt-oss-20b")
	_ = os.MkdirAll(d, 0755)
	fakeMainGGUFWithTokenizerContract(t, filepath.Join(d, "gpt-oss-20b.gguf"), "gpt-oss-20b", "gpt-oss", 32, 2880, 24,
		tokenizerFixtureOptions{Model: "gpt2", AddBOS: boolFixture(true), BOSID: u32Fixture(1)})
	fakeSpeculativeGGUFWithContract(t, filepath.Join(d, "eagle3-gpt-oss-20b-bad.gguf"),
		"EAGLE3 gpt-oss-20b draft", "eagle3", "model", 32, []int32{2, 12, 24}, 2880, 0, false,
		speculativeFixtureOptions{DraftHidden: 2880, TokenizerModel: "gpt2", AddBOS: boolFixture(false), BOSID: u32Fixture(1)})
	fakeSpeculativeGGUFWithContract(t, filepath.Join(d, "eagle3-gpt-oss-20b-good.gguf"),
		"EAGLE3 gpt-oss-20b draft", "eagle3", "model", 32, []int32{2, 12, 24}, 2880, 0, false,
		speculativeFixtureOptions{DraftHidden: 2880, TokenizerModel: "gpt2", AddBOS: boolFixture(true), BOSID: u32Fixture(1)})

	an, err := NewApp().AnalyzeDeterministic(d)
	if err != nil {
		t.Fatal(err)
	}
	if !an.Valid || an.NeedsResolution {
		t.Fatalf("special-token-aware ranking must pick the compatible candidate: %+v", an)
	}
	selected := ""
	for _, c := range an.Components {
		if c.Selected && c.Role == RoleEagle3Draft {
			selected = c.Name
		}
	}
	if selected != "eagle3-gpt-oss-20b-good.gguf" {
		t.Fatalf("special-token-aware selection chose %q", selected)
	}
}

func TestTargetFingerprintChangesWithRuntimeSpecialContract(t *testing.T) {
	d := t.TempDir()
	p1 := filepath.Join(d, "a.gguf")
	p2 := filepath.Join(d, "b.gguf")
	fakeMainGGUFWithTokenizerContract(t, p1, "main", "gpt-oss", 32, 2880, 24,
		tokenizerFixtureOptions{Model: "gpt2", AddBOS: boolFixture(true), BOSID: u32Fixture(1)})
	fakeMainGGUFWithTokenizerContract(t, p2, "main", "gpt-oss", 32, 2880, 24,
		tokenizerFixtureOptions{Model: "gpt2", AddBOS: boolFixture(true), BOSID: u32Fixture(2)})
	a, err := ParseGGUF(p1)
	if err != nil {
		t.Fatal(err)
	}
	b, err := ParseGGUF(p2)
	if err != nil {
		t.Fatal(err)
	}
	if speculativeTargetFingerprint(a) == speculativeTargetFingerprint(b) {
		t.Fatal("target fingerprint must change when effective BOS contract changes")
	}
}

func TestSpeculativeBOSIDDifferenceIgnoredWhenAddBOSDisabled(t *testing.T) {
	d := filepath.Join(t.TempDir(), "gpt-oss-20b")
	_ = os.MkdirAll(d, 0755)
	fakeMainGGUFWithTokenizerContract(t, filepath.Join(d, "gpt-oss-20b.gguf"), "gpt-oss-20b", "gpt-oss", 32, 2880, 24,
		tokenizerFixtureOptions{Model: "gpt2", AddBOS: boolFixture(false), BOSID: u32Fixture(1)})
	fakeSpeculativeGGUFWithContract(t, filepath.Join(d, "eagle3-gpt-oss-20b.gguf"),
		"EAGLE3 gpt-oss-20b draft", "eagle3", "model", 32, []int32{2, 12, 24}, 2880, 0, false,
		speculativeFixtureOptions{DraftHidden: 2880, TokenizerModel: "gpt2", AddBOS: boolFixture(false), BOSID: u32Fixture(7)})

	an, err := NewApp().AnalyzeDeterministic(d)
	if err != nil {
		t.Fatal(err)
	}
	if !an.Valid {
		t.Fatalf("BOS id is not compared by pinned runtime when add_bos=false: %+v", an.Findings)
	}
}

func TestGemma4EffectiveAddBOSOverride(t *testing.T) {
	d := t.TempDir()
	p := filepath.Join(d, "gemma4.gguf")
	fakeMainGGUFWithTokenizerContract(t, p, "gemma4", "gemma4", 32, 64, 2,
		tokenizerFixtureOptions{Model: "gemma4", AddBOS: boolFixture(false), BOSID: u32Fixture(2)})
	info, err := ParseGGUF(p)
	if err != nil {
		t.Fatal(err)
	}
	c := tokenizerRuntimeContractFromGGUF(info)
	if !c.Known || !c.AddBOS || c.BOSID != 2 || c.VocabType != "bpe" {
		t.Fatalf("Gemma4 runtime override not mirrored: %+v", c)
	}
}

func TestGGUFCollectsEOGTokenIDsWithoutKeepingWholeVocab(t *testing.T) {
	d := t.TempDir()
	p := filepath.Join(d, "advisor.gguf")
	fakeGGUFToken(t, p, "Advisor", "smollm3", []string{
		"hello",
		"<|end_of_text|>",
		"world",
		"<|eom_id|>",
		"<|eot_id|>",
		"<|im_end|>",
	})
	info, err := ParseGGUF(p)
	if err != nil {
		t.Fatal(err)
	}
	want := []int64{1, 3, 4, 5}
	if !reflect.DeepEqual(info.EOGTokenIDs, want) {
		t.Fatalf("EOG token ids=%v, want %v", info.EOGTokenIDs, want)
	}
}

func TestParakeetTDTGenericRNNTTopologyIsNotOCR(t *testing.T) {
	d := filepath.Join(t.TempDir(), "Parakeet-TDT-0.6B-v3-MAX")
	if err := os.MkdirAll(d, 0755); err != nil {
		t.Fatal(err)
	}
	fakeONNX(t, filepath.Join(d, "encoder.int8.onnx"))
	fakeONNX(t, filepath.Join(d, "decoder.int8.onnx"))
	fakeONNX(t, filepath.Join(d, "joiner.int8.onnx"))
	if err := os.WriteFile(filepath.Join(d, "tokens.txt"), []byte("<blk>\na\nb\n"), 0644); err != nil {
		t.Fatal(err)
	}

	an, err := NewApp().AnalyzeDeterministic(d)
	if err != nil {
		t.Fatal(err)
	}
	if !an.Valid || an.Kind != "asr-rnnt-onnx" || an.Runtime != "onnxruntime" {
		t.Fatalf("Parakeet/TDT topology must be generic RNN-T/TDT ASR, not OCR: valid=%v kind=%s runtime=%s findings=%+v", an.Valid, an.Kind, an.Runtime, an.Findings)
	}
	roles := map[string]int{}
	for _, c := range an.Components {
		roles[c.Role]++
	}
	if roles["encoder"] != 1 || roles["decoder"] != 1 || roles["joiner"] != 1 || roles["tokens"] != 1 {
		t.Fatalf("bad Parakeet/TDT roles: %+v", roles)
	}
	if roles["recognizer"] != 0 || roles["recognizer-ru"] != 0 || roles["recognizer-multi"] != 0 || roles["detector"] != 0 {
		t.Fatalf("OCR role leaked into ASR topology: %+v", roles)
	}
}

func makeNemotronASRFixture(t *testing.T, d string, includeDecoder bool) {
	t.Helper()
	fakeONNX(t, filepath.Join(d, "encoder.onnx"))
	_ = os.WriteFile(filepath.Join(d, "encoder.onnx.data"), []byte("weights"), 0644)
	if includeDecoder {
		fakeONNX(t, filepath.Join(d, "decoder.onnx"))
		_ = os.WriteFile(filepath.Join(d, "decoder.onnx.data"), []byte("weights"), 0644)
	}
	fakeONNX(t, filepath.Join(d, "joint.onnx"))
	_ = os.WriteFile(filepath.Join(d, "joint.onnx.data"), []byte("weights"), 0644)
	fakeONNX(t, filepath.Join(d, "silero_vad.onnx"))
	genai := `{"model":{"type":"nemotron_speech","vocab_size":13088,"chunk_samples":8960,"blank_id":13087,"encoder":{"filename":"encoder.onnx"},"decoder":{"filename":"decoder.onnx"},"joiner":{"filename":"joint.onnx"},"vad":{"filename":"silero_vad.onnx"}}}`
	_ = os.WriteFile(filepath.Join(d, "genai_config.json"), []byte(genai), 0644)
	_ = os.WriteFile(filepath.Join(d, "model_config.json"), []byte(`{"type":"onnxmodel","config":{"onnx_file_name":"joint.onnx"}}`), 0644)
	_ = os.WriteFile(filepath.Join(d, "audio_processor_config.json"), []byte(`{"feature_size":128,"sampling_rate":16000}`), 0644)
	_ = os.WriteFile(filepath.Join(d, "tokenizer.json"), []byte(`{"model":{"type":"BPE"}}`), 0644)
	_ = os.WriteFile(filepath.Join(d, "tokenizer_config.json"), []byte(`{"tokenizer_class":"T5Tokenizer"}`), 0644)
	_ = os.WriteFile(filepath.Join(d, "vocab.txt"), []byte("<unk>\nhello\n"), 0644)
}

func TestNemotronASRIsDetectedBeforePPOCR(t *testing.T) {
	d := filepath.Join(t.TempDir(), "Nemotron ASR ONNX Models CPU")
	if err := os.MkdirAll(d, 0755); err != nil {
		t.Fatal(err)
	}
	makeNemotronASRFixture(t, d, true)
	a := NewApp()
	an, err := a.AnalyzeDeterministic(d)
	if err != nil {
		t.Fatal(err)
	}
	if !an.Valid || an.Kind != "nemotron-asr-onnx" || an.Runtime != "onnxruntime" {
		t.Fatalf("Nemotron must win over OCR heuristic: valid=%v kind=%s runtime=%s findings=%+v comps=%+v", an.Valid, an.Kind, an.Runtime, an.Findings, an.Components)
	}
	roles := map[string]int{}
	for _, c := range an.Components {
		roles[c.Role]++
	}
	if roles["encoder"] != 1 || roles["decoder"] != 1 || roles["joiner"] != 1 || roles["vad"] != 1 {
		t.Fatalf("bad Nemotron roles: %+v", roles)
	}
}

func TestNemotronMissingDecoderReportsExactProblemNotOCR(t *testing.T) {
	d := filepath.Join(t.TempDir(), "Nemotron ASR ONNX Models CPU")
	if err := os.MkdirAll(d, 0755); err != nil {
		t.Fatal(err)
	}
	makeNemotronASRFixture(t, d, false)
	a := NewApp()
	an, err := a.AnalyzeDeterministic(d)
	if err != nil {
		t.Fatal(err)
	}
	if an.Kind != "nemotron-asr-onnx" {
		t.Fatalf("missing-decoder Nemotron must not be misclassified as OCR: kind=%s findings=%+v", an.Kind, an.Findings)
	}
	if an.Valid {
		t.Fatalf("config explicitly requires decoder.onnx, incomplete fixture must fail closed")
	}
	found := false
	for _, f := range an.Findings {
		if f.Code == "NEMOTRON_DECODER_MISSING" {
			found = true
		}
		if strings.Contains(strings.ToLower(f.Message), "pp-ocr") {
			t.Fatalf("OCR finding leaked into Nemotron profile: %+v", f)
		}
	}
	if !found {
		t.Fatalf("expected exact missing decoder finding: %+v", an.Findings)
	}
}

func TestMergedNemotronJointCanSatisfyDecodePath(t *testing.T) {
	an := &Analysis{Source: "Nemotron merged", Valid: true, Components: []Component{
		{Name: "encoder.onnx", Rel: "encoder.onnx", Ext: ".onnx", Format: "onnx", Runtime: "onnxruntime", Role: "encoder", RoleConfidence: 94, Selected: true, ONNX: &ONNXInfo{IRVersion: 8, HasGraph: true}},
		{Name: "joint.onnx", Rel: "joint.onnx", Ext: ".onnx", Format: "onnx", Runtime: "onnxruntime", Role: "joiner", RoleConfidence: 62, Selected: true, ONNX: &ONNXInfo{IRVersion: 8, HasGraph: true, Inputs: []string{"encoder_output", "targets", "h_in", "c_in"}, Outputs: []string{"joint_logits", "h_out", "c_out"}}},
		{Name: "audio_processor_config.json", Rel: "audio_processor_config.json", Ext: ".json", Format: "json", Role: "processor-config", Selected: true, TextSample: `{"sample_rate":16000}`},
		{Name: "tokenizer.json", Rel: "tokenizer.json", Ext: ".json", Format: "json", Role: "tokenizer", Selected: true},
		{Name: "vocab.txt", Rel: "vocab.txt", Ext: ".txt", Format: "txt", Role: "vocab", Selected: true},
	}}
	validateNemotronASR(an, "Nemotron merged")
	if !an.Valid || an.Kind != "nemotron-asr-onnx" {
		t.Fatalf("merged decoder+joint topology should be accepted when graph I/O proves it: valid=%v findings=%+v comps=%+v", an.Valid, an.Findings, an.Components)
	}
	found := false
	for _, c := range an.Components {
		if c.Role == "decoder-joiner" {
			found = true
		}
	}
	if !found {
		t.Fatalf("merged joint role was not established: %+v", an.Components)
	}
}

func TestTextSeq2SeqConfigBlocksWhisperLikeMergedTopology(t *testing.T) {
	an := &Analysis{Valid: true, Source: "t5-fixture", Components: []Component{
		{Name: "encoder_model.onnx", Rel: "encoder_model.onnx", Ext: ".onnx", Format: "onnx", Runtime: "onnxruntime", Role: "encoder", Selected: true},
		{Name: "decoder_model_merged.onnx", Rel: "decoder_model_merged.onnx", Ext: ".onnx", Format: "onnx", Runtime: "onnxruntime", Role: "decoder-merged", Selected: true},
		{Name: "config.json", Rel: "config.json", Ext: ".json", Format: "json", Role: "model-config", Selected: true, TextSample: `{"model_type":"t5","architectures":["T5ForConditionalGeneration"],"is_encoder_decoder":true}`},
		{Name: "tokenizer.json", Rel: "tokenizer.json", Ext: ".json", Format: "json", Role: "tokenizer", Selected: true},
	}}
	if looksLikeWhisperMAX(an, "anything") {
		t.Fatalf("T5 config must veto Whisper even for encoder + merged-decoder topology")
	}
}
