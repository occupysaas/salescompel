package bundle

import (
	"archive/zip"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
)

// ReadManifest reads only manifest.json of the bundle at path, a folder or a
// ZIP, and returns it with its SHA-256. Nothing else in the bundle is read
// or checked, so it is quick on a large bundle.
func ReadManifest(path string) (*Manifest, string, error) {
	st, err := os.Stat(path)
	if err != nil {
		return nil, "", err
	}
	var r io.ReadCloser
	if st.IsDir() {
		if r, err = os.Open(filepath.Join(path, "manifest.json")); err != nil {
			return nil, "", fmt.Errorf("%s is not a bundle: it has no manifest.json", path)
		}
	} else {
		z, err := zip.OpenReader(path)
		if err != nil {
			return nil, "", fmt.Errorf("%s is not a bundle folder or ZIP", path)
		}
		defer z.Close()
		for _, f := range z.File {
			if f.Name == "manifest.json" {
				if r, err = f.Open(); err != nil {
					return nil, "", err
				}
				break
			}
		}
		if r == nil {
			return nil, "", fmt.Errorf("%s is not a bundle: it has no manifest.json", path)
		}
	}
	b, err := io.ReadAll(io.LimitReader(r, maxManifestSize+1))
	if cerr := r.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return nil, "", err
	}
	if len(b) > maxManifestSize {
		return nil, "", errors.New("manifest is too large")
	}
	m, problem := parseManifest(b)
	if problem != "" {
		return nil, "", fmt.Errorf("%s: %s", path, problem)
	}
	sum := sha256.Sum256(b)
	return m, hex.EncodeToString(sum[:]), nil
}
