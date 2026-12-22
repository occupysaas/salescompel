package load

import (
	"context"
	"errors"
	"fmt"
	"io"
	"math"
	"slices"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5"
	"salescompel/internal/bundle"
	"salescompel/internal/metadata"
	"salescompel/internal/records"
)

const (
	phaseFiles = "files"
	filesPass  = 1
	// fileChunk is the rows per chunk in the files phase: bodies are large.
	fileChunk = 20

	codeFileMissing = "file-missing"
	codeFileCorrupt = "file-corrupt"
)

// fileChunkSize is the files chunk: 20 rows, or less when --chunk asks.
func (l *Loader) fileChunkSize() int {
	if l.opts.Chunk > 0 && l.opts.Chunk < fileChunk {
		return l.opts.Chunk
	}
	return fileChunk
}

// loadFiles runs the files phase (spec "Loading files"): Attachments, then
// ContentVersions (oldest version of each document first), then
// ContentDocumentLinks, in chunks that commit their records, blobs, ID map
// rows, outcomes and checkpoint together. A rerun resumes each step after
// its checkpoint; a completed phase isn't run again.
func (l *Loader) loadFiles(ctx context.Context) error {
	if l.run.Done(phaseFiles) {
		return nil
	}
	if err := l.resolveActor(ctx); err != nil {
		return err
	}
	cat, plan, err := l.buildPlan(ctx)
	if err != nil {
		return err
	}
	for _, object := range plan.Files {
		file := objectFile(l.in, object)
		if file == nil {
			continue
		}
		if err := l.loadFileObject(ctx, cat, object, file); err != nil {
			return fmt.Errorf("files %s: %w", object, err)
		}
	}
	return withTenant(ctx, l.db, l.run.Tenant, func(tx pgx.Tx) error {
		return l.run.CompletePhase(ctx, tx, phaseFiles)
	})
}

// fileLoad is one files step in progress.
type fileLoad struct {
	l          *Loader
	object     string
	shape      *rowShape
	delta      *deltaShape
	special    map[string]int // lookup columns the step resolves itself
	header     []string
	urlCol     int // ContentUrl or -1
	docObject  metadata.Object
	checkpoint int64
	counts     StepCounts
	canRead    map[string]bool
}

// ownLookups are the polymorphic and document lookups the files phase
// resolves itself: a polymorphic one may name any loaded object, and a
// version's document is created by its first version.
var ownLookups = map[string]bool{"ParentId": true, "LinkedEntityId": true, "ContentDocumentId": true, "FirstPublishLocationId": true}

// derivedFileFields are stored columns the record service computes.
var derivedFileFields = map[string]bool{"FileType": true, "FileExtension": true, "ContentSize": true, "Checksum": true,
	"VersionNumber": true, "IsLatest": true, "BodyLength": true, "LatestPublishedVersionId": true}

func (l *Loader) loadFileObject(ctx context.Context, cat metadata.Snapshot, object string, file *bundle.ObjectFile) error {
	checkpoint, counts, done, _, err := l.readStepAt(ctx, phaseFiles, filesPass, object)
	if err != nil || done {
		return err
	}
	o, err := cat.Object(object)
	if err != nil {
		return err
	}
	docObject, err := cat.Object("ContentDocument")
	if err != nil {
		return err
	}
	header, problems := file.Header()
	if err := problemError(problems); err != nil {
		return err
	}
	shape := newRowShape(o, header, nil)
	fl := &fileLoad{l: l, object: object, shape: shape, special: map[string]int{}, header: header,
		urlCol: colIndex(header, "ContentUrl"), docObject: docObject, checkpoint: checkpoint, counts: counts, canRead: map[string]bool{}}
	if l.isDelta() {
		fl.delta = newDeltaShape(o, header, false)
	}
	cols := shape.cols[:0]
	for _, c := range shape.cols {
		if ownLookups[c.Field.Name] {
			fl.special[c.Field.Name] = c.Index
			continue
		}
		cols = append(cols, c)
	}
	shape.cols = cols
	kept := []string{}
	for _, name := range shape.ignored {
		if !derivedFileFields[name] {
			kept = append(kept, name)
		}
	}
	fl.counts.IgnoredColumns = kept
	commit := func(rows []sourceRow, final bool) error { return fl.commit(ctx, rows, final) }
	if object == "ContentVersion" {
		return fl.streamVersions(file, header, commit)
	}
	return streamChunksOf(l.fileChunkSize(), file, checkpoint, commit)
}

// fileShaColumn names the bundle column that holds a binary's SHA-256.
const fileShaColumn = "SalesCompelFileSha256"

func colIndex(header []string, name string) int {
	for i, h := range header {
		if strings.EqualFold(strings.TrimSpace(h), name) {
			return i
		}
	}
	return -1
}

// versionKey is what a ContentVersion's place in the load order needs.
type versionKey struct {
	row    int64
	doc    string
	number float64
}

// streamVersions hands versions to commit sorted by (ContentDocumentId,
// VersionNumber), ties by row. Memory is bounded by one small key per row,
// never by the rows themselves: a first scan keeps (row, document, version
// number) per row and sorts those. The checkpoint counts rows in that order,
// which is the row number when the file is already sorted (an export's
// usual shape, streamed in one pass). Otherwise each chunk's rows are
// fetched by number with a scan that stops at the last one it needs.
func (fl *fileLoad) streamVersions(file *bundle.ObjectFile, header []string, commit func([]sourceRow, bool) error) error {
	docCol, numCol := colIndex(header, "ContentDocumentId"), colIndex(header, "VersionNumber")
	var keys []versionKey
	problems, err := file.Rows(func(n int, rec []string) error {
		doc := strings.TrimSpace(cell(rec, docCol))
		if k, ok := mapKey(doc); ok {
			doc = k
		}
		num, _ := strconv.ParseFloat(strings.TrimSpace(cell(rec, numCol)), 64)
		if math.IsNaN(num) {
			num = 0
		}
		keys = append(keys, versionKey{int64(n), doc, num})
		return nil
	})
	if err != nil {
		return err
	}
	if err := problemError(problems); err != nil {
		return err
	}
	cmp := func(a, b versionKey) int {
		switch {
		case a.doc == "" || b.doc == "":
			return int(a.row - b.row) // no document: keep file order
		case a.doc != b.doc:
			return strings.Compare(a.doc, b.doc)
		case a.number != b.number:
			if a.number < b.number {
				return -1
			}
			return 1
		}
		return int(a.row - b.row)
	}
	// Rows without a document sort among themselves by row but must not
	// break the order of the rest, so order them as one group by row.
	slices.SortStableFunc(keys, func(a, b versionKey) int {
		switch {
		case (a.doc == "") != (b.doc == ""):
			if a.doc == "" {
				return -1
			}
			return 1
		}
		return cmp(a, b)
	})
	sorted := true
	for i, k := range keys {
		if k.row != int64(i+1) {
			sorted = false
			break
		}
	}
	if sorted {
		return streamChunksOf(fl.l.fileChunkSize(), file, fl.checkpoint, commit)
	}
	size := fl.l.fileChunkSize()
	for start := int(fl.checkpoint); ; start += versionWindow {
		wend := min(start+versionWindow, len(keys))
		rows, err := fetchRows(file, keys[start:wend])
		if err != nil {
			return err
		}
		for i := 0; ; i += size {
			cend := min(i+size, len(rows))
			last := wend == len(keys) && cend == len(rows)
			if err := commit(rows[i:cend], last); err != nil || last {
				return err
			}
			if cend == len(rows) {
				break
			}
		}
	}
}

// versionWindow is how many sorted versions one scan fetches in the unsorted
// case; the window is then committed in chunks. Only row cells are held,
// never binaries.
var versionWindow = 2000

var errFetched = errors.New("fetched")

// fetchRows reads the rows named by keys, in keys' order.
func fetchRows(file *bundle.ObjectFile, keys []versionKey) ([]sourceRow, error) {
	want := make(map[int64]int, len(keys))
	var last int64
	for i, k := range keys {
		want[k.row] = i
		last = max(last, k.row)
	}
	rows := make([]sourceRow, len(keys))
	found := 0
	problems, err := file.Rows(func(n int, rec []string) error {
		if i, ok := want[int64(n)]; ok {
			rows[i] = sourceRow{int64(n), slices.Clone(rec)}
			found++
		}
		if int64(n) >= last {
			return errFetched
		}
		return nil
	})
	if err != nil && !errors.Is(err, errFetched) {
		return nil, err
	}
	if err := problemError(problems); err != nil {
		return nil, err
	}
	if found != len(keys) {
		return nil, fmt.Errorf("%w: input changed while loading", ErrInputProblem)
	}
	return rows, nil
}

// commit runs one chunk in one records transaction; see objectLoad.commit.
func (fl *fileLoad) commit(ctx context.Context, rows []sourceRow, final bool) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	l := fl.l
	ids := l.idMap()
	checkpoint := fl.checkpoint + int64(len(rows))
	if fl.object != "ContentVersion" && len(rows) > 0 {
		checkpoint = rows[len(rows)-1].n
	}
	var counts StepCounts
	err := l.records.Within(ctx, l.principal(), func(tx pgx.Tx, ops *records.Tx) error {
		if l.delta.Rerun && len(rows) > 0 {
			// Version sorting can put nonconsecutive CSV rows in this chunk.
			numbers := make([]int64, len(rows))
			for i, r := range rows {
				numbers[i] = r.n
			}
			if err := fl.delta.readKept(tx.Query(ctx, keptRowsSQL+"row_no=ANY($5)",
				l.run.Tenant, l.delta.BaseRun, fl.object, codeConflictKept, numbers)); err != nil {
				return err
			}
		}
		counts = fl.counts.clone()
		outs := make([]Outcome, 0, len(rows))
		b := &rowBuilder{tx: tx, ids: ids, shape: fl.shape, canRead: fl.canRead, actorID: l.actor.id, tenantID: l.run.Tenant}
		for _, r := range rows {
			o, warns, err := fl.row(ctx, tx, ops, b, r)
			if err != nil {
				return fmt.Errorf("row %d: %w", r.n, err)
			}
			counts.add(o, warns)
			outs = append(outs, o)
		}
		counts.addDerived(ops.DeferredTouches())
		counts.InputRows = checkpoint
		return l.saveStepAt(ctx, tx, phaseFiles, filesPass, fl.object, checkpoint, counts, final, outs)
	})
	if err != nil {
		ids.Reset()
		return err
	}
	fl.counts, fl.checkpoint = counts, checkpoint
	if len(rows) > 0 && l.opts.Progress != nil {
		fmt.Fprintf(l.opts.Progress, "files %s pass %d: %d rows committed\n", fl.object, filesPass, checkpoint)
	}
	return nil
}

// countingReader counts what the store takes and keeps the source's read
// error, which the store would take for the end of a short body.
type countingReader struct {
	r   io.Reader
	n   int64
	err error
}

func (c *countingReader) Read(p []byte) (int, error) {
	n, err := c.r.Read(p)
	c.n += int64(n)
	if err != nil && err != io.EOF {
		c.err = err
	}
	return n, err
}
