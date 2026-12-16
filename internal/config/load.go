package config

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"syscall"
)

const (
	MaxConfigBytes     = 64 * 1024
	forbiddenFileModes = 0o077
	forbiddenDirModes  = 0o022
	RootUID, RootGID   = 0, 0
)

var ErrInsecureFile = errors.New("insecure config file")

type Owner struct {
	UID int
	GID int
}

var RootOwner = Owner{UID: RootUID, GID: RootGID}

func Load(path string, expectedOwner Owner) (*Config, error) {
	data, err := ReadSecureFile(path, expectedOwner)
	if err != nil {
		return nil, err
	}
	return Parse(data)
}

func ReadSecureFile(path string, expectedOwner Owner) ([]byte, error) {
	if !filepath.IsAbs(path) {
		return nil, fmt.Errorf("%s: %w: path must be absolute", path, ErrInsecureFile)
	}
	if err := checkParentDir(filepath.Dir(path), expectedOwner); err != nil {
		return nil, err
	}
	fd, err := syscall.Open(path, syscall.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_CLOEXEC|syscall.O_NONBLOCK, 0)
	if err != nil {
		if errors.Is(err, syscall.ELOOP) {
			return nil, fmt.Errorf("%s: %w: must not be a symlink", path, ErrInsecureFile)
		}
		return nil, fmt.Errorf("open %s: %w", path, err)
	}
	file := os.NewFile(uintptr(fd), path)
	defer file.Close()

	var st syscall.Stat_t
	if err := syscall.Fstat(fd, &st); err != nil {
		return nil, fmt.Errorf("stat %s: %w", path, err)
	}
	if err := checkFileStat(path, st, expectedOwner); err != nil {
		return nil, err
	}
	data, err := io.ReadAll(io.LimitReader(file, MaxConfigBytes+1))
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", path, err)
	}
	if len(data) > MaxConfigBytes {
		return nil, fmt.Errorf("%s: %w: larger than %d bytes", path, ErrInsecureFile, MaxConfigBytes)
	}
	return data, nil
}

func checkFileStat(path string, st syscall.Stat_t, expectedOwner Owner) error {
	switch {
	case st.Mode&syscall.S_IFMT != syscall.S_IFREG:
		return fmt.Errorf("%s: %w: must be a regular file", path, ErrInsecureFile)
	case int(st.Uid) != expectedOwner.UID || int(st.Gid) != expectedOwner.GID:
		return fmt.Errorf("%s: %w: owner is %d:%d, must be %d:%d", path, ErrInsecureFile, st.Uid, st.Gid, expectedOwner.UID, expectedOwner.GID)
	case st.Mode&forbiddenFileModes != 0:
		return fmt.Errorf("%s: %w: mode is %04o, must be 0600 or 0400", path, ErrInsecureFile, st.Mode&0o7777)
	}
	return nil
}

func checkParentDir(dir string, expectedOwner Owner) error {
	info, err := os.Lstat(dir)
	if err != nil {
		return fmt.Errorf("stat %s: %w", dir, err)
	}
	st, ok := info.Sys().(*syscall.Stat_t)
	switch {
	case !ok:
		return fmt.Errorf("%s: %w: cannot read ownership", dir, ErrInsecureFile)
	case !info.IsDir():
		return fmt.Errorf("%s: %w: parent must be a real directory", dir, ErrInsecureFile)
	case int(st.Uid) != expectedOwner.UID:
		return fmt.Errorf("%s: %w: directory owner is %d, must be %d", dir, ErrInsecureFile, st.Uid, expectedOwner.UID)
	case st.Mode&forbiddenDirModes != 0:
		return fmt.Errorf("%s: %w: directory is writable by group or others (mode %04o)", dir, ErrInsecureFile, st.Mode&0o7777)
	}
	return nil
}
