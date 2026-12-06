package service

import (
	"aigateway/internal/checkpoint"
	"aigateway/internal/workspace"
	"fmt"
	"os"
	"path/filepath"
)

// OfflineProjects shares the same exclusive directory owner lock as the
// serving Core. The catalog can be prepared before gateway.cfg exists. This
// does not clear a dirty execution checkpoint or grant external permissions.
func OfflineProjects(configPath string, cmd workspace.Command) (workspace.Result, error) {
	p, err := filepath.Abs(configPath)
	if err != nil {
		return workspace.Result{}, err
	}
	if _, err = os.Lstat(p); err == nil {
		p, err = filepath.EvalSymlinks(p)
		if err != nil {
			return workspace.Result{}, err
		}
	} else if !os.IsNotExist(err) {
		return workspace.Result{}, err
	}
	dir, err := filepath.EvalSymlinks(filepath.Dir(p))
	if err != nil {
		return workspace.Result{}, err
	}
	state := filepath.Join(dir, "gateway-state")
	if !cmd.Mutating() {
		var result workspace.Result
		err = checkpoint.View(state, func(bool) error {
			var err error
			result, err = workspace.ExecuteView(state, dir, cmd)
			return err
		})
		return result, err
	}
	s, _, err := checkpoint.Open(state)
	if err != nil {
		return workspace.Result{}, fmt.Errorf("workspace owner: %w", err)
	}
	defer s.Close()
	w, err := workspace.Open(state, dir)
	if err != nil {
		return workspace.Result{}, err
	}
	return w.Execute(cmd)
}
