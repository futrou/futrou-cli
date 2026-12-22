// Package safefs keeps writes and deletes inside the folder they belong to. A
// symbolic link (a checkout can hold any) or a path from a server never makes
// the CLI change something outside it.
//
// A path below the current folder is confined to the current folder. A path
// outside it was named by the user, and is confined to its own folder.
package safefs

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

// anchor splits path into the folder it is confined to and the path below it.
// dir says that path is itself the folder to work in.
func anchor(path string, dir bool) (root, name string, err error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return "", "", err
	}
	cwd, err := os.Getwd()
	if err != nil {
		return "", "", err
	}
	if rel, err := filepath.Rel(cwd, abs); err == nil && filepath.IsLocal(rel) {
		return cwd, rel, nil
	}
	if dir {
		return abs, ".", nil
	}
	return filepath.Dir(abs), filepath.Base(abs), nil
}

// explain says in the user's words why os.Root refused a path.
func explain(path string, err error) error {
	if err != nil && strings.Contains(err.Error(), "path escapes") {
		return fmt.Errorf("%s: a link leads out of the folder, nothing was changed there (give the real path to use it): %w", path, err)
	}
	return err
}

func openRoot(dir string, create bool) (*os.Root, error) {
	if create {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return nil, err
		}
	}
	return os.OpenRoot(dir)
}

// Open returns the folder path is confined to and the name of path below it, to
// write it with. The folders above path are made. The caller closes the root.
func Open(path string) (*os.Root, string, error) {
	dir, name, err := anchor(path, false)
	if err != nil {
		return nil, "", err
	}
	// only a folder the user named outside the current one can be missing here
	root, err := openRoot(dir, true)
	if err != nil {
		return nil, "", err
	}
	if parent := filepath.Dir(name); parent != "." {
		if err := root.MkdirAll(parent, 0o755); err != nil {
			root.Close()
			return nil, "", explain(path, err)
		}
	}
	return root, name, nil
}

// OpenDir makes the folder path and returns it: nothing written through it
// leaves the folder. The caller closes the root.
func OpenDir(path string) (*os.Root, error) {
	dir, name, err := anchor(path, true)
	if err != nil {
		return nil, err
	}
	root, err := openRoot(dir, true)
	if err != nil || name == "." {
		return root, err
	}
	defer root.Close()
	if err := root.MkdirAll(name, 0o755); err != nil {
		return nil, explain(path, err)
	}
	sub, err := root.OpenRoot(name)
	return sub, explain(path, err)
}

// WriteFile is os.WriteFile that never leaves the folder of path; it makes the
// folders above path.
func WriteFile(path string, data []byte, perm fs.FileMode) error {
	root, name, err := Open(path)
	if err != nil {
		return err
	}
	defer root.Close()
	return explain(path, root.WriteFile(name, data, perm))
}

// Remove is os.Remove that never leaves the folder of path. A link is removed
// itself, not what it points to.
func Remove(path string) error {
	dir, name, err := anchor(path, false)
	if err != nil {
		return err
	}
	root, err := openRoot(dir, false)
	if err != nil {
		return err
	}
	defer root.Close()
	return explain(path, root.Remove(name))
}

// CreateTemp is os.CreateTemp in the folder dir below root. It also returns the
// name of the file below root.
func CreateTemp(root *os.Root, dir, prefix string) (*os.File, string, error) {
	for {
		random := make([]byte, 8)
		if _, err := rand.Read(random); err != nil {
			return nil, "", err
		}
		name := filepath.Join(dir, prefix+hex.EncodeToString(random))
		f, err := root.OpenFile(name, os.O_RDWR|os.O_CREATE|os.O_EXCL, 0o600)
		if errors.Is(err, fs.ErrExist) {
			continue
		}
		return f, name, explain(name, err)
	}
}

// NoLinks fails when a part of rel below base is a link (or a Windows junction).
// It is for the folders the CLI makes itself and then empties, where a link must
// not be followed even when it stays inside base. A missing part is fine.
func NoLinks(base, rel string) error {
	path := base
	for _, part := range strings.Split(filepath.ToSlash(filepath.Clean(rel)), "/") {
		path = filepath.Join(path, part)
		info, err := os.Lstat(path)
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		if err != nil {
			return err
		}
		if info.Mode()&(fs.ModeSymlink|fs.ModeIrregular) != 0 {
			return fmt.Errorf("%s is a link; remove it, the CLI only uses its own folder there", path)
		}
	}
	return nil
}
