package main

import (
	"context"
	"crypto/sha256"
	"fmt"
	"io"
	"os"
)

// Bind the preview to both staged objects and the bytes still on disk.
// Porcelain -z without rename pairing gives one XY record per path.
func changeFingerprint(ctx context.Context, dir string, changes, secrets []string) (string, error) {
	staged, err := inert(ctx, dir, "diff", "--cached", "--raw", "--no-abbrev", "--no-renames", "--no-ext-diff", "--ignore-submodules=all", "-z")
	if err != nil {
		return "", err
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return "", err
	}
	defer root.Close()
	h := sha256.New()
	fmt.Fprintf(h, "%x\n", sha256.Sum256(staged))
	for _, path := range secrets {
		changes = append(changes, "!! "+path)
	}
	for _, entry := range changes {
		if err := ctx.Err(); err != nil {
			return "", err
		}
		if len(entry) < 4 || entry[2] != ' ' {
			return "", fmt.Errorf("invalid worktree status %q", entry)
		}
		path := entry[3:]
		info, err := root.Lstat(path)
		if os.IsNotExist(err) && (entry[0] == 'D' || entry[1] == 'D') {
			fmt.Fprintf(h, "%q missing\n", entry)
			continue
		}
		if err != nil {
			return "", err
		}
		sum := sha256.New()
		switch {
		case info.Mode()&os.ModeSymlink != 0:
			target, err := root.Readlink(path)
			if err != nil {
				return "", err
			}
			io.WriteString(sum, target)
		case info.Mode().IsRegular():
			file, err := root.Open(path)
			if err != nil {
				return "", err
			}
			_, err = io.Copy(sum, file)
			file.Close()
			if err != nil {
				return "", err
			}
		default:
			return "", fmt.Errorf("cannot check %q before removal", path)
		}
		fmt.Fprintf(h, "%q %o %x\n", entry, info.Mode(), sum.Sum(nil))
	}
	return fmt.Sprintf("%x", h.Sum(nil)), nil
}
