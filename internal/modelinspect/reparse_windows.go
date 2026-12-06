//go:build windows

package modelinspect

import (
	"fmt"
	"path/filepath"
	"strings"
	"syscall"
)

func windowsModelPath(path string) (*uint16, error) {
	p, e := filepath.Abs(path)
	if e != nil {
		return nil, e
	}
	if !strings.HasPrefix(p, `\\?\`) && !strings.HasPrefix(p, `\\.\`) {
		if strings.HasPrefix(p, `\\`) {
			p = `\\?\UNC\` + p[2:]
		} else {
			p = `\\?\` + p
		}
	}
	return syscall.UTF16PtrFromString(p)
}
func rejectReparsePoint(path string) error {
	p, err := windowsModelPath(path)
	if err != nil {
		return err
	}
	attrs, err := syscall.GetFileAttributes(p)
	if err != nil {
		return err
	}
	if attrs&syscall.FILE_ATTRIBUTE_REPARSE_POINT != 0 {
		return fmt.Errorf("запрещён Windows reparse-point: %s", path)
	}
	return nil
}
