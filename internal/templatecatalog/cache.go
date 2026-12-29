package templatecatalog

import (
	"archive/zip"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

// CacheDir is the directory of the template cache: below the directory named by
// the environment, or else below the cache directory of the user.
func CacheDir() (string, error) {
	if path := os.Getenv(cacheEnv); path != "" {
		return filepath.Join(path, "templates"), nil
	}
	root, err := os.UserCacheDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(root, "galaxio", "templates"), nil
}

// ClearCache removes the template cache and returns the directory it was in.
func ClearCache() (string, error) {
	dir, err := CacheDir()
	if err != nil {
		return "", err
	}
	if err := os.RemoveAll(dir); err != nil {
		return "", err
	}
	return dir, nil
}

// archivesDir is the directory of the cache that holds unpacked archives.
func archivesDir() (string, error) {
	root, err := CacheDir()
	if err != nil {
		return "", err
	}
	dir := filepath.Join(root, "sources")

	return dir, os.MkdirAll(dir, 0o755)
}

func templateCacheArchiveDir(key string) (string, error) {
	dir, err := archivesDir()
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256([]byte(key))

	return filepath.Join(dir, hex.EncodeToString(sum[:])), nil
}

func cacheReady(dir string, markerPath string) (bool, error) {
	info, err := os.Stat(markerPath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return false, nil
		}
		return false, err
	}
	if !info.Mode().IsRegular() {
		return false, nil
	}
	entryInfo, err := os.Stat(dir)
	if err != nil {
		return false, err
	}
	return entryInfo.IsDir(), nil
}

func extractZip(reader *zip.Reader, destination string) error {
	for _, file := range reader.File {
		target := filepath.Join(destination, filepath.Clean(file.Name))
		if !strings.HasPrefix(target, filepath.Clean(destination)+string(os.PathSeparator)) {
			return fmt.Errorf("zip entry escapes destination: %s", file.Name)
		}
		if file.FileInfo().IsDir() {
			if err := os.MkdirAll(target, 0o755); err != nil {
				return err
			}
			continue
		}
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return err
		}
		content, err := file.Open()
		if err != nil {
			return err
		}
		if err := copyFile(target, content, file.FileInfo().Mode().Perm()); err != nil {
			_ = content.Close()
			return err
		}
		if err := content.Close(); err != nil {
			return err
		}
	}
	return nil
}

func copyFile(path string, content io.Reader, mode os.FileMode) error {
	target, err := os.OpenFile(path, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, mode)
	if err != nil {
		return err
	}
	_, copyErr := io.Copy(target, content)
	return errors.Join(copyErr, target.Close())
}
