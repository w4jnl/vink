package cli

import (
	"errors"
	"os"
	"path/filepath"
)

// WritePrivate writes data that holds secrets to path, readable by its
// owner alone also when path was there before with a wider mode: a new
// file takes its place, so a reader who had the old one open sees none of
// it. A symbolic link stays and its target is replaced; what is not a
// regular file, such as /dev/stdout, is written to as it is.
func WritePrivate(path string, data []byte) error {
	info, err := os.Stat(path)
	switch {
	case errors.Is(err, os.ErrNotExist):
	case err != nil:
		return err
	case !info.Mode().IsRegular():
		return os.WriteFile(path, data, 0o600)
	default:
		if path, err = filepath.EvalSymlinks(path); err != nil {
			return err
		}
	}
	// CreateTemp makes the file with mode 0600
	f, err := os.CreateTemp(filepath.Dir(path), ".vink-*")
	if err != nil {
		return err
	}
	defer func() { _ = os.Remove(f.Name()) }() // gone already after the rename
	_, err = f.Write(data)
	if err := errors.Join(err, f.Close()); err != nil {
		return err
	}
	return os.Rename(f.Name(), path)
}
