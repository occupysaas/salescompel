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

var errorsHeader = []string{"Row", "SourceId", "Code", "Message", "Fields"}

var conflictsHeader = []string{"SourceId", "TargetId", "EditedAt", "Fields"}

// WriteReports writes the JSON and Markdown reports and per-object CSVs,
// each through a temporary file and a rename, so a reader never sees half
// a file. CSV files of objects with no such rows any more, and temp
// files a crashed write left, are removed.
func WriteReports(dir string, r Report, outcomes OutcomeSource) error {
	if err := os.MkdirAll(dir, 0o755); err != nil {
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
	err = writeObjectFiles(filepath.Join(dir, "errors"), errorsHeader, func(write csvRow) error {
		return outcomes(func(object string, o Outcome) error {
			return write(object, []string{strconv.FormatInt(o.Row, 10), o.SourceID, o.Code, message(o.Code), strings.Join(o.Fields, ";")})
		})
	})
	if err != nil {
		return err
	}
	conflicts := filepath.Join(dir, "conflicts")
	if r.Delta == nil || r.Delta.ConflictsKept == 0 {
		return removeStaleFiles(conflicts, nil)
	}
	return writeObjectFiles(conflicts, conflictsHeader, func(write csvRow) error {
		for _, c := range r.Delta.Conflicts {
			if c.Code != codeConflictKept {
				continue
			}
			if err := write(c.Object, []string{c.SourceID, c.TargetID, c.EditedAt, strings.Join(c.Fields, ";")}); err != nil {
				return err
			}
		}
		return nil
	})
}

func removeStaleFiles(dir string, written map[string]bool) error {
	entries, err := os.ReadDir(dir)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	for _, e := range entries {
		// Stale CSV files, and temp files a crashed write left.
		if name := e.Name(); strings.HasPrefix(name, ".tmp-") || strings.HasSuffix(name, ".csv") && !written[name] {
			if err := os.Remove(filepath.Join(dir, name)); err != nil {
				return err
			}
		}
	}
	return nil
}

// objectFileWriter is one CSV being written to its temp file.
type objectFileWriter struct {
	f    *os.File
	w    *csv.Writer
	path string
}

func (e *objectFileWriter) finish() error {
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

type csvRow func(object string, cells []string) error

// Rows arrive grouped by object, so only one temporary file is open.
func writeObjectFiles(dir string, header []string, rows func(csvRow) error) error {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	written := map[string]bool{}
	var cur *objectFileWriter
	var curObject string
	err := rows(func(object string, cells []string) error {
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
			cur, curObject = &objectFileWriter{f: f, w: csv.NewWriter(f), path: filepath.Join(dir, name)}, object
			written[name] = true
			if err := cur.w.Write(header); err != nil {
				return err
			}
		}
		return cur.w.Write(cells)
	})
	if cur != nil {
		if err == nil {
			err = cur.finish()
		} else {
			cur.f.Close()
			os.Remove(cur.f.Name())
		}
	}
	if err != nil {
		return err
	}
	return removeStaleFiles(dir, written)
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
