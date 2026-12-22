package load

import (
	"context"
	"encoding/csv"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5"
)

// OutcomeSource hands fn every failed and skipped row, ordered by object
// then row number.
type OutcomeSource func(fn func(object string, o Outcome) error) error

// RunOutcomes is the OutcomeSource of run's stored row outcomes.
func RunOutcomes(ctx context.Context, db DB, run *Run) OutcomeSource {
	return func(fn func(string, Outcome) error) error {
		return withTenant(ctx, db, run.Tenant, func(tx pgx.Tx) error {
			rows, err := tx.Query(ctx, `SELECT object,row_no,coalesce(source_id,''),outcome,coalesce(code,''),coalesce(fields,'{}')
				FROM sc_load.row_outcomes WHERE tenant_id=$1 AND run_id=$2 AND outcome IN ('failed','skipped') ORDER BY object,row_no`, run.Tenant, run.ID)
			if err != nil {
				return err
			}
			defer rows.Close()
			for rows.Next() {
				var object string
				var o Outcome
				if err := rows.Scan(&object, &o.Row, &o.SourceID, &o.Kind, &o.Code, &o.Fields); err != nil {
					return err
				}
				if err := fn(object, o); err != nil {
					return err
				}
			}
			return rows.Err()
		})
	}
}

// errorsHeader is the errors/<Object>.csv header.
var errorsHeader = []string{"Row", "SourceId", "Code", "Message", "Fields"}

// WriteReports writes load-report.json, load-report.md and one
// errors/<Object>.csv per object with a failed or skipped row into dir,
// each through a temporary file and a rename, so a reader never sees half
// a file. Error files of objects with no such rows any more, and temp
// files a crashed write left, are removed.
func WriteReports(dir string, r Report, outcomes OutcomeSource) error {
	if err := os.MkdirAll(filepath.Join(dir, "errors"), 0o755); err != nil {
		return err
	}
	raw, err := json.MarshalIndent(r, "", "  ")
	if err != nil {
		return err
	}
	if err := writeAtomic(filepath.Join(dir, "load-report.json"), append(raw, '\n')); err != nil {
		return err
	}
	if err := writeAtomic(filepath.Join(dir, "load-report.md"), []byte(renderMarkdown(r))); err != nil {
		return err
	}
	written, err := writeErrorFiles(filepath.Join(dir, "errors"), outcomes)
	if err != nil {
		return err
	}
	entries, err := os.ReadDir(filepath.Join(dir, "errors"))
	if err != nil {
		return err
	}
	for _, e := range entries {
		// Stale error files, and temp files a crashed write left.
		if name := e.Name(); strings.HasPrefix(name, ".tmp-") || strings.HasSuffix(name, ".csv") && !written[name] {
			if err := os.Remove(filepath.Join(dir, "errors", name)); err != nil {
				return err
			}
		}
	}
	return nil
}

// errorFile is one errors/<Object>.csv being written to its temp file.
type errorFile struct {
	f    *os.File
	w    *csv.Writer
	path string
}

func (e *errorFile) finish() error {
	e.w.Flush()
	err := e.w.Error()
	if err == nil {
		err = e.f.Sync()
	}
	err = errors.Join(err, e.f.Close())
	if err != nil {
		os.Remove(e.f.Name())
		return err
	}
	return os.Rename(e.f.Name(), e.path)
}

func writeErrorFiles(dir string, outcomes OutcomeSource) (map[string]bool, error) {
	written := map[string]bool{}
	var cur *errorFile
	var curObject string
	err := outcomes(func(object string, o Outcome) error {
		if cur == nil || object != curObject {
			if cur != nil {
				if err := cur.finish(); err != nil {
					cur = nil
					return err
				}
			}
			name := safeFileName(object) + ".csv"
			f, err := os.CreateTemp(dir, ".tmp-"+name+"-*")
			if err != nil {
				cur = nil
				return err
			}
			cur, curObject = &errorFile{f: f, w: csv.NewWriter(f), path: filepath.Join(dir, name)}, object
			written[name] = true
			if err := cur.w.Write(errorsHeader); err != nil {
				return err
			}
		}
		return cur.w.Write([]string{strconv.FormatInt(o.Row, 10), o.SourceID, o.Code, message(o.Code), strings.Join(o.Fields, ";")})
	})
	if cur != nil {
		if err == nil {
			err = cur.finish()
		} else {
			cur.f.Close()
			os.Remove(cur.f.Name())
		}
	}
	return written, err
}

// safeFileName keeps an object API name usable as a file name.
func safeFileName(object string) string {
	return strings.Map(func(r rune) rune {
		if r == '/' || r == '\\' || r == 0 || r == ':' {
			return '_'
		}
		return r
	}, object)
}

// writeAtomic writes data to path through a temporary file in its folder.
func writeAtomic(path string, data []byte) error {
	f, err := os.CreateTemp(filepath.Dir(path), ".tmp-"+filepath.Base(path)+"-*")
	if err != nil {
		return err
	}
	if _, err = f.Write(data); err == nil {
		err = f.Sync()
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		os.Remove(f.Name())
		return err
	}
	return os.Rename(f.Name(), path)
}
