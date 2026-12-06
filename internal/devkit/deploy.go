package devkit

import (
	"aigateway/internal/thirdparty/zstd"
	"archive/zip"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

const DistributionName = "AI-DevKit-0.6.0-Full.zip"
const maxDistributionBytes uint64 = 16 << 30
const maxDistributionEntries = 100000
const zipZstandard uint16 = 93

// DeployAdjacent is an explicit operator-authorized local installation. It
// never overwrites an installed plugin or executes anything from the archive.
// A separately obtained SHA-256 binds this exact distribution to the request.
func DeployAdjacent(ctx context.Context, parent, expected string, progress func(string)) error {
	if !digest(expected) {
		return fmt.Errorf("требуется SHA-256 дистрибутива")
	}
	if e := dir(parent); e != nil {
		return e
	}
	for _, name := range []string{"DevKit", "AI DevKit", "devkit"} {
		if _, e := os.Lstat(filepath.Join(parent, name)); e == nil {
			return fmt.Errorf("DevKit уже существует; используйте отдельную установку")
		} else if !os.IsNotExist(e) {
			return e
		}
	}
	lock := filepath.Join(parent, ".devkit-deploy.lock")
	if e := os.Mkdir(lock, 0700); e != nil {
		return fmt.Errorf("развёртывание занято или требует восстановления: %w", e)
	}
	defer os.Remove(lock)
	fpath := filepath.Join(parent, DistributionName)
	if e := regular(fpath); e != nil {
		return e
	}
	f, e := os.Open(fpath)
	if e != nil {
		return e
	}
	defer f.Close()
	st, e := f.Stat()
	if e != nil {
		return e
	}
	if st.Size() <= 0 || uint64(st.Size()) > maxDistributionBytes {
		return fmt.Errorf("неверный размер дистрибутива")
	}
	emit := func(s string) {
		if progress != nil {
			progress(s)
		}
	}
	emit("Проверка SHA-256 дистрибутива")
	h := sha256.New()
	buf := make([]byte, 1<<20)
	if _, e = copyDeploy(ctx, h, f, buf, uint64(st.Size())); e != nil {
		return e
	}
	if fmt.Sprintf("%x", h.Sum(nil)) != expected {
		return fmt.Errorf("SHA-256 дистрибутива не совпадает")
	}
	zr, e := zip.NewReader(f, st.Size())
	if e != nil {
		return e
	}
	// Deployment reads and closes one entry at a time. Reuse its history
	// buffer across the Zstandard entries of this archive.
	decoder := zstd.NewReader(nil)
	zr.RegisterDecompressor(zipZstandard, func(r io.Reader) io.ReadCloser {
		decoder.Reset(r)
		return io.NopCloser(decoder)
	})
	if len(zr.File) == 0 || len(zr.File) > maxDistributionEntries {
		return fmt.Errorf("лимит числа записей")
	}
	var total uint64
	seen := map[string]bool{}
	for _, z := range zr.File {
		n := strings.TrimSuffix(z.Name, "/")
		if n != "DevKit" && !strings.HasPrefix(n, "DevKit/") {
			return fmt.Errorf("неверный корень ZIP")
		}
		if !deploymentPath(n) {
			return fmt.Errorf("небезопасный путь %q", n)
		}
		k := strings.ToLower(n)
		if seen[k] {
			return fmt.Errorf("повтор пути %q", n)
		}
		seen[k] = true
		if z.FileInfo().IsDir() {
			continue
		}
		if !z.Mode().IsRegular() {
			return fmt.Errorf("запись ZIP не является обычным файлом: %q", n)
		}
		switch z.Method {
		case zip.Store, zip.Deflate, zipZstandard:
		default:
			return fmt.Errorf("метод сжатия ZIP %d не поддерживается: %q", z.Method, n)
		}
		if z.UncompressedSize64 > maxDistributionBytes-total {
			return fmt.Errorf("лимит развёрнутого объёма")
		}
		total += z.UncompressedSize64
	}
	free, e := deploymentFree(parent)
	if e != nil {
		return e
	}
	if free < total+64<<20 {
		return fmt.Errorf("недостаточно свободного места")
	}
	stage, e := os.MkdirTemp(parent, ".devkit-stage-")
	if e != nil {
		return e
	}
	defer os.RemoveAll(stage)
	root := filepath.Join(stage, "DevKit")
	if e = os.Mkdir(root, 0700); e != nil {
		return e
	}
	var oldLauncherSHA string
	for i, z := range zr.File {
		if e = ctx.Err(); e != nil {
			return e
		}
		n := strings.TrimSuffix(z.Name, "/")
		if n == "DevKit" {
			continue
		}
		if strings.EqualFold(n, "DevKit/AI DevKit.exe") || strings.EqualFold(n, "DevKit/AI-DevKit.exe") {
			// Legacy distributions bind this member to the aggregate manifest.
			// Verify it directly from the archive and omit it from the install.
			if oldLauncherSHA != "" || z.FileInfo().IsDir() || z.UncompressedSize64 > 64<<20 {
				return fmt.Errorf("некорректная запись прежнего AI DevKit.exe")
			}
			launcher, err := z.Open()
			if err != nil {
				return err
			}
			h.Reset()
			nRead, err := copyDeploy(ctx, h, launcher, buf, z.UncompressedSize64)
			closeErr := launcher.Close()
			if err != nil {
				return err
			}
			if closeErr != nil || nRead != z.UncompressedSize64 {
				return fmt.Errorf("прежний AI DevKit.exe не прошёл проверку ZIP")
			}
			oldLauncherSHA = fmt.Sprintf("%x", h.Sum(nil))
			continue
		}
		p := filepath.Join(stage, filepath.FromSlash(n))
		if z.FileInfo().IsDir() {
			if e = os.MkdirAll(p, 0700); e != nil {
				return e
			}
			continue
		}
		if e = os.MkdirAll(filepath.Dir(p), 0700); e != nil {
			return e
		}
		r, er := z.Open()
		if er != nil {
			return fmt.Errorf("открытие записи %q: %w", n, er)
		}
		out, er := os.OpenFile(p, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
		if er != nil {
			r.Close()
			return er
		}
		count, er := copyDeploy(ctx, out, r, buf, z.UncompressedSize64)
		ce := out.Close()
		re := r.Close()
		if er != nil {
			return fmt.Errorf("чтение записи %q: %w", n, er)
		}
		if ce != nil {
			return ce
		}
		if re != nil {
			return re
		}
		if count != z.UncompressedSize64 {
			return fmt.Errorf("размер файла не совпадает")
		}
		if i%500 == 0 || i == len(zr.File)-1 {
			emit(fmt.Sprintf("Распаковка: %d / %d", i+1, len(zr.File)))
		}
	}
	// Verify actual component manifests before publishing the installation.
	b, e := read(filepath.Join(root, "DevKit.json"), 1<<20)
	if e != nil {
		return e
	}
	var m struct {
		Schema           int    `json:"schema"`
		PluginID         string `json:"plugin_id"`
		Version          string `json:"devkit_version"`
		Platform         string `json:"platform"`
		ExecutableSHA256 string `json:"executable_sha256"`
		Active           int    `json:"active_package_count"`
	}
	if e = json.Unmarshal(b, &m); e != nil {
		return e
	}
	if m.Schema != 1 || m.PluginID != "ai-devkit" || m.Version != Version || m.Platform != "windows-amd64" || m.Active < 1 || m.Active > maxComponents {
		return fmt.Errorf("неверное описание DevKit")
	}
	if oldLauncherSHA != m.ExecutableSHA256 {
		return fmt.Errorf("прежний AI DevKit.exe или его SHA-256 не совпадает с манифестом")
	}
	if e = regular(filepath.Join(root, "DevKit.txt")); e != nil {
		return e
	}
	r, e := Versions(ctx, root)
	if e != nil {
		return e
	}
	active := 0
	for _, v := range r.Versions {
		if v.State != "declared_present_unverified" || v.Representation != "directory" {
			return fmt.Errorf("недействительный компонент %s %s", v.ID, v.Version)
		}
		emit("Проверка: " + v.ID + " " + v.Version)
		if _, e = Verify(ctx, root, v.ID, v.Version); e != nil {
			return e
		}
		if v.Active {
			active++
		}
	}
	if active != m.Active || len(r.Diagnostics) != 0 {
		return fmt.Errorf("состав DevKit не совпадает")
	}
	if e = ctx.Err(); e != nil {
		return e
	}
	target := filepath.Join(parent, "DevKit")
	if _, e = os.Lstat(target); !os.IsNotExist(e) {
		return fmt.Errorf("целевой каталог уже существует или недоступен")
	}
	if e = os.Rename(root, target); e != nil {
		return e
	}
	emit("DevKit развёрнут; исходный архив сохранён")
	return nil
}

func deploymentPath(n string) bool {
	if !safeRel(n) || strings.ContainsAny(n, "<>\"|?*") {
		return false
	}
	for _, s := range strings.Split(n, "/") {
		if strings.HasSuffix(s, ".") || strings.HasSuffix(s, " ") {
			return false
		}
		for _, r := range s {
			if r < 32 {
				return false
			}
		}
		b := strings.ToUpper(strings.SplitN(s, ".", 2)[0])
		switch b {
		case "CON", "PRN", "AUX", "NUL", "CONIN$", "CONOUT$":
			return false
		}
		if strings.HasPrefix(b, "COM") || strings.HasPrefix(b, "LPT") {
			if len(b) == 4 && b[3] >= '0' && b[3] <= '9' || strings.ContainsAny(b, "¹²³") {
				return false
			}
		}
	}
	return true
}
func copyDeploy(ctx context.Context, w io.Writer, r io.Reader, buf []byte, limit uint64) (uint64, error) {
	var n uint64
	for {
		if e := ctx.Err(); e != nil {
			return n, e
		}
		k, e := r.Read(buf)
		if k > 0 {
			if uint64(k) > limit-n {
				return n, fmt.Errorf("лимит данных")
			}
			wr, er := w.Write(buf[:k])
			n += uint64(wr)
			if er != nil {
				return n, er
			}
			if wr != k {
				return n, io.ErrShortWrite
			}
		}
		if e == io.EOF {
			return n, nil
		}
		if e != nil {
			return n, e
		}
		if k == 0 {
			return n, io.ErrNoProgress
		}
	}
}
