package macapp

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

const (
	bundleName     = "OpenBotKit.app"
	executableName = "openbotkit"
)

func Dir() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("get home dir: %w", err)
	}
	return filepath.Join(home, "Applications", bundleName), nil
}

func Executable() (string, bool) {
	dir, err := Dir()
	if err != nil {
		return "", false
	}
	path := filepath.Join(dir, "Contents", "MacOS", executableName)
	info, err := os.Stat(path)
	return path, err == nil && info.Mode().IsRegular()
}

func Install(archive []byte) error {
	dir, err := Dir()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(dir), 0o755); err != nil {
		return err
	}
	staged, previous := dir+".new", dir+".old"
	for _, path := range []string{staged, previous} {
		if err := os.RemoveAll(path); err != nil {
			return err
		}
	}
	if err := extract(archive, staged); err != nil {
		os.RemoveAll(staged)
		return err
	}
	if err := requireExecutable(staged); err != nil {
		os.RemoveAll(staged)
		return err
	}
	if err := os.Rename(dir, previous); err != nil && !os.IsNotExist(err) {
		os.RemoveAll(staged)
		return err
	}
	if err := os.Rename(staged, dir); err != nil {
		os.Rename(previous, dir)
		os.RemoveAll(staged)
		return err
	}
	return os.RemoveAll(previous)
}

func requireExecutable(dir string) error {
	info, err := os.Stat(filepath.Join(dir, "Contents", "MacOS", executableName))
	if err != nil || !info.Mode().IsRegular() || info.Mode().Perm()&0o100 == 0 {
		return fmt.Errorf("archive has no executable Contents/MacOS/%s", executableName)
	}
	return nil
}

func extract(archive []byte, dest string) error {
	gz, err := gzip.NewReader(bytes.NewReader(archive))
	if err != nil {
		return err
	}
	tr := tar.NewReader(gz)
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
		rel, err := bundlePath(hdr.Name)
		if err != nil {
			return err
		}
		target := filepath.Join(dest, rel)
		switch hdr.Typeflag {
		case tar.TypeDir:
			err = os.MkdirAll(target, 0o755)
		case tar.TypeReg:
			err = writeFile(target, tr, os.FileMode(hdr.Mode).Perm())
		default:
			err = fmt.Errorf("unsupported entry %s in app archive", hdr.Name)
		}
		if err != nil {
			return err
		}
	}
}

func bundlePath(name string) (string, error) {
	clean := filepath.Clean(name)
	parts := strings.Split(clean, string(filepath.Separator))
	if filepath.IsAbs(clean) || parts[0] != bundleName {
		return "", fmt.Errorf("unexpected path %q in app archive", name)
	}
	return filepath.Join(parts[1:]...), nil
}

func writeFile(path string, r io.Reader, mode os.FileMode) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, mode|0o200)
	if err != nil {
		return err
	}
	if _, err := io.Copy(f, r); err != nil {
		f.Close()
		return err
	}
	return f.Close()
}
