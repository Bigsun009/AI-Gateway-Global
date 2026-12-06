// Extracted from OmniLoom OModel Builder 9.3.6 AI; see UPSTREAM.md.
package modelinspect

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

var quantRE = regexp.MustCompile(`(?i)(?:^|[-_.])(MIX_Q3GUD_IM|Q[2-8](?:_K_(?:XS|S|M|L|XL)|_K|_[01](?:_(?:XS|S|M|L|XL))?)?|IQ[1-4][A-Z0-9_]*|NVFP4|MXFP4|FP8|F16|BF16|F32)(?:[-_.]|$)`)

var sileroRE = regexp.MustCompile(`(?i)^v([0-9]+(?:[_\.]?[0-9]+)*)_(ru|en)\.pt$`)

const (
	ProfilePPOCRMaxRUEN = "ppocr-max-ru-en"
	ProfileWhisperMAX   = "whisper-max"
	ProfileNemotronASR  = "nemotron-asr"
)

func (a *App) AnalyzeDeterministic(path string) (*Analysis, error) {
	return a.analyzeDeterministicProfile(path, "")
}

func (a *App) analyzeDeterministicProfile(path, profile string) (*Analysis, error) {
	a.Health.Source = path
	a.setHealth("scan", "Детерминированный семантический анализ", path, "deterministic semantic analysis started")
	st, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if st.Mode()&os.ModeSymlink != 0 {
		return nil, fmt.Errorf("выбранный путь является символической ссылкой и не принимается: %s", path)
	}
	if err := rejectReparsePoint(path); err != nil {
		return nil, err
	}
	if !st.IsDir() && !st.Mode().IsRegular() {
		return nil, fmt.Errorf("поддерживается только обычный файл или безопасный каталог: %s", path)
	}
	var an *Analysis
	if !st.IsDir() {
		an, err = a.analyzeSingle(path)
	} else {
		an, err = a.analyzeFolder(path, profile)
	}
	if err != nil {
		return nil, err
	}
	an.TargetProfile = profile
	finalizeAnalysis(an)
	a.setHealth("scan", "Детерминированный анализ завершён", path, "deterministic analysis completed")
	return an, nil
}

func (a *App) analyzeSingle(path string) (*Analysis, error) { return a.analyzeSinglePinned(path, nil) }
func (a *App) analyzeSinglePinned(path string, pinned *os.File) (*Analysis, error) {
	c, findings, err := a.inspectComponentPinned(path, filepath.Base(path), pinned)
	if err != nil {
		return nil, err
	}
	an := &Analysis{Source: path, Components: []Component{c}, Findings: findings, Valid: true, Confidence: 96}
	an.Kind = singleKind(c)
	an.Runtime = c.Runtime
	an.Family = c.Family
	an.SuggestedName = suggestName(c)
	if c.Runtime == AudioCppRuntime && c.AudioCPP != nil {
		a.validateAudioCppSingle(an, path)
		return an, nil
	}
	if c.Runtime == MossTTSRuntime {
		a.validateMossTTSSingle(an)
		return an, nil
	}
	if c.Runtime == NeMoSpeechRuntime {
		a.validateNeMoSpeechSingle(an)
		return an, nil
	}
	if c.Format == "gguf" && c.Role == RoleDecisionModel {
		if c.DecisionType != "" && c.DecisionEndpoint == "/v1/systemone" && c.DecisionRequiredPR > 0 && ggufHasSystemOneTemplate(c.GGUF) {
			an.Findings = append(an.Findings, Finding{Info, "DECISION_SINGLE_NO_PACKAGE", "Native decision GGUF структурно распознана как кандидат для llama.cpp; реальная загрузка runtime этим режимом не проверялась. Одиночный GGUF хранится как обычный файл и в .omodel не упаковывается."})
		} else {
			an.Findings = append(an.Findings, Finding{Error, "DECISION_SINGLE_UNPROVEN", "GGUF содержит признаки decision-модели, но runtime-контракт /v1/systemone не доказан для принятого llama.cpp baseline."})
		}
	}
	if c.Format == "pytorch" {
		if standalonePyTorchPackable(c) {
			an.Findings = append(an.Findings, Finding{Info, "PYTORCH_SINGLE_PACKABLE", "Самодостаточная PyTorch-модель может быть упакована в .omodel."})
		} else {
			an.Findings = append(an.Findings, Finding{Warning, "PYTORCH_SINGLE_UNPROVEN", "PyTorch-файл распознан, но его самодостаточность не доказана; одиночная упаковка разрешена только для TorchScript/подтверждённого профиля."})
		}
	}
	if c.Role == "unknown" {
		an.Valid = false
		an.Findings = append(an.Findings, Finding{Error, "UNKNOWN_SINGLE", "Формат одиночного файла не распознан как модель."})
	}
	if c.Role == "resource" || isProjectorRole(c.Role) || isDraftRole(c.Role) || c.Role == RoleTextEncoder || c.Role == RoleVAE || c.Role == RoleControlNet || c.Role == RoleImageEncoder {
		an.Valid = false
		an.Findings = append(an.Findings, Finding{Error, "NOT_MODEL", "Выбран вспомогательный sidecar-файл, а не самостоятельная модель."})
	}
	return an, nil
}

func (a *App) analyzeFolder(root, profile string) (*Analysis, error) {
	files, err := scanFilesContext(a.context(), root)
	if err != nil {
		return nil, err
	}
	if len(files) == 0 {
		return nil, fmt.Errorf("в папке нет файлов модели")
	}
	an := &Analysis{Source: root, TargetProfile: profile, Valid: true, Confidence: 82}
	for _, p := range files {
		if e := a.context().Err(); e != nil {
			return nil, e
		}
		rel, _ := filepath.Rel(root, p)
		c, f, e := a.inspectComponent(p, rel)
		if e != nil {
			an.Findings = append(an.Findings, Finding{Error, "READ", fmt.Sprintf("%s: %v", rel, e)})
			continue
		}
		an.Components = append(an.Components, c)
		an.Findings = append(an.Findings, f...)
	}
	if a.refineNeMoSpeechPackage(an, root) {
		return an, nil
	}
	if a.refineMossTTSCPPPackage(an) {
		return an, nil
	}
	if a.refineAudioCppPackage(an, root) {
		return an, nil
	}
	if refineSeedVRPackage(an, root) {
		return an, nil
	}
	if refineONNXASRPackage(an, root) {
		return an, nil
	}
	refineFolderSemantics(an)
	refineGenerativePipelineSemantics(an)
	a.reasonFolder(an, root)
	return an, nil
}

func (a *App) context() context.Context {
	if a.ctx != nil {
		return a.ctx
	}
	return context.Background()
}

const maxScanEntries = 8192
const maxScanFiles = 1024
const maxScanDepth = 32

func scanFiles(root string) ([]string, error) { return scanFilesContext(context.Background(), root) }
func scanFilesContext(ctx context.Context, root string) ([]string, error) {
	var out []string
	seen := 0
	var visit func(string, int) error
	visit = func(dir string, depth int) error {
		if e := ctx.Err(); e != nil {
			return e
		}
		if depth > maxScanDepth {
			return ErrInspectionLimit
		}
		before, e := os.Lstat(dir)
		if e != nil {
			return e
		}
		if !before.IsDir() || before.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("небезопасный каталог: %s", dir)
		}
		if e = rejectReparsePoint(dir); e != nil {
			return e
		}
		f, e := os.Open(dir)
		if e != nil {
			return e
		}
		defer f.Close()
		st, e := f.Stat()
		if e != nil {
			return e
		}
		if !st.IsDir() || !os.SameFile(before, st) {
			return fmt.Errorf("не каталог: %s", dir)
		}
		for {
			if e := ctx.Err(); e != nil {
				return e
			}
			batch, e := f.ReadDir(128)
			for _, d := range batch {
				if ce := ctx.Err(); ce != nil {
					return ce
				}
				seen++
				if seen > maxScanEntries {
					return ErrInspectionLimit
				}
				path := filepath.Join(dir, d.Name())
				if d.Type()&os.ModeSymlink != 0 {
					return fmt.Errorf("в каталоге модели обнаружена символическая ссылка; пакетный анализ остановлен: %s", path)
				}
				if x := rejectReparsePoint(path); x != nil {
					return fmt.Errorf("небезопасный reparse-point: %w", x)
				}
				low := strings.ToLower(d.Name())
				if d.IsDir() {
					switch low {
					case ".git", ".hg", ".svn", "__pycache__", "node_modules":
						continue
					}
					if x := visit(path, depth+1); x != nil {
						return x
					}
					continue
				}
				if strings.HasPrefix(low, "readme") || strings.HasPrefix(low, "license") || strings.HasPrefix(low, "changelog") || strings.HasPrefix(low, "notice") || low == ".gitattributes" || low == ".gitignore" || low == "quantize_config.json" || low == "quantization_config.json" {
					continue
				}
				switch strings.ToLower(filepath.Ext(low)) {
				case ".md", ".pdf", ".png", ".jpg", ".jpeg", ".webp", ".gif", ".svg", ".zip", ".7z", ".rar", ".exe", ".dll", ".cmd", ".ps1", ".go", ".py", ".cpp", ".h", ".whl":
					continue
				}
				if len(out) >= maxScanFiles {
					return ErrInspectionLimit
				}
				out = append(out, path)
			}
			if e == io.EOF {
				return nil
			}
			if e != nil {
				return e
			}
		}
	}
	if e := visit(root, 0); e != nil {
		return nil, e
	}
	sort.Strings(out)
	return out, nil
}

func (a *App) inspectComponent(path, rel string) (Component, []Finding, error) {
	return a.inspectComponentPinned(path, rel, nil)
}
func (a *App) inspectComponentPinned(path, rel string, pinned *os.File) (Component, []Finding, error) {
	fi, err := os.Lstat(path)
	if err != nil {
		return Component{}, nil, err
	}
	if fi.Mode()&os.ModeSymlink != 0 || !fi.Mode().IsRegular() {
		return Component{}, nil, fmt.Errorf("небезопасный или не обычный файл: %s", path)
	}
	if err := rejectReparsePoint(path); err != nil {
		return Component{}, nil, err
	}
	c := Component{Path: path, Rel: filepath.ToSlash(rel), Name: fi.Name(), Ext: strings.ToLower(filepath.Ext(fi.Name())), Size: fi.Size(), Quant: "default", Variant: "default", Role: "unknown", Format: "binary", Runtime: "external", Group: firstGroup(rel), Selected: true}
	var findings []Finding
	low := strings.ToLower(fi.Name())
	relLow := strings.ToLower(filepath.ToSlash(rel))
	c.Quant = detectQuant(fi.Name())
	switch c.Ext {
	case ".gguf":
		c.Format = "gguf"
		c.Runtime = "llama.cpp"
		var info *GGUFInfo
		var e error
		if pinned != nil {
			id, err := verifyOpenedIdentity(path, fi, pinned)
			if err != nil {
				return c, findings, err
			}
			info, e = parseGGUFSeekableContext(a.context(), io.NewSectionReader(pinned, 0, id.Size), uint64(id.Size))
		} else {
			info, e = ParseGGUFContext(a.context(), path)
		}
		if e != nil {
			return c, findings, e
		}
		c.GGUF = info
		c.Family = firstNonEmpty(info.Name, stripModelTokens(fi.Name()))
		if applyAudioCppGGUFSemantics(&c, &findings) {
			return c, findings, nil
		}
		if applyMossTTSCPPGGUFSemantics(&c, &findings) {
			return c, findings, nil
		}
		if applyNeMoSpeechGGUFSemantics(&c, &findings) {
			return c, findings, nil
		}
		if hint := pipelinePathHint(c.Rel); hint != "" {
			setRole(&c, hint, 96, "pipeline:path")
			c.Runtime = "stable-diffusion.cpp"
		}
		if isDiffusionGGUF(c) {
			setRole(&c, RoleDiffusionModel, 98, "gguf:diffusion-family")
			c.Runtime = "stable-diffusion.cpp"
			c.PipelineFamily = diffusionFamilyFromText(c.Name + " " + c.Rel + " " + info.Architecture + " " + info.Name)
		}
		setRole(&c, RoleMainModel, 70, "gguf:generic-model")

		typ := strings.ToLower(strings.TrimSpace(info.Type))
		arch := strings.ToLower(strings.TrimSpace(info.Architecture))
		metaText := strings.ToLower(info.Name + " " + info.Metadata["general.basename"] + " " + info.Metadata["general.description"])
		c.IntegratedMTP = ggufHasIntegratedMTP(info, fi.Name())
		c.SpeculativeType = ggufSpeculativeKind(info, fi.Name())
		if c.SpeculativeType != "" {
			c.SpeculativeVocabPolicy = ggufSpeculativeVocabPolicy(info, c.SpeculativeType)
		}

		switch typ {
		case "mmproj", "projector":
			setRole(&c, RoleVisionProjector, 100, "gguf:general.type="+typ)
		case "draft":
			setRole(&c, RoleDraftModel, 100, "gguf:general.type=draft")
			if c.SpeculativeType == "" {
				c.SpeculativeType = "draft-simple"
			}
		case "dflash":
			if c.SpeculativeType == "draft-dspark" {
				setRole(&c, RoleDSparkDraft, 100, "gguf:general.type=dflash+dspark")
			} else {
				setRole(&c, RoleDFlashDraft, 100, "gguf:general.type=dflash")
				c.SpeculativeType = "draft-dflash"
			}
		case "mtp":
			setRole(&c, RoleMTPHead, 100, "gguf:general.type=mtp")
			c.SpeculativeType = "draft-mtp"
		case "adapter", "imatrix":
			setRole(&c, "resource", 100, "gguf:general.type="+typ)
		}
		switch arch {
		case "gemma4-assistant", "gemma4_assistant":

			setRole(&c, RoleMTPHead, 100, "gguf:architecture="+arch)
			c.SpeculativeType = "draft-mtp"
			c.Runtime = "llama.cpp"
		case "eagle3":
			setRole(&c, RoleEagle3Draft, 100, "gguf:architecture=eagle3")
			c.SpeculativeType = "draft-eagle3"
		case "dflash":
			if c.SpeculativeType == "draft-dspark" {
				setRole(&c, RoleDSparkDraft, 100, "gguf:architecture=dflash+dspark")
			} else {
				setRole(&c, RoleDFlashDraft, 100, "gguf:architecture=dflash")
				c.SpeculativeType = "draft-dflash"
			}
		case "clip":

			if typ == "mmproj" || strings.Contains(low, "mmproj") || strings.Contains(low, "projector") || strings.Contains(metaText, "projector") || strings.Contains(metaText, "perception") {
				setRole(&c, RoleVisionProjector, 96, "gguf:clip-projector-evidence")
			}
		}

		if (typ == "" || typ == "model") && ggufArchitectureUsuallyGenerative(arch) && !IsCrispEmbedCandidate(c) {
			setRole(&c, RoleMainModel, 76, "gguf:generative-architecture")
			c.Runtime = "llama.cpp"
		}
		if c.IntegratedMTP && (typ == "" || typ == "model") {
			setRole(&c, RoleMainModel, 98, "gguf:integrated-mtp-backbone")
			c.Runtime = "llama.cpp"
			findings = append(findings, Finding{Info, "MTP_INTEGRATED", "В основной GGUF обнаружена встроенная MTP-голова; файл остаётся main-model."})
		}

		if strings.Contains(low, "mmproj") || strings.Contains(low, "projector") {
			setRole(&c, RoleVisionProjector, 82, "name:projector")
		}
		if c.SpeculativeType == "draft-eagle3" && !ggufLooksLikeFullBackbone(info) {
			setRole(&c, RoleEagle3Draft, 92, "gguf:speculative-eagle3")
		} else if c.SpeculativeType == "draft-dspark" && !ggufLooksLikeFullBackbone(info) {
			setRole(&c, RoleDSparkDraft, 92, "gguf:speculative-dspark")
		} else if c.SpeculativeType == "draft-dflash" && !ggufLooksLikeFullBackbone(info) {
			setRole(&c, RoleDFlashDraft, 92, "gguf:speculative-dflash")
		} else if strings.Contains(low, "mtp") {

			if c.IntegratedMTP {
				setRole(&c, RoleMainModel, 98, "gguf:integrated-mtp-backbone")
			} else {
				setRole(&c, RoleMTPHead, 86, "name:mtp")
				c.SpeculativeType = "draft-mtp"
			}
		} else if strings.Contains(low, "draft") || strings.Contains(low, "speculative") || strings.Contains(low, "speculator") {
			setRole(&c, RoleDraftModel, 80, "name:draft")
			if c.SpeculativeType == "" {
				c.SpeculativeType = "draft-simple"
			}
		}

		applyNativeDecisionSemantics(&c, &findings)

		if c.SpeculativeType != "" {
			c.SpeculativeVocabPolicy = ggufSpeculativeVocabPolicy(info, c.SpeculativeType)
		}

		if IsCrispEmbedCandidate(c) {
			if strings.Contains(strings.ToLower(c.Family+" "+low), "rerank") || ggufLooksLikeReranker(info) {
				setRole(&c, RoleReranker, 94, "gguf:embedding-classifier")
			} else {
				setRole(&c, RoleEmbeddingModel, 92, "gguf:embedding-evidence")
			}
			c.Runtime = "llama.cpp"
			findings = append(findings, Finding{Info, "EMBEDDING_GGUF", "GGUF распознан как embedding/reranker; внутри .omodel его читает встроенный llama.cpp."})
		}
		asrNameEvidence := strings.Contains(strings.ToLower(info.Name), "asr") || strings.Contains(strings.ToLower(info.Metadata["general.basename"]), "asr") || strings.Contains(strings.ToLower(info.Metadata["general.description"]), "asr")
		if asrNameEvidence && (typ == "" || typ == "model") && ggufArchitectureUsuallyGenerative(arch) {

			setRole(&c, "asr-model", 94, "gguf:asr-model-metadata")
			c.Runtime = "llama.cpp"
		} else if strings.Contains(low, "asr") {

			setRole(&c, "asr-model", 82, "name:asr-weak")
		}
	case ".onnx":
		c.Format = "onnx"
		c.Runtime = "onnxruntime"
		c.Family = stripModelTokens(fi.Name())
		c.Role = onnxRole(low, relLow)
		c.RoleConfidence = 45
		c.RoleSource = "name:path-weak"
		if c.Role != "model" {
			c.RoleConfidence = 62
		}
		info, e := ParseONNXHeader(path)
		if e != nil {
			return c, findings, fmt.Errorf("%s: неверный ONNX: %w", rel, e)
		}
		c.ONNX = info
	case ".pt", ".pth":
		c.Format = "pytorch"
		c.Runtime = "pytorch"
		setRole(&c, RoleMainModel, 75, "format:pytorch")
		c.Family = stripModelTokens(fi.Name())
		info, e := InspectTorch(path)
		if e != nil {
			return c, findings, e
		}
		c.Torch = info
		if m := sileroRE.FindStringSubmatch(fi.Name()); m != nil {
			setRole(&c, "tts-model", 100, "format:silero-name")
			c.Family = "Silero TTS " + strings.ToUpper(m[2])
			findings = append(findings, Finding{Info, "SILERO_TTS", "Silero TTS распознана как самостоятельная PyTorch-модель."})
		} else {
			hint := pipelinePathHint(c.Rel)
			fam := diffusionFamilyFromText(c.Name + " " + c.Rel)
			switch {
			case hint == RoleDiffusionModel || fam != "":
				setRole(&c, RoleDiffusionModel, 90, "pipeline:pytorch-image-component")
				c.Runtime = "stable-diffusion.cpp"
				c.PipelineFamily = fam
			case hint == RoleVAE || strings.Contains(low, "vae") || strings.Contains(low, "autoencoder"):
				setRole(&c, RoleVAE, 90, "pipeline:pytorch-vae")
				c.Runtime = "stable-diffusion.cpp"
			case hint == RoleTextEncoder:
				setRole(&c, RoleTextEncoder, 88, "pipeline:pytorch-text-encoder")
				c.Runtime = "stable-diffusion.cpp"
			}
		}
	case ".safetensors", ".sft":
		c.Format = "safetensors"
		c.Runtime = "stable-diffusion.cpp"
		c.Family = stripModelTokens(fi.Name())
		info, e := ParseSafetensorsHeader(path)
		if e != nil {
			return c, findings, e
		}
		c.Safetensors = info
		role, fam, _, conf := safetensorsPipelineRole(info, c.Rel, fi.Name())
		if role != "" {
			setRole(&c, role, conf, "safetensors:pipeline-topology")
			c.PipelineFamily = fam
			if role == RoleTextEncoder {
				c.PipelineComponent = pipelineEncoderKind(c)
			}
		} else {
			setRole(&c, RoleMainModel, 65, "format:safetensors-generic")
			c.Runtime = "external"
			findings = append(findings, Finding{Warning, "SAFETENSORS_GENERIC", "Safetensors распознан как модельный файл, но его pipeline-role не доказана по topology/path."})
		}
	case ".ckpt", ".bin":
		c.Format = strings.TrimPrefix(c.Ext, ".")
		c.Runtime = "external"
		if hint := pipelinePathHint(c.Rel); hint != "" {
			setRole(&c, hint, 90, "pipeline:path")
			c.Runtime = "stable-diffusion.cpp"
		} else if strings.Contains(low, "vae") || strings.Contains(low, "autoencoder") || low == "ae.ckpt" || low == "ae.bin" {
			setRole(&c, RoleVAE, 88, "pipeline:name-vae")
			c.Runtime = "stable-diffusion.cpp"
		} else if diffusionFamilyFromText(low) != "" {
			setRole(&c, RoleDiffusionModel, 88, "pipeline:name-diffusion")
			c.PipelineFamily = diffusionFamilyFromText(low)
			c.Runtime = "stable-diffusion.cpp"
		} else {
			setRole(&c, RoleMainModel, 70, "format:external-model")
		}
		c.Family = stripModelTokens(fi.Name())
		findings = append(findings, Finding{Warning, "EXTERNAL_RUNTIME", "Файл можно упаковать; runtime определяется role graph или требует отдельного подтверждения."})
	case ".json", ".yml", ".yaml", ".txt", ".model", ".jinja", ".data", ".onnx_data", ".npz", ".npy", ".vocab", ".dict", ".tsv", ".csv", ".far":
		c.Format = strings.TrimPrefix(c.Ext, ".")
		c.Role = companionRole(low, relLow)
		c.RoleConfidence = 55
		c.RoleSource = "resource:name-content"
		if hint := pipelinePathHint(c.Rel); hint == "scheduler" {
			c.Role = "scheduler"
			c.RoleConfidence = 94
			c.RoleSource = "pipeline:path"
		} else if hint == "tokenizer" {
			c.Role = "tokenizer"
			c.RoleConfidence = 94
			c.RoleSource = "pipeline:path"
		}
		c.Family = stripModelTokens(fi.Name())
		if c.Size <= 2<<20 {
			if b, e := readSmallPinnedFile(path, 2<<20); e == nil {
				c.TextSample = string(b)
				if len(c.TextSample) > 65536 {
					c.TextSample = c.TextSample[:65536]
				}
			}
		}
		if c.Role == "unknown" && c.Ext == ".txt" && looksLikeDictionarySample(c.TextSample) {
			setRole(&c, "dictionary", 78, "resource:dictionary-content")
		}
		if c.Role == "unknown" && (c.Ext == ".json" || c.Ext == ".yml" || c.Ext == ".yaml") && looksLikeModelConfigSample(c.TextSample) {
			setRole(&c, "model-config", 78, "resource:config-content")
		}
	default:
		findings = append(findings, Finding{Warning, "UNKNOWN", fmt.Sprintf("Неизвестный файл %s: автоматически в пакет не принимается.", rel)})
	}
	post, err := os.Lstat(path)
	if err != nil {
		return Component{}, findings, err
	}
	if post.Mode()&os.ModeSymlink != 0 || !post.Mode().IsRegular() || !os.SameFile(fi, post) || fi.Size() != post.Size() {
		return Component{}, findings, fmt.Errorf("файл изменил идентичность во время анализа: %s", path)
	}
	return c, findings, nil
}

func readSmallPinnedFile(path string, limit int64) ([]byte, error) {
	f, opened, err := openPinnedRead(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	if opened.Size > limit {
		return nil, fmt.Errorf("файл превышает лимит чтения %d байт", limit)
	}
	return io.ReadAll(io.LimitReader(f, limit+1))
}

func firstGroup(rel string) string {
	s := filepath.ToSlash(rel)
	if i := strings.IndexByte(s, '/'); i >= 0 {
		return s[:i]
	}
	return "root"
}

func onnxRole(name, rel string) string {
	s := name + " " + rel
	switch {
	case strings.Contains(name, "silero_vad") || strings.Contains(name, "silero-vad"):
		return "vad"
	case strings.Contains(name, "decoder_joint") || strings.Contains(name, "decoder-joint") || strings.Contains(name, "decoderjoint"):
		return "decoder-joiner"
	case name == "joint.onnx" || strings.Contains(name, "joiner") || strings.Contains(name, "joint_network"):
		return "joiner"
	case strings.Contains(s, "rec-en") || strings.Contains(s, "english_rec"):
		return "legacy-rec-en"
	case strings.Contains(s, "rec-ru") || strings.Contains(s, "russian") || strings.Contains(s, "eslav") || strings.Contains(s, "cyril"):
		return "recognizer-ru"
	case strings.Contains(s, "rec-multi") || strings.Contains(s, "medium_rec") || strings.Contains(s, "multilingual") || strings.Contains(s, "pp-ocrv6") && strings.Contains(s, "rec"):
		return "recognizer-multi"
	case strings.Contains(s, "detector") || strings.Contains(s, "_det") || strings.Contains(s, "/det") || strings.HasPrefix(rel, "det/") || strings.Contains(name, "det."):
		return "detector"
	case strings.Contains(name, "decoder_model_merged") || strings.Contains(name, "decoder-merged") || strings.Contains(name, "merged_decoder"):
		return "decoder-merged"
	case strings.Contains(name, "decoder_with_past") || strings.Contains(name, "decoder-with-past"):
		return "decoder-with-past"
	case strings.Contains(name, "encoder"):
		return "encoder"
	case strings.Contains(name, "decoder"):
		return "decoder"
	case strings.Contains(name, "joiner"):
		return "joiner"
	case strings.Contains(name, "lm_head"):
		return "lm-head"
	case strings.Contains(name, "embed"):
		return "embedding"
	default:
		return "model"
	}
}

func companionRole(name, rel string) string {
	s := name + " " + rel
	switch {
	case strings.Contains(name, "safetensors.index") || strings.Contains(name, "pytorch_model.bin.index"):
		return "weights-index"
	case name == "model_index.json":
		return "pipeline-config"
	case strings.Contains(name, "scheduler"):
		return "scheduler"
	case strings.Contains(name, "tokenizer") || strings.Contains(name, "spiece") || strings.Contains(name, "sentencepiece"):
		return "tokenizer"
	case strings.Contains(name, "vocab"):
		return "vocab"
	case strings.Contains(name, "merges"):
		return "merges"
	case strings.Contains(name, "tokens") || strings.Contains(name, "units"):
		return "tokens"
	case strings.Contains(name, "preprocessor") || strings.Contains(name, "processor_config") || strings.Contains(name, "feature_extractor"):
		return "processor-config"
	case name == "inference.yml" || name == "inference.yaml" || name == "inference.json" || strings.Contains(name, "config.json") || strings.Contains(name, "config.yml") || strings.Contains(name, "config.yaml"):
		return "model-config"
	case strings.Contains(s, "dict") || strings.Contains(s, "charset") || strings.Contains(s, "label") || strings.Contains(s, "classes"):
		return "dictionary"
	case strings.Contains(name, "chat_template") || strings.Contains(name, "chat-template"):
		return "chat-template"
	case strings.Contains(name, "onnx.data") || strings.HasSuffix(name, ".onnx_data") || strings.HasSuffix(name, ".data"):
		return "onnx-external-weights"
	case strings.Contains(name, "mel_filter") || strings.Contains(name, "cmvn"):
		return "audio-resource"
	default:
		return "unknown"
	}
}

func (a *App) reasonFolder(an *Analysis, root string) {
	lowRoot := strings.ToLower(filepath.Base(root))
	switch an.TargetProfile {
	case ProfilePPOCRMaxRUEN:
		validatePPOCRv6(an)
		return
	case ProfileWhisperMAX:
		validateWhisperMAX(an, root)
		return
	case ProfileNemotronASR:
		validateNemotronASR(an, root)
		return
	}
	if looksLikeGenerativePipeline(an.Components) {
		validateGenerativePipeline(an, root)
		return
	}

	if looksLikeTextSeq2SeqONNX(an) {
		validateONNXTextSeq2Seq(an, root)
		return
	}
	if looksLikeNemotronASR(an.Components, lowRoot) {
		validateNemotronASR(an, root)
		return
	}
	if strings.Contains(lowRoot, "pp-ocrv6") || looksLikePPOCRv6(an.Components) {
		validatePPOCRv6(an)
		return
	}
	if looksLikeWhisperMAX(an, lowRoot) {
		validateWhisperMAX(an, root)
		return
	}
	if looksLikeONNXPipeline(an.Components, lowRoot) {
		validateONNXPipeline(an, root)
		return
	}

	var modelIdx, projectorIdx, draftIdx, embIdx, rerankIdx []int
	for i := range an.Components {
		c := an.Components[i]
		switch {
		case isMainModelRole(c.Role):
			modelIdx = append(modelIdx, i)
		case isProjectorRole(c.Role):
			projectorIdx = append(projectorIdx, i)
		case isDraftRole(c.Role):
			draftIdx = append(draftIdx, i)
		case isEmbeddingRole(c.Role):
			embIdx = append(embIdx, i)
		case isRerankerRole(c.Role):
			rerankIdx = append(rerankIdx, i)
		}
	}

	if len(embIdx) > 0 && len(modelIdx) == 0 {
		selectAlternatives(an, embIdx, "embedding-model", -1)
		selected := selectedIndices(an, embIdx)
		if len(selected) != 1 {
			an.Valid = false
			an.NeedsResolution = true
			an.Findings = append(an.Findings, Finding{Error, "EMBED_ALT_AMBIGUOUS", "Не удалось однозначно выбрать один embedding-вариант для MAX."})
			return
		}
		c := an.Components[selected[0]]
		an.Kind = "embedding"
		an.Runtime = "llama.cpp"
		an.Family = c.Family
		an.SuggestedName = safeName(filepath.Base(root) + "-MAX")
		validateNoUnknown(an)
		return
	}
	if len(rerankIdx) > 0 && len(modelIdx) == 0 {
		selectAlternatives(an, rerankIdx, "reranker", -1)
		selected := selectedIndices(an, rerankIdx)
		if len(selected) != 1 {
			an.Valid = false
			an.NeedsResolution = true
			an.Findings = append(an.Findings, Finding{Error, "RERANK_ALT_AMBIGUOUS", "Не удалось однозначно выбрать один reranker-вариант для MAX."})
			return
		}
		c := an.Components[selected[0]]
		an.Kind = "reranker"
		an.Runtime = "llama.cpp"
		an.Family = c.Family
		an.SuggestedName = safeName(filepath.Base(root) + "-MAX")
		validateNoUnknown(an)
		return
	}
	if len(modelIdx) == 0 {
		an.Valid = false
		an.Findings = append(an.Findings, Finding{Error, "NO_MODEL", "Не найден основной файл модели."})
		return
	}

	groups := groupComponents(an.Components)
	if len(groups) > 1 && allGroupsHaveModel(groups) {
		validateVariantPackage(an, root, groups)
		return
	}

	if len(modelIdx) > 1 {
		models := componentsAt(an, modelIdx)
		if !sameFamily(models) {
			an.Valid = false
			an.Findings = append(an.Findings, Finding{Error, "MULTI_MODEL", "В папке несколько независимых основных моделей. Правило .omodel: одна логическая модель на пакет."})
			return
		}
		selectAlternatives(an, modelIdx, "main-model", -1)
	}
	mainSel := selectedIndices(an, modelIdx)
	if len(mainSel) != 1 {
		an.Valid = false
		an.NeedsResolution = true
		an.Findings = append(an.Findings, Finding{Error, "MAIN_ALT_AMBIGUOUS", "Не удалось однозначно выбрать основной MAX-вариант."})
		return
	}
	mainIndex := mainSel[0]
	main := an.Components[mainIndex]

	if len(an.Components) == 1 && standalonePackable(main) {
		an.Family = main.Family
		an.Runtime = main.Runtime
		an.Kind = singleKind(main)
		an.SuggestedName = suggestName(main)
		an.Confidence = 96
		validateNoUnknown(an)
		return
	}

	if main.IntegratedMTP {
		active := make([]int, 0, len(draftIdx))
		for _, i := range draftIdx {
			c := &an.Components[i]
			if c.Role == RoleMTPHead {
				c.Selected = false
				c.AlternativeGroup = "mtp-source"
				c.SelectionReason = "встроенная MTP уже присутствует в main-model; внешний MTP не включается в MAX"
				an.Findings = append(an.Findings, Finding{Info, "MTP_EXTERNAL_EXCLUDED", fmt.Sprintf("%s обнаружен как внешний MTP, но main-model уже содержит встроенную MTP; внешний файл не включается.", c.Rel)})
				continue
			}
			active = append(active, i)
		}
		draftIdx = active
	}

	if len(projectorIdx) > 1 {
		selectAlternatives(an, projectorIdx, "vision-projector", mainIndex)
	}
	if len(draftIdx) > 1 {
		selectAlternatives(an, draftIdx, "draft", mainIndex)
	}

	if main.Role == "asr-model" {
		for _, i := range selectedIndices(an, projectorIdx) {
			c := &an.Components[i]
			setRole(c, RoleAudioProjector, 100, "topology:asr-main+mmproj")
		}
	}
	selectedDraftIdx := selectedIndices(an, draftIdx)
	applySpeculativeBindings(an, mainIndex, selectedDraftIdx)
	main = an.Components[mainIndex]
	selectedProjectors := componentsAt(an, selectedIndices(an, projectorIdx))
	selectedDrafts := componentsAt(an, selectedDraftIdx)

	an.Family = main.Family
	an.Runtime = main.Runtime
	an.Kind = kindFromMain(main, selectedProjectors, selectedDrafts)
	an.SuggestedName = safeName(filepath.Base(root) + "-MAX")
	rootVariant := main.Quant
	if rootVariant == "" || rootVariant == "default" {
		rootVariant = "default"
	}
	for i := range an.Components {
		if an.Components[i].Group == "root" && an.Components[i].Selected {
			an.Components[i].Variant = rootVariant
		}
	}
	validateCompanions(an, main, selectedProjectors, selectedDrafts)
	validateMiniCPMV47Bundle(an, main, selectedProjectors, selectedDrafts)
	validateMiMoV26Bundle(an, main, selectedProjectors)
	validatePaddleOCRVL16Bundle(an, main, selectedProjectors)
	validateNoUnknown(an)
	if an.Valid && !an.NeedsResolution && countSelectedPayload(an.Components) > 1 {
		an.Confidence = 92
	}
}

func selectedIndices(an *Analysis, idxs []int) []int {
	out := make([]int, 0, len(idxs))
	for _, i := range idxs {
		if an.Components[i].Selected {
			out = append(out, i)
		}
	}
	return out
}

func componentsAt(an *Analysis, idxs []int) []Component {
	out := make([]Component, 0, len(idxs))
	for _, i := range idxs {
		out = append(out, an.Components[i])
	}
	return out
}

func countSelectedPayload(cs []Component) int {
	n := 0
	for _, c := range cs {
		if componentIncluded(c) {
			n++
		}
	}
	return n
}

func selectAlternatives(an *Analysis, idxs []int, group string, mainIndex int) {
	if len(idxs) <= 1 {
		return
	}
	best := -1
	bestScore := -1 << 30
	second := -1 << 30
	for _, i := range idxs {
		c := an.Components[i]
		score := alternativeCandidateScore(c)
		if mainIndex >= 0 {
			main := an.Components[mainIndex]
			compat := familyCompatibility(main, c)
			if knownHardCompanionPair(main, c) {
				compat = 1
			}
			switch compat {
			case 1:
				score += 120
			case -1:
				score -= 500
			}
			score += miniCPMV47ProjectorPreference(main, c)
			if group == "draft" {
				score += speculativeTargetScore(main, c)
			}
		}
		if score > bestScore {
			second = bestScore
			bestScore = score
			best = i
		} else if score > second {
			second = score
		}
	}
	if best < 0 {
		return
	}

	if second > -1<<29 && bestScore-second <= 2 && (group == "draft" || an.Components[best].RoleConfidence < 90) {
		an.NeedsResolution = true
		an.Valid = false
		an.Findings = append(an.Findings, Finding{Error, "ALT_AMBIGUOUS", fmt.Sprintf("Несколько равнозначных кандидатов роли %s; автоматический выбор небезопасен.", group)})
		return
	}
	for _, i := range idxs {
		c := &an.Components[i]
		c.AlternativeGroup = group
		if i == best {
			c.Selected = true
			c.SelectionReason = "MAX: выбран лучший совместимый кандидат"
			continue
		}
		c.Selected = false
		c.SelectionReason = "альтернатива той же роли; не включается в MAX"
		an.Findings = append(an.Findings, Finding{Info, "ALT_EXCLUDED", fmt.Sprintf("%s исключён из MAX как альтернатива роли %s; выбран %s.", c.Rel, group, an.Components[best].Rel)})
	}
}

func alternativeCandidateScore(c Component) int {
	score := c.RoleConfidence * 5
	score += variantRank(c.Quant)
	score += speculativePriority(c.SpeculativeType)
	if c.GGUF != nil {
		if strings.TrimSpace(c.GGUF.Type) != "" {
			score += 20
		}
		if strings.TrimSpace(c.GGUF.Name) != "" && !isGenericCompanionName(c.Name) {
			score += 10
		}
	}
	return score
}

func speculativeTargetScore(main, draft Component) int {
	if main.GGUF == nil || draft.GGUF == nil || !isDraftRole(draft.Role) {
		return 0
	}
	score := 0
	switch draft.SpeculativeType {
	case "draft-eagle3":
		if n, ok := ggufMetaArrayCountBySuffix(draft.GGUF, ".target_layers"); !ok || n != 3 {
			score -= 800
		} else {
			score += 120
		}
		if targetHidden, ok := ggufMetaUintBySuffix(draft.GGUF, ".target_hidden_size"); ok && targetHidden > 0 {
			if mainHidden, ok := ggufMetaUintBySuffix(main.GGUF, ".embedding_length"); ok && mainHidden > 0 {
				if targetHidden == mainHidden {
					score += 300
				} else {
					score -= 1200
				}
			} else {
				score += 40
			}
		} else {
			score -= 500
		}
	case "draft-dflash", "draft-dspark":
		if n, ok := ggufMetaArrayCountBySuffix(draft.GGUF, ".target_layers"); !ok || n == 0 {
			score -= 800
		} else {
			score += 120
		}
	}
	if draft.SpeculativeVocabPolicy == "target-mapped" {
		if shape, ok := ggufTensorShape(draft.GGUF, "d2t"); ok && len(shape) == 1 && shape[0] > 0 {
			if main.GGUF.VocabCount == 0 || shape[0] <= main.GGUF.VocabCount {
				score += 80
			} else {
				score -= 600
			}
		} else {
			score -= 600
		}
	} else if main.GGUF.VocabSHA256 != "" && draft.GGUF.VocabSHA256 != "" {
		if main.GGUF.VocabSHA256 == draft.GGUF.VocabSHA256 {
			score += 140
		} else {
			score -= 500
		}
	}
	score += speculativeTargetTopologyScore(main, draft)
	score += checkSpeculativeTargetContract(main, draft).Score
	score += checkSpeculativeCrossModelBinding(main, draft).Score
	score += checkSpeculativeProtocolContract(draft).Score
	return score
}

func speculativeTargetTopologyScore(main, draft Component) int {
	if main.GGUF == nil || draft.GGUF == nil {
		return 0
	}
	switch draft.SpeculativeType {
	case "draft-eagle3", "draft-dflash", "draft-dspark":
	default:
		return 0
	}
	layers, ok := ggufMetaIntArrayBySuffix(draft.GGUF, ".target_layers")
	if !ok || len(layers) == 0 {
		return -900
	}
	blocks := ggufDeclaredBlockCount(main.GGUF)
	if blocks <= 0 {
		return 0
	}
	seen := map[int64]bool{}
	score := 180
	for _, id := range layers {
		if id < 0 {
			return -2000
		}
		if draft.SpeculativeType == "draft-eagle3" {

			if id > int64(blocks) {
				return -2000
			}
		} else if id >= int64(blocks) {

			return -2000
		}
		if seen[id] {
			score -= 20
		}
		seen[id] = true
	}
	return score
}

func kindFromMain(main Component, mm, draft []Component) string {
	if main.Role == RoleDecisionModel {
		if len(mm) > 0 {
			return "decision-multimodal"
		}
		return "decision"
	}
	if main.Role == "asr-model" && len(mm) > 0 {
		return "asr-multimodal"
	}
	if main.IntegratedMTP && len(mm) > 0 {
		if len(draft) > 0 {
			return "multimodal-integrated-mtp+" + speculativeKindLabel(draft[0])
		}
		return "multimodal-integrated-mtp"
	}
	if main.IntegratedMTP {
		if len(draft) > 0 {
			return "integrated-mtp+" + speculativeKindLabel(draft[0])
		}
		return "integrated-mtp"
	}
	if len(mm) > 0 && len(draft) > 0 {
		return "multimodal+" + speculativeKindLabel(draft[0])
	}
	if len(mm) > 0 {
		return "multimodal"
	}
	if len(draft) > 0 {
		return "model+" + speculativeKindLabel(draft[0])
	}
	return "model"
}

func speculativeKindLabel(c Component) string {
	if c.SpeculativeType != "" {
		return c.SpeculativeType
	}
	return "draft"
}

func speculativePriority(kind string) int {
	switch kind {
	case "draft-dspark":
		return 95
	case "draft-dflash":
		return 90
	case "draft-eagle3":
		return 85
	case "draft-mtp":
		return 80
	case "draft-simple":
		return 50
	default:
		return 0
	}
}

func applySpeculativeBindings(an *Analysis, mainIndex int, draftIdx []int) {
	if mainIndex < 0 || mainIndex >= len(an.Components) {
		return
	}
	main := an.Components[mainIndex]
	for _, i := range draftIdx {
		if i < 0 || i >= len(an.Components) {
			continue
		}
		c := &an.Components[i]
		if !isDraftRole(c.Role) || c.GGUF == nil {
			continue
		}
		state, source, findings := evaluateSpeculativeBinding(main, *c)
		c.SpeculativeTargetBinding = state
		c.SpeculativeBindingSource = source
		topologyFindings := applySpeculativeTargetTopology(main, c)
		findings = append(findings, topologyFindings...)
		contractFindings := applySpeculativeTargetContract(main, c)
		findings = append(findings, contractFindings...)
		crossFindings := applySpeculativeCrossModelBinding(main, c)
		findings = append(findings, crossFindings...)
		protocolFindings := applySpeculativeProtocolContract(c)
		findings = append(findings, protocolFindings...)
		an.Findings = append(an.Findings, findings...)
		for _, f := range findings {
			if f.Severity == Error {
				an.Valid = false
			}
		}
	}
}

func applySpeculativeTargetTopology(main Component, draft *Component) []Finding {
	if draft == nil || main.GGUF == nil || draft.GGUF == nil {
		return nil
	}
	switch draft.SpeculativeType {
	case "draft-eagle3", "draft-dflash", "draft-dspark":
	default:
		return nil
	}
	layers, ok := ggufMetaIntArrayBySuffix(draft.GGUF, ".target_layers")
	if !ok || len(layers) == 0 {
		draft.SpeculativeTargetTopology = "unproven"
		return nil
	}
	draft.SpeculativeTargetLayers = append([]int64(nil), layers...)
	blocks := ggufDeclaredBlockCount(main.GGUF)
	draft.SpeculativeTargetBlocks = blocks
	if blocks <= 0 {
		draft.SpeculativeTargetTopology = "unproven"
		return []Finding{{Warning, "SPEC_TARGET_BLOCK_COUNT_UNKNOWN",
			"Номера target_layers прочитаны, но main-model не объявляет block_count; диапазон слоёв проверит Арбитр: " + draft.Name}}
	}

	var findings []Finding
	seen := map[int64]bool{}
	hasError := false
	for _, id := range layers {
		if id < 0 {
			hasError = true
			findings = append(findings, Finding{Error, "SPEC_TARGET_LAYER_NEGATIVE",
				fmt.Sprintf("%s содержит отрицательный target layer id=%d.", draft.Name, id)})
			continue
		}
		if draft.SpeculativeType == "draft-eagle3" {
			if id > int64(blocks) {
				hasError = true
				findings = append(findings, Finding{Error, "SPEC_TARGET_LAYER_RANGE",
					fmt.Sprintf("%s содержит target layer id=%d при block_count=%d; EAGLE-3 допускает 0..%d, где %d означает nextn.", draft.Name, id, blocks, blocks, blocks)})
			}
		} else if id >= int64(blocks) {
			hasError = true
			findings = append(findings, Finding{Error, "SPEC_TARGET_LAYER_RANGE",
				fmt.Sprintf("%s содержит target layer id=%d при block_count=%d; DFlash/DSpark требует 0..%d.", draft.Name, id, blocks, blocks-1)})
		}
		if seen[id] {
			findings = append(findings, Finding{Warning, "SPEC_TARGET_LAYER_DUPLICATE",
				fmt.Sprintf("%s повторяет target layer id=%d; runtime это допускает, но Builder оставляет предупреждение как признак необычной topology.", draft.Name, id)})
		}
		seen[id] = true
	}
	if hasError {
		draft.SpeculativeTargetTopology = "invalid"
		return findings
	}
	draft.SpeculativeTargetTopology = "verified"
	if draft.SpeculativeBindingSource == "" {
		draft.SpeculativeBindingSource = "target-layer-topology"
	} else if !strings.Contains(draft.SpeculativeBindingSource, "target-layer-topology") {
		draft.SpeculativeBindingSource += "+target-layer-topology"
	}
	findings = append(findings, Finding{Info, "SPEC_TARGET_TOPOLOGY_VERIFIED",
		fmt.Sprintf("%s: target_layers=%s проверены относительно block_count=%d.", draft.Name, formatInt64List(layers), blocks)})
	return findings
}

type speculativeContractCheck struct {
	State        string
	TargetHidden uint64
	DraftHidden  uint64
	FusionInput  uint64
	D2TRows      uint64
	Score        int
	Findings     []Finding
}

func checkSpeculativeTargetContract(main, draft Component) speculativeContractCheck {
	r := speculativeContractCheck{State: "unproven"}
	if main.GGUF == nil || draft.GGUF == nil {
		return r
	}
	switch draft.SpeculativeType {
	case "draft-eagle3", "draft-dflash", "draft-dspark":
	default:
		return r
	}

	layers, layersOK := ggufMetaIntArrayBySuffix(draft.GGUF, ".target_layers")
	if !layersOK || len(layers) == 0 {

		r.Score = -900
		return r
	}

	draftHidden, draftHiddenOK := ggufMetaUintBySuffix(draft.GGUF, ".embedding_length")
	if !draftHiddenOK || draftHidden == 0 {
		r.State = "invalid"
		r.Score = -1800
		r.Findings = append(r.Findings, Finding{Error, "SPEC_DRAFT_HIDDEN_MISSING",
			"Speculative sidecar не объявляет собственный embedding_length, необходимый embedded llama.cpp: " + draft.Name})
		return r
	}
	r.DraftHidden = draftHidden

	mainHidden, mainHiddenOK := ggufMetaUintBySuffix(main.GGUF, ".embedding_length")
	if mainHiddenOK && mainHidden > 0 {
		r.TargetHidden = mainHidden
	}

	fusionSourceHidden := draftHidden
	if draft.SpeculativeType == "draft-eagle3" {
		targetHidden, ok := ggufMetaUintBySuffix(draft.GGUF, ".target_hidden_size")
		if !ok || targetHidden == 0 {

			r.State = "invalid"
			r.Score = -1600
			return r
		}
		fusionSourceHidden = targetHidden
		r.TargetHidden = targetHidden
		if mainHiddenOK && mainHidden > 0 && targetHidden != mainHidden {

			r.State = "invalid"
			r.Score = -2000
			return r
		}
	} else if mainHiddenOK && mainHidden > 0 {

		if mainHidden != draftHidden {
			r.State = "invalid"
			r.Score = -2200
			r.Findings = append(r.Findings, Finding{Error, "DFLASH_TARGET_WIDTH_MISMATCH",
				fmt.Sprintf("%s имеет embedding_length=%d, а target-model=%d; DFlash/DSpark требует одинаковую ширину hidden-state.", draft.Name, draftHidden, mainHidden)})
			return r
		}
	}

	if uint64(len(layers)) > ^uint64(0)/fusionSourceHidden {
		r.State = "invalid"
		r.Score = -2200
		r.Findings = append(r.Findings, Finding{Error, "SPEC_FUSION_DIM_OVERFLOW", "Размер входа feature-fusion переполняет uint64: " + draft.Name})
		return r
	}
	expectedFusion := uint64(len(layers)) * fusionSourceHidden
	r.FusionInput = expectedFusion
	fcShape, fcOK := ggufTensorShape(draft.GGUF, "fc.weight")
	if !fcOK {
		r.State = "invalid"
		r.Score = -2000
		r.Findings = append(r.Findings, Finding{Error, "SPEC_FUSION_FC_MISSING",
			"Speculative sidecar не содержит обязательный tensor fc.weight для feature-fusion: " + draft.Name})
		return r
	}
	if !tensorShapeEquals(fcShape, expectedFusion, draftHidden) {
		r.State = "invalid"
		r.Score = -2200
		r.Findings = append(r.Findings, Finding{Error, "SPEC_FUSION_FC_SHAPE",
			fmt.Sprintf("%s: fc.weight имеет shape=%s, ожидается [%d,%d] из target_layers и hidden-size.", draft.Name, formatUint64List(fcShape), expectedFusion, draftHidden)})
		return r
	}
	r.Score += 260

	if d2tShape, ok := ggufTensorShape(draft.GGUF, "d2t"); ok {
		if len(d2tShape) == 1 && d2tShape[0] > 0 {
			r.D2TRows = d2tShape[0]
		}
		if typ, typeOK := ggufTensorType(draft.GGUF, "d2t"); !typeOK || typ != ggmlTypeI64 {
			r.State = "invalid"
			r.Score = -2200
			r.Findings = append(r.Findings, Finding{Error, "SPEC_D2T_TYPE",
				fmt.Sprintf("%s: tensor d2t должен иметь GGML_TYPE_I64 (%d), найден type=%d.", draft.Name, ggmlTypeI64, typ)})
			return r
		}
		r.Score += 120
	}

	expectedOutputVocab := draft.GGUF.VocabCount
	if r.D2TRows > 0 {
		expectedOutputVocab = r.D2TRows
	}
	if outShape, ok := ggufTensorShape(draft.GGUF, "output.weight"); ok {
		if expectedOutputVocab > 0 && !tensorShapeEquals(outShape, draftHidden, expectedOutputVocab) {
			r.State = "invalid"
			r.Score = -2200
			r.Findings = append(r.Findings, Finding{Error, "SPEC_OUTPUT_SHAPE",
				fmt.Sprintf("%s: output.weight имеет shape=%s, ожидается [%d,%d].", draft.Name, formatUint64List(outShape), draftHidden, expectedOutputVocab)})
			return r
		}
		r.Score += 80
	} else {
		if r.D2TRows > 0 && main.GGUF.VocabCount > 0 && r.D2TRows != main.GGUF.VocabCount {
			r.State = "invalid"
			r.Score = -2200
			r.Findings = append(r.Findings, Finding{Error, "SPEC_REDUCED_OUTPUT_MISSING",
				fmt.Sprintf("%s использует d2t с %d строками при target vocab=%d, но не содержит собственного output.weight; target lm_head нельзя безопасно наследовать.", draft.Name, r.D2TRows, main.GGUF.VocabCount)})
			return r
		}
		if mainHiddenOK && mainHidden > 0 && draftHidden != mainHidden {
			r.State = "invalid"
			r.Score = -2200
			r.Findings = append(r.Findings, Finding{Error, "SPEC_INHERITED_OUTPUT_WIDTH",
				fmt.Sprintf("%s не содержит собственного output.weight, но draft hidden=%d отличается от target hidden=%d; наследуемый target lm_head несовместим по ширине.", draft.Name, draftHidden, mainHidden)})
			return r
		}
	}

	if tokShape, ok := ggufTensorShape(draft.GGUF, "token_embd.weight"); ok {
		if len(tokShape) != 2 || tokShape[0] != draftHidden {
			r.State = "invalid"
			r.Score = -2200
			r.Findings = append(r.Findings, Finding{Error, "SPEC_TOKEN_EMBD_SHAPE",
				fmt.Sprintf("%s: token_embd.weight имеет shape=%s, первая размерность должна быть draft hidden=%d.", draft.Name, formatUint64List(tokShape), draftHidden)})
			return r
		}
		if main.GGUF.VocabCount > 0 && tokShape[1] < main.GGUF.VocabCount {
			r.State = "invalid"
			r.Score = -2200
			r.Findings = append(r.Findings, Finding{Error, "SPEC_TOKEN_EMBD_VOCAB",
				fmt.Sprintf("%s: token_embd.weight содержит %d строк vocab, меньше target vocab=%d.", draft.Name, tokShape[1], main.GGUF.VocabCount)})
			return r
		}
		r.Score += 60
	} else if mainHiddenOK && mainHidden > 0 && draftHidden != mainHidden {
		r.State = "invalid"
		r.Score = -2200
		r.Findings = append(r.Findings, Finding{Error, "SPEC_INHERITED_TOKEN_WIDTH",
			fmt.Sprintf("%s не содержит собственного token_embd.weight, но draft hidden=%d отличается от target hidden=%d; target embeddings нельзя наследовать.", draft.Name, draftHidden, mainHidden)})
		return r
	}

	if draft.SpeculativeType == "draft-dspark" {
		w1, ok1 := ggufTensorShape(draft.GGUF, "markov_w1.weight")
		w2, ok2 := ggufTensorShape(draft.GGUF, "markov_w2.weight")
		if !ok1 || !ok2 || len(w1) != 2 || len(w2) != 2 || w1[0] == 0 || w1[0] != w2[0] {
			r.State = "invalid"
			r.Score = -2200
			r.Findings = append(r.Findings, Finding{Error, "DSPARK_MARKOV_CONTRACT",
				"DSpark требует согласованную пару markov_w1.weight / markov_w2.weight с одинаковым rank: " + draft.Name})
			return r
		}
		if draft.GGUF.VocabCount > 0 && w1[1] != draft.GGUF.VocabCount {
			r.State = "invalid"
			r.Score = -2200
			r.Findings = append(r.Findings, Finding{Error, "DSPARK_MARKOV_W1_VOCAB",
				fmt.Sprintf("%s: markov_w1.weight shape=%s, ожидается rank x tokenizer-vocab=%d.", draft.Name, formatUint64List(w1), draft.GGUF.VocabCount)})
			return r
		}
		markovOut := draft.GGUF.VocabCount
		if r.D2TRows > 0 {
			markovOut = r.D2TRows
		}
		if markovOut > 0 && w2[1] != markovOut {
			r.State = "invalid"
			r.Score = -2200
			r.Findings = append(r.Findings, Finding{Error, "DSPARK_MARKOV_W2_VOCAB",
				fmt.Sprintf("%s: markov_w2.weight shape=%s, ожидается rank x draft-output-vocab=%d.", draft.Name, formatUint64List(w2), markovOut)})
			return r
		}
		r.Score += 180
	}

	if !mainHiddenOK || mainHidden == 0 {
		r.State = "partial"
		r.Findings = append(r.Findings, Finding{Warning, "SPEC_TARGET_CONTRACT_PARTIAL",
			"Внутренний speculative tensor-contract согласован, но main-model не объявляет embedding_length; окончательную ширину target проверит Арбитр: " + draft.Name})
		return r
	}

	r.State = "verified"
	r.Score += 260
	r.Findings = append(r.Findings, Finding{Info, "SPEC_TARGET_CONTRACT_VERIFIED",
		fmt.Sprintf("%s: target contract проверен (target hidden=%d, draft hidden=%d, fusion input=%d).", draft.Name, r.TargetHidden, r.DraftHidden, r.FusionInput)})
	return r
}

func applySpeculativeTargetContract(main Component, draft *Component) []Finding {
	if draft == nil {
		return nil
	}
	r := checkSpeculativeTargetContract(main, *draft)
	draft.SpeculativeTargetContract = r.State
	draft.SpeculativeTargetHidden = r.TargetHidden
	draft.SpeculativeDraftHidden = r.DraftHidden
	draft.SpeculativeFusionInput = r.FusionInput
	draft.SpeculativeD2TRows = r.D2TRows
	return r.Findings
}

type speculativeCrossModelCheck struct {
	State             string
	Tokenizer         string
	VocabTypeBinding  string
	SpecialTokens     string
	TargetVocab       uint64
	TargetVocabType   string
	TargetAddBOS      bool
	TargetBOSID       int64
	TargetAddEOS      bool
	TargetEOSID       int64
	TargetFingerprint string
	D2TMapping        string
	D2TMin            int64
	D2TMax            int64
	Score             int
	Findings          []Finding
}

func isStructuredSpeculativeDraft(c Component) bool {
	switch c.SpeculativeType {
	case "draft-eagle3", "draft-dflash", "draft-dspark":
		return true
	default:
		return false
	}
}

func checkSpeculativeCrossModelBinding(main, draft Component) speculativeCrossModelCheck {
	r := speculativeCrossModelCheck{
		State: "unproven", Tokenizer: "unproven", VocabTypeBinding: "unproven", SpecialTokens: "unproven",
		D2TMapping: "not-used", D2TMin: -1, D2TMax: -1, TargetBOSID: -1, TargetEOSID: -1,
	}
	if main.GGUF == nil || draft.GGUF == nil || !isStructuredSpeculativeDraft(draft) {
		return r
	}

	if main.GGUF.VocabCount == 0 || draft.GGUF.VocabCount == 0 {
		r.State = "partial"
		r.Tokenizer = "unproven"
		r.Findings = append(r.Findings, Finding{Warning, "SPEC_TARGET_TOKENIZER_UNPROVEN",
			"Tokenizer target/draft не содержит полного token-count proof; target identity остаётся частичной: " + draft.Name})
	} else {
		r.TargetVocab = main.GGUF.VocabCount
		if main.GGUF.VocabCount != draft.GGUF.VocabCount {
			r.State = "invalid"
			r.Score = -3200
			r.Tokenizer = "invalid"
			r.Findings = append(r.Findings, Finding{Error, "SPEC_TARGET_TOKENIZER_VOCAB",
				fmt.Sprintf("%s: tokenizer vocab main=%d, draft=%d. d2t уменьшает draft-output rows, а не tokenizer; sidecar должен использовать target tokenizer.", draft.Name, main.GGUF.VocabCount, draft.GGUF.VocabCount)})
			return r
		}
		r.Score += 160
		if main.GGUF.VocabSHA256 != "" && draft.GGUF.VocabSHA256 != "" {
			if main.GGUF.VocabSHA256 != draft.GGUF.VocabSHA256 {
				r.State = "invalid"
				r.Score = -3400
				r.Tokenizer = "invalid"
				r.Findings = append(r.Findings, Finding{Error, "SPEC_TARGET_TOKENIZER_HASH",
					"Последовательность tokenizer tokens у target и speculative sidecar различается: " + draft.Name})
				return r
			}
			r.Tokenizer = "verified"
			r.Score += 360
		} else {
			r.State = "partial"
			r.Tokenizer = "count-only"
			r.Score += 60
		}
	}

	mainTok := tokenizerRuntimeContractFromGGUF(main.GGUF)
	draftTok := tokenizerRuntimeContractFromGGUF(draft.GGUF)
	r.TargetFingerprint = speculativeTargetFingerprint(main.GGUF)
	r.TargetVocabType = mainTok.VocabType
	r.TargetAddBOS = mainTok.AddBOS
	r.TargetBOSID = mainTok.BOSID
	r.TargetAddEOS = mainTok.AddEOS
	r.TargetEOSID = mainTok.EOSID

	if mainTok.Known && draftTok.Known {
		if mainTok.VocabType != draftTok.VocabType {
			r.State = "invalid"
			r.Score = -3800
			r.VocabTypeBinding = "invalid"
			r.SpecialTokens = "invalid"
			r.Findings = append(r.Findings, Finding{Error, "SPEC_TARGET_VOCAB_TYPE",
				fmt.Sprintf("%s: runtime vocab type target=%s, draft=%s; speculative runtime требует одинаковый vocab type.", draft.Name, mainTok.VocabType, draftTok.VocabType)})
			return r
		}
		r.VocabTypeBinding = "verified"
		r.Score += 120

		if mainTok.AddBOS != draftTok.AddBOS {
			r.State = "invalid"
			r.Score = -3900
			r.SpecialTokens = "invalid"
			r.Findings = append(r.Findings, Finding{Error, "SPEC_TARGET_ADD_BOS",
				fmt.Sprintf("%s: effective add_bos target=%t, draft=%t; pinned speculative runtime требует совпадение.", draft.Name, mainTok.AddBOS, draftTok.AddBOS)})
			return r
		}
		if mainTok.AddBOS && mainTok.BOSID != draftTok.BOSID {
			r.State = "invalid"
			r.Score = -3900
			r.SpecialTokens = "invalid"
			r.Findings = append(r.Findings, Finding{Error, "SPEC_TARGET_BOS_ID",
				fmt.Sprintf("%s: effective BOS target=%d, draft=%d при add_bos=true.", draft.Name, mainTok.BOSID, draftTok.BOSID)})
			return r
		}
		if mainTok.AddEOS != draftTok.AddEOS {
			r.State = "invalid"
			r.Score = -3900
			r.SpecialTokens = "invalid"
			r.Findings = append(r.Findings, Finding{Error, "SPEC_TARGET_ADD_EOS",
				fmt.Sprintf("%s: effective add_eos target=%t, draft=%t; pinned speculative runtime требует совпадение.", draft.Name, mainTok.AddEOS, draftTok.AddEOS)})
			return r
		}
		if mainTok.AddEOS && mainTok.EOSID != draftTok.EOSID {
			r.State = "invalid"
			r.Score = -3900
			r.SpecialTokens = "invalid"
			r.Findings = append(r.Findings, Finding{Error, "SPEC_TARGET_EOS_ID",
				fmt.Sprintf("%s: effective EOS target=%d, draft=%d при add_eos=true.", draft.Name, mainTok.EOSID, draftTok.EOSID)})
			return r
		}
		r.SpecialTokens = "verified"
		r.Score += 180
		r.Findings = append(r.Findings, Finding{Info, "SPEC_TARGET_SPECIAL_TOKENS_VERIFIED",
			fmt.Sprintf("%s: runtime special-token contract verified (%s).", draft.Name, describeSpecialTokenContract(mainTok))})
	} else {
		r.Findings = append(r.Findings, Finding{Warning, "SPEC_TARGET_SPECIAL_TOKENS_UNPROVEN",
			"Tokenizer model/type metadata недостаточно для полного BOS/EOS runtime proof; token-sequence binding остаётся отдельным доказательством: " + draft.Name})
	}

	if main.GGUF.TokenizerModel != "" && draft.GGUF.TokenizerModel != "" && !strings.EqualFold(main.GGUF.TokenizerModel, draft.GGUF.TokenizerModel) {
		r.Findings = append(r.Findings, Finding{Warning, "SPEC_TARGET_TOKENIZER_MODEL",
			fmt.Sprintf("%s: tokenizer.ggml.model target=%q, draft=%q; effective vocab type binding=%s.", draft.Name, main.GGUF.TokenizerModel, draft.GGUF.TokenizerModel, r.VocabTypeBinding)})
	}

	if d2tShape, ok := ggufTensorShape(draft.GGUF, "d2t"); ok {
		r.D2TMapping = "unproven"
		if len(d2tShape) != 1 || d2tShape[0] == 0 {
			r.State = "invalid"
			r.Score = -3400
			r.D2TMapping = "invalid"
			r.Findings = append(r.Findings, Finding{Error, "SPEC_D2T_MAPPING_SHAPE", "d2t должен быть непустым одномерным target-id mapping: " + draft.Name})
			return r
		}
		vals, haveValues := draft.GGUF.TensorI64Data["d2t"]
		if !haveValues {
			if r.State != "invalid" {
				r.State = "partial"
			}
			r.Findings = append(r.Findings, Finding{Warning, "SPEC_D2T_MAPPING_UNPROVEN",
				"d2t shape/type распознаны, но значения mapping не прочитаны; диапазон target token IDs окончательно проверит Арбитр: " + draft.Name})
		} else {
			if uint64(len(vals)) != d2tShape[0] {
				r.State = "invalid"
				r.Score = -3400
				r.D2TMapping = "invalid"
				r.Findings = append(r.Findings, Finding{Error, "SPEC_D2T_MAPPING_LENGTH",
					fmt.Sprintf("%s: d2t payload содержит %d значений при shape[0]=%d.", draft.Name, len(vals), d2tShape[0])})
				return r
			}
			seen := make(map[int64]struct{}, len(vals))
			duplicates := 0
			var minID, maxID int64
			for i, id := range vals {
				if i == 0 || id < minID {
					minID = id
				}
				if i == 0 || id > maxID {
					maxID = id
				}
				if id < 0 || (main.GGUF.VocabCount > 0 && uint64(id) >= main.GGUF.VocabCount) {
					r.State = "invalid"
					r.Score = -3600
					r.D2TMapping = "invalid"
					r.Findings = append(r.Findings, Finding{Error, "SPEC_D2T_TARGET_RANGE",
						fmt.Sprintf("%s: d2t[%d]=%d вне target vocab range 0..%d.", draft.Name, i, id, maxInt64Display(main.GGUF.VocabCount))})
					return r
				}
				if _, exists := seen[id]; exists {
					duplicates++
				}
				seen[id] = struct{}{}
			}
			r.D2TMin, r.D2TMax = minID, maxID
			r.D2TMapping = "verified"
			r.Score += 280
			if duplicates > 0 {
				r.Findings = append(r.Findings, Finding{Warning, "SPEC_D2T_DUPLICATE_TARGET",
					fmt.Sprintf("%s: d2t содержит %d повторных target token ID; runtime это не запрещает, но mapping необычен.", draft.Name, duplicates)})
			}
		}
	}

	if r.TargetFingerprint != "" {
		r.Findings = append(r.Findings, Finding{Info, "SPEC_TARGET_FINGERPRINT",
			fmt.Sprintf("%s: target fingerprint %s=%s.", draft.Name, speculativeTargetFingerprintSchema, r.TargetFingerprint)})
	}

	if r.State == "unproven" {
		r.State = "verified"
	}
	if r.State == "verified" && r.Tokenizer == "verified" && (r.D2TMapping == "verified" || r.D2TMapping == "not-used") {
		r.Score += 300
		r.Findings = append(r.Findings, Finding{Info, "SPEC_TARGET_IDENTITY_VERIFIED",
			fmt.Sprintf("%s: target identity verified by tokenizer token sequence%s.", draft.Name, d2tProofSuffix(r))})
	} else if r.State != "invalid" {
		r.State = "partial"
		r.Findings = append(r.Findings, Finding{Warning, "SPEC_TARGET_IDENTITY_PARTIAL",
			"Cross-model target identity доказана только частично; структурные проверки пройдены, окончательную admission оставляем Арбитру: " + draft.Name})
	}
	return r
}

func maxInt64Display(v uint64) int64 {
	if v == 0 {
		return -1
	}
	if v-1 > uint64(^uint64(0)>>1) {
		return int64(^uint64(0) >> 1)
	}
	return int64(v - 1)
}

func d2tProofSuffix(r speculativeCrossModelCheck) string {
	if r.D2TMapping == "verified" {
		return fmt.Sprintf(" и d2t target-id range %d..%d", r.D2TMin, r.D2TMax)
	}
	return ""
}

func applySpeculativeCrossModelBinding(main Component, draft *Component) []Finding {
	if draft == nil {
		return nil
	}
	r := checkSpeculativeCrossModelBinding(main, *draft)
	draft.SpeculativeTargetIdentity = r.State
	draft.SpeculativeTokenizerBinding = r.Tokenizer
	draft.SpeculativeVocabTypeBinding = r.VocabTypeBinding
	draft.SpeculativeSpecialTokenBinding = r.SpecialTokens
	draft.SpeculativeTargetVocabType = r.TargetVocabType
	draft.SpeculativeTargetAddBOS = r.TargetAddBOS
	draft.SpeculativeTargetBOSID = r.TargetBOSID
	draft.SpeculativeTargetAddEOS = r.TargetAddEOS
	draft.SpeculativeTargetEOSID = r.TargetEOSID
	draft.SpeculativeTargetFingerprint = r.TargetFingerprint
	draft.SpeculativeTargetVocab = r.TargetVocab
	draft.SpeculativeD2TMapping = r.D2TMapping
	draft.SpeculativeD2TMinTargetID = r.D2TMin
	draft.SpeculativeD2TMaxTargetID = r.D2TMax
	return r.Findings
}

type speculativeProtocolCheck struct {
	State           string
	Variant         string
	BlockSize       uint64
	BlockSizeSource string
	ConvKernel      uint64
	ConvGroup       uint64
	SelectorRank    uint64
	SelectorTopK    uint64
	Confidence      string
	Topology        string
	HCCount         uint64
	SlidingWindow   uint64
	OutputGroups    uint64
	OutputLoraRank  uint64
	Score           int
	Findings        []Finding
}

type dsv4ProtocolCheck struct {
	State          string
	SlidingWindow  uint64
	OutputGroups   uint64
	OutputLoraRank uint64
	Score          int
	Findings       []Finding
}

func checkDSV4ProtocolTopology(draft Component, draftHidden uint64, hiddenOK bool, hcCount uint64) dsv4ProtocolCheck {
	r := dsv4ProtocolCheck{State: "verified"}
	info := draft.GGUF
	fail := func(code, msg string) dsv4ProtocolCheck {
		r.State = "invalid"
		r.Score = -3000
		r.Findings = append(r.Findings, Finding{Error, code, msg})
		return r
	}
	if info == nil || hcCount == 0 {
		r.State = "unproven"
		return r
	}
	if !hiddenOK || draftHidden == 0 {
		return fail("DSV4_HIDDEN_MISSING", "DSV4 DFlash/DSpark требует embedding_length для проверки hyper-connection topology: "+draft.Name)
	}
	blocks := ggufDeclaredBlockCount(info)
	if blocks <= 0 {
		return fail("DSV4_BLOCK_COUNT_MISSING", "DSV4 DFlash/DSpark требует положительный block_count: "+draft.Name)
	}

	qLora, qLoraOK := ggufMetaUintBySuffix(info, ".attention.q_lora_rank")
	swa, swaOK := ggufMetaUintBySuffix(info, ".attention.sliding_window")
	headCount, headOK := ggufMetaUintBySuffix(info, ".attention.head_count")
	headDim, headDimOK := ggufMetaUintBySuffix(info, ".attention.key_length")
	nExpert, expertOK := ggufMetaUintBySuffix(info, ".expert_count")
	nShared, sharedOK := ggufMetaUintBySuffix(info, ".expert_shared_count")
	oGroups, oGroupsOK := ggufMetaUintBySuffix(info, ".attention.output_group_count")
	oRank, oRankOK := ggufMetaUintBySuffix(info, ".attention.output_lora_rank")
	gating, gatingOK := ggufMetaUintBySuffix(info, ".expert_gating_func")
	r.SlidingWindow = swa
	r.OutputGroups = oGroups
	r.OutputLoraRank = oRank

	if !qLoraOK || qLora == 0 || !swaOK || swa == 0 || !headOK || headCount == 0 || !headDimOK || headDim == 0 ||
		!expertOK || nExpert == 0 || !sharedOK || nShared == 0 || !oGroupsOK || oGroups == 0 || !oRankOK || oRank == 0 {
		return fail("DSV4_REQUIRED_METADATA",
			fmt.Sprintf("%s: DSV4 требует q_lora_rank, sliding_window, head_count, key_length, expert_count, expert_shared_count, output_group_count и output_lora_rank > 0.", draft.Name))
	}
	if !gatingOK || gating != 4 {
		return fail("DSV4_GATING_FUNC",
			fmt.Sprintf("%s: expert_gating_func=%d; embedded llama.cpp для DSV4 DSpark принимает только sqrtsoftplus (4).", draft.Name, gating))
	}
	for _, suffix := range []string{
		".expert_weights_scale", ".expert_weights_norm",
		".hyper_connection.sinkhorn_iterations", ".hyper_connection.epsilon",
	} {
		if _, ok := ggufMetaBySuffix(info, suffix); !ok {
			return fail("DSV4_REQUIRED_METADATA", fmt.Sprintf("%s: отсутствует обязательная DSV4 metadata %s.", draft.Name, suffix))
		}
	}
	if !ggufScalarOrArrayCovers(info, ".swiglu_clamp_exp", blocks) {
		return fail("DSV4_SWIGLU_CLAMP", fmt.Sprintf("%s: swiglu_clamp_exp отсутствует или короче block_count=%d.", draft.Name, blocks))
	}

	ffExp, ffOK := ggufPositiveUintScalarOrArray(info, ".expert_feed_forward_length", blocks)
	if !ffOK {
		return fail("DSV4_EXPERT_FF_LENGTH", fmt.Sprintf("%s: expert_feed_forward_length должен быть положительным scalar или массивом не короче block_count=%d.", draft.Name, blocks))
	}
	compress, compressOK := ggufMetaIntArrayBySuffix(info, ".attention.compress_ratios")
	if !compressOK || len(compress) < blocks {
		return fail("DSV4_COMPRESS_RATIOS", fmt.Sprintf("%s: attention.compress_ratios должен содержать минимум %d значений.", draft.Name, blocks))
	}
	for i := 0; i < blocks; i++ {
		if compress[i] != 0 {
			return fail("DSV4_COMPRESSED_ATTENTION_FORBIDDEN",
				fmt.Sprintf("%s: attention.compress_ratios[%d]=%d; DSV4 DSpark draft требует uncompressed attention на всех стадиях.", draft.Name, i, compress[i]))
		}
	}

	if hcCount > ^uint64(0)/draftHidden {
		return fail("DSV4_DIM_OVERFLOW", "DSV4 hc_dim переполняет uint64: "+draft.Name)
	}
	hcDim := hcCount * draftHidden
	if hcCount > ^uint64(0)-2 || hcCount > ^uint64(0)/(hcCount+2) {
		return fail("DSV4_DIM_OVERFLOW", "DSV4 hc_mix_dim переполняет uint64: "+draft.Name)
	}
	hcMix := (hcCount + 2) * hcCount
	if headCount > ^uint64(0)/headDim {
		return fail("DSV4_DIM_OVERFLOW", "DSV4 attention width переполняет uint64: "+draft.Name)
	}
	attnWidth := headCount * headDim
	if attnWidth%oGroups != 0 {
		return fail("DSV4_OUTPUT_GROUP_DIVISIBILITY",
			fmt.Sprintf("%s: head_count*key_length=%d не делится на output_group_count=%d.", draft.Name, attnWidth, oGroups))
	}
	if oGroups > ^uint64(0)/oRank {
		return fail("DSV4_DIM_OVERFLOW", "DSV4 output LoRA dimensions переполняют uint64: "+draft.Name)
	}
	outBRows := oGroups * oRank

	checkExact := func(name string, want ...uint64) bool {
		sh, ok := ggufTensorShape(info, name)
		if !ok || !tensorShapeEquals(sh, want...) {
			r.State = "invalid"
			r.Score = -3000
			r.Findings = append(r.Findings, Finding{Error, "DSV4_TENSOR_SHAPE",
				fmt.Sprintf("%s: %s shape=%s, ожидается %s.", draft.Name, name, formatUint64List(sh), formatUint64List(want))})
			return false
		}
		return true
	}
	checkElems := func(name string, want uint64) bool {
		sh, ok := ggufTensorShape(info, name)
		got, safe := tensorElementCount(sh)
		if !ok || !safe || got != want {
			r.State = "invalid"
			r.Score = -3000
			r.Findings = append(r.Findings, Finding{Error, "DSV4_TENSOR_ELEMENTS",
				fmt.Sprintf("%s: %s elements=%d shape=%s, ожидается %d элементов (ALLOW_RESHAPE).", draft.Name, name, got, formatUint64List(sh), want)})
			return false
		}
		return true
	}

	if !checkExact("output_hc_fn.weight", hcDim, hcCount) ||
		!checkExact("output_hc_base.weight", hcCount) ||
		!checkExact("output_hc_scale.weight", 1) {
		return r
	}

	for i := 0; i < blocks; i++ {
		nFF := ffExp[i]
		if nFF == 0 || nFF > ^uint64(0)/nExpert || nFF > ^uint64(0)/nShared {
			return fail("DSV4_FF_DIM_OVERFLOW", fmt.Sprintf("%s: некорректная expert FF topology на block %d.", draft.Name, i))
		}
		sharedFF := nFF * nShared
		prefix := fmt.Sprintf("blk.%d.", i)
		if !checkExact(prefix+"attn_norm.weight", draftHidden) ||
			!checkExact(prefix+"attn_sinks.weight", headCount) ||
			!checkExact(prefix+"attn_q_a.weight", draftHidden, qLora) ||
			!checkExact(prefix+"attn_q_a_norm.weight", qLora) ||
			!checkExact(prefix+"attn_q_b.weight", qLora, attnWidth) ||
			!checkExact(prefix+"attn_kv.weight", draftHidden, headDim) ||
			!checkExact(prefix+"attn_kv_a_norm.weight", headDim) {
			return r
		}
		if oRank > ^uint64(0)/(attnWidth/oGroups) || oGroups > ^uint64(0)/(oRank*(attnWidth/oGroups)) {
			return fail("DSV4_DIM_OVERFLOW", "DSV4 attn_output_a dimensions переполняют uint64: "+draft.Name)
		}
		wantOA := (attnWidth / oGroups) * oRank * oGroups
		if !checkElems(prefix+"attn_output_a.weight", wantOA) ||
			!checkExact(prefix+"attn_output_b.weight", outBRows, draftHidden) ||
			!checkExact(prefix+"hc_attn_fn.weight", hcDim, hcMix) ||
			!checkExact(prefix+"hc_attn_base.weight", hcMix) ||
			!checkExact(prefix+"hc_attn_scale.weight", 3) ||
			!checkExact(prefix+"hc_ffn_fn.weight", hcDim, hcMix) ||
			!checkExact(prefix+"hc_ffn_base.weight", hcMix) ||
			!checkExact(prefix+"hc_ffn_scale.weight", 3) ||
			!checkExact(prefix+"ffn_gate_inp.weight", draftHidden, nExpert) ||
			!checkExact(prefix+"exp_probs_b.bias", nExpert) ||
			!checkExact(prefix+"ffn_norm.weight", draftHidden) ||
			!checkExact(prefix+"ffn_gate_exps.weight", draftHidden, nFF, nExpert) ||
			!checkExact(prefix+"ffn_down_exps.weight", nFF, draftHidden, nExpert) ||
			!checkExact(prefix+"ffn_up_exps.weight", draftHidden, nFF, nExpert) ||
			!checkExact(prefix+"ffn_gate_shexp.weight", draftHidden, sharedFF) ||
			!checkExact(prefix+"ffn_down_shexp.weight", sharedFF, draftHidden) ||
			!checkExact(prefix+"ffn_up_shexp.weight", draftHidden, sharedFF) {
			return r
		}
	}
	r.Score = 420
	r.Findings = append(r.Findings, Finding{Info, "DSV4_TOPOLOGY_VERIFIED",
		fmt.Sprintf("%s: DSV4 topology verified, blocks=%d hc=%d swa=%d output_groups=%d output_lora_rank=%d.", draft.Name, blocks, hcCount, swa, oGroups, oRank)})
	return r
}

func ggufScalarOrArrayCovers(info *GGUFInfo, suffix string, count int) bool {
	v, ok := ggufMetaBySuffix(info, suffix)
	if !ok {
		return false
	}
	if strings.HasPrefix(v, "[array:") {
		n, ok := ggufMetaArrayCountBySuffix(info, suffix)
		return ok && n >= uint64(count)
	}
	return strings.TrimSpace(v) != ""
}

func ggufPositiveUintScalarOrArray(info *GGUFInfo, suffix string, count int) ([]uint64, bool) {
	if n, ok := ggufMetaUintBySuffix(info, suffix); ok {
		if n == 0 {
			return nil, false
		}
		out := make([]uint64, count)
		for i := range out {
			out[i] = n
		}
		return out, true
	}
	vals, ok := ggufMetaIntArrayBySuffix(info, suffix)
	if !ok || len(vals) < count {
		return nil, false
	}
	out := make([]uint64, count)
	for i := 0; i < count; i++ {
		if vals[i] <= 0 {
			return nil, false
		}
		out[i] = uint64(vals[i])
	}
	return out, true
}

func tensorElementCount(shape []uint64) (uint64, bool) {
	if len(shape) == 0 {
		return 0, false
	}
	var n uint64 = 1
	for _, d := range shape {
		if d == 0 || n > ^uint64(0)/d {
			return 0, false
		}
		n *= d
	}
	return n, true
}

func checkSpeculativeProtocolContract(draft Component) speculativeProtocolCheck {
	r := speculativeProtocolCheck{State: "unproven"}
	if draft.GGUF == nil {
		return r
	}
	if draft.SpeculativeType != "draft-dflash" && draft.SpeculativeType != "draft-dspark" {
		return r
	}

	info := draft.GGUF
	draftHidden, hiddenOK := ggufMetaUintBySuffix(info, ".embedding_length")
	blockSize, blockOK := ggufMetaUintBySuffix(info, ".block_size")
	convKernel, kernelOK := ggufMetaUintBySuffix(info, ".conv_kernel_size")
	convGroup, groupOK := ggufMetaUintBySuffix(info, ".conv_group_size")
	selectorRank, selectorRankOK := ggufMetaUintBySuffix(info, ".selector_rank")
	selectorTopK, selectorTopKOK := ggufMetaUintBySuffix(info, ".selector_top_k")
	r.ConvKernel = convKernel
	r.ConvGroup = convGroup
	r.SelectorRank = selectorRank
	r.SelectorTopK = selectorTopK
	hcCount, hcOK := ggufMetaUintBySuffix(info, ".hyper_connection.count")
	r.HCCount = hcCount

	_, selectorHiddenTensor := ggufTensorShape(info, "selector_hidden.weight")
	_, selectorPrevTensor := ggufTensorShape(info, "selector_predecessor.weight")
	_, selectorNextTensor := ggufTensorShape(info, "selector_successor.weight")
	selectorEvidence := selectorHiddenTensor || selectorPrevTensor || selectorNextTensor || selectorRankOK || selectorTopKOK
	convTensorEvidence := ggufHasTensorLike(info, "attn_conv_base") || ggufHasTensorLike(info, "attn_conv_proj") ||
		ggufHasTensorLike(info, "ffn_conv_base") || ggufHasTensorLike(info, "ffn_conv_proj")
	convEvidence := kernelOK || groupOK || convTensorEvidence

	liliEvidence := ggufHasMetaPrefix(info, "lilicorr.") || ggufHasTensorLike(info, "lilicorr.")
	if draft.SpeculativeType == "draft-dspark" && hcOK && hcCount > 0 {
		r.Variant = "dspark-dsv4"
	} else if draft.SpeculativeType == "draft-dspark" {
		r.Variant = "dspark"
	} else if hcOK && hcCount > 0 {
		r.Variant = "dflash-dsv4"
	} else if liliEvidence {
		r.Variant = "lilicorr"
	} else if selectorEvidence {
		r.Variant = "dflash2"
	} else if convEvidence {
		r.Variant = "dflash-conv"
	} else {
		r.Variant = "dflash1"
	}

	if blockOK {
		if blockSize == 0 {
			r.State = "invalid"
			r.Score = -2200
			r.Findings = append(r.Findings, Finding{Error, "DFLASH_BLOCK_SIZE_ZERO", "dflash.block_size не может быть равен 0: " + draft.Name})
			return r
		}
		r.BlockSize = blockSize
		r.BlockSizeSource = "metadata"
	} else if r.Variant == "dflash1" || r.Variant == "dflash-conv" || r.Variant == "dflash-dsv4" {
		r.BlockSize = 16
		r.BlockSizeSource = "runtime-default"
	} else {
		r.State = "invalid"
		r.Score = -2200
		r.Findings = append(r.Findings, Finding{Error, "DFLASH_BLOCK_SIZE_MISSING",
			fmt.Sprintf("%s (%s) требует явный положительный dflash.block_size; embedded llama.cpp использует его как часть protocol contract.", draft.Name, r.Variant)})
		return r
	}

	if (kernelOK && convKernel > 0) != (groupOK && convGroup > 0) {
		r.Findings = append(r.Findings, Finding{Warning, "DFLASH_CONV_METADATA_PARTIAL",
			fmt.Sprintf("%s задаёт только часть conv metadata (kernel=%d group=%d); embedded llama.cpp не активирует conv path без обоих значений.", draft.Name, convKernel, convGroup)})
	}
	convActive := kernelOK && groupOK && convKernel > 0 && convGroup > 0
	if convActive && hiddenOK && draftHidden > 0 && draftHidden%convGroup != 0 {
		r.State = "invalid"
		r.Score = -2200
		r.Findings = append(r.Findings, Finding{Error, "DFLASH_CONV_GROUP_DIVISIBILITY",
			fmt.Sprintf("%s: embedding_length=%d не делится на dflash.conv_group_size=%d.", draft.Name, draftHidden, convGroup)})
		return r
	}

	if hcOK && hcCount > 0 {
		if selectorEvidence || liliEvidence {
			r.State = "invalid"
			r.Score = -2800
			r.Findings = append(r.Findings, Finding{Error, "DFLASH_DSV4_PROTOCOL_COLLISION",
				"DSV4 hyper-connection branch не загружает DFlash2 selector/LiLiCorr topology; смешанный GGUF отклонён: " + draft.Name})
			return r
		}
		if convEvidence {
			r.Findings = append(r.Findings, Finding{Warning, "DFLASH_DSV4_CONV_IGNORED",
				"DSV4 hyper-connection branch завершает arch loader до обычного DFlash conv path; conv metadata/tensors не считаются активными: " + draft.Name})
		}
		dsv4 := checkDSV4ProtocolTopology(draft, draftHidden, hiddenOK, hcCount)
		r.SlidingWindow = dsv4.SlidingWindow
		r.OutputGroups = dsv4.OutputGroups
		r.OutputLoraRank = dsv4.OutputLoraRank
		r.Findings = append(r.Findings, dsv4.Findings...)
		if dsv4.State == "invalid" {
			r.State = "invalid"
			r.Score = -3000
			return r
		}
		if dsv4.State == "partial" {
			r.State = "partial"
			r.Score += dsv4.Score
		} else {
			r.Topology = "verified"
			r.Score += dsv4.Score
		}
	}

	if selectorEvidence {
		if liliEvidence {
			r.State = "invalid"
			r.Score = -2400
			r.Findings = append(r.Findings, Finding{Error, "DFLASH_SELECTOR_LILICORR_COLLISION",
				"DFlash2 selector и LiLiCorr взаимоисключаемы в embedded llama.cpp: " + draft.Name})
			return r
		}
		if !selectorHiddenTensor || !selectorPrevTensor || !selectorNextTensor || !selectorRankOK || selectorRank == 0 || !selectorTopKOK || selectorTopK == 0 || !convActive {
			r.State = "invalid"
			r.Score = -2400
			r.Findings = append(r.Findings, Finding{Error, "DFLASH2_SELECTOR_CONTRACT",
				fmt.Sprintf("%s: DFlash2 требует selector_hidden/predecessor/successor, selector_rank>0, selector_top_k>0 и активные conv_kernel/conv_group.", draft.Name)})
			return r
		}
		if !hiddenOK || draftHidden == 0 {
			r.State = "invalid"
			r.Score = -2200
			r.Findings = append(r.Findings, Finding{Error, "DFLASH2_HIDDEN_MISSING", "DFlash2 требует embedding_length для проверки selector lattice: " + draft.Name})
			return r
		}
		if selectorTopK == ^uint64(0) || selectorTopK > ^uint64(0)/(selectorTopK+1) || selectorTopK*(selectorTopK+1) > draftHidden {
			r.State = "invalid"
			r.Score = -2400
			r.Findings = append(r.Findings, Finding{Error, "DFLASH2_SELECTOR_LATTICE",
				fmt.Sprintf("%s: selector_top_k=%d требует минимум %d hidden rows, но embedding_length=%d.", draft.Name, selectorTopK, selectorTopK*(selectorTopK+1), draftHidden)})
			return r
		}
		if sh, _ := ggufTensorShape(info, "selector_hidden.weight"); !tensorShapeEquals(sh, draftHidden, selectorRank) {
			r.State = "invalid"
			r.Score = -2400
			r.Findings = append(r.Findings, Finding{Error, "DFLASH2_SELECTOR_HIDDEN_SHAPE", fmt.Sprintf("%s: selector_hidden.weight shape=%s, ожидается [%d,%d].", draft.Name, formatUint64List(sh), draftHidden, selectorRank)})
			return r
		}
		if info.VocabCount > 0 {
			for name, shape := range map[string][]uint64{"selector_predecessor.weight": nil, "selector_successor.weight": nil} {
				_ = shape
				sh, _ := ggufTensorShape(info, name)
				if !tensorShapeEquals(sh, selectorRank, info.VocabCount) {
					r.State = "invalid"
					r.Score = -2400
					r.Findings = append(r.Findings, Finding{Error, "DFLASH2_SELECTOR_VOCAB_SHAPE", fmt.Sprintf("%s: %s shape=%s, ожидается [%d,%d].", draft.Name, name, formatUint64List(sh), selectorRank, info.VocabCount)})
					return r
				}
			}
		}
	}

	if convActive {
		blocks := ggufDeclaredBlockCount(info)
		if blocks <= 0 || !hiddenOK || draftHidden == 0 {
			r.State = "partial"
			r.Score += 40
			r.Findings = append(r.Findings, Finding{Warning, "DFLASH_CONV_TENSOR_PARTIAL",
				"Conv metadata согласована, но block_count/embedding_length недостаточно для полной проверки per-layer conv tensors: " + draft.Name})
		} else {
			groups := draftHidden / convGroup
			if convKernel > ^uint64(0)/2 || groups > ^uint64(0)/(2*convKernel) {
				r.State = "invalid"
				r.Score = -2400
				r.Findings = append(r.Findings, Finding{Error, "DFLASH_CONV_DIM_OVERFLOW", "DFlash conv tensor dimensions переполняют uint64: " + draft.Name})
				return r
			}
			projected := 2 * convKernel * groups
			for i := 0; i < blocks; i++ {
				checks := []struct {
					name  string
					shape []uint64
				}{
					{fmt.Sprintf("blk.%d.attn_conv_base", i), []uint64{draftHidden, convKernel, 2}},
					{fmt.Sprintf("blk.%d.attn_conv_proj.weight", i), []uint64{draftHidden, projected}},
					{fmt.Sprintf("blk.%d.ffn_conv_base", i), []uint64{draftHidden, convKernel, 2}},
					{fmt.Sprintf("blk.%d.ffn_conv_proj.weight", i), []uint64{draftHidden, projected}},
				}
				for _, chk := range checks {
					sh, ok := ggufTensorShape(info, chk.name)
					if !ok || !tensorShapeEquals(sh, chk.shape...) {
						r.State = "invalid"
						r.Score = -2400
						r.Findings = append(r.Findings, Finding{Error, "DFLASH_CONV_TENSOR_SHAPE", fmt.Sprintf("%s: %s shape=%s, ожидается %s.", draft.Name, chk.name, formatUint64List(sh), formatUint64List(chk.shape))})
						return r
					}
				}
			}
			r.Topology = "verified"
			r.Score += 180
		}
	}

	if liliEvidence {
		hidden, hiddenMeta := ggufMetaUintExact(info, "lilicorr.hidden_size")
		topK, topKMeta := ggufMetaUintExact(info, "lilicorr.candidate_topk")
		heads, headsMeta := ggufMetaUintExact(info, "lilicorr.num_heads")
		layers, layersMeta := ggufMetaUintExact(info, "lilicorr.num_layers")
		factor, factorMeta := ggufMetaUintExact(info, "lilicorr.factor_dim")
		mlp, mlpMeta := ggufMetaUintExact(info, "lilicorr.mlp_hidden_size")
		if !hiddenMeta || hidden == 0 || !topKMeta || topK == 0 || !headsMeta || heads == 0 || !layersMeta || layers == 0 || !factorMeta || factor == 0 || !mlpMeta || mlp == 0 || r.BlockSize < 2 {
			r.State = "invalid"
			r.Score = -2400
			r.Findings = append(r.Findings, Finding{Error, "LILICORR_METADATA_CONTRACT", "LiLiCorr требует hidden_size, candidate_topk, num_heads, num_layers, factor_dim, mlp_hidden_size и block_size>=2: " + draft.Name})
			return r
		}
		if hidden%heads != 0 {
			r.State = "invalid"
			r.Score = -2400
			r.Findings = append(r.Findings, Finding{Error, "LILICORR_HEAD_DIVISIBILITY", fmt.Sprintf("%s: lilicorr.hidden_size=%d не делится на num_heads=%d.", draft.Name, hidden, heads)})
			return r
		}
		if !hiddenOK || draftHidden == 0 {
			r.State = "invalid"
			r.Score = -2200
			r.Findings = append(r.Findings, Finding{Error, "LILICORR_DRAFT_HIDDEN_MISSING", "LiLiCorr требует embedding_length для проверки candidate lattice: " + draft.Name})
			return r
		}
		if topK == ^uint64(0) || topK > ^uint64(0)/(topK+1) || topK*(topK+1) > draftHidden {
			r.State = "invalid"
			r.Score = -2400
			r.Findings = append(r.Findings, Finding{Error, "LILICORR_LATTICE_WIDTH", fmt.Sprintf("%s: candidate_topk=%d требует минимум %d hidden rows, но embedding_length=%d.", draft.Name, topK, topK*(topK+1), draftHidden)})
			return r
		}
		blocks := ggufDeclaredBlockCount(info)
		if blocks > 0 && layers > uint64(blocks) {
			r.State = "invalid"
			r.Score = -2400
			r.Findings = append(r.Findings, Finding{Error, "LILICORR_LAYER_COUNT", fmt.Sprintf("%s: lilicorr.num_layers=%d превышает dflash.block_count=%d.", draft.Name, layers, blocks)})
			return r
		}
		slots := r.BlockSize - 1
		if topK > 0 && slots > ^uint64(0)/topK {
			r.State = "invalid"
			r.Score = -2400
			r.Findings = append(r.Findings, Finding{Error, "LILICORR_DIM_OVERFLOW", "LiLiCorr slot/candidate dimensions переполняют uint64: " + draft.Name})
			return r
		}
		nodes := slots * topK
		if hidden > ^uint64(0)/3 {
			r.State = "invalid"
			r.Score = -2400
			r.Findings = append(r.Findings, Finding{Error, "LILICORR_FACTOR_DIM_OVERFLOW", "LiLiCorr factor input dimensions переполняют uint64: " + draft.Name})
			return r
		}
		checks := []struct {
			name     string
			shape    []uint64
			required bool
		}{
			{"lilicorr.pass_hidden_proj.weight", []uint64{draftHidden, hidden}, true},
			{"lilicorr.slot_embedding.weight", []uint64{hidden, slots}, true},
			{"lilicorr.rank_embedding.weight", []uint64{hidden, topK}, true},
			{"lilicorr.attention_bias.bias", []uint64{nodes, nodes, heads}, true},
			{"lilicorr.context_proj.weight", []uint64{draftHidden, hidden}, true},
			{"lilicorr.output_norm.weight", []uint64{hidden}, true},
			{"lilicorr.anchor_norm.weight", []uint64{hidden}, true},
			{"lilicorr.factor_input_proj.weight", []uint64{3 * hidden, hidden}, true},
			{"lilicorr.out_head.weight", []uint64{hidden, factor}, true},
			{"lilicorr.in_head.weight", []uint64{hidden, factor}, true},
			{"lilicorr.anchor_out_head.weight", []uint64{hidden, factor}, true},
			{"lilicorr.token_proj.weight", []uint64{draftHidden, hidden}, hidden != draftHidden},
		}
		for _, chk := range checks {
			sh, ok := ggufTensorShape(info, chk.name)
			if !ok {
				if chk.required {
					r.State = "invalid"
					r.Score = -2400
					r.Findings = append(r.Findings, Finding{Error, "LILICORR_TENSOR_MISSING", fmt.Sprintf("%s: отсутствует обязательный tensor %s.", draft.Name, chk.name)})
					return r
				}
				continue
			}
			if !tensorShapeEquals(sh, chk.shape...) {
				r.State = "invalid"
				r.Score = -2400
				r.Findings = append(r.Findings, Finding{Error, "LILICORR_TENSOR_SHAPE", fmt.Sprintf("%s: %s shape=%s, ожидается %s.", draft.Name, chk.name, formatUint64List(sh), formatUint64List(chk.shape))})
				return r
			}
		}

		if blocks <= 0 {
			r.State = "invalid"
			r.Score = -2600
			r.Findings = append(r.Findings, Finding{Error, "LILICORR_BLOCK_COUNT_MISSING", "LiLiCorr требует block_count для адресации дополнительных head-layers: " + draft.Name})
			return r
		}
		threeHidden := 3 * hidden
		globalBias := []struct {
			name  string
			shape []uint64
			when  bool
		}{
			{"lilicorr.token_proj.bias", []uint64{hidden}, hidden != draftHidden},
			{"lilicorr.pass_hidden_proj.bias", []uint64{hidden}, true},
			{"lilicorr.context_proj.bias", []uint64{hidden}, true},
			{"lilicorr.factor_input_proj.bias", []uint64{hidden}, true},
			{"lilicorr.out_head.bias", []uint64{factor}, true},
			{"lilicorr.in_head.bias", []uint64{factor}, true},
			{"lilicorr.anchor_out_head.bias", []uint64{factor}, true},
		}
		for _, chk := range globalBias {
			if !chk.when {
				continue
			}
			sh, ok := ggufTensorShape(info, chk.name)
			if !ok || !tensorShapeEquals(sh, chk.shape...) {
				r.State = "invalid"
				r.Score = -2600
				r.Findings = append(r.Findings, Finding{Error, "LILICORR_BIAS_TOPOLOGY",
					fmt.Sprintf("%s: %s shape=%s, ожидается %s.", draft.Name, chk.name, formatUint64List(sh), formatUint64List(chk.shape))})
				return r
			}
		}

		featureBid := blocks + int(layers)
		featureChecks := []struct {
			name  string
			shape []uint64
		}{
			{fmt.Sprintf("blk.%d.ffn_norm.weight", featureBid), []uint64{5}},
			{fmt.Sprintf("blk.%d.ffn_norm.bias", featureBid), []uint64{5}},
			{fmt.Sprintf("blk.%d.ffn_up.weight", featureBid), []uint64{5, hidden}},
			{fmt.Sprintf("blk.%d.ffn_up.bias", featureBid), []uint64{hidden}},
			{fmt.Sprintf("blk.%d.ffn_down.weight", featureBid), []uint64{hidden, hidden}},
			{fmt.Sprintf("blk.%d.ffn_down.bias", featureBid), []uint64{hidden}},
		}
		for _, chk := range featureChecks {
			sh, ok := ggufTensorShape(info, chk.name)
			if !ok || !tensorShapeEquals(sh, chk.shape...) {
				r.State = "invalid"
				r.Score = -2600
				r.Findings = append(r.Findings, Finding{Error, "LILICORR_FEATURE_TOPOLOGY",
					fmt.Sprintf("%s: %s shape=%s, ожидается %s.", draft.Name, chk.name, formatUint64List(sh), formatUint64List(chk.shape))})
				return r
			}
		}
		for i := 0; i < int(layers); i++ {
			bid := blocks + i
			layerChecks := []struct {
				name  string
				shape []uint64
			}{
				{fmt.Sprintf("blk.%d.attn_norm.weight", bid), []uint64{hidden}},
				{fmt.Sprintf("blk.%d.ffn_norm.weight", bid), []uint64{hidden}},
				{fmt.Sprintf("lilicorr.layers.%d.attn.in_proj.weight", i), []uint64{hidden, threeHidden}},
				{fmt.Sprintf("lilicorr.layers.%d.attn.in_proj.bias", i), []uint64{threeHidden}},
				{fmt.Sprintf("blk.%d.attn_output.weight", bid), []uint64{hidden, hidden}},
				{fmt.Sprintf("blk.%d.attn_output.bias", bid), []uint64{hidden}},
				{fmt.Sprintf("blk.%d.ffn_up.weight", bid), []uint64{hidden, mlp}},
				{fmt.Sprintf("blk.%d.ffn_up.bias", bid), []uint64{mlp}},
				{fmt.Sprintf("blk.%d.ffn_down.weight", bid), []uint64{mlp, hidden}},
				{fmt.Sprintf("blk.%d.ffn_down.bias", bid), []uint64{hidden}},
			}
			for _, chk := range layerChecks {
				sh, ok := ggufTensorShape(info, chk.name)
				if !ok || !tensorShapeEquals(sh, chk.shape...) {
					r.State = "invalid"
					r.Score = -2600
					r.Findings = append(r.Findings, Finding{Error, "LILICORR_LAYER_TOPOLOGY",
						fmt.Sprintf("%s: %s shape=%s, ожидается %s.", draft.Name, chk.name, formatUint64List(sh), formatUint64List(chk.shape))})
					return r
				}
			}
		}
		r.Topology = "verified"
		r.Score += 360
	}

	if draft.SpeculativeType == "draft-dspark" {
		if selectorEvidence || liliEvidence {
			r.State = "invalid"
			r.Score = -2600
			r.Findings = append(r.Findings, Finding{Error, "DSPARK_PROTOCOL_COLLISION", "DSpark не должен одновременно активировать DFlash2 selector или LiLiCorr path: " + draft.Name})
			return r
		}
		w1, ok1 := ggufTensorShape(info, "markov_w1.weight")
		rank := uint64(0)
		if ok1 && len(w1) == 2 {
			rank = w1[0]
		}
		confShape, confOK := ggufTensorShape(info, "conf_proj.weight")
		confMeta, confMetaOK := ggufMetaBoolExact(info, "dflash.has_confidence_head")
		if confOK {
			r.Confidence = "available"
			if !hiddenOK || rank == 0 || draftHidden > ^uint64(0)-rank || !tensorShapeEquals(confShape, draftHidden+rank, 1) {
				r.State = "invalid"
				r.Score = -2400
				r.Findings = append(r.Findings, Finding{Error, "DSPARK_CONFIDENCE_SHAPE", fmt.Sprintf("%s: conf_proj.weight shape=%s, ожидается [%d,1].", draft.Name, formatUint64List(confShape), draftHidden+rank)})
				return r
			}
			if bias, ok := ggufTensorShape(info, "conf_proj.bias"); ok && !tensorShapeEquals(bias, 1) {
				r.State = "invalid"
				r.Score = -2400
				r.Findings = append(r.Findings, Finding{Error, "DSPARK_CONFIDENCE_BIAS_SHAPE", fmt.Sprintf("%s: conf_proj.bias shape=%s, ожидается [1].", draft.Name, formatUint64List(bias))})
				return r
			}
			if confMetaOK && !confMeta {
				r.Confidence = "disabled-by-metadata"
				r.Findings = append(r.Findings, Finding{Warning, "DSPARK_CONFIDENCE_DISABLED", "Confidence tensor присутствует, но dflash.has_confidence_head=false запрещает threshold mode в runtime: " + draft.Name})
			}
			r.Score += 100
		} else {
			r.Confidence = "unavailable"
			if confMetaOK && confMeta {
				r.State = "invalid"
				r.Score = -2400
				r.Findings = append(r.Findings, Finding{Error, "DSPARK_CONFIDENCE_CLAIM_MISMATCH", "dflash.has_confidence_head=true, но conf_proj.weight отсутствует: " + draft.Name})
				return r
			}
			r.Findings = append(r.Findings, Finding{Info, "DSPARK_CONFIDENCE_OPTIONAL", "DSpark confidence-head отсутствует; базовый speculative режим допустим, threshold p_min должен оставаться 0: " + draft.Name})
		}
	}

	if r.State == "unproven" || r.State == "partial" {
		if r.State == "partial" {
			return r
		}
		r.State = "verified"
	}
	r.Score += 220
	r.Findings = append(r.Findings, Finding{Info, "SPEC_PROTOCOL_CONTRACT_VERIFIED",
		fmt.Sprintf("%s: protocol contract=%s, block_size=%d (%s).", draft.Name, r.Variant, r.BlockSize, r.BlockSizeSource)})
	return r
}

func applySpeculativeProtocolContract(draft *Component) []Finding {
	if draft == nil {
		return nil
	}
	r := checkSpeculativeProtocolContract(*draft)
	draft.SpeculativeProtocolContract = r.State
	draft.SpeculativeProtocolVariant = r.Variant
	draft.SpeculativeBlockSize = r.BlockSize
	draft.SpeculativeBlockSizeSource = r.BlockSizeSource
	draft.SpeculativeConvKernel = r.ConvKernel
	draft.SpeculativeConvGroup = r.ConvGroup
	draft.SpeculativeSelectorRank = r.SelectorRank
	draft.SpeculativeSelectorTopK = r.SelectorTopK
	draft.SpeculativeConfidence = r.Confidence
	draft.SpeculativeProtocolTopology = r.Topology
	draft.SpeculativeHCCount = r.HCCount
	draft.SpeculativeSlidingWindow = r.SlidingWindow
	draft.SpeculativeOutputGroups = r.OutputGroups
	draft.SpeculativeOutputLoraRank = r.OutputLoraRank
	return r.Findings
}

func tensorShapeEquals(shape []uint64, expected ...uint64) bool {
	if len(shape) != len(expected) {
		return false
	}
	for i := range expected {
		if shape[i] != expected[i] {
			return false
		}
	}
	return true
}

func formatUint64List(v []uint64) string {
	if len(v) == 0 {
		return "[]"
	}
	parts := make([]string, len(v))
	for i, n := range v {
		parts[i] = strconv.FormatUint(n, 10)
	}
	return "[" + strings.Join(parts, ",") + "]"
}

func formatInt64List(v []int64) string {
	if len(v) == 0 {
		return ""
	}
	parts := make([]string, len(v))
	for i, n := range v {
		parts[i] = strconv.FormatInt(n, 10)
	}
	return strings.Join(parts, ",")
}

func evaluateSpeculativeBinding(main, draft Component) (string, string, []Finding) {
	var findings []Finding
	if main.GGUF == nil || draft.GGUF == nil {
		return "unproven", "non-gguf", findings
	}
	kind := draft.SpeculativeType
	policy := draft.SpeculativeVocabPolicy
	if policy == "" {
		policy = ggufSpeculativeVocabPolicy(draft.GGUF, kind)
	}

	familyState := familyCompatibility(main, draft)
	binding := "unproven"
	source := ""
	if familyState > 0 {
		binding = "family"
		source = "family/name"
	}

	if kind == "draft-mtp" {
		mainArch := strings.ToLower(strings.TrimSpace(main.GGUF.Architecture))
		draftArch := strings.ToLower(strings.TrimSpace(draft.GGUF.Architecture))
		if strings.HasPrefix(mainArch, "gemma4") && (draftArch == "gemma4-assistant" || draftArch == "gemma4_assistant") && familyState > 0 {
			binding = "structural+family"
			source = "gemma4-assistant+family/name"
			findings = append(findings, Finding{Info, "GEMMA4_MTP_PAIR", "Отдельный Gemma 4 E4B MTP-drafter согласован с основной Gemma 4 моделью по архитектуре и идентичности модели."})
		}
	}

	switch kind {
	case "draft-eagle3":
		layers, ok := ggufMetaArrayCountBySuffix(draft.GGUF, ".target_layers")
		if !ok {
			findings = append(findings, Finding{Error, "EAGLE3_TARGET_LAYERS_MISSING", "EAGLE-3 требует metadata target_layers; без неё embedded llama.cpp не сможет связать draft с target: " + draft.Name})
		} else if layers != 3 {
			findings = append(findings, Finding{Error, "EAGLE3_TARGET_LAYERS_COUNT", fmt.Sprintf("EAGLE-3 требует ровно 3 target_layers, найдено %d: %s", layers, draft.Name)})
		}
		targetHidden, hiddenOK := ggufMetaUintBySuffix(draft.GGUF, ".target_hidden_size")
		if !hiddenOK || targetHidden == 0 {
			findings = append(findings, Finding{Error, "EAGLE3_TARGET_HIDDEN_MISSING", "EAGLE-3 требует target_hidden_size: " + draft.Name})
		} else if mainHidden, ok := ggufMetaUintBySuffix(main.GGUF, ".embedding_length"); ok && mainHidden > 0 {
			if targetHidden != mainHidden {
				findings = append(findings, Finding{Error, "SPEC_TARGET_HIDDEN_MISMATCH", fmt.Sprintf("%s ожидает target_hidden_size=%d, но main-model объявляет embedding_length=%d.", draft.Name, targetHidden, mainHidden)})
			} else {
				binding = "structural"
				source = "target_layers+target_hidden_size"
			}
		} else if ok {
			binding = "structural"
			source = "target_layers+target_hidden_size"
		}
	case "draft-dflash", "draft-dspark":
		layers, ok := ggufMetaArrayCountBySuffix(draft.GGUF, ".target_layers")
		if !ok || layers == 0 {
			findings = append(findings, Finding{Error, "DFLASH_TARGET_LAYERS_MISSING", "DFlash/DSpark требует непустой target_layers metadata: " + draft.Name})
		} else if familyState > 0 {
			binding = "structural+family"
			source = "target_layers+family/name"
		}
	}

	if policy == "target-mapped" {
		shape, ok := ggufTensorShape(draft.GGUF, "d2t")
		if !ok || len(shape) != 1 || shape[0] == 0 {
			findings = append(findings, Finding{Error, "SPEC_D2T_INVALID", "target-mapped speculative draft должен содержать одномерный непустой tensor d2t: " + draft.Name})
		} else if main.GGUF.VocabCount > 0 && shape[0] > main.GGUF.VocabCount {
			findings = append(findings, Finding{Error, "SPEC_D2T_TOO_LARGE", fmt.Sprintf("d2t содержит %d строк, что больше target vocab %d: %s", shape[0], main.GGUF.VocabCount, draft.Name)})
		} else {
			findings = append(findings, Finding{Info, "SPEC_D2T_MAPPING", fmt.Sprintf("%s использует d2t mapping (%d draft rows -> target vocab); reduced draft vocab разрешён.", draft.Name, shape[0])})
		}
	}

	if binding == "unproven" && familyState == 0 && len(findings) == 0 {
		findings = append(findings, Finding{Warning, "SPEC_TARGET_UNPROVEN", "Связь speculative sidecar с выбранной target-моделью структурно не доказана; окончательно её проверит Арбитр: " + draft.Name})
	}
	return binding, source, findings
}

func groupComponents(cs []Component) map[string][]Component {
	m := map[string][]Component{}
	for _, c := range cs {
		m[c.Group] = append(m[c.Group], c)
	}
	return m
}

func allGroupsHaveModel(gs map[string][]Component) bool {
	if len(gs) < 2 {
		return false
	}
	for _, cs := range gs {
		n := 0
		for _, c := range cs {
			if isMainModelRole(c.Role) {
				n++
			}
		}
		if n != 1 {
			return false
		}
	}
	return true
}

func validateVariantPackage(an *Analysis, root string, groups map[string][]Component) {
	var mains []Component
	runtime := ""
	family := ""
	for g, cs := range groups {
		var main *Component
		var mm, draft []Component
		for i := range cs {
			c := cs[i]
			switch {
			case isMainModelRole(c.Role):
				if main != nil {
					an.Valid = false
					an.Findings = append(an.Findings, Finding{Error, "VARIANT_MULTI_MODEL", "В варианте " + g + " больше одной основной модели."})
				} else {
					cc := c
					main = &cc
				}
			case isProjectorRole(c.Role):
				mm = append(mm, c)
			case isDraftRole(c.Role):
				draft = append(draft, c)
			}
		}
		if main == nil {
			continue
		}
		mains = append(mains, *main)
		if runtime == "" {
			runtime = main.Runtime
		}
		if runtime != main.Runtime {
			an.Valid = false
			an.Findings = append(an.Findings, Finding{Error, "VARIANT_RUNTIME", "Варианты используют разные runtime."})
		}
		if family == "" {
			family = main.Family
		}
		for di := range draft {
			state, source, findings := evaluateSpeculativeBinding(*main, draft[di])
			draft[di].SpeculativeTargetBinding = state
			draft[di].SpeculativeBindingSource = source
			findings = append(findings, applySpeculativeTargetTopology(*main, &draft[di])...)
			findings = append(findings, applySpeculativeTargetContract(*main, &draft[di])...)
			findings = append(findings, applySpeculativeCrossModelBinding(*main, &draft[di])...)
			findings = append(findings, applySpeculativeProtocolContract(&draft[di])...)
			an.Findings = append(an.Findings, findings...)
			for _, f := range findings {
				if f.Severity == Error {
					an.Valid = false
				}
			}
			for ci := range an.Components {
				if an.Components[ci].Rel == draft[di].Rel {
					an.Components[ci].SpeculativeTargetBinding = draft[di].SpeculativeTargetBinding
					an.Components[ci].SpeculativeBindingSource = draft[di].SpeculativeBindingSource
					an.Components[ci].SpeculativeTargetTopology = draft[di].SpeculativeTargetTopology
					an.Components[ci].SpeculativeTargetLayers = append([]int64(nil), draft[di].SpeculativeTargetLayers...)
					an.Components[ci].SpeculativeTargetBlocks = draft[di].SpeculativeTargetBlocks
					an.Components[ci].SpeculativeTargetContract = draft[di].SpeculativeTargetContract
					an.Components[ci].SpeculativeTargetHidden = draft[di].SpeculativeTargetHidden
					an.Components[ci].SpeculativeDraftHidden = draft[di].SpeculativeDraftHidden
					an.Components[ci].SpeculativeFusionInput = draft[di].SpeculativeFusionInput
					an.Components[ci].SpeculativeD2TRows = draft[di].SpeculativeD2TRows
					an.Components[ci].SpeculativeProtocolContract = draft[di].SpeculativeProtocolContract
					an.Components[ci].SpeculativeProtocolVariant = draft[di].SpeculativeProtocolVariant
					an.Components[ci].SpeculativeBlockSize = draft[di].SpeculativeBlockSize
					an.Components[ci].SpeculativeBlockSizeSource = draft[di].SpeculativeBlockSizeSource
					an.Components[ci].SpeculativeConvKernel = draft[di].SpeculativeConvKernel
					an.Components[ci].SpeculativeConvGroup = draft[di].SpeculativeConvGroup
					an.Components[ci].SpeculativeSelectorRank = draft[di].SpeculativeSelectorRank
					an.Components[ci].SpeculativeSelectorTopK = draft[di].SpeculativeSelectorTopK
					an.Components[ci].SpeculativeConfidence = draft[di].SpeculativeConfidence
					an.Components[ci].SpeculativeTargetIdentity = draft[di].SpeculativeTargetIdentity
					an.Components[ci].SpeculativeTokenizerBinding = draft[di].SpeculativeTokenizerBinding
					an.Components[ci].SpeculativeVocabTypeBinding = draft[di].SpeculativeVocabTypeBinding
					an.Components[ci].SpeculativeSpecialTokenBinding = draft[di].SpeculativeSpecialTokenBinding
					an.Components[ci].SpeculativeTargetVocabType = draft[di].SpeculativeTargetVocabType
					an.Components[ci].SpeculativeTargetAddBOS = draft[di].SpeculativeTargetAddBOS
					an.Components[ci].SpeculativeTargetBOSID = draft[di].SpeculativeTargetBOSID
					an.Components[ci].SpeculativeTargetAddEOS = draft[di].SpeculativeTargetAddEOS
					an.Components[ci].SpeculativeTargetEOSID = draft[di].SpeculativeTargetEOSID
					an.Components[ci].SpeculativeTargetFingerprint = draft[di].SpeculativeTargetFingerprint
					an.Components[ci].SpeculativeTargetVocab = draft[di].SpeculativeTargetVocab
					an.Components[ci].SpeculativeD2TMapping = draft[di].SpeculativeD2TMapping
					an.Components[ci].SpeculativeD2TMinTargetID = draft[di].SpeculativeD2TMinTargetID
					an.Components[ci].SpeculativeD2TMaxTargetID = draft[di].SpeculativeD2TMaxTargetID
					break
				}
			}
		}
		validateCompanions(an, *main, mm, draft)
		for i := range an.Components {
			if an.Components[i].Group == g {
				an.Components[i].Variant = strings.ToLower(g)
			}
		}
	}
	if !sameFamily(mains) {
		an.Valid = false
		an.Findings = append(an.Findings, Finding{Error, "VARIANT_FAMILY", "Подпапки содержат разные семейства моделей, а не варианты одной модели."})
	}
	an.Kind = "model-variants"
	an.Runtime = runtime
	an.Family = family
	an.SuggestedName = safeName(filepath.Base(root) + "-MAX")
	an.Confidence = 93
	validateNoUnknown(an)
}

func validateCompanions(an *Analysis, main Component, mm, draft []Component) {
	if len(mm) > 1 {
		an.Valid = false
		an.Findings = append(an.Findings, Finding{Error, "MM_COUNT", "Для одного варианта найдено несколько mmproj/projector."})
	}
	for _, x := range mm {
		state := familyCompatibility(main, x)
		if knownHardCompanionPair(main, x) {
			state = 1
		}
		if state < 0 {
			an.Valid = false
			an.Findings = append(an.Findings, Finding{Error, "MM_MISMATCH", fmt.Sprintf("Проектор %s по имени/семейству не соответствует %s.", x.Name, main.Name)})
		}
		if state == 0 {
			an.Findings = append(an.Findings, Finding{Warning, "MM_PAIR_UNPROVEN", fmt.Sprintf("Проектор %s имеет слишком общее имя; окончательно пару проверит Арбитр.", x.Name)})
		} else if knownHardCompanionPair(main, x) {
			if isMiniCPMV47Main(main) && isMiniCPMV47Projector(x) {
				an.Findings = append(an.Findings, Finding{Info, "MINICPMV47_MMPROJ_PAIR", "MiniCPM-V 4.7 vision-projector подтверждён по M-RoPE/projector GGUF contract."})
			} else {
				an.Findings = append(an.Findings, Finding{Info, "GEMMA4_MMPROJ_PAIR", "Gemma 4 vision-projector подтверждён по архитектуре main-model и GGUF projector contract."})
			}
		}
	}
	if len(draft) > 1 {
		an.Valid = false
		an.Findings = append(an.Findings, Finding{Error, "DRAFT_COUNT", "Для одного варианта найдено несколько speculative sidecar-компонентов после выбора альтернатив."})
	}
	for _, x := range draft {
		if familyCompatibility(main, x) < 0 {
			an.Valid = false
			an.Findings = append(an.Findings, Finding{Error, "DRAFT_MISMATCH", fmt.Sprintf("Speculative sidecar %s похож на другую target-модель.", x.Name)})
		}
		if main.GGUF != nil && x.GGUF != nil {
			structured := isStructuredSpeculativeDraft(x)
			if !structured && main.GGUF.VocabCount > 0 && x.GGUF.VocabCount > 0 && main.GGUF.VocabCount != x.GGUF.VocabCount {
				an.Valid = false
				an.Findings = append(an.Findings, Finding{Error, "VOCAB_MISMATCH", fmt.Sprintf("Vocab main=%d, draft=%d.", main.GGUF.VocabCount, x.GGUF.VocabCount)})
			}
			if !structured && main.GGUF.VocabCount > 0 && x.GGUF.VocabCount > 0 && main.GGUF.VocabSHA256 != "" && x.GGUF.VocabSHA256 != "" && main.GGUF.VocabSHA256 != x.GGUF.VocabSHA256 {
				an.Valid = false
				an.Findings = append(an.Findings, Finding{Error, "VOCAB_HASH_MISMATCH", "SHA-256 последовательности tokenizer tokens у main и draft различается."})
			}
			if !structured && main.GGUF.TokenizerModel != "" && x.GGUF.TokenizerModel != "" && !strings.EqualFold(main.GGUF.TokenizerModel, x.GGUF.TokenizerModel) {
				an.Valid = false
				an.Findings = append(an.Findings, Finding{Error, "TOKENIZER_MISMATCH", "Tokenizer model у main и draft различается."})
			}
			if structured && x.SpeculativeVocabPolicy == "target-mapped" {
				if sh, ok := ggufTensorShape(x.GGUF, "d2t"); ok && len(sh) == 1 && sh[0] > 0 {
					an.Findings = append(an.Findings, Finding{Info, "SPEC_REDUCED_OUTPUT_VOCAB", fmt.Sprintf("%s: d2t задаёт %d draft-output rows при target tokenizer vocab=%d; tokenizer sidecar остаётся target-sized.", x.SpeculativeType, sh[0], main.GGUF.VocabCount)})
				}
			}
			if main.GGUF.Architecture != "" && x.GGUF.Architecture != "" && !strings.EqualFold(main.GGUF.Architecture, x.GGUF.Architecture) {
				switch x.SpeculativeType {
				case "draft-eagle3":
					an.Findings = append(an.Findings, Finding{Info, "EAGLE3_ARCH", "EAGLE-3 имеет собственную draft-архитектуру и читает hidden states target-модели: " + x.Name})
				case "draft-dspark":
					an.Findings = append(an.Findings, Finding{Info, "DSPARK_ARCH", "DSpark - специализированный speculative sidecar (DFlash backbone + Markov head): " + x.Name})
				case "draft-dflash":
					an.Findings = append(an.Findings, Finding{Info, "DFLASH_ARCH", "DFlash имеет отдельную speculative draft-архитектуру: " + x.Name})
				default:
					an.Findings = append(an.Findings, Finding{Warning, "DRAFT_ARCH", "Архитектуры main и draft различаются; нужен пробный прогон Арбитра."})
				}
			}
		}
		if x.SpeculativeType != "" {
			an.Findings = append(an.Findings, Finding{Info, "SPECULATIVE_KIND", fmt.Sprintf("%s распознан как %s и будет упакован как speculative sidecar, а не main-model.", x.Name, x.SpeculativeType)})
		}
	}
}

func familyCompatibility(a, b Component) int {
	ta, tb := familyTokens(a.Family+" "+a.Name), familyTokens(b.Family+" "+b.Name)
	if len(tb) == 0 || isGenericCompanionName(b.Name) {
		return 0
	}
	if len(ta) == 0 {
		return 0
	}
	n := 0
	for x := range ta {
		if tb[x] {
			n++
		}
	}
	if n > 0 {
		return 1
	}
	return -1
}

func isGenericCompanionName(s string) bool {
	l := strings.ToLower(stripExt(s))
	l = quantRE.ReplaceAllString(l, "")
	l = strings.NewReplacer("mmproj", "", "projector", "", "mtp", "", "draft", "", "dflash", "", "dspark", "", "eagle3", "", "eagle-3", "", "speculator", "", "kquant", "", "quant", "", "model", "").Replace(l)
	l = strings.Trim(l, "-_. ")
	return len(l) < 3
}

func validateNoUnknown(an *Analysis) {
	for _, c := range an.Components {
		if !c.Selected {
			continue
		}
		if c.Role == "unknown" {
			an.Valid = false
			an.Findings = append(an.Findings, Finding{Error, "UNKNOWN_REQUIRED", "Неопознанный файл не включается автоматически: " + c.Rel})
		}
	}
}

func nemotronConfigText(cs []Component) string {
	var b strings.Builder
	for _, c := range cs {
		if c.TextSample == "" {
			continue
		}
		n := strings.ToLower(c.Name)
		if c.Role == "model-config" || c.Role == "processor-config" || c.Role == "resource" ||
			strings.Contains(n, "genai_config") || strings.Contains(n, "model_config") || strings.Contains(n, "audio_processor") {
			b.WriteString("\n")
			b.WriteString(strings.ToLower(c.TextSample))
		}
	}
	return b.String()
}

func looksLikeNemotronASR(cs []Component, root string) bool {
	haveEncoder, haveJoint, haveVAD, haveAudioCfg, haveTokens := false, false, false, false, false
	for _, c := range cs {
		low := strings.ToLower(c.Name)
		if c.Format == "onnx" {
			if c.Role == "encoder" || strings.Contains(low, "encoder") {
				haveEncoder = true
			}
			if c.Role == "joiner" || c.Role == "decoder-joiner" || low == "joint.onnx" || strings.Contains(low, "joiner") {
				haveJoint = true
			}
			if c.Role == "vad" || strings.Contains(low, "silero_vad") || strings.Contains(low, "silero-vad") {
				haveVAD = true
			}
		}
		if strings.Contains(low, "audio_processor") || c.Role == "processor-config" {
			haveAudioCfg = true
		}
		switch c.Role {
		case "tokenizer", "tokens", "vocab":
			haveTokens = true
		}
	}
	if !haveEncoder || !haveJoint || !haveTokens {
		return false
	}
	cfg := nemotronConfigText(cs)
	strong := strings.Contains(cfg, "nemotron_speech") || strings.Contains(cfg, "nemotron") ||
		(strings.Contains(cfg, "blank_id") && strings.Contains(cfg, "chunk_samples") && strings.Contains(cfg, "join"))
	hint := strings.Contains(root, "nemotron") || strings.Contains(root, "nemo") || strings.Contains(root, "asr") || strings.Contains(root, "speech")
	return (strong || hint) && (haveVAD || haveAudioCfg || strong)
}

func configReferencesNemotronDecoder(cs []Component) bool {
	cfg := nemotronConfigText(cs)
	if cfg == "" {
		return false
	}
	return strings.Contains(cfg, "decoder.onnx") ||
		(strings.Contains(cfg, `"decoder"`) && strings.Contains(cfg, `"filename"`))
}

func looksLikeMergedRNNTJoint(info *ONNXInfo) bool {
	if info == nil {
		return false
	}
	in := strings.ToLower(strings.Join(info.Inputs, " "))
	out := strings.ToLower(strings.Join(info.Outputs, " "))
	hasEncoder := strings.Contains(in, "encoder") || strings.Contains(in, "encoded")
	hasPredictor := strings.Contains(in, "target") || strings.Contains(in, "token") || strings.Contains(in, "input_id") ||
		strings.Contains(in, "h_in") || strings.Contains(in, "c_in") || strings.Contains(in, "lstm")
	hasJointOut := strings.Contains(out, "logit") || strings.Contains(out, "joint")
	hasStateOut := strings.Contains(out, "h_out") || strings.Contains(out, "c_out") || strings.Contains(out, "lstm") || strings.Contains(out, "state")
	return hasEncoder && hasPredictor && hasJointOut && hasStateOut
}

func validateNemotronASR(an *Analysis, root string) {
	an.Kind = "nemotron-asr-onnx"
	an.Runtime = "onnxruntime"
	an.Family = "Nemotron / NeMo RNN-T ASR"
	an.SuggestedName = safeName(filepath.Base(root) + "-MAX")
	an.Confidence = 94

	strongCfg := false
	cfg := nemotronConfigText(an.Components)
	if strings.Contains(cfg, "nemotron_speech") || strings.Contains(cfg, "nemotron") {
		strongCfg = true
	}

	for i := range an.Components {
		c := &an.Components[i]
		low := strings.ToLower(c.Name)
		if c.Format != "onnx" {
			continue
		}
		switch {
		case strings.Contains(low, "silero_vad") || strings.Contains(low, "silero-vad"):
			setRole(c, "vad", 98, "config:nemotron-vad")
		case low == "joint.onnx" || strings.Contains(low, "joiner"):
			if looksLikeMergedRNNTJoint(c.ONNX) {
				setRole(c, "decoder-joiner", 96, "onnx:rnnt-merged-io")
			} else {
				setRole(c, "joiner", 94, "config:nemotron-rnnt")
			}
		case strings.Contains(low, "encoder"):
			setRole(c, "encoder", 94, "config:nemotron-rnnt")
		case strings.Contains(low, "decoder"):
			setRole(c, "decoder", 94, "config:nemotron-rnnt")
		}
	}

	counts := map[string]int{}
	for _, c := range an.Components {
		counts[c.Role]++
	}
	if counts["encoder"] != 1 {
		an.Valid = false
		an.Findings = append(an.Findings, Finding{Error, "NEMOTRON_ENCODER", fmt.Sprintf("Для Nemotron/NeMo ASR нужен один encoder; найдено %d.", counts["encoder"])})
	}

	splitOK := counts["decoder"] == 1 && counts["joiner"] == 1
	mergedOK := counts["decoder-joiner"] == 1
	if !splitOK && !mergedOK {
		if counts["decoder"] == 0 && configReferencesNemotronDecoder(an.Components) {
			an.Valid = false
			an.Findings = append(an.Findings, Finding{Error, "NEMOTRON_DECODER_MISSING", "Конфигурация требует decoder.onnx, но файл не найден. Проверьте, полностью ли скопирован комплект модели."})
		} else {
			an.Valid = false
			an.NeedsResolution = true
			an.Findings = append(an.Findings, Finding{Error, "NEMOTRON_DECODE_PATH", "Не удалось подтвердить путь декодирования RNN-T: нужен decoder + joint либо доказанный объединённый decoder/joint-граф."})
		}
	}
	if counts["decoder"] > 1 || counts["joiner"] > 1 || counts["decoder-joiner"] > 1 {
		an.Valid = false
		an.Findings = append(an.Findings, Finding{Error, "NEMOTRON_DUPLICATE", "Найдено несколько исполняемых вариантов decoder/joint; MAX требует однозначный набор."})
	}
	if counts["tokenizer"]+counts["tokens"]+counts["vocab"] == 0 {
		an.Valid = false
		an.Findings = append(an.Findings, Finding{Error, "NEMOTRON_TOKENIZER", "Не найден tokenizer/vocab/tokens, необходимый для ASR-декодирования."})
	}
	if counts["processor-config"] == 0 && !strings.Contains(cfg, "audio_processor") && !strings.Contains(cfg, "num_mels") {
		an.Findings = append(an.Findings, Finding{Warning, "NEMOTRON_PROCESSOR", "Аудио-preprocessor не подтверждён конфигурацией; проверьте состав комплекта."})
		if an.Confidence > 90 {
			an.Confidence = 90
		}
	}
	if counts["vad"] == 0 {
		an.Findings = append(an.Findings, Finding{Info, "NEMOTRON_VAD", "Отдельный VAD не найден; это допустимо, если текущий runtime не требует его."})
	}
	if !strongCfg {
		an.Findings = append(an.Findings, Finding{Warning, "NEMOTRON_CONFIG_WEAK", "RNN-T структура распознана, но Nemotron-семейство слабо подтверждено конфигурацией."})
		if an.Confidence > 91 {
			an.Confidence = 91
		}
	}

	for i := range an.Components {
		c := &an.Components[i]
		if c.Role == "unknown" && c.Size <= 8<<20 {
			switch c.Ext {
			case ".json", ".txt", ".model":
				c.Role = "resource"
			}
		}
	}
	validateNoUnknown(an)
	an.Findings = append(an.Findings, Finding{Info, "NEMOTRON_PROFILE", "Распознан ASR/RNN-T комплект: encoder + decoder/joint + tokenizer; OCR-профиль не применяется."})
}

func looksLikePPOCRv6(cs []Component) bool {
	for _, c := range cs {
		if c.Role == "detector" || c.Role == "recognizer" || c.Role == "recognizer-ru" || c.Role == "recognizer-multi" || c.Role == "legacy-rec-en" {
			return true
		}
		if strings.Contains(strings.ToLower(c.Rel), "pp-ocrv6") {
			return true
		}
	}
	return false
}

func validatePPOCRv6(an *Analysis) {
	an.Kind = "pp-ocrv6-max-ru-en"
	an.Runtime = "onnxruntime"
	an.Family = "PP-OCR MAX RU+EN"
	an.SuggestedName = "PP-OCRv6-MAX-RU-EN"
	an.Confidence = 94

	counts := map[string]int{}
	cfg := map[string]int{}
	evidence := map[string]bool{}
	unresolved := 0

	for i := range an.Components {
		c := &an.Components[i]
		counts[c.Role]++
		rel := strings.ToLower(c.Rel)
		text := strings.ToLower(c.TextSample)

		if c.Role == "legacy-rec-en" {
			c.Role = "ignored"
			an.Findings = append(an.Findings, Finding{Warning, "PP6_LEGACY_EN_IGNORED", "Отдельный English-recognizer распознан как альтернативный и не будет включён в MAX: " + c.Rel})
			continue
		}
		if c.Format == "onnx" && (c.Role == "model" || c.Role == "recognizer") {
			unresolved++
		}
		if c.Role == "model-config" {
			gcs := componentsForGroup(an.Components, c.Group)
			sc := scoreSemanticGroup(c.Group, gcs)
			r := roleFromSemanticScore(sc)
			if r != "" {
				cfg[r]++
			}
			if strings.Contains(text, "pp-ocrv6") || strings.Contains(text, "ppocrv6") || strings.Contains(text, "pplcnetv4") {
				evidence["v6"] = true
			}
			if strings.Contains(text, "russian") || strings.Contains(text, "eslav") || strings.Contains(text, "cyril") || strings.Contains(text, "кирил") {
				evidence["ru"] = true
			}
		}
		if c.Role == "dictionary" && cyrillicRatio(c.TextSample) >= 0.08 {
			evidence["ru"] = true
		}
		_ = rel
	}

	for _, r := range []string{"detector", "recognizer-ru", "recognizer-multi"} {
		if counts[r] != 1 {
			an.Valid = false
			an.Findings = append(an.Findings, Finding{Error, "PP6_MISSING", fmt.Sprintf("Для MAX нужен ровно один компонент роли %s; найдено %d. Роль определяется по структуре/config/топологии, а не по имени файла.", r, counts[r])})
		}
		if cfg[r] == 0 {
			an.Findings = append(an.Findings, Finding{Warning, "PP6_CONFIG_WEAK", fmt.Sprintf("Для роли %s нет сильного подтверждения из config; структура может быть новой. При наличии советчика будет запрошена AI-экспертиза.", r)})
		}
	}
	if unresolved > 0 {
		an.Valid = false
		an.Findings = append(an.Findings, Finding{Error, "PP6_AMBIGUOUS_ROLE", fmt.Sprintf("Осталось ONNX-компонентов с неоднозначной ролью: %d. Их можно разрешить семантическим советчиком и затем повторно проверить.", unresolved)})
	}
	if !evidence["v6"] {
		an.Findings = append(an.Findings, Finding{Warning, "PP6_VERSION_UNPROVEN", "По содержимому конфигов версия PP-OCRv6 не доказана однозначно. Это не привязка к имени: Builder допускает новую раскладку и снижает уверенность."})
		if an.Confidence > 86 {
			an.Confidence = 86
		}
	}
	if !evidence["ru"] {
		an.Findings = append(an.Findings, Finding{Warning, "PP6_RU_WEAK", "Кириллический профиль найден по топологии/ролям, но язык слабо подтверждён словарём или config."})
		if an.Confidence > 88 {
			an.Confidence = 88
		}
	}
	an.Findings = append(an.Findings, Finding{Info, "PP6_POLICY", "MAX-профиль выбирается семантически: detector + кириллический recognizer + multilingual/Latin recognizer. Имена inference.onnx/model.onnx и названия директорий не являются обязательными."})
	validateNoUnknown(an)
}

func looksLikeWhisperMAX(an *Analysis, root string) bool {
	cs := an.Components
	explicitWhisperConfig := false
	if cfg, ok := transformersConfigFromAnalysis(an); ok {
		if cfg.provesTextSeq2Seq() {
			return false
		}
		explicitWhisperConfig = cfg.provesWhisper()
	}

	onnxCount := 0
	haveEncoder, haveMerged, haveAudioPreprocessor := false, false, false
	for _, c := range cs {
		low := strings.ToLower(c.Name)
		if c.Role == "processor-config" || c.Role == "audio-resource" ||
			strings.Contains(low, "preprocessor") || strings.Contains(low, "feature_extractor") {
			haveAudioPreprocessor = true
		}
		if c.Format != "onnx" {
			continue
		}
		onnxCount++
		if low == "encoder_model.onnx" || c.Role == "encoder" {
			haveEncoder = true
		}
		if low == "decoder_model_merged.onnx" || c.Role == "decoder-merged" {
			haveMerged = true
		}
	}
	if onnxCount == 0 {
		return false
	}
	whisperHint := strings.Contains(root, "whisper") || explicitWhisperConfig || haveAudioPreprocessor
	if haveEncoder && haveMerged && whisperHint {
		return true
	}
	return strings.Contains(root, "whisper") && onnxCount >= 2
}

func isWhisperQuantizedAlternative(name string) bool {
	l := strings.ToLower(name)
	markers := []string{"q4", "q4f16", "int8", "uint8", "bnb4", "quantized", "quantize"}
	for _, m := range markers {
		if strings.Contains(l, m) {
			return true
		}
	}
	return false
}

func validateWhisperMAX(an *Analysis, root string) {
	if cfg, ok := transformersConfigFromAnalysis(an); ok && cfg.provesTextSeq2Seq() {
		an.Valid = false
		an.Kind = "onnx-text-seq2seq"
		an.Runtime = "onnxruntime"
		an.Family = strings.ToUpper(cfg.ModelType)
		an.Findings = append(an.Findings, Finding{Error, "WHISPER_CONFIG_CONFLICT", fmt.Sprintf("Whisper-профиль запрещён: %s доказывает текстовую encoder-decoder архитектуру model_type=%s, architectures=%s.", cfg.Source, cfg.ModelType, strings.Join(cfg.Architectures, ","))})
		return
	}
	an.Kind = "whisper-large-v3-turbo-russian-onnx-max"
	an.Runtime = "onnxruntime"
	an.Family = "Whisper Large V3 Turbo Russian"
	an.SuggestedName = "Whisper-Large-V3-Turbo-Russian-MAX"
	an.Confidence = 94

	hasMerged := false
	for _, c := range an.Components {
		if c.Role == "decoder-merged" {
			hasMerged = true
			break
		}
	}
	for i := range an.Components {
		c := &an.Components[i]
		low := strings.ToLower(c.Name)
		if c.Format == "onnx" && isWhisperQuantizedAlternative(low) {
			c.Role = "ignored"
			an.Findings = append(an.Findings, Finding{Info, "WHISPER_ALT_IGNORED", "Квантованная/альтернативная ONNX-ветка не включается в MAX: " + c.Rel})
			continue
		}

		if hasMerged && (c.Role == "decoder-with-past" || c.Role == "decoder") {
			c.Role = "ignored"
			an.Findings = append(an.Findings, Finding{Info, "WHISPER_ALT_IGNORED", "Отдельная decoder-ветка не включается, когда уже найден объединённый decode-path: " + c.Rel})
		}

		if c.Role == "unknown" && c.Size <= 8<<20 {
			switch c.Ext {
			case ".json", ".txt", ".yml", ".yaml", ".model", ".jinja":
				c.Role = "resource"
			}
		}
	}

	counts := map[string]int{}
	for _, c := range an.Components {
		counts[c.Role]++
	}
	if counts["encoder"] != 1 {
		an.Valid = false
		an.Findings = append(an.Findings, Finding{Error, "WHISPER_MISSING", fmt.Sprintf("Whisper MAX требует одну encoder-роль; найдено %d. Роль определяется по ONNX I/O/config, а имя файла необязательно.", counts["encoder"])})
	}
	if counts["decoder-merged"] != 1 {

		an.Valid = false
		an.Findings = append(an.Findings, Finding{Error, "WHISPER_MISSING", fmt.Sprintf("Whisper MAX требует один объединённый decoder; найдено %d. Неоднозначный граф может быть уточнён AI-советчиком и затем перепроверен.", counts["decoder-merged"])})
	}

	configs := counts["model-config"] + counts["resource"]
	tokenResources := counts["tokenizer"] + counts["vocab"] + counts["merges"] + counts["tokens"] + counts["dictionary"]
	processorResources := counts["processor-config"] + counts["audio-resource"] + counts["resource"]
	if configs == 0 {
		an.Findings = append(an.Findings, Finding{Warning, "WHISPER_CONFIG_WEAK", "Не найдено конфигурационных ресурсов; новая раскладка допустима, но уверенность снижена."})
		if an.Confidence > 86 {
			an.Confidence = 86
		}
	}
	if tokenResources == 0 {
		an.Valid = false
		an.Findings = append(an.Findings, Finding{Error, "WHISPER_RESOURCE", "Не найден tokenizer/vocab/tokens ресурс, необходимый для воспроизводимого ASR-пакета."})
	}
	if processorResources == 0 {
		an.Findings = append(an.Findings, Finding{Warning, "WHISPER_PREPROCESS_WEAK", "Не удалось явно определить preprocessor/normalizer ресурс; советчик может уточнить новую структуру."})
		if an.Confidence > 86 {
			an.Confidence = 86
		}
	}
	if counts["onnx-external-weights"] > 0 {
		an.Findings = append(an.Findings, Finding{Info, "WHISPER_EXTERNAL_DATA", "Найдены внешние ONNX-веса; они будут включены как часть выбранного графа."})
	} else {
		an.Findings = append(an.Findings, Finding{Info, "WHISPER_INLINE_WEIGHTS", "Отдельный ONNX external-data sidecar не найден; это допустимо, если текущий экспорт хранит веса внутри графа."})
	}

	for _, c := range an.Components {
		if c.Format == "onnx" && (c.Role == "model" || c.Role == "decoder" || c.Role == "recognizer") {
			an.Valid = false
			an.Findings = append(an.Findings, Finding{Error, "WHISPER_AMBIGUOUS_ROLE", "ONNX-граф имеет неоднозначную роль: " + c.Rel + ". При наличии советчика роль можно уточнить и затем проверить повторно."})
		}
	}
	validateNoUnknown(an)
	an.Findings = append(an.Findings, Finding{Info, "WHISPER_MAX_POLICY", "MAX определяется ролями и ONNX-семантикой: encoder + объединённый decoder + tokenizer/config/preprocessor; точные имена файлов не являются контрактом."})
	_ = root
}

func looksLikeONNXPipeline(cs []Component, root string) bool {

	n := map[string]int{}
	onnxCount := 0
	for _, c := range cs {
		if c.Format != "onnx" {
			continue
		}
		onnxCount++
		n[c.Role]++
	}
	if onnxCount == 0 {
		return false
	}
	if n["joiner"] > 0 && n["encoder"] > 0 {
		return true
	}
	if n["encoder"] > 0 && (n["decoder"] > 0 || n["decoder-merged"] > 0) {
		return true
	}

	return onnxCount >= 2 && (strings.Contains(root, "whisper") || strings.Contains(root, "asr") || strings.Contains(root, "speech"))
}

func validateONNXTextSeq2Seq(an *Analysis, root string) {
	cfg, _ := transformersConfigFromAnalysis(an)
	counts := map[string]int{}
	for _, c := range an.Components {
		counts[c.Role]++
	}
	an.Kind = "onnx-text-seq2seq"
	an.Runtime = "onnxruntime"
	if cfg.ModelType != "" {
		an.Family = strings.ToUpper(cfg.ModelType) + " text-to-text"
	} else {
		an.Family = filepath.Base(root)
	}
	an.SuggestedName = safeName(filepath.Base(root) + "-MAX")
	an.Confidence = 98
	if counts["encoder"] < 1 {
		an.Valid = false
		an.Findings = append(an.Findings, Finding{Error, "SEQ2SEQ_ENCODER_MISSING", "Текстовый ONNX Seq2Seq-комплект должен содержать encoder."})
	}
	if counts["decoder"]+counts["decoder-merged"] < 1 {
		an.Valid = false
		an.Findings = append(an.Findings, Finding{Error, "SEQ2SEQ_DECODER_MISSING", "Текстовый ONNX Seq2Seq-комплект должен содержать основной decoder."})
	}
	if counts["decoder-with-past"] > 0 {
		an.Findings = append(an.Findings, Finding{Info, "SEQ2SEQ_KV_DECODER", "Найден decoder_with_past: это KV-cache ветвь текстовой Seq2Seq-модели, а не признак Whisper."})
	}
	if counts["tokenizer"]+counts["vocab"]+counts["merges"]+counts["tokens"] == 0 {
		an.Valid = false
		an.Findings = append(an.Findings, Finding{Error, "SEQ2SEQ_TOKENIZER_MISSING", "Не найден tokenizer/vocab ресурс текстовой Seq2Seq-модели."})
	}
	if cfg.ModelType != "" {
		an.Findings = append(an.Findings, Finding{Info, "TRANSFORMERS_SEQ2SEQ", fmt.Sprintf("Распознана текстовая Transformers encoder-decoder модель: model_type=%s, architectures=%s; Whisper/OCR-профили не применяются.", cfg.ModelType, strings.Join(cfg.Architectures, ","))})
	}
	validateNoUnknown(an)
}

func validateONNXPipeline(an *Analysis, root string) {
	counts := map[string]int{}
	for _, c := range an.Components {
		counts[c.Role]++
	}
	if counts["joiner"] > 0 {
		an.Kind = "asr-rnnt-onnx"
		for _, r := range []string{"encoder", "decoder", "joiner"} {
			if counts[r] != 1 {
				an.Valid = false
				an.Findings = append(an.Findings, Finding{Error, "ONNX_PIPELINE", fmt.Sprintf("RNN-T комплект требует один %s; найдено %d.", r, counts[r])})
			}
		}
	} else {
		if strings.Contains(strings.ToLower(root), "whisper") || strings.Contains(strings.ToLower(root), "asr") || strings.Contains(strings.ToLower(root), "speech") {
			an.Kind = "asr-onnx"
		} else {
			an.Kind = "onnx-seq2seq"
		}
		if counts["encoder"] < 1 || counts["decoder"] < 1 {
			an.Valid = false
			an.Findings = append(an.Findings, Finding{Error, "ONNX_PIPELINE", "ASR/Whisper комплект должен содержать encoder и decoder."})
		}
	}
	an.Runtime = "onnxruntime"
	an.Family = filepath.Base(root)
	an.SuggestedName = safeName(filepath.Base(root) + "-MAX")
	an.Confidence = 92
	if counts["tokens"]+counts["tokenizer"]+counts["vocab"] == 0 {
		an.Findings = append(an.Findings, Finding{Warning, "ASR_TOKENIZER", "Не найден tokenizer/tokens/vocab; проверьте, встроен ли словарь в модель."})
	}
	validateNoUnknown(an)
}

func finalizeAnalysis(an *Analysis) {
	for _, f := range an.Findings {
		if f.Severity == Error {
			an.Valid = false
		}
	}
	if an.NeedsResolution || an.Advisor.Unresolved {
		an.Valid = false
	}
	if an.SuggestedName == "" {
		an.SuggestedName = safeName(stripExt(filepath.Base(an.Source)) + "-MAX")
	}
	if an.Confidence == 0 {
		an.Confidence = 80
	}
	if an.Valid {
		an.StructuralStatus = "identified"
	} else {
		an.StructuralStatus = "invalid"
	}
	an.RuntimeCandidate = normalizeOModelRuntime(an.Runtime)
	an.RuntimeQualification = "not_tested"
	an.TrustedProvenance = "not_established"
}

func standalonePyTorchPackable(c Component) bool {
	if !c.Selected || c.Format != "pytorch" || normalizeOModelRuntime(c.Runtime) != "pytorch" || c.Torch == nil {
		return false
	}
	if !isMainModelRole(c.Role) {
		return false
	}
	if c.Torch.SelfContained || c.Torch.TorchScript {
		return true
	}

	return c.Role == "tts-model" && c.Torch.Archive && sileroRE.MatchString(c.Name)
}

func singleKind(c Component) string {
	if c.Runtime == AudioCppRuntime && c.AudioCPP != nil {
		return audioCppKind(c.AudioCPP)
	}
	if c.Runtime == MossTTSRuntime {
		switch c.Role {
		case RoleMainModel:
			return "tts-moss"
		case RoleMossCodec:
			return "audio-codec"
		case RoleMossTokenizer:
			return "tokenizer"
		}
	}
	switch c.Role {
	case "tts-model":
		return "tts"
	case RoleDecisionModel:
		return "decision"
	case RoleEmbeddingModel, "embedding":
		return "embedding"
	case RoleReranker:
		return "reranker"
	case "asr-model":
		return "asr"
	case RoleDiffusionModel:
		return "image-generation-model"
	}
	return "model"
}

func suggestName(c Component) string {
	if m := sileroRE.FindStringSubmatch(c.Name); m != nil {
		return fmt.Sprintf("Silero-TTS-v%s-%s-MAX", strings.ReplaceAll(m[1], "_", "."), strings.ToUpper(m[2]))
	}
	return safeName(stripExt(c.Name) + "-MAX")
}

func detectQuant(s string) string {
	m := quantRE.FindStringSubmatch(s)
	if len(m) > 1 {
		return strings.ToLower(m[1])
	}
	return "default"
}

func firstNonEmpty(v ...string) string {
	for _, x := range v {
		if strings.TrimSpace(x) != "" {
			return x
		}
	}
	return "unknown"
}

func stripExt(s string) string { return strings.TrimSuffix(s, filepath.Ext(s)) }

func stripModelTokens(s string) string {
	s = stripExt(s)
	s = quantRE.ReplaceAllString(s, "-")
	repl := regexp.MustCompile(`(?i)(mmproj|projector|mtp|dflash|draft|speculative|kquant|quant|model|instruct|gguf|onnx|qat|ud|f16|bf16)`)
	s = repl.ReplaceAllString(s, "-")
	return strings.Trim(s, "-_. ")
}

func safeName(s string) string {
	bad := regexp.MustCompile(`[<>:"/\\|?*]+`)
	s = bad.ReplaceAllString(s, "-")
	s = strings.TrimSpace(s)
	if s == "" {
		return "Model-MAX"
	}
	return s
}

func familyTokens(s string) map[string]bool {
	r := regexp.MustCompile(`[a-z0-9]+`)
	m := map[string]bool{}
	stop := map[string]bool{"gguf": true, "model": true, "mmproj": true, "projector": true, "instruct": true, "chat": true, "quant": true, "draft": true, "dflash": true, "dspark": true, "eagle3": true, "eagle": true, "mtp": true, "speculator": true}
	for _, x := range r.FindAllString(strings.ToLower(s), -1) {
		if len(x) >= 3 && !stop[x] {
			m[x] = true
		}
	}
	return m
}

func knownHardCompanionPair(main, companion Component) bool {
	if main.GGUF == nil || companion.GGUF == nil {
		return false
	}
	mainArch := strings.ToLower(strings.TrimSpace(main.GGUF.Architecture))
	compArch := strings.ToLower(strings.TrimSpace(companion.GGUF.Architecture))
	compType := strings.ToLower(strings.TrimSpace(companion.GGUF.Type))

	if isMiniCPMV47Main(main) && isMiniCPMV47Projector(companion) {
		return true
	}

	if strings.HasPrefix(mainArch, "gemma4") && isProjectorRole(companion.Role) && compArch == "clip" && (compType == "mmproj" || compType == "projector") {
		return true
	}

	if strings.HasPrefix(mainArch, "gemma4") && companion.Role == RoleMTPHead && (compArch == "gemma4-assistant" || compArch == "gemma4_assistant") {
		return true
	}
	return false
}

func sameFamily(cs []Component) bool {
	if len(cs) < 2 {
		return true
	}
	for i := 1; i < len(cs); i++ {
		if familyCompatibility(cs[0], cs[i]) < 0 {
			return false
		}
	}
	return true
}
