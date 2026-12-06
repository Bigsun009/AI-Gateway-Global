//go:build windows

package modelinspect

import (
	"fmt"
	"os"
	"syscall"
)

func openPinnedRead(path string) (*os.File, openedIdentity, error) {
	before, err := validateRegularLstat(path)
	if err != nil {
		return nil, openedIdentity{}, err
	}
	p, err := windowsModelPath(path)
	if err != nil {
		return nil, openedIdentity{}, err
	}
	attrs, err := syscall.GetFileAttributes(p)
	if err != nil {
		return nil, openedIdentity{}, err
	}
	if attrs&syscall.FILE_ATTRIBUTE_REPARSE_POINT != 0 {
		return nil, openedIdentity{}, fmt.Errorf("запрещён Windows reparse-point: %s", path)
	}
	h, err := syscall.CreateFile(
		p,
		syscall.GENERIC_READ,
		syscall.FILE_SHARE_READ,
		nil,
		syscall.OPEN_EXISTING,
		syscall.FILE_ATTRIBUTE_NORMAL|syscall.FILE_FLAG_OPEN_REPARSE_POINT,
		0,
	)
	if err != nil {
		return nil, openedIdentity{}, err
	}
	var info syscall.ByHandleFileInformation
	if err := syscall.GetFileInformationByHandle(h, &info); err != nil || info.FileAttributes&syscall.FILE_ATTRIBUTE_REPARSE_POINT != 0 {
		_ = syscall.CloseHandle(h)
		return nil, openedIdentity{}, fmt.Errorf("не удалось подтвердить обычный файл без reparse-point: %s (%v)", path, err)
	}
	f := os.NewFile(uintptr(h), path)
	if f == nil {
		_ = syscall.CloseHandle(h)
		return nil, openedIdentity{}, fmt.Errorf("не удалось создать os.File для %s", path)
	}
	id, err := verifyOpenedIdentity(path, before, f)
	if err != nil {
		_ = f.Close()
		return nil, openedIdentity{}, err
	}
	return f, id, nil
}
