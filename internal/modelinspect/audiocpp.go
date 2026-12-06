// Extracted from OmniLoom OModel Builder 9.3.6 AI; see UPSTREAM.md.
package modelinspect

import (
	"archive/zip"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

const (
	AudioCppRuntime          = "audio.cpp"
	AudioCppSpecVersion      = 1
	AudioCppValidatedRelease = "v0.9.3"
	RoleAudioComponent       = "audio-component"
)

type AudioCppPackageSpec struct {
	ID              string   `json:"id"`
	DisplayName     string   `json:"display_name"`
	Format          string   `json:"format"`
	Precision       string   `json:"precision"`
	TargetDirectory string   `json:"target_directory"`
	Files           []string `json:"files"`
	StripPrefix     string   `json:"strip_prefix"`
	Default         bool     `json:"default"`
}

type AudioCppSourceSpec struct {
	Format          string                     `json:"format"`
	Roots           map[string]string          `json:"roots"`
	Files           map[string]json.RawMessage `json:"files"`
	OptionalFiles   map[string]json.RawMessage `json:"optional_files"`
	Tensors         map[string]json.RawMessage `json:"tensors"`
	OptionalTensors map[string]json.RawMessage `json:"optional_tensors"`
}

type AudioCppSpec struct {
	SchemaVersion int                   `json:"schema_version"`
	Family        string                `json:"family"`
	DisplayName   string                `json:"display_name"`
	Description   string                `json:"description"`
	Category      string                `json:"category"`
	Status        string                `json:"status"`
	Tasks         []string              `json:"tasks"`
	Modes         []string              `json:"modes"`
	Packages      []AudioCppPackageSpec `json:"packages"`
	Sources       []AudioCppSourceSpec  `json:"sources"`
}

type AudioCppInfo struct {
	Family           string
	DisplayName      string
	Category         string
	Status           string
	Tasks            []string
	Modes            []string
	SpecSource       string
	SpecVersion      int
	EmbeddedSidecars []string
	Spec             *AudioCppSpec
}

func audioCppSpecFromGGUF(info *GGUFInfo) (*AudioCppInfo, bool, error) {
	if info == nil {
		return nil, false, nil
	}
	verRaw, vok := info.Metadata["audiocpp.model_spec.version"]
	famRaw, fok := info.Metadata["audiocpp.model_spec.family"]
	jsonRaw, jok := info.Metadata["audiocpp.model_spec.json"]
	if !vok && !fok && !jok {
		return nil, false, nil
	}
	if !vok || !fok || !jok {
		return nil, true, fmt.Errorf("неполный audio.cpp GGUF contract: обязательны audiocpp.model_spec.version/family/json")
	}
	if strings.TrimSpace(verRaw) != "1" {
		return nil, true, fmt.Errorf("audiocpp.model_spec.version=%q не поддерживается; Builder валидирован для schema v1", verRaw)
	}
	spec, err := parseAudioCppSpec([]byte(jsonRaw), "embedded GGUF")
	if err != nil {
		return nil, true, err
	}
	family := strings.TrimSpace(famRaw)
	if family == "" || !strings.EqualFold(family, spec.Family) {
		return nil, true, fmt.Errorf("audio.cpp family mismatch: metadata=%q spec=%q", family, spec.Family)
	}
	return &AudioCppInfo{
		Family:           spec.Family,
		DisplayName:      firstNonEmpty(spec.DisplayName, spec.Family),
		Category:         spec.Category,
		Status:           spec.Status,
		Tasks:            append([]string(nil), spec.Tasks...),
		Modes:            append([]string(nil), spec.Modes...),
		SpecSource:       "embedded GGUF",
		SpecVersion:      AudioCppSpecVersion,
		EmbeddedSidecars: append([]string(nil), info.StringArrays["audiocpp.embedded_files.names"]...),
		Spec:             spec,
	}, true, nil
}

func parseAudioCppSpec(raw []byte, source string) (*AudioCppSpec, error) {
	var spec AudioCppSpec
	if err := json.Unmarshal(raw, &spec); err != nil {
		return nil, fmt.Errorf("audio.cpp model spec %s: неверный JSON: %w", source, err)
	}
	spec.Family = strings.TrimSpace(spec.Family)
	if spec.Family == "" {
		return nil, fmt.Errorf("audio.cpp model spec %s: отсутствует family", source)
	}
	if spec.SchemaVersion < 0 || spec.SchemaVersion > AudioCppSpecVersion {
		return nil, fmt.Errorf("audio.cpp model spec %s: schema_version=%d новее поддерживаемой v%d", source, spec.SchemaVersion, AudioCppSpecVersion)
	}
	if len(spec.Packages) == 0 && len(spec.Sources) == 0 {
		return nil, fmt.Errorf("audio.cpp model spec %s: отсутствуют packages/sources", source)
	}
	return &spec, nil
}

func applyAudioCppGGUFSemantics(c *Component, findings *[]Finding) bool {
	if c == nil || c.GGUF == nil {
		return false
	}
	info, present, err := audioCppSpecFromGGUF(c.GGUF)
	if !present {
		return false
	}
	c.Runtime = AudioCppRuntime
	c.RuntimeOwner = AudioCppRuntime
	setRole(c, RoleMainModel, 100, "audiocpp:embedded-model-spec")
	if err != nil {
		*findings = append(*findings, Finding{Error, "AUDIOCPP_GGUF_SPEC", err.Error()})
		return true
	}
	c.AudioCPP = info
	c.Family = info.Family
	*findings = append(*findings, Finding{Info, "AUDIOCPP_GGUF", fmt.Sprintf("audio.cpp GGUF: family=%s, tasks=%s, model-spec v1 встроен в GGUF.", info.Family, joinOrDash(info.Tasks))})
	return true
}

func joinOrDash(v []string) string {
	if len(v) == 0 {
		return "—"
	}
	return strings.Join(v, ",")
}

type audioCppSpecCandidate struct {
	info       *AudioCppInfo
	specPath   string
	configPath string
}

func discoverAudioCppSpec(root string, comps []Component) (*audioCppSpecCandidate, error) {
	var embedded []*AudioCppInfo
	for i := range comps {
		if comps[i].AudioCPP != nil && comps[i].AudioCPP.Spec != nil {
			embedded = append(embedded, comps[i].AudioCPP)
		}
	}
	if len(embedded) > 0 {
		family := embedded[0].Family
		for _, x := range embedded[1:] {
			if !strings.EqualFold(family, x.Family) {
				return nil, fmt.Errorf("в каталоге смешаны audio.cpp GGUF разных families: %s и %s", family, x.Family)
			}
		}
		return &audioCppSpecCandidate{info: embedded[0]}, nil
	}

	// audio.cpp's documented local discovery: config hint, model_spec.json,
	// then model_specs/<family>.json. We intentionally do not guess a family by filename.
	var familyHint, specHint, configPath string
	for _, name := range []string{"config.json", "model_config.json"} {
		p := filepath.Join(root, name)
		raw, err := os.ReadFile(p)
		if err != nil {
			continue
		}
		var obj map[string]any
		if json.Unmarshal(raw, &obj) != nil {
			continue
		}
		familyHint, specHint = audioCppHintsFromConfig(obj)
		if familyHint != "" || specHint != "" {
			configPath = p
			break
		}
	}
	if specHint != "" {
		if strings.HasPrefix(strings.TrimSpace(specHint), "{") {
			spec, err := parseAudioCppSpec([]byte(specHint), "inline config")
			if err != nil {
				return nil, err
			}
			if familyHint != "" && !strings.EqualFold(familyHint, spec.Family) {
				return nil, fmt.Errorf("audio.cpp config family=%q не совпадает с inline spec family=%q", familyHint, spec.Family)
			}
			return &audioCppSpecCandidate{info: infoFromAudioSpec(spec, "inline config"), configPath: configPath}, nil
		}
		p := specHint
		if !filepath.IsAbs(p) {
			p = filepath.Join(root, filepath.FromSlash(p))
		}
		if cand, err := loadAudioCppLocalSpec(p); err == nil {
			if familyHint != "" && !strings.EqualFold(familyHint, cand.info.Family) {
				return nil, fmt.Errorf("audio.cpp config family=%q не совпадает со spec family=%q", familyHint, cand.info.Family)
			}
			cand.configPath = configPath
			return cand, nil
		} else {
			return nil, err
		}
	}

	for _, p := range []string{filepath.Join(root, "model_spec.json"), filepath.Join(root, "model-spec.json")} {
		if cand, err := loadAudioCppLocalSpec(p); err == nil {
			if familyHint == "" || strings.EqualFold(familyHint, cand.info.Family) {
				cand.configPath = configPath
				return cand, nil
			}
		}
	}
	if familyHint != "" {
		for _, p := range []string{filepath.Join(root, "model_specs", familyHint+".json"), filepath.Join(root, familyHint+".json")} {
			if cand, err := loadAudioCppLocalSpec(p); err == nil {
				cand.configPath = configPath
				return cand, nil
			}
		}
	}
	matches, _ := filepath.Glob(filepath.Join(root, "model_specs", "*.json"))
	if len(matches) == 1 {
		if cand, err := loadAudioCppLocalSpec(matches[0]); err == nil {
			cand.configPath = configPath
			return cand, nil
		}
	}
	return nil, nil
}

func audioCppHintsFromConfig(obj map[string]any) (family, spec string) {
	if s, ok := obj["audiocpp_family"].(string); ok {
		family = strings.TrimSpace(s)
	}
	if v, ok := obj["audiocpp_model_spec"]; ok {
		spec = audioCppSpecHintValue(v)
	}
	if nested, ok := obj["audiocpp"].(map[string]any); ok {
		if family == "" {
			if s, ok := nested["family"].(string); ok {
				family = strings.TrimSpace(s)
			}
		}
		if spec == "" {
			if v, ok := nested["model_spec"]; ok {
				spec = audioCppSpecHintValue(v)
			}
			if spec == "" {
				if v, ok := nested["package_spec"]; ok {
					spec = audioCppSpecHintValue(v)
				}
			}
		}
	}
	return
}

func audioCppSpecHintValue(v any) string {
	switch x := v.(type) {
	case string:
		return strings.TrimSpace(x)
	case map[string]any:
		b, _ := json.Marshal(x)
		return string(b)
	}
	return ""
}

func loadAudioCppLocalSpec(path string) (*audioCppSpecCandidate, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	spec, err := parseAudioCppSpec(raw, filepath.ToSlash(path))
	if err != nil {
		return nil, err
	}
	return &audioCppSpecCandidate{info: infoFromAudioSpec(spec, filepath.ToSlash(path)), specPath: path}, nil
}

func infoFromAudioSpec(spec *AudioCppSpec, source string) *AudioCppInfo {
	return &AudioCppInfo{Family: spec.Family, DisplayName: firstNonEmpty(spec.DisplayName, spec.Family), Category: spec.Category, Status: spec.Status, Tasks: append([]string(nil), spec.Tasks...), Modes: append([]string(nil), spec.Modes...), SpecSource: source, SpecVersion: spec.SchemaVersion, Spec: spec}
}

func (a *App) refineAudioCppPackage(an *Analysis, root string) bool {
	cand, err := discoverAudioCppSpec(root, an.Components)
	if err != nil {
		an.Valid = false
		an.Runtime = AudioCppRuntime
		an.Findings = append(an.Findings, Finding{Error, "AUDIOCPP_SPEC", err.Error()})
		return true
	}
	if cand == nil || cand.info == nil || cand.info.Spec == nil {
		return false
	}
	info := cand.info
	an.Runtime = AudioCppRuntime
	an.Family = info.Family
	an.Kind = audioCppKind(info)
	an.SuggestedName = safeName(filepath.Base(root) + "-MAX")
	an.Confidence = 98

	for i := range an.Components {
		an.Components[i].Selected = false
	}

	pkg, pkgIdxs, pkgOK := matchAudioCppPackage(root, an.Components, info.Spec)
	srcIdxs, embeddedOnly, detail, srcOK := matchAudioCppSource(root, an.Components, info)
	hasEmbedded := false
	hasGGUFSource := false
	for i := range an.Components {
		if an.Components[i].AudioCPP != nil {
			hasEmbedded = true
		}
	}
	for _, src := range info.Spec.Sources {
		if strings.EqualFold(strings.TrimSpace(src.Format), "gguf") {
			hasGGUFSource = true
		}
	}

	if hasEmbedded && hasGGUFSource && !srcOK {
		an.Valid = false
		an.Findings = append(an.Findings, Finding{Error, "AUDIOCPP_SOURCE_CONTRACT", fmt.Sprintf("audio.cpp GGUF family=%s содержит model spec, но обязательные GGUF source/sidecar resources не подтверждены.", info.Family)})
		return true
	}

	idxs := unionAudioCppIndices(pkgIdxs, srcIdxs)
	if pkgOK || srcOK {
		markAudioCppSelected(an, idxs, info, "audiocpp:model-spec")
		selectLocalAudioSpecFiles(an, root, cand)
		if pkgOK {
			an.Findings = append(an.Findings, Finding{Info, "AUDIOCPP_PACKAGE", fmt.Sprintf("audio.cpp package подтверждён: family=%s, package=%s, format=%s, precision=%s, tasks=%s.", info.Family, firstNonEmpty(pkg.ID, pkg.DisplayName), pkg.Format, firstNonEmpty(pkg.Precision, "native"), joinOrDash(info.Tasks))})
		}
		if srcOK {
			if embeddedOnly {
				an.Findings = append(an.Findings, Finding{Info, "AUDIOCPP_SIDECARS_EMBEDDED", "Обязательные sidecar-файлы audio.cpp подтверждены внутри GGUF; внешнее дублирование не требуется."})
			}
			an.Findings = append(an.Findings, Finding{Info, "AUDIOCPP_SOURCE", fmt.Sprintf("audio.cpp source contract подтверждён: family=%s, %s, tasks=%s.", info.Family, detail, joinOrDash(info.Tasks))})
		}
		return true
	}

	for i := range an.Components {
		if an.Components[i].AudioCPP != nil {
			an.Components[i].Runtime = AudioCppRuntime
			an.Components[i].RuntimeOwner = AudioCppRuntime
		}
	}
	an.Valid = false
	an.Findings = append(an.Findings, Finding{Error, "AUDIOCPP_LAYOUT_UNPROVEN", fmt.Sprintf("Найден audio.cpp model spec family=%s, но фактический набор файлов не соответствует ни одному package/source contract. Сборка заблокирована.", info.Family)})
	return true
}

func unionAudioCppIndices(groups ...[]int) []int {
	seen := map[int]bool{}
	out := make([]int, 0)
	for _, g := range groups {
		for _, i := range g {
			if seen[i] {
				continue
			}
			seen[i] = true
			out = append(out, i)
		}
	}
	return out
}

func audioCppKind(info *AudioCppInfo) string {
	if info == nil {
		return "audio-model"
	}
	cat := strings.ToLower(strings.TrimSpace(info.Category))
	if cat != "" {
		return "audio.cpp-" + normalizeManifestToken(cat, "model")
	}
	if len(info.Tasks) > 0 {
		return "audio.cpp-" + normalizeManifestToken(info.Tasks[0], "model")
	}
	return "audio.cpp-model"
}

func matchAudioCppPackage(root string, cs []Component, spec *AudioCppSpec) (AudioCppPackageSpec, []int, bool) {
	type hit struct {
		p     AudioCppPackageSpec
		idx   []int
		score int
	}
	var hits []hit
	for _, p := range spec.Packages {
		format := strings.ToLower(strings.TrimSpace(p.Format))
		if format != "gguf" && format != "safetensors" {
			continue
		}
		if len(p.Files) == 0 {
			continue
		}
		idxs := make([]int, 0, len(p.Files))
		used := map[int]bool{}
		ok := true
		for _, want := range p.Files {
			i := findAudioCppFileIndex(root, cs, want, p)
			if i < 0 || used[i] {
				ok = false
				break
			}
			used[i] = true
			idxs = append(idxs, i)
		}
		if ok {
			score := len(idxs)*100 + audioPrecisionRank(p.Precision)
			if p.Default {
				score += 10
			}
			hits = append(hits, hit{p, idxs, score})
		}
	}
	if len(hits) == 0 {
		return AudioCppPackageSpec{}, nil, false
	}
	sort.SliceStable(hits, func(i, j int) bool { return hits[i].score > hits[j].score })
	return hits[0].p, hits[0].idx, true
}

func audioPrecisionRank(s string) int {
	u := strings.ToUpper(s)
	switch {
	case strings.Contains(u, "F32"):
		return 90
	case strings.Contains(u, "BF16"):
		return 85
	case strings.Contains(u, "F16"):
		return 80
	case strings.Contains(u, "Q8"):
		return 70
	case strings.Contains(u, "Q6"):
		return 60
	case strings.Contains(u, "Q5"):
		return 50
	case strings.Contains(u, "Q4"):
		return 40
	case strings.Contains(u, "Q3"):
		return 30
	case strings.Contains(u, "Q2"):
		return 20
	}
	return 10
}

func findAudioCppFileIndex(root string, cs []Component, want string, p AudioCppPackageSpec) int {
	want = filepath.ToSlash(filepath.Clean(filepath.FromSlash(want)))
	cands := []string{want}
	for _, prefix := range []string{filepath.ToSlash(strings.Trim(p.StripPrefix, "/")), filepath.ToSlash(strings.Trim(p.TargetDirectory, "/"))} {
		if prefix != "" && strings.HasPrefix(strings.ToLower(want), strings.ToLower(prefix)+"/") {
			cands = append(cands, want[len(prefix)+1:])
		}
	}
	for i := range cs {
		rel := filepath.ToSlash(cs[i].Rel)
		for _, w := range cands {
			if strings.EqualFold(rel, w) {
				return i
			}
		}
	}
	base := filepath.Base(filepath.FromSlash(want))
	found := -1
	for i := range cs {
		if strings.EqualFold(cs[i].Name, base) {
			if found >= 0 {
				return -1
			}
			found = i
		}
	}
	return found
}

func matchAudioCppSource(root string, cs []Component, info *AudioCppInfo) ([]int, bool, string, bool) {
	if info == nil || info.Spec == nil {
		return nil, false, "", false
	}
	for _, src := range info.Spec.Sources {
		format := strings.ToLower(strings.TrimSpace(src.Format))
		var primary []int
		for i := range cs {
			if format == "gguf" && cs[i].Format == "gguf" {
				primary = append(primary, i)
			}
			if format == "safetensors" && cs[i].Format == "safetensors" {
				primary = append(primary, i)
			}
		}
		if len(primary) == 0 {
			continue
		}

		if format == "gguf" && len(primary) > 1 {
			filtered := primary[:0]
			for _, i := range primary {
				if cs[i].AudioCPP != nil && strings.EqualFold(cs[i].AudioCPP.Family, info.Family) {
					filtered = append(filtered, i)
				}
			}
			if len(filtered) > 0 {
				primary = filtered
			}
		}
		if len(primary) != 1 && format == "gguf" {
			continue
		}
		selected := map[int]bool{}
		for _, i := range primary {
			selected[i] = true
		}
		embeddedNames := map[string]bool{}
		if format == "gguf" {
			for _, n := range cs[primary[0]].GGUF.StringArrays["audiocpp.embedded_files.names"] {
				embeddedNames[strings.ToLower(filepath.ToSlash(n))] = true
			}
		}
		allEmbedded := len(src.Files) > 0
		ok := true
		for _, raw := range src.Files {
			ref := audioCppResourceRef(raw)
			if ref == "" {
				ok = false
				break
			}
			if audioCppRefSatisfiedByGGUF(ref, src.Roots) {
				continue
			}
			path := audioCppRefPath(ref)
			if path == "" {
				continue
			}
			if i := findRelOrBaseIndex(cs, path); i >= 0 {
				selected[i] = true
				allEmbedded = false
				continue
			}
			if embeddedNames[strings.ToLower(filepath.ToSlash(path))] || embeddedNames[strings.ToLower(filepath.Base(filepath.FromSlash(path)))] {
				continue
			}
			ok = false
			break
		}
		if !ok {
			continue
		}
		for _, raw := range src.Tensors {
			ref := audioCppResourceRef(raw)
			if ref == "" {
				ok = false
				break
			}
			if audioCppRefSatisfiedByGGUF(ref, src.Roots) {
				continue
			}
			path := audioCppRefPath(ref)
			if path == "" {
				continue
			}
			i := findRelOrBaseIndex(cs, path)
			if i < 0 {
				ok = false
				break
			}
			selected[i] = true
			if strings.HasSuffix(strings.ToLower(path), ".index.json") {
				if !selectSafetensorsShards(root, cs, i, selected) {
					ok = false
					break
				}
			}
		}
		if !ok {
			continue
		}

		for _, group := range []map[string]json.RawMessage{src.OptionalFiles, src.OptionalTensors} {
			for _, raw := range group {
				ref := audioCppResourceRef(raw)
				path := audioCppRefPath(ref)
				if path != "" {
					if i := findRelOrBaseIndex(cs, path); i >= 0 {
						selected[i] = true
					}
				}
			}
		}
		idxs := make([]int, 0, len(selected))
		for i := range selected {
			idxs = append(idxs, i)
		}
		sort.Ints(idxs)
		return idxs, format == "gguf" && allEmbedded, "source=" + format, true
	}
	return nil, false, "", false
}

func audioCppResourceRef(raw json.RawMessage) string {
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return strings.TrimSpace(s)
	}
	var obj map[string]any
	if json.Unmarshal(raw, &obj) == nil {
		for _, k := range []string{"source", "path", "file"} {
			if v, ok := obj[k].(string); ok {
				return strings.TrimSpace(v)
			}
		}
	}
	return ""
}

func audioCppRefSatisfiedByGGUF(ref string, roots map[string]string) bool {
	parts := strings.SplitN(ref, ":", 2)
	alias := strings.TrimSpace(parts[0])
	if strings.EqualFold(alias, "$gguf") || strings.EqualFold(strings.TrimSpace(roots[alias]), "$gguf") {
		return true
	}
	return len(parts) == 2 && strings.TrimSpace(parts[1]) == "" && strings.EqualFold(strings.TrimSpace(roots[alias]), "$gguf")
}

func audioCppRefPath(ref string) string {
	parts := strings.SplitN(ref, ":", 2)
	if len(parts) == 2 {
		return strings.Trim(strings.TrimSpace(parts[1]), "/\\")
	}
	if strings.HasPrefix(ref, "$") {
		return ""
	}
	return strings.Trim(strings.TrimSpace(ref), "/\\")
}

func findRelOrBaseIndex(cs []Component, path string) int {
	want := filepath.ToSlash(path)
	for i := range cs {
		if strings.EqualFold(filepath.ToSlash(cs[i].Rel), want) {
			return i
		}
	}
	base := filepath.Base(filepath.FromSlash(path))
	found := -1
	for i := range cs {
		if strings.EqualFold(cs[i].Name, base) {
			if found >= 0 {
				return -1
			}
			found = i
		}
	}
	return found
}

func selectSafetensorsShards(root string, cs []Component, index int, selected map[int]bool) bool {
	raw, err := os.ReadFile(cs[index].Path)
	if err != nil {
		return false
	}
	var obj struct {
		WeightMap map[string]string `json:"weight_map"`
	}
	if json.Unmarshal(raw, &obj) != nil || len(obj.WeightMap) == 0 {
		return false
	}
	baseDir := filepath.Dir(filepath.FromSlash(cs[index].Rel))
	for _, rel := range obj.WeightMap {
		want := filepath.ToSlash(filepath.Join(baseDir, filepath.FromSlash(rel)))
		i := findRelOrBaseIndex(cs, want)
		if i < 0 {
			return false
		}
		selected[i] = true
	}
	return true
}

func markAudioCppSelected(an *Analysis, idxs []int, info *AudioCppInfo, source string) {
	primary := -1
	for _, i := range idxs {
		if i < 0 || i >= len(an.Components) {
			continue
		}
		c := &an.Components[i]
		c.Selected = true
		c.Runtime = AudioCppRuntime
		c.RuntimeOwner = AudioCppRuntime
		c.Family = info.Family
		if c.AudioCPP == nil && c.Format == "gguf" {
			c.AudioCPP = info
		}
		if primary < 0 && (c.Format == "gguf" || c.Format == "safetensors" || c.Format == "pytorch" || c.Format == "onnx") {
			primary = i
		}
	}
	if primary < 0 && len(idxs) > 0 {
		primary = idxs[0]
	}
	for _, i := range idxs {
		if i < 0 || i >= len(an.Components) {
			continue
		}
		c := &an.Components[i]
		if i == primary {
			setRole(c, RoleMainModel, 100, source+":primary")
		} else if isProjectorRole(c.Role) {
			c.RoleConfidence = 100
			c.RoleSource = source + ":projector"
		} else {
			setRole(c, RoleAudioComponent, 100, source+":component")
		}
	}
}

func selectLocalAudioSpecFiles(an *Analysis, root string, cand *audioCppSpecCandidate) {
	if cand == nil || cand.specPath == "" {
		return
	}
	for _, p := range []string{cand.specPath, cand.configPath} {
		if p == "" {
			continue
		}
		rel, err := filepath.Rel(root, p)
		if err != nil || strings.HasPrefix(rel, "..") {
			continue
		}
		if i := findRelOrBaseIndex(an.Components, filepath.ToSlash(rel)); i >= 0 {
			c := &an.Components[i]
			c.Selected = true
			c.Runtime = AudioCppRuntime
			c.RuntimeOwner = AudioCppRuntime
			setRole(c, "model-config", 100, "audiocpp:local-spec")
		}
	}
}

func (a *App) validateAudioCppSingle(an *Analysis, path string) {
	if an == nil || len(an.Components) != 1 || an.Components[0].AudioCPP == nil {
		return
	}
	c := an.Components[0]
	info := c.AudioCPP
	an.Runtime = AudioCppRuntime
	an.Family = info.Family
	an.Kind = audioCppKind(info)
	an.SuggestedName = suggestName(c)
	an.Confidence = 99
	root := filepath.Dir(path)
	_, pkgIdxs, pkgOK := matchAudioCppPackage(root, an.Components, info.Spec)
	_, embeddedOnly, detail, srcOK := matchAudioCppSource(root, an.Components, info)
	hasGGUFSource := false
	for _, src := range info.Spec.Sources {
		if strings.EqualFold(strings.TrimSpace(src.Format), "gguf") {
			hasGGUFSource = true
			break
		}
	}
	if hasGGUFSource && !srcOK {
		an.Valid = false
		an.Findings = append(an.Findings, Finding{Error, "AUDIOCPP_SINGLE_RESOURCES", "Самоописываемый audio.cpp GGUF найден, но его обязательные embedded/external sidecars не подтверждены. Если sidecars лежат рядом, выберите каталог в режиме проверки/УМНОМ режиме."})
		return
	}
	if !pkgOK && !srcOK {
		an.Valid = false
		an.Findings = append(an.Findings, Finding{Error, "AUDIOCPP_SINGLE_LAYOUT", "audio.cpp model spec распознан, но одиночный файл не соответствует package/source contract."})
		return
	}
	_ = pkgIdxs
	if srcOK {
		if embeddedOnly {
			an.Findings = append(an.Findings, Finding{Info, "AUDIOCPP_SIDECARS_EMBEDDED", "Обязательные audio.cpp sidecars находятся внутри GGUF."})
		}
		an.Findings = append(an.Findings, Finding{Info, "AUDIOCPP_SOURCE", fmt.Sprintf("audio.cpp source contract подтверждён: %s.", detail)})
	}
	an.Findings = append(an.Findings, Finding{Info, "AUDIOCPP_SINGLE_NO_PACKAGE", "Одиночный audio.cpp GGUF проверен; по правилу .omodel одиночный GGUF не пакетируется и хранится как обычный файл."})
}

func verifyAudioCppReplay(r *OModelReplayReport, pm *format1Manifest, entries map[string]*zip.File, container io.ReaderAt, containerSize int64) {
	if r == nil || pm == nil || pm.KV["runtime"] != AudioCppRuntime {
		return
	}
	payloadSet := map[string]bool{}
	for _, p := range pm.Payloads {
		rel := strings.TrimPrefix(filepath.ToSlash(p.Path), "payload/")
		payloadSet[strings.ToLower(rel)] = true
		payloadSet[strings.ToLower(filepath.Base(filepath.FromSlash(rel)))] = true
	}

	var spec *AudioCppSpec
	var embeddedNames []string
	var specSource string
	for _, p := range pm.Payloads {
		if p.Role != "model" || !strings.HasSuffix(strings.ToLower(p.Name), ".gguf") {
			continue
		}
		z := entries[strings.ToLower(p.Path)]
		if z == nil || z.Method != zip.Store {
			continue
		}
		off, e := z.DataOffset()
		if e != nil {
			continue
		}
		info, e := parseGGUFSeekable(io.NewSectionReader(container, off, int64(z.UncompressedSize64)), z.UncompressedSize64)
		if e != nil {
			r.addFinding(Error, "AUDIOCPP_REPLAY_GGUF", fmt.Sprintf("%s: %v", p.Path, e))
			return
		}
		ac, present, e := audioCppSpecFromGGUF(info)
		if present {
			if e != nil {
				r.addFinding(Error, "AUDIOCPP_REPLAY_SPEC", e.Error())
				return
			}
			spec = ac.Spec
			embeddedNames = append(embeddedNames, ac.EmbeddedSidecars...)
			specSource = "embedded GGUF"
			break
		}
	}

	if spec == nil {
		for _, p := range pm.Payloads {
			rel := strings.ToLower(strings.TrimPrefix(filepath.ToSlash(p.Path), "payload/"))
			if !(strings.HasSuffix(rel, "model_spec.json") || strings.Contains(rel, "model_specs/") && strings.HasSuffix(rel, ".json")) {
				continue
			}
			z := entries[strings.ToLower(p.Path)]
			if z == nil || z.UncompressedSize64 > 4<<20 {
				continue
			}
			rd, e := z.Open()
			if e != nil {
				continue
			}
			raw, e := io.ReadAll(rd)
			_ = rd.Close()
			if e != nil {
				continue
			}
			candidate, e := parseAudioCppSpec(raw, p.Path)
			if e == nil {
				spec = candidate
				specSource = p.Path
				break
			}
		}
	}
	if spec == nil {
		r.addFinding(Error, "AUDIOCPP_REPLAY_NO_SPEC", "runtime=audio.cpp, но в пакете не найден доказуемый audio.cpp model spec (embedded GGUF или model_spec/model_specs JSON).")
		return
	}
	if !strings.EqualFold(strings.TrimSpace(pm.KV["family"]), strings.TrimSpace(spec.Family)) {
		r.addFinding(Error, "AUDIOCPP_REPLAY_FAMILY", fmt.Sprintf("manifest family=%q не совпадает с audio.cpp spec family=%q", pm.KV["family"], spec.Family))
		return
	}
	if !audioCppReplayLayoutValid(spec, payloadSet, embeddedNames) {
		r.addFinding(Error, "AUDIOCPP_REPLAY_LAYOUT", "payload не соответствует package/source contract audio.cpp model spec либо отсутствуют обязательные sidecars/components.")
		return
	}
	r.addFinding(Info, "AUDIOCPP_REPLAY", fmt.Sprintf("audio.cpp package contract подтверждён повторно: family=%s, spec=%s, baseline=%s.", spec.Family, specSource, AudioCppValidatedRelease))
}

func audioCppReplayLayoutValid(spec *AudioCppSpec, payloadSet map[string]bool, embedded []string) bool {
	if spec == nil {
		return false
	}
	embed := map[string]bool{}
	for _, n := range embedded {
		n = strings.ToLower(filepath.ToSlash(n))
		embed[n] = true
		embed[strings.ToLower(filepath.Base(filepath.FromSlash(n)))] = true
	}

	for _, p := range spec.Packages {
		if len(p.Files) == 0 {
			continue
		}
		ok := true
		for _, f := range p.Files {
			f = filepath.ToSlash(f)
			candidates := []string{strings.ToLower(f), strings.ToLower(filepath.Base(filepath.FromSlash(f)))}
			for _, prefix := range []string{p.StripPrefix, p.TargetDirectory} {
				prefix = strings.Trim(filepath.ToSlash(prefix), "/")
				if prefix != "" && strings.HasPrefix(strings.ToLower(f), strings.ToLower(prefix)+"/") {
					candidates = append(candidates, strings.ToLower(f[len(prefix)+1:]))
				}
			}
			found := false
			for _, c := range candidates {
				if payloadSet[c] {
					found = true
					break
				}
			}
			if !found {
				ok = false
				break
			}
		}
		if ok {
			return true
		}
	}

	for _, src := range spec.Sources {
		format := strings.ToLower(strings.TrimSpace(src.Format))
		if format != "gguf" && format != "safetensors" {
			continue
		}
		ok := true
		for _, group := range []map[string]json.RawMessage{src.Files, src.Tensors} {
			for _, raw := range group {
				ref := audioCppResourceRef(raw)
				if ref == "" {
					ok = false
					break
				}
				if format == "gguf" && audioCppRefSatisfiedByGGUF(ref, src.Roots) {
					continue
				}
				path := audioCppRefPath(ref)
				if path == "" {
					continue
				}
				k := strings.ToLower(filepath.ToSlash(path))
				b := strings.ToLower(filepath.Base(filepath.FromSlash(path)))
				if !payloadSet[k] && !payloadSet[b] && !embed[k] && !embed[b] {
					ok = false
					break
				}
			}
			if !ok {
				break
			}
		}
		if ok {
			return true
		}
	}
	return false
}
