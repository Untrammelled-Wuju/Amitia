package dev_mode

import (
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
)

func HashBuildArtifact(ctx context.Context, root string) (string, error) {
	hash := sha256.New()
	files := 0
	err := filepath.Walk(root, func(path string, info os.FileInfo, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		if info.IsDir() {
			return nil
		}
		if !info.Mode().IsRegular() {
			return fmt.Errorf("dev_mode: artifact is not a regular file: %s", path)
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return fmt.Errorf("dev_mode: resolve artifact path: %w", err)
		}
		file, err := os.Open(path)
		if err != nil {
			return fmt.Errorf("dev_mode: open artifact %s: %w", path, err)
		}
		name := []byte(filepath.ToSlash(rel))
		var size [8]byte
		binary.BigEndian.PutUint64(size[:], uint64(len(name)))
		hash.Write(size[:])
		hash.Write(name)
		binary.BigEndian.PutUint64(size[:], uint64(info.Size()))
		hash.Write(size[:])
		_, readErr := io.Copy(hash, file)
		after, statErr := file.Stat()
		closeErr := file.Close()
		if readErr != nil || statErr != nil || closeErr != nil {
			return fmt.Errorf("dev_mode: read artifact %s: %w", path, errors.Join(readErr, statErr, closeErr))
		}
		if !os.SameFile(info, after) || info.Size() != after.Size() || !info.ModTime().Equal(after.ModTime()) {
			return fmt.Errorf("dev_mode: artifact changed while hashing: %s", path)
		}
		files++
		return nil
	})
	if err != nil {
		return "", fmt.Errorf("dev_mode: hash artifact tree: %w", err)
	}
	if files == 0 {
		return "", fmt.Errorf("dev_mode: artifact tree has no files: %s", root)
	}
	return hex.EncodeToString(hash.Sum(nil)), nil
}
