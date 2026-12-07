package workspace

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
)

func OpenSafeRoot(dir string) (*os.Root, error) {
	info, err := os.Lstat(filepath.Clean(dir))
	if err != nil {
		return nil, err
	}
	if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return nil, fmt.Errorf("%s: expected a real directory", dir)
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, err
	}
	opened, err := root.Stat(".")
	if err != nil || !os.SameFile(info, opened) {
		root.Close()
		return nil, fmt.Errorf("%s: directory changed while opening", dir)
	}
	return root, nil
}

func AssertSafeSiteDirectory(dir string) error {
	abs, err := filepath.Abs(dir)
	if err != nil {
		return err
	}
	resolved, err := filepath.EvalSymlinks(abs)
	if err != nil {
		return err
	}
	info, err := os.Stat(resolved)
	if err != nil {
		return err
	}
	if !info.IsDir() {
		return fmt.Errorf("%s: site root must be a directory", dir)
	}
	if filepath.Dir(resolved) == resolved {
		return fmt.Errorf("%s: broad system or personal directory cannot be a site root", dir)
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return err
	}
	blocked := []string{home, os.TempDir(), filepath.Join(home, "Downloads"), filepath.Join(home, "Desktop"), filepath.Join(home, "Documents")}
	for _, candidate := range blocked {
		candidate, err = filepath.Abs(candidate)
		if err != nil {
			return err
		}
		if real, resolveErr := filepath.EvalSymlinks(candidate); resolveErr == nil {
			candidate = real
		} else if !errors.Is(resolveErr, fs.ErrNotExist) {
			return resolveErr
		}
		if resolved == candidate {
			return fmt.Errorf("%s: broad system or personal directory cannot be a site root", dir)
		}
	}
	return nil
}

func OpenDirectory(root *os.Root, name string) (*os.Root, error) {
	if !filepath.IsLocal(name) {
		return nil, fmt.Errorf("%s: expected a local directory path", name)
	}
	current, err := root.OpenRoot(".")
	if err != nil {
		return nil, err
	}
	for _, segment := range splitPath(name) {
		info, statErr := current.Lstat(segment)
		if statErr != nil {
			current.Close()
			return nil, statErr
		}
		if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
			current.Close()
			return nil, fmt.Errorf("%s: expected a real directory", name)
		}
		next, openErr := current.OpenRoot(segment)
		if openErr != nil {
			current.Close()
			return nil, openErr
		}
		opened, statErr := next.Stat(".")
		current.Close()
		if statErr != nil || !os.SameFile(info, opened) {
			next.Close()
			return nil, fmt.Errorf("%s: directory changed while opening", name)
		}
		current = next
	}
	return current, nil
}

func splitPath(name string) []string {
	name = filepath.Clean(name)
	if name == "." {
		return nil
	}
	var segments []string
	for name != "." {
		segments = append(segments, filepath.Base(name))
		name = filepath.Dir(name)
	}
	for i, j := 0, len(segments)-1; i < j; i, j = i+1, j-1 {
		segments[i], segments[j] = segments[j], segments[i]
	}
	return segments
}

func ReadRegularFile(root *os.Root, name string, limit int64) ([]byte, error) {
	if !filepath.IsLocal(name) {
		return nil, fmt.Errorf("%s: expected a local file path", name)
	}
	parent, err := OpenDirectory(root, filepath.Dir(name))
	if err != nil {
		return nil, err
	}
	defer parent.Close()
	base := filepath.Base(name)
	info, err := parent.Lstat(base)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("%s: expected a regular file without symbolic links", name)
	}
	file, err := parent.OpenFile(base, os.O_RDONLY|noFollowFlag, 0)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	opened, err := file.Stat()
	if err != nil || !opened.Mode().IsRegular() || !os.SameFile(info, opened) {
		return nil, fmt.Errorf("%s: file changed while opening", name)
	}
	if limit > 0 && opened.Size() > limit {
		return nil, fmt.Errorf("%s: file exceeds %d bytes", name, limit)
	}
	var reader io.Reader = file
	if limit > 0 {
		reader = io.LimitReader(file, limit+1)
	}
	data, err := io.ReadAll(reader)
	if limit > 0 && int64(len(data)) > limit {
		return nil, fmt.Errorf("%s: file exceeds %d bytes", name, limit)
	}
	return data, err
}

func AtomicWrite(root *os.Root, name string, content []byte, mode fs.FileMode) error {
	if filepath.Base(name) != name || name == "." || name == ".." {
		return fmt.Errorf("%s: atomic write requires a file name", name)
	}
	previous, err := ReadRegularFile(root, name, 0)
	if err == nil && bytes.Equal(previous, content) {
		info, statErr := root.Lstat(name)
		if statErr != nil {
			return statErr
		}
		if info.Mode().IsRegular() && (runtime.GOOS == "windows" || info.Mode().Perm() == mode.Perm()) {
			return nil
		}
	}
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	temporary := "." + name + "-" + RandomID() + ".tmp"
	file, err := root.OpenFile(temporary, os.O_WRONLY|os.O_CREATE|os.O_EXCL|noFollowFlag, mode)
	if err != nil {
		return err
	}
	defer root.Remove(temporary)
	_, err = file.Write(content)
	if err == nil {
		err = file.Sync()
	}
	if closeErr := file.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	if info, statErr := root.Lstat(name); statErr == nil && !info.Mode().IsRegular() {
		return fmt.Errorf("%s: expected a regular file without symbolic links", name)
	} else if statErr != nil && !errors.Is(statErr, fs.ErrNotExist) {
		return statErr
	}
	return root.Rename(temporary, name)
}

func RandomID() string {
	var data [16]byte
	if _, err := rand.Read(data[:]); err != nil {
		panic(err)
	}
	return hex.EncodeToString(data[:])
}
