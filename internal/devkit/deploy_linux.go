package devkit

import "syscall"

func deploymentFree(p string) (uint64, error) {
	var st syscall.Statfs_t
	e := syscall.Statfs(p, &st)
	return uint64(st.Bavail) * uint64(st.Bsize), e
}
