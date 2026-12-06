// Extracted from OmniLoom OModel Builder 9.3.6 AI; see UPSTREAM.md.
package modelinspect

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"os"
)

type openedIdentity struct {
	Info os.FileInfo
	Size int64
}

func validateRegularLstat(path string) (os.FileInfo, error) {
	fi, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if fi.Mode()&os.ModeSymlink != 0 {
		return nil, fmt.Errorf("запрещена символическая ссылка: %s", path)
	}
	if !fi.Mode().IsRegular() {
		return nil, fmt.Errorf("ожидался обычный файл: %s", path)
	}
	return fi, nil
}

func verifyOpenedIdentity(path string, before os.FileInfo, f *os.File) (openedIdentity, error) {
	if f == nil {
		return openedIdentity{}, fmt.Errorf("не открыт файл: %s", path)
	}
	after, err := f.Stat()
	if err != nil {
		return openedIdentity{}, err
	}
	if !after.Mode().IsRegular() {
		return openedIdentity{}, fmt.Errorf("открытый объект не является обычным файлом: %s", path)
	}
	if before == nil || !os.SameFile(before, after) {
		return openedIdentity{}, fmt.Errorf("файл изменил идентичность между Lstat и open: %s", path)
	}
	if before.Size() != after.Size() {
		return openedIdentity{}, fmt.Errorf("размер файла изменился между Lstat и open: %s", path)
	}
	return openedIdentity{Info: after, Size: after.Size()}, nil
}

func sameOpenedObject(a, b os.FileInfo) bool {
	if a == nil || b == nil || !os.SameFile(a, b) {
		return false
	}
	return a.Size() == b.Size() && a.ModTime().Equal(b.ModTime())
}

func hashReaderAt(ra io.ReaderAt, size int64) (string, error) {
	if ra == nil || size < 0 {
		return "", fmt.Errorf("неверный ReaderAt/размер")
	}
	h := sha256.New()
	n, err := io.CopyBuffer(h, io.NewSectionReader(ra, 0, size), make([]byte, 8<<20))
	if err != nil {
		return "", err
	}
	if n != size {
		return "", fmt.Errorf("контейнер прочитан не полностью: %d из %d байт", n, size)
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}
