// Package childproc manages an owned, bootstrap-gated subprocess. The stdin
// pipe carries only startup credentials; all ongoing exchange uses AGP.
package childproc

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"sync"
	"time"
)

type Process struct {
	cmd  *exec.Cmd
	job  func()
	done chan struct{}
	once sync.Once
	err  error
}

func Start(exe, role string, bootstrap []byte) (*Process, error) {
	if role != "--stack-holon" && role != "--gui" && role != "--gpu-probe" {
		return nil, fmt.Errorf("unsupported child role")
	}
	if len(bootstrap) == 0 || len(bootstrap) > 256 {
		return nil, fmt.Errorf("invalid bootstrap")
	}
	r, w, e := os.Pipe()
	if e != nil {
		return nil, e
	}
	defer w.Close()
	cmd := exec.Command(exe, role)
	cmd.Stdin = r
	cmd.Env = childEnv(role)
	if role == "--gui" || role == "--gpu-probe" {
		// Native graphics libraries can consult user cache paths or fall back
		// to the working directory. Keep both outside the portable install.
		temp := os.TempDir()
		if st, err := os.Stat(temp); err == nil && st.IsDir() && filepath.IsAbs(temp) {
			cmd.Dir = temp
		}
	}
	e = cmd.Start()
	r.Close()
	if e != nil {
		return nil, e
	}
	p := &Process{cmd: cmd, done: make(chan struct{})}
	p.job, e = protect(cmd)
	if e != nil {
		_ = w.Close() // child receives EOF before any bootstrap on ownership failure
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
		return nil, fmt.Errorf("child ownership: %w", e)
	}
	go func() { p.err = cmd.Wait(); close(p.done) }()
	// The bounded bootstrap fits in the pipe without a reader. Do not authorize
	// the child before successful ownership assignment.
	if n, e := w.Write(bootstrap); e != nil || n != len(bootstrap) {
		p.Close()
		if e == nil {
			e = io.ErrShortWrite
		}
		return nil, e
	}
	return p, nil
}
func (p *Process) stop()  { p.once.Do(p.job) }
func (p *Process) Close() { p.stop(); <-p.done }

// StopWithin never treats termination request as confirmed process exit.
// A caller that sees false must not launch another probe for this resource.
func (p *Process) StopWithin(ctx context.Context) bool {
	p.stop()
	select {
	case <-p.done:
		return true
	default:
	}
	select {
	case <-p.done:
		return true
	case <-ctx.Done():
		return false
	}
}
func (p *Process) WaitContext(ctx context.Context) error {
	select {
	case <-p.done:
		return p.err
	case <-ctx.Done():
		return ctx.Err()
	}
}
func (p *Process) WaitGracefully() error {
	select {
	case <-p.done:
		return p.err
	case <-time.After(2 * time.Second):
		p.Close()
		return fmt.Errorf("child did not exit after terminal result")
	}
}
func childEnv(role string) []string {
	var result []string
	keys := []string{"SystemRoot", "WINDIR", "TEMP", "TMP", "LANG"}
	if role == "--gui" || role == "--gpu-probe" {
		keys = append(keys, "LOCALAPPDATA", "APPDATA")
	}
	for _, k := range keys {
		if v, ok := os.LookupEnv(k); ok {
			result = append(result, k+"="+v)
		}
	}
	return result
}
