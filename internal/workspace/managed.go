package workspace

import (
	"aigateway/internal/agp"
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// ManagedRoot is an owner setting in the existing project catalog.
// No files are moved on change. Clearing requires a separate owner action.
func (c *Catalog) SetManagedRoot(path string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if path == "" {
		return fmt.Errorf("select an existing storage directory")
	}
	path, err := canonicalDir(path)
	if err != nil {
		return err
	}
	s := clone(c.data)
	s.ManagedRoot = path
	return c.save(s)
}

// ClearManagedRoot is an explicit rollback of the policy, not a file deletion.
func (c *Catalog) ClearManagedRoot() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	s := clone(c.data)
	s.ManagedRoot = ""
	return c.save(s)
}

const managedPrefix = "@managed"
const MaxAttachment int64 = 64 << 20

// A managed project has its own ID directory. Handles are pinned and checked
// before publication. This controls Gateway I/O, not another process's ACLs.
type managedSpace struct {
	base, projects, project *os.Root
	path, id                string
}

func (m *managedSpace) close() {
	if m.project != nil {
		m.project.Close()
	}
	if m.projects != nil {
		m.projects.Close()
	}
	if m.base != nil {
		m.base.Close()
	}
}
func ensureChild(r *os.Root, name string) (*os.Root, error) {
	if err := r.Mkdir(name, 0700); err != nil && !errors.Is(err, os.ErrExist) {
		return nil, err
	}
	return childDir(r, name)
}
func openManaged(path, id string, create bool) (*managedSpace, error) {
	if !validID(id) {
		return nil, fmt.Errorf("invalid project ID")
	}
	m := &managedSpace{path: path, id: id}
	var err error
	m.base, err = openRoot(path)
	if err != nil {
		return nil, err
	}
	ok := false
	defer func() {
		if !ok {
			m.close()
		}
	}()
	open := childDir
	if create {
		open = ensureChild
	}
	m.projects, err = open(m.base, "Projects")
	if err != nil {
		return nil, err
	}
	m.project, err = open(m.projects, id)
	if err != nil {
		return nil, err
	}
	if create {
		for _, name := range []string{"Attachments", "Results"} {
			r, e := ensureChild(m.project, name)
			if e != nil {
				return nil, e
			}
			r.Close()
		}
	}
	if err = m.check(); err != nil {
		return nil, err
	}
	ok = true
	return m, nil
}
func (m *managedSpace) check() error {
	r, e := openRoot(m.path)
	if e != nil {
		return e
	}
	defer r.Close()
	a, e := r.Stat(".")
	if e != nil {
		return e
	}
	b, e := m.base.Stat(".")
	if e != nil || !os.SameFile(a, b) {
		return fmt.Errorf("managed root changed")
	}
	if e = stillChild(m.base, "Projects", m.projects); e != nil {
		return e
	}
	return stillChild(m.projects, m.id, m.project)
}

// Owner-only bounded local import. The source is not moved or modified.
// This is an explicit import, not automatic interception of chat attachments.
func (c *Catalog) ImportAttachment(id, source string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.failed || c.data.ManagedRoot == "" {
		return "", fmt.Errorf("managed storage not configured or catalog unavailable")
	}
	if _, err := find(c.data, id); err != nil {
		return "", err
	}
	if !localAbsolute(source) {
		return "", fmt.Errorf("absolute local source file required")
	}
	source = filepath.Clean(source)
	name := filepath.Base(source)
	if err := normalFilename(name); err != nil {
		return "", err
	}
	parent, err := canonicalDir(filepath.Dir(source))
	if err != nil {
		return "", err
	}
	if !same(parent, filepath.Dir(source)) {
		return "", fmt.Errorf("source parent link rejected")
	}
	if overlap(c.appRoot, source) || within(c.data.ManagedRoot, source) {
		return "", fmt.Errorf("cannot import application or managed storage files")
	}
	srcRoot, err := openRoot(parent)
	if err != nil {
		return "", err
	}
	defer srcRoot.Close()
	before, err := srcRoot.Lstat(name)
	if err != nil {
		return "", err
	}
	if !before.Mode().IsRegular() || before.Size() > MaxAttachment {
		return "", fmt.Errorf("regular file up to 64 MiB required")
	}
	f, err := srcRoot.OpenFile(name, readFlags, 0)
	if err != nil {
		return "", err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || !os.SameFile(before, info) || !info.Mode().IsRegular() || before.Size() != info.Size() {
		return "", fmt.Errorf("source changed")
	}
	m, err := openManaged(c.data.ManagedRoot, id, true)
	if err != nil {
		return "", err
	}
	defer m.close()
	attachments, err := childDir(m.project, "Attachments")
	if err != nil {
		return "", err
	}
	defer attachments.Close()
	var random [16]byte
	if _, err = rand.Read(random[:]); err != nil {
		return "", err
	}
	slot := hex.EncodeToString(random[:])
	if err = attachments.Mkdir(slot, 0700); err != nil {
		return "", err
	}
	dest, err := childDir(attachments, slot)
	if err != nil {
		return "", err
	}
	defer func() {
		if dest != nil {
			dest.Close()
		}
	}()
	check := func() error {
		after, e := f.Stat()
		if e != nil || after.Size() != info.Size() || !after.ModTime().Equal(info.ModTime()) {
			return fmt.Errorf("source changed during import")
		}
		cur, e := srcRoot.Lstat(name)
		if e != nil || !os.SameFile(info, cur) || cur.Size() != info.Size() || !cur.ModTime().Equal(info.ModTime()) {
			return fmt.Errorf("source replaced during import")
		}
		if e = m.check(); e != nil {
			return e
		}
		if e = stillChild(m.project, "Attachments", attachments); e != nil {
			return e
		}
		return stillChild(attachments, slot, dest)
	}
	// Fixed bounded per-import staging slot; no overwrite, original preserved.
	if err = publishVerified(ctx, dest, name, f, info.Size(), check); err != nil {
		// Remove only our empty, still-identical slot; preserve anything else.
		if stillChild(attachments, slot, dest) == nil {
			dest.Close()
			dest = nil
			_ = attachments.Remove(slot)
		}
		return "", err
	}
	return managedPrefix + "/Attachments/" + slot + "/" + name, nil
}

func normalFilename(name string) error {
	if _, e := agentPath(name); e != nil || name == "." || strings.Contains(name, "/") || len([]rune(name)) > 100 || strings.ContainsAny(name, `<>"|?*`) || strings.TrimRight(name, " .") != name {
		return fmt.Errorf("single normal filename required")
	}
	base := strings.ToUpper(strings.TrimRight(strings.SplitN(name, ".", 2)[0], " "))
	if base == "CON" || base == "PRN" || base == "AUX" || base == "NUL" || base == "CONIN$" || base == "CONOUT$" || (len([]rune(base)) == 4 && (strings.HasPrefix(base, "COM") || strings.HasPrefix(base, "LPT")) && strings.ContainsRune("0123456789¹²³", []rune(base)[3])) {
		return fmt.Errorf("reserved filename")
	}
	return nil
}

// Shared bounded AGP read-back verification and exclusive publication.
// Never follows a user-supplied destination or overwrites an existing file.
func publishVerified(ctx context.Context, dest *os.Root, name string, src io.ReaderAt, size int64, check func() error) error {
	if e := ctx.Err(); e != nil {
		return e
	}
	const tmp = ".gateway-stage"
	f, e := dest.OpenFile(tmp, os.O_RDWR|os.O_CREATE|os.O_EXCL, 0600)
	if e != nil {
		return e
	}
	defer dest.Remove(tmp)
	defer f.Close()
	info, e := f.Stat()
	if e != nil {
		return e
	}
	seal, e := agp.CopyVerified(ctx, src, f, size)
	if e != nil || seal.VerifiedThrough != size {
		return fmt.Errorf("staged output integrity not confirmed: %v", e)
	}
	if e = f.Sync(); e != nil {
		return e
	}
	if e = f.Close(); e != nil {
		return e
	}
	current, e := dest.Lstat(tmp)
	if e != nil || !current.Mode().IsRegular() || current.Size() != size || !os.SameFile(info, current) {
		return fmt.Errorf("staged output changed")
	}
	if e = check(); e != nil {
		return e
	}
	if e = ctx.Err(); e != nil {
		return e
	}
	return dest.Link(tmp, name)
}

// Owner browsing shares the same safe managed namespace without creating files.
func (c *Catalog) ownerManagedScope(id, rel string) (*Scope, error) {
	snap := c.Snapshot()
	if snap.ManagedRoot == "" || (rel != managedPrefix && !strings.HasPrefix(rel, managedPrefix+"/")) {
		return nil, nil
	}
	p, e := find(snap, id)
	if e != nil {
		return nil, e
	}
	r, e := openRoot(p.Root)
	if e != nil {
		return nil, e
	}
	m, e := openManaged(snap.ManagedRoot, id, false)
	if e != nil {
		r.Close()
		return nil, e
	}
	return &Scope{root: r, managed: m}, nil
}

// ManagedFolderPath is for the local owner/Explorer only. It never creates a folder.
func (c *Catalog) ManagedFolderPath(id string) (string, error) {
	snap := c.Snapshot()
	if snap.ManagedRoot == "" {
		return "", fmt.Errorf("managed storage not configured")
	}
	if _, err := find(snap, id); err != nil {
		return "", err
	}
	m, e := openManaged(snap.ManagedRoot, id, false)
	if e != nil {
		return "", e
	}
	defer m.close()
	return filepath.Join(snap.ManagedRoot, "Projects", id), nil
}
