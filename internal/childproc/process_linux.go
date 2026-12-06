package childproc

import "os/exec"

func protect(c *exec.Cmd) (func(), error) { return func() { _ = c.Process.Kill() }, nil }
