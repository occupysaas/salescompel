package extract

import (
	"crypto/sha256"
	"encoding/csv"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"salescompel/internal/bundle"
)

const (
	stateVersion = 1
	// stateFile and journalDir live at the top of the partial folder and are
	// removed before the bundle is closed.
	stateFile  = "extract-state.json"
	journalDir = ".resume"
)

// runState is a run's progress, saved after every finished object so an
// interrupted run can continue (D83-09).
type runState struct {
	Version     int    `json:"version"`
	Fingerprint string `json:"fingerprint"`
	OrgID       string `json:"orgId"`
	Edition     string `json:"edition"`
	Until       string `json:"until"`
	// Covered is lower than Until when the source's deletion list had not
	// reached Until for some object; the next delta starts there.
	Covered      string                `json:"covered,omitempty"`
	Writer       bundle.WriterState    `json:"writer"`
	Done         map[string]bool       `json:"done"`
	Sum          Summary               `json:"summary"`
	HaveVersions bool                  `json:"haveVersions"`
	DocIDs       []string              `json:"docIds"`
	Delta        *bundle.ManifestDelta `json:"delta,omitempty"`
}

// coveredUntil is the time the bundle covers the source up to.
func (st *runState) coveredUntil() string {
	if st.Covered != "" {
		return st.Covered
	}
	return st.Until
}

// lowerCovered lowers the covered-until time to t, if t is earlier.
func (st *runState) lowerCovered(t time.Time) {
	if cur, err := time.Parse(time.RFC3339, st.coveredUntil()); err != nil || t.Before(cur) {
		st.Covered = t.UTC().Format(time.RFC3339)
	}
}

// fingerprint names the options a resumed run must repeat.
func fingerprint(o Options, host string) string {
	objects := make([]string, len(o.Objects))
	for i, n := range o.Objects {
		objects[i] = strings.ToLower(n)
	}
	sort.Strings(objects)
	since, base := "", ""
	if o.Delta != nil {
		since = o.Delta.Since.UTC().Format(time.RFC3339)
		if o.Delta.Base != nil {
			base = o.Delta.Base.ManifestSHA256
		}
	}
	sum := sha256.Sum256([]byte(fmt.Sprintf("%s|%s|%v|%v|%v|%s|%s|%s|%s", o.SourceKind, o.APIVersion, o.NoData, o.NoMetadata, o.NoFiles, strings.Join(objects, ","), since, base, host)))
	return hex.EncodeToString(sum[:])
}

// checkpoint marks step done and saves the state: a rename, so the file is
// whole or the earlier one.
func (r *run) checkpoint(step string) error {
	// A cancelled run stops here even when its last calls had already
	// answered; the step is then read again on resume.
	if err := r.ctx.Err(); err != nil {
		return err
	}
	r.st.Done[step] = true
	r.st.Writer = r.w.State()
	return r.save()
}

// save writes the state as it stands. The first save, before any object is
// done, lets a run cut off inside its first object resume too.
func (r *run) save() error {
	b, err := json.Marshal(r.st)
	if err != nil {
		return err
	}
	path := filepath.Join(r.partial, stateFile)
	if err := os.WriteFile(path+".tmp", b, 0o600); err != nil {
		return err
	}
	return os.Rename(path+".tmp", path)
}

// resume opens the interrupted run kept in the partial folder.
func (r *run) resume() error {
	b, err := os.ReadFile(filepath.Join(r.partial, stateFile))
	if err != nil {
		return fmt.Errorf("nothing to resume: %s holds no interrupted run; run without --resume", r.partial)
	}
	var st runState
	if err := json.Unmarshal(b, &st); err != nil || st.Version != stateVersion || st.Done == nil {
		return fmt.Errorf("the interrupted run in %s can't be read by this build; run without --resume to start over", r.partial)
	}
	if st.Fingerprint != fingerprint(r.o, r.c.base) {
		return fmt.Errorf("the interrupted run in %s used other options or another instance URL; repeat them, or run without --resume to start over", r.partial)
	}
	w, err := bundle.ResumeWriter(r.partial, bundle.ManifestSource{Kind: r.o.SourceKind, APIVersion: r.o.APIVersion}, st.Writer)
	if err != nil {
		return err
	}
	ents, err := os.ReadDir(r.partial)
	if err != nil {
		return err
	}
	for _, e := range ents {
		// A first-pass file of the object that was cut off.
		if !e.IsDir() && e.Name() != stateFile {
			if err := os.Remove(filepath.Join(r.partial, e.Name())); err != nil {
				return err
			}
		}
	}
	r.w, r.st = w, &st
	r.say("resuming: %d steps are already done", len(st.Done))
	return nil
}

// worthKeeping reports whether a failed run finished anything a later run
// can continue from.
func (r *run) worthKeeping() bool {
	if len(r.st.Done) > 0 {
		return true
	}
	ents, _ := os.ReadDir(filepath.Join(r.partial, journalDir))
	for _, e := range ents {
		if fi, err := e.Info(); err == nil && fi.Size() > 0 {
			return true
		}
	}
	return false
}

// dropState removes the resume files, which are not part of a bundle.
func (r *run) dropState() error {
	if err := os.RemoveAll(filepath.Join(r.partial, journalDir)); err != nil {
		return err
	}
	for _, name := range []string{stateFile, stateFile + ".tmp"} {
		if err := os.Remove(filepath.Join(r.partial, name)); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}
	return nil
}

// journal remembers, for one file object, which row's body is stored under
// which hash, so a resumed run downloads only what is missing. A nil journal
// remembers nothing.
type journal struct {
	path  string
	known map[string]string
	f     *os.File
	w     *csv.Writer
}

// openJournal reads the object's journal, if an interrupted run left one,
// and opens it for more.
func openJournal(partial, object string) (*journal, error) {
	dir := filepath.Join(partial, journalDir)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	j := &journal{path: filepath.Join(dir, object+".csv"), known: map[string]string{}}
	cut := false
	if b, err := os.ReadFile(j.path); err == nil {
		cr := csv.NewReader(strings.NewReader(string(b)))
		cr.FieldsPerRecord = -1
		for {
			row, err := cr.Read()
			if err != nil {
				break // the end, or a line cut off by the interruption
			}
			if len(row) == 2 {
				j.known[row[0]] = row[1]
			}
		}
		cut = len(b) > 0 && b[len(b)-1] != '\n'
	}
	f, err := os.OpenFile(j.path, os.O_WRONLY|os.O_CREATE|os.O_APPEND, 0o600)
	if err != nil {
		return nil, err
	}
	if cut {
		// Start on a new line, so the cut-off entry spoils only itself.
		if _, err := f.WriteString("\n"); err != nil {
			f.Close()
			return nil, err
		}
	}
	j.f, j.w = f, csv.NewWriter(f)
	return j, nil
}

// stored returns the hash of the body journaled for key when the bundle
// still holds it.
func (j *journal) stored(w *bundle.Writer, key string) (sha, reason string, err error) {
	if j == nil {
		return "", "", nil
	}
	sha, ok := j.known[key]
	if !ok {
		return "", "", nil
	}
	if ok, err = w.Adopt(sha); err != nil || !ok {
		return "", "", err
	}
	return sha, "", nil
}

func (j *journal) add(key, sha string) error {
	if j == nil {
		return nil
	}
	if err := j.w.Write([]string{key, sha}); err != nil {
		return err
	}
	j.w.Flush()
	return j.w.Error()
}

// close closes the journal. The file stays until the bundle is finished: the
// object is not safe before its checkpoint, which comes after this.
func (j *journal) close() error {
	if j == nil {
		return nil
	}
	return j.f.Close()
}
