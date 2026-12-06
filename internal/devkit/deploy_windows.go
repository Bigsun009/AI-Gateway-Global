package devkit

import "golang.org/x/sys/windows"

func deploymentFree(p string) (uint64, error) {
	s, e := windows.UTF16PtrFromString(p)
	if e != nil {
		return 0, e
	}
	var free uint64
	e = windows.GetDiskFreeSpaceEx(s, &free, nil, nil)
	return free, e
}
