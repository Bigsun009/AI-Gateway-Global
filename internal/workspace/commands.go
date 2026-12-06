package workspace

import (
	"fmt"
	"os"
)

type Operation string

const (
	CatalogView          Operation = "catalog"
	RegisterProject      Operation = "register"
	CreateProject        Operation = "create"
	SelectProject        Operation = "select"
	UnregisterProject    Operation = "unregister"
	ListDirectory        Operation = "list"
	PreviewFile          Operation = "preview"
	ResolveFolder        Operation = "folder"
	SetManagedRoot       Operation = "managed-root"
	ClearManagedRoot     Operation = "managed-clear"
	ResolveManagedFolder Operation = "managed-folder"
	ImportAttachment     Operation = "import-attachment"
)

type Command struct {
	Op             Operation
	ID, Name, Path string
}
type Result struct {
	Catalog      Snapshot
	Directory    *Directory
	Text, Folder string
}

func (v Command) Mutating() bool {
	switch v.Op {
	case RegisterProject, CreateProject, SelectProject, UnregisterProject, SetManagedRoot, ClearManagedRoot, ImportAttachment:
		return true
	}
	return false
}

// ExecuteView also supports an unused installation whose state dir is absent.
func ExecuteView(state, appRoot string, cmd Command) (Result, error) {
	if cmd.Mutating() {
		return Result{}, fmt.Errorf("read-only workspace view")
	}
	c, err := Open(state, appRoot)
	if os.IsNotExist(err) {
		c = &Catalog{data: Snapshot{Version: 1, Projects: []Project{}}}
	} else if err != nil {
		return Result{}, err
	}
	return c.Execute(cmd)
}
func (c *Catalog) Execute(v Command) (Result, error) {
	var r Result
	var err error
	switch v.Op {
	case CatalogView:
	case SetManagedRoot:
		err = c.SetManagedRoot(v.Path)
	case ClearManagedRoot:
		err = c.ClearManagedRoot()
	case ResolveManagedFolder:
		r.Folder, err = c.ManagedFolderPath(v.ID)
	case ImportAttachment:
		r.Text, err = c.ImportAttachment(v.ID, v.Path)
	case RegisterProject:
		_, err = c.Register(v.Name, v.Path)
	case CreateProject:
		_, err = c.Create(v.Name, v.Path)
	case SelectProject:
		err = c.Select(v.ID)
	case UnregisterProject:
		err = c.Unregister(v.ID)
	case ListDirectory:
		var d Directory
		d, err = c.List(v.ID, v.Path)
		if err == nil {
			r.Directory = &d
		}
	case PreviewFile:
		r.Text, err = c.Preview(v.ID, v.Path)
	case ResolveFolder:
		r.Folder, err = c.RootPath(v.ID)
	default:
		err = fmt.Errorf("unknown workspace operation")
	}
	r.Catalog = c.Snapshot()
	if v.Op == CatalogView || v.Op == SetManagedRoot || v.Op == ClearManagedRoot {
		r.Folder = r.Catalog.ManagedRoot
	}
	return r, err
}
