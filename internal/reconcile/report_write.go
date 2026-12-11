package reconcile

import (
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

type diffFile struct {
	file *os.File
	csv  *csv.Writer
}
type DiffWriter struct {
	dir   string
	files map[string]diffFile
}

func NewDiffWriter(dir string) (*DiffWriter, error) {
	path := filepath.Join(dir, "differences")
	if err := os.MkdirAll(path, 0700); err != nil {
		return nil, err
	}
	return &DiffWriter{path, map[string]diffFile{}}, nil
}
func (w *DiffWriter) Write(object string, d Difference) error {
	return w.write(object, d, Explained(d.Code))
}
func (w *DiffWriter) WriteLoadOutcome(object string, d Difference) error {
	return w.write(object, d, true)
}
func (w *DiffWriter) write(object string, d Difference, explained bool) error {
	if w.files == nil {
		return os.ErrClosed
	}
	if !filepath.IsLocal(object) || filepath.Base(object) != object || object == "." {
		return fmt.Errorf("invalid difference object name %q", object)
	}
	out, ok := w.files[object]
	if !ok {
		f, err := os.OpenFile(filepath.Join(w.dir, object+".csv"), os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0600)
		if err != nil {
			return err
		}
		out = diffFile{f, csv.NewWriter(f)}
		w.files[object] = out
		if err := out.csv.Write([]string{"Row", "SourceId", "TargetId", "Code", "Explained", "Fields"}); err != nil {
			return err
		}
	}
	return out.csv.Write([]string{strconv.FormatInt(d.Row, 10), d.SourceID, d.TargetID, d.Code, strconv.FormatBool(explained), strings.Join(d.Fields, ";")})
}
func (w *DiffWriter) Close() error {
	var err error
	for _, out := range w.files {
		out.csv.Flush()
		err = errors.Join(err, out.csv.Error(), out.file.Close())
	}
	w.files = nil
	return err
}
func WriteReport(dir string, r Report, force bool) error {
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	if !force {
		entries, err := os.ReadDir(dir)
		if err != nil {
			return err
		}
		if len(entries) > 0 {
			return fmt.Errorf("report directory %q is not empty", dir)
		}
	}
	r.Format = "salescompel-reconcile-report"
	r.Version = 1
	data, err := json.MarshalIndent(r, "", "  ")
	if err != nil {
		return err
	}
	if err = os.WriteFile(filepath.Join(dir, "reconcile-report.json"), append(data, '\n'), 0600); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dir, "reconcile-report.md"), []byte(markdown(r)), 0600)
}
