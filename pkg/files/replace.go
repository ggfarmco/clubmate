package files

import (
	"io/fs"
	"os"
	"path/filepath"
)

const (
	privateDir  = 0o700
	privateFile = 0o600
)

func Save(path string, data []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), privateDir); err != nil {
		return err
	}
	return Replace(path, data, privateFile)
}

func Replace(path string, data []byte, perm fs.FileMode) error {
	return replace(path, data, perm, false)
}

func ReplaceSynced(path string, data []byte, perm fs.FileMode) error {
	return replace(path, data, perm, true)
}

func replace(path string, data []byte, perm fs.FileMode, sync bool) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), "."+filepath.Base(path)+".*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if err := fill(tmp, data, perm, sync); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}

func fill(f *os.File, data []byte, perm fs.FileMode, sync bool) error {
	if _, err := f.Write(data); err != nil {
		return err
	}
	if err := f.Chmod(perm); err != nil {
		return err
	}
	if !sync {
		return nil
	}
	return f.Sync()
}
