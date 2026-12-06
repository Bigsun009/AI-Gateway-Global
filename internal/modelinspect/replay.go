// Extracted from OmniLoom OModel Builder 9.3.6 AI; see UPSTREAM.md.
package modelinspect

import (
	"archive/zip"
	"context"
	"fmt"
	"io"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"
)

type ReplayVerdict string

const (
	ReplayIntact   ReplayVerdict = "intact"
	ReplayModified ReplayVerdict = "modified"
)

type ReplayPayload struct {
	Index           int
	Name            string
	Path            string
	Role            string
	Variant         string
	Size            int64
	ExpectedHash    string
	ActualHash      string
	HashOK          bool
	CRCOK           bool
	Architecture    string `json:"architecture,omitempty"`
	IntegratedMTP   bool   `json:"integrated_mtp,omitempty"`
	SpeculativeType string `json:"speculative_type,omitempty"`
	IdentifiedRole  string `json:"identified_role,omitempty"`
	VisionEvidence  bool   `json:"vision_evidence,omitempty"`
	AudioEvidence   bool   `json:"audio_evidence,omitempty"`
}

type OModelReplayReport struct {
	Path                 string
	PackageID            string
	Family               string
	Runtime              string
	PrimaryVariant       string
	ContainerSHA256      string
	Verdict              ReplayVerdict
	Payloads             []ReplayPayload
	Findings             []Finding
	StructuralStatus     string
	PackageIntegrity     string
	RuntimeCandidate     string
	RuntimeQualification string
	TrustedProvenance    string
}

type format1Manifest struct {
	KV       map[string]string
	Payloads []format1Payload
}

type format1Payload struct {
	Index   int
	Name    string
	Role    string
	Variant string
	Path    string
	Size    int64
	SHA256  string
}

var manifestKeyRE = regexp.MustCompile(`^[a-z0-9._]+$`)

var manifestTokenRE = regexp.MustCompile(`^[a-z0-9._-]{1,64}$`)

var sha256LowerRE = regexp.MustCompile(`^[0-9a-f]{64}$`)

var payloadKeyRE = regexp.MustCompile(`^payload\.([0-9]+)\.([a-z0-9_]+)$`)

var format1HeaderKeys = map[string]bool{
	"omodel.version":    true,
	"container":         true,
	"package.id":        true,
	"family":            true,
	"runtime":           true,
	"primary.variant":   true,
	"payload.count":     true,
	"hash":              true,
	"compression":       true,
	"manifest.encoding": true,
	"manifest.newline":  true,
}

var format1PayloadFields = map[string]bool{
	"name":                     true,
	"role":                     true,
	"variant":                  true,
	"path":                     true,
	"size":                     true,
	"sha256":                   true,
	"source":                   true,
	"remote_id":                true,
	"remote_last_modified_utc": true,
	"repo_commit":              true,
}

func (a *App) ReplayOModel(path string) (*OModelReplayReport, error) {
	return a.ReplayOModelContext(context.Background(), path)
}

func (a *App) ReplayOModelContext(ctx context.Context, path string) (*OModelReplayReport, error) {
	if e := ctx.Err(); e != nil {
		return nil, e
	}
	r := &OModelReplayReport{
		Path: path, Verdict: ReplayModified,
		StructuralStatus: "invalid", PackageIntegrity: "not_checked",
		RuntimeQualification: "not_tested", TrustedProvenance: "not_established",
	}
	a.setHealth("replay", "Проверка .omodel", path, "replay started")

	container, opened, err := openPinnedRead(path)
	if err != nil {
		return nil, err
	}
	defer container.Close()
	if opened.Size <= 0 {
		return nil, fmt.Errorf(".omodel пуст")
	}

	zr, reader, directoryStart, err := packageZIP(ctx, container, opened.Size)
	if err != nil {
		return nil, err
	}
	rawReader := &replayReader{ctx: ctx, src: container, suffix: reader.suffix, start: reader.start, verifySnapshot: true}
	rawReader.report = a.byteProgress("container_initial", opened.Size)
	initialHash, err := hashReaderAt(rawReader, opened.Size)
	if err != nil {
		return nil, fmt.Errorf("не удалось вычислить SHA-256 открытого контейнера: %w", err)
	}
	r.ContainerSHA256 = initialHash
	rawReader.verifySnapshot = false
	rawReader.suffix = nil
	if replayAfterOpenHook != nil {
		replayAfterOpenHook(path)
	}
	finalizePinned := func() error {
		post, e := container.Stat()
		if e != nil {
			return fmt.Errorf("не удалось повторно проверить открытый контейнер: %w", e)
		}
		if !sameOpenedObject(opened.Info, post) {
			r.addFinding(Error, "REPLAY_SOURCE_MODIFIED", "Открытый .omodel изменился во время проверки; положительный вердикт запрещён.")
		}
		if e := reader.check(); e != nil {
			return e
		}
		rawReader.report = a.byteProgress("container_final", opened.Size)
		finalHash, e := hashReaderAt(rawReader, opened.Size)
		if e != nil {
			return fmt.Errorf("не удалось повторно вычислить SHA-256 открытого контейнера: %w", e)
		}
		if finalHash != initialHash {
			r.addFinding(Error, "REPLAY_SOURCE_MODIFIED", "Содержимое открытого .omodel изменилось во время проверки; container SHA-256 не совпал.")
		}
		if hasIntegrityErrors(r.Findings) {
			r.PackageIntegrity = "modified"
		} else if r.PackageIntegrity == "not_checked" {
			r.PackageIntegrity = "intact"
		}
		return nil
	}

	entries := map[string]*zip.File{}
	var dataRanges [][2]int64
	manifestCount := 0
	for _, z := range zr.File {
		folded := strings.ToLower(z.Name)
		if _, ok := entries[folded]; ok {
			r.addFinding(Error, "ZIP_DUPLICATE", "Повтор ZIP entry без учёта регистра: "+z.Name)
			continue
		}
		entries[folded] = z
		if z.Method != zip.Store {
			r.addFinding(Error, "ZIP_COMPRESSION", fmt.Sprintf("%s: method=%d; разрешён только STORE (0)", z.Name, z.Method))
		}
		if z.CompressedSize64 != z.UncompressedSize64 {
			r.addFinding(Error, "ZIP_STORE_SIZE", fmt.Sprintf("%s: compressed_size != uncompressed_size", z.Name))
		}
		if z.Flags&((1<<0)|(1<<5)|(1<<6)) != 0 {
			r.addFinding(Error, "ZIP_FLAGS", fmt.Sprintf("%s: запрещённые flags 0x%04x", z.Name, z.Flags))
		}
		if strings.HasSuffix(z.Name, "/") || z.FileInfo().IsDir() {
			r.addFinding(Error, "ZIP_DIRECTORY_ENTRY", "Записи-папки запрещены: "+z.Name)
		}
		if z.Name == "manifest.omf" {
			manifestCount++
		} else if err := validatePayloadPath(z.Name); err != nil {
			r.addFinding(Error, "ZIP_PATH", err.Error())
		}
		if off, e := z.DataOffset(); e == nil {
			end := off + int64(z.CompressedSize64)
			if off < 0 || z.CompressedSize64 > uint64(opened.Size) || end < off || end > directoryStart {
				r.addFinding(Error, "ZIP_RANGE", fmt.Sprintf("%s: data range выходит за файл", z.Name))
			} else {
				dataRanges = append(dataRanges, [2]int64{off, end})
				if strings.HasPrefix(z.Name, "payload/") && off%int64(format1PayloadAlignment) != 0 {
					r.addFinding(Warning, "PAYLOAD_UNALIGNED", fmt.Sprintf("%s: DataOffset=%d не кратен 65536; пакет читаем, но прямой mmap этого payload без дополнительного отображения/копии не гарантирован", z.Name, off))
				}
			}
		} else {
			r.addFinding(Error, "ZIP_OFFSET", fmt.Sprintf("%s: DataOffset: %v", z.Name, e))
		}
	}
	if manifestCount != 1 {
		r.addFinding(Error, "MANIFEST_COUNT", fmt.Sprintf("manifest.omf должен быть ровно один, найдено %d", manifestCount))
	}
	sort.Slice(dataRanges, func(i, j int) bool { return dataRanges[i][0] < dataRanges[j][0] })
	for i := 1; i < len(dataRanges); i++ {
		if dataRanges[i][0] < dataRanges[i-1][1] {
			r.addFinding(Error, "ZIP_OVERLAP", "Данные ZIP entries перекрываются")
			break
		}
	}

	// Never open/decompress a structurally rejected entry.
	if hasIntegrityErrors(r.Findings) {
		if e := finalizePinned(); e != nil {
			return nil, e
		}
		return r, nil
	}
	mz := entries["manifest.omf"]
	if mz == nil {
		r.addFinding(Error, "MANIFEST_MISSING", "Нет manifest.omf")
		if e := finalizePinned(); e != nil {
			return nil, e
		}
		return r, nil
	}
	if mz.UncompressedSize64 > 1<<20 {
		r.addFinding(Error, "MANIFEST_SIZE", "manifest.omf превышает 1 МиБ")
		if e := finalizePinned(); e != nil {
			return nil, e
		}
		return r, nil
	}
	mr, err := mz.Open()
	if err != nil {
		return nil, err
	}
	raw, err := io.ReadAll(io.LimitReader(mr, (1<<20)+1))
	closeErr := mr.Close()
	if err != nil {
		return nil, err
	}
	if closeErr != nil {
		return nil, closeErr
	}
	pm, err := parseFormat1Manifest(raw)
	if err != nil {
		r.addFinding(Error, "MANIFEST_INVALID", err.Error())
		if e := finalizePinned(); e != nil {
			return nil, e
		}
		return r, nil
	}

	r.PackageID = pm.KV["package.id"]
	r.Family = pm.KV["family"]
	r.Runtime = pm.KV["runtime"]
	r.RuntimeCandidate = r.Runtime
	r.PrimaryVariant = pm.KV["primary.variant"]

	expectedEntries := len(pm.Payloads) + 1
	if len(zr.File) != expectedEntries {
		r.addFinding(Error, "ZIP_EXTRA_ENTRY", fmt.Sprintf("ZIP entries=%d, по manifest должно быть %d", len(zr.File), expectedEntries))
	}

	totalPayload := int64(0)
	for _, p := range pm.Payloads {
		if p.Size > opened.Size-totalPayload {
			r.addFinding(Error, "PAYLOAD_SIZE", "Суммарный размер payload превышает размер контейнера")
			if e := finalizePinned(); e != nil {
				return nil, e
			}
			return r, nil
		}
		totalPayload += p.Size
	}
	prog := NewProgress(a, totalPayload)
	reader.limited = false
	hashBuffer := make([]byte, 8<<20) // reused for all payloads
	for _, p := range pm.Payloads {
		rp := ReplayPayload{Index: p.Index, Name: p.Name, Path: p.Path, Role: p.Role, Variant: p.Variant, Size: p.Size, ExpectedHash: p.SHA256}
		z := entries[strings.ToLower(p.Path)]
		if z == nil {
			r.addFinding(Error, "PAYLOAD_MISSING", p.Path+": entry отсутствует")
			r.Payloads = append(r.Payloads, rp)
			continue
		}
		if z.Name != p.Path {
			r.addFinding(Error, "PAYLOAD_PATH_CASE", fmt.Sprintf("payload.%d.path=%q, ZIP entry=%q", p.Index, p.Path, z.Name))
		}
		if int64(z.UncompressedSize64) != p.Size {
			r.addFinding(Error, "PAYLOAD_SIZE", fmt.Sprintf("%s: manifest=%d ZIP=%d", p.Path, p.Size, z.UncompressedSize64))
			r.Payloads = append(r.Payloads, rp)
			continue
		}
		rr, e := z.Open()
		if e != nil {
			r.addFinding(Error, "PAYLOAD_OPEN", fmt.Sprintf("%s: %v", p.Path, e))
			r.Payloads = append(r.Payloads, rp)
			continue
		}
		got, readErr := hashReader(rr, prog, "Проверка пакета: "+p.Name, hashBuffer)
		closeErr := rr.Close()
		if e := reader.check(); e != nil {
			return nil, e
		}
		if readErr != nil || closeErr != nil {
			if readErr == nil {
				readErr = closeErr
			}
			r.addFinding(Error, "PAYLOAD_CRC", fmt.Sprintf("%s: %v", p.Path, readErr))
		} else {
			rp.CRCOK = true
			rp.ActualHash = got
			rp.HashOK = got == p.SHA256
			if !rp.HashOK {
				r.addFinding(Error, "PAYLOAD_SHA256", fmt.Sprintf("%s: manifest=%s actual=%s", p.Path, p.SHA256, got))
			}
		}
		r.Payloads = append(r.Payloads, rp)
	}
	if prog.active {
		prog.Complete("Проверка .omodel завершена")
	}

	if hasIntegrityErrors(r.Findings) {
		if e := finalizePinned(); e != nil {
			return nil, e
		}
		return r, nil
	}
	reader.limited = true // aggregate semantic metadata reads, never weight hashes
	verifyAudioCppReplay(r, pm, entries, reader, opened.Size)
	verifyMossTTSCPPReplay(r, pm, entries, reader, opened.Size)
	verifyNeMoSpeechCPPReplay(r, pm, entries, reader, opened.Size)
	verifyMiniCPMV47Replay(r, pm, entries, reader, opened.Size)
	verifyMiMoV26Replay(r, pm, entries, reader, opened.Size)
	verifyPaddleOCRVL16Replay(r, pm, entries, reader, opened.Size)
	verifyONNXASRReplay(r, pm, entries, reader, opened.Size)
	verifySeedVRReplay(r, pm, entries, reader, opened.Size)
	if e := finalizePinned(); e != nil {
		return nil, e
	}
	if hasIntegrityErrors(r.Findings) {
		r.PackageIntegrity = "modified"
	} else {
		r.PackageIntegrity = "intact"
	}
	if !hasErrors(r.Findings) {
		r.Verdict = ReplayIntact
		r.StructuralStatus = "identified"
	} else {
		r.StructuralStatus = "invalid"
	}
	a.setHealth("replay", "Проверка .omodel завершена", path, "replay completed")
	return r, nil
}

// ReplayOModelWithExpectedSHA performs the normal pinned Replay and, when an
// external expected container SHA-256 is supplied, records provenance against
// that independent trust root. Package integrity and trusted provenance remain
// separate verdicts by design.
func (a *App) ReplayOModelWithExpectedSHA(path, expectedSHA256 string) (*OModelReplayReport, error) {
	return a.ReplayOModelWithExpectedSHAContext(context.Background(), path, expectedSHA256)
}

func (a *App) ReplayOModelWithExpectedSHAContext(ctx context.Context, path, expectedSHA256 string) (*OModelReplayReport, error) {
	expected := strings.ToLower(strings.TrimSpace(expectedSHA256))
	if expected != "" && !sha256LowerRE.MatchString(expected) {
		return nil, fmt.Errorf("expected SHA-256 должен содержать ровно 64 hex-символа")
	}
	r, err := a.ReplayOModelContext(ctx, path)
	if err != nil {
		return nil, err
	}
	if expected == "" {
		return r, nil
	}
	if !sha256LowerRE.MatchString(expected) {
		return nil, fmt.Errorf("expected SHA-256 должен содержать ровно 64 hex-символа")
	}
	if strings.EqualFold(expected, r.ContainerSHA256) {
		r.TrustedProvenance = "verified"
		r.addFinding(Info, "TRUSTED_PROVENANCE_VERIFIED", "Полный SHA-256 контейнера совпал с явно заданным внешним expected SHA-256.")
	} else {
		r.TrustedProvenance = "failed"
		r.addFinding(Warning, "TRUSTED_PROVENANCE_MISMATCH", "Полный SHA-256 контейнера не совпал с явно заданным внешним expected SHA-256; это не меняет отдельно вычисленную целостность ZIP/manifest/payload.")
	}
	return r, nil
}

var replayAfterOpenHook func(string)

func parseFormat1Manifest(raw []byte) (*format1Manifest, error) {
	if len(raw) == 0 {
		return nil, fmt.Errorf("manifest.omf пуст")
	}
	if len(raw) > 1<<20 {
		return nil, fmt.Errorf("manifest.omf превышает 1 МиБ")
	}
	if !utf8.Valid(raw) {
		return nil, fmt.Errorf("manifest.omf не UTF-8")
	}
	if len(raw) >= 3 && raw[0] == 0xef && raw[1] == 0xbb && raw[2] == 0xbf {
		return nil, fmt.Errorf("manifest.omf содержит UTF-8 BOM")
	}
	text := string(raw)
	if strings.ContainsRune(text, '\r') || strings.ContainsRune(text, '\x00') {
		return nil, fmt.Errorf("manifest.omf содержит CR/NUL; разрешён только LF")
	}
	if !strings.HasSuffix(text, "\n") {
		return nil, fmt.Errorf("последняя строка manifest.omf должна заканчиваться LF")
	}

	kv := map[string]string{}
	rawLines := strings.Split(text, "\n")
	for n, line := range rawLines[:len(rawLines)-1] {
		if line == "" {
			return nil, fmt.Errorf("пустая строка в manifest.omf: %d", n+1)
		}
		eq := strings.IndexByte(line, '=')
		if eq <= 0 {
			return nil, fmt.Errorf("строка %d не содержит корректный key=value", n+1)
		}
		key := line[:eq]
		if !manifestKeyRE.MatchString(key) {
			return nil, fmt.Errorf("недопустимый ключ %q", key)
		}
		if _, exists := kv[key]; exists {
			return nil, fmt.Errorf("повтор ключа %q", key)
		}
		value, err := unescapeManifestValue(line[eq+1:])
		if err != nil {
			return nil, fmt.Errorf("%s: %w", key, err)
		}
		if !format1HeaderKeys[key] {
			m := payloadKeyRE.FindStringSubmatch(key)
			if m == nil || !format1PayloadFields[m[2]] {
				return nil, fmt.Errorf("неизвестный ключ формата 1: %s", key)
			}
		}
		kv[key] = value
	}

	requiredHeader := map[string]string{
		"omodel.version":    "1",
		"container":         "zip64-store",
		"hash":              "sha256",
		"compression":       "store",
		"manifest.encoding": "utf-8",
	}
	for key, want := range requiredHeader {
		got, ok := kv[key]
		if !ok {
			return nil, fmt.Errorf("нет обязательного ключа %s", key)
		}
		if got != want {
			return nil, fmt.Errorf("%s=%q, ожидалось %q", key, got, want)
		}
	}
	if v, ok := kv["manifest.newline"]; ok && v != "lf" {
		return nil, fmt.Errorf("manifest.newline=%q, ожидалось lf", v)
	}
	pkg := kv["package.id"]
	if !manifestTokenRE.MatchString(pkg) {
		return nil, fmt.Errorf("package.id недопустим: %q", pkg)
	}
	if strings.TrimSpace(kv["family"]) == "" {
		return nil, fmt.Errorf("family пуст")
	}
	runtime := kv["runtime"]
	if !omodelAllowedRuntimes[runtime] {
		return nil, fmt.Errorf("runtime=%q не поддерживается форматом 1", runtime)
	}
	if strings.TrimSpace(kv["primary.variant"]) == "" {
		return nil, fmt.Errorf("primary.variant пуст")
	}

	count, err := parseCanonicalUint(kv["payload.count"], 1, 1024)
	if err != nil {
		return nil, fmt.Errorf("payload.count: %w", err)
	}
	pm := &format1Manifest{KV: kv, Payloads: make([]format1Payload, 0, count)}
	seenPaths := map[string]bool{}
	requiredPayload := []string{"name", "role", "variant", "path", "size", "sha256"}
	for i := 0; i < count; i++ {
		prefix := fmt.Sprintf("payload.%d.", i)
		for _, field := range requiredPayload {
			if _, ok := kv[prefix+field]; !ok {
				return nil, fmt.Errorf("нет обязательного ключа %s%s", prefix, field)
			}
		}
		name := kv[prefix+"name"]
		if name == "" {
			return nil, fmt.Errorf("%sname пуст", prefix)
		}
		role := kv[prefix+"role"]
		variant := kv[prefix+"variant"]
		if !manifestTokenRE.MatchString(role) {
			return nil, fmt.Errorf("%srole недопустим: %q", prefix, role)
		}
		if !manifestTokenRE.MatchString(variant) {
			return nil, fmt.Errorf("%svariant недопустим: %q", prefix, variant)
		}
		path := kv[prefix+"path"]
		if err := validatePayloadPath(path); err != nil {
			return nil, fmt.Errorf("%spath: %w", prefix, err)
		}
		folded := strings.ToLower(path)
		if seenPaths[folded] {
			return nil, fmt.Errorf("payload path повторён без учёта регистра: %s", path)
		}
		seenPaths[folded] = true
		size, err := parseCanonicalInt64(kv[prefix+"size"])
		if err != nil {
			return nil, fmt.Errorf("%ssize: %w", prefix, err)
		}
		sh := kv[prefix+"sha256"]
		if !sha256LowerRE.MatchString(sh) {
			return nil, fmt.Errorf("%ssha256 должен быть 64 lowercase hex", prefix)
		}
		pm.Payloads = append(pm.Payloads, format1Payload{Index: i, Name: name, Role: role, Variant: variant, Path: path, Size: size, SHA256: sh})
	}

	for key := range kv {
		m := payloadKeyRE.FindStringSubmatch(key)
		if m == nil {
			continue
		}
		idxText := m[1]
		if len(idxText) > 1 && idxText[0] == '0' {
			return nil, fmt.Errorf("payload index с ведущим нулём: %s", key)
		}
		idx, err := strconv.Atoi(idxText)
		if err != nil || idx < 0 || idx >= count {
			return nil, fmt.Errorf("payload index вне payload.count: %s", key)
		}
	}
	return pm, nil
}

func unescapeManifestValue(s string) (string, error) {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] != '\\' {
			b.WriteByte(s[i])
			continue
		}
		if i+1 >= len(s) {
			return "", fmt.Errorf("незавершённый escape")
		}
		i++
		switch s[i] {
		case '\\':
			b.WriteByte('\\')
		case 'r':
			b.WriteByte('\r')
		case 'n':
			b.WriteByte('\n')
		case '=':
			b.WriteByte('=')
		default:
			return "", fmt.Errorf("неизвестный escape \\%c", s[i])
		}
	}
	return b.String(), nil
}

func parseCanonicalUint(s string, min, max int) (int, error) {
	if s == "" || strings.HasPrefix(s, "+") || (len(s) > 1 && s[0] == '0') {
		return 0, fmt.Errorf("неканоническое десятичное число %q", s)
	}
	for _, r := range s {
		if r < '0' || r > '9' {
			return 0, fmt.Errorf("не десятичное число %q", s)
		}
	}
	n64, err := strconv.ParseInt(s, 10, 32)
	if err != nil || n64 < int64(min) || n64 > int64(max) {
		return 0, fmt.Errorf("число %q вне диапазона %d..%d", s, min, max)
	}
	return int(n64), nil
}

func parseCanonicalInt64(s string) (int64, error) {
	if s == "" || strings.HasPrefix(s, "+") || strings.HasPrefix(s, "-") || (len(s) > 1 && s[0] == '0') {
		return 0, fmt.Errorf("неканоническое неотрицательное число %q", s)
	}
	for _, r := range s {
		if r < '0' || r > '9' {
			return 0, fmt.Errorf("не десятичное число %q", s)
		}
	}
	n, err := strconv.ParseInt(s, 10, 64)
	if err != nil || n < 0 {
		return 0, fmt.Errorf("неверное число %q", s)
	}
	return n, nil
}

func hashWholeFile(path string) (string, error) {
	f, opened, err := openPinnedRead(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	return hashReaderAt(f, opened.Size)
}

func hasErrors(fs []Finding) bool {
	for _, f := range fs {
		if f.Severity == Error {
			return true
		}
	}
	return false
}

func hasIntegrityErrors(fs []Finding) bool {
	for _, f := range fs {
		if f.Severity != Error {
			continue
		}
		code := f.Code
		if strings.HasPrefix(code, "ZIP_") || strings.HasPrefix(code, "MANIFEST_") || strings.HasPrefix(code, "PAYLOAD_") ||
			code == "REPLAY_SOURCE_MODIFIED" || code == "CONTAINER_SHA256" {
			return true
		}
	}
	return false
}

func (r *OModelReplayReport) addFinding(sev Severity, code, msg string) {
	r.Findings = append(r.Findings, Finding{Severity: sev, Code: code, Message: msg})
}
