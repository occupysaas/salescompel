package extract

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

// PrepareOut checks the output path before anything is read from the org and
// returns it cleaned. The path must be a new or empty directory, or, with
// force, a non-empty directory. A file, "." or "/" is never accepted, and
// neither is a left-over <out>.old from an earlier forced run.
func PrepareOut(out string, force bool) (string, error) {
	if out == "" {
		return "", errors.New("output directory is required")
	}
	clean := filepath.Clean(out)
	if b := filepath.Base(clean); b == "." || b == ".." || b == string(filepath.Separator) {
		return "", fmt.Errorf("%s is not a usable output directory", out)
	}
	if _, err := os.Lstat(clean + ".old"); err == nil {
		return "", fmt.Errorf("%s.old exists from an earlier run; remove or rename it first", clean)
	} else if !errors.Is(err, os.ErrNotExist) {
		return "", err
	}
	fi, err := os.Lstat(clean)
	if errors.Is(err, os.ErrNotExist) {
		return clean, nil
	}
	if err != nil {
		return "", err
	}
	if !fi.IsDir() {
		return "", fmt.Errorf("%s exists and is not a directory", clean)
	}
	ents, err := os.ReadDir(clean)
	if err != nil {
		return "", err
	}
	if len(ents) > 0 && !force {
		return "", fmt.Errorf("%s exists and is not empty; use --force to replace it", clean)
	}
	return clean, nil
}

// install renames partial to out. A non-empty out is moved aside only with
// force, and removed only after the new folder is in place.
func install(partial, out string, force bool) error {
	fi, err := os.Lstat(out)
	if err != nil {
		return os.Rename(partial, out)
	}
	if !fi.IsDir() {
		return fmt.Errorf("%s exists and is not a directory", out)
	}
	ents, err := os.ReadDir(out)
	if err != nil {
		return err
	}
	if len(ents) > 0 && !force {
		return fmt.Errorf("%s exists and is not empty; use --force to replace it", out)
	}
	old := out + ".old"
	if _, err := os.Lstat(old); err == nil {
		return fmt.Errorf("%s exists; remove or rename it first", old)
	}
	if err := os.Rename(out, old); err != nil {
		return err
	}
	if err := os.Rename(partial, out); err != nil {
		if rerr := os.Rename(old, out); rerr != nil {
			return errors.Join(err, fmt.Errorf("could not restore %s; the previous output is in %s", out, old))
		}
		return err
	}
	return os.RemoveAll(old)
}
