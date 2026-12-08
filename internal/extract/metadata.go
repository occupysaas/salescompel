package extract

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/base64"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"path"
	"sort"
	"strings"
	"time"

	"salescompel/internal/bundle"
)

// MetadataResult is what ExtractMetadata found.
type MetadataResult struct {
	Namespace    string
	Components   int
	Inaccessible []bundle.InaccessibleEntry
}

var folderTypes = map[string][]string{
	"Report":        {"ReportFolder"},
	"Dashboard":     {"DashboardFolder"},
	"Document":      {"DocumentFolder"},
	"EmailTemplate": {"EmailFolder", "EmailTemplateFolder"},
}

// typeMembers keeps the member names per type in first-seen order.
type typeMembers struct {
	order []string
	set   map[string]map[string]bool
	list  map[string][]string
}

func newTypeMembers() *typeMembers {
	return &typeMembers{set: map[string]map[string]bool{}, list: map[string][]string{}}
}

func (t *typeMembers) add(typ, member string) {
	if t.set[typ] == nil {
		t.set[typ] = map[string]bool{}
		t.order = append(t.order, typ)
	}
	if !t.set[typ][member] {
		t.set[typ][member] = true
		t.list[typ] = append(t.list[typ], member)
	}
}

func (t *typeMembers) types(only string) []packageType {
	var out []packageType
	for _, name := range t.order {
		if only == "" || only == name {
			out = append(out, packageType{Name: name, Members: t.list[name]})
		}
	}
	return out
}

// ExtractMetadata retrieves the org's metadata into metadata/ of w.
func ExtractMetadata(ctx context.Context, c *Client, w *bundle.Writer, apiVersion string, poll time.Duration, deadline time.Duration) (MetadataResult, error) {
	var res MetadataResult
	var desc describeMetadataResp
	if err := c.SOAP(ctx, describeMetadataReq{Version: apiVersion}, &desc); err != nil {
		if code, ok := retrieveFailCode(err); ok {
			res.Inaccessible = append(res.Inaccessible, retrieveFailedEntry("", code))
			return res, nil
		}
		return res, fmt.Errorf("metadata describe: %w", err)
	}
	res.Namespace = strings.TrimSpace(desc.Namespace)

	members := newTypeMembers()
	listFail := func(typ string, err error) error {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if errors.Is(err, ErrUnauthorized) {
			return err
		}
		res.Inaccessible = append(res.Inaccessible, bundle.InaccessibleEntry{
			Area: "metadata", Type: typ, Reason: "list failed: " + errCode(err)})
		return nil
	}
	for _, o := range desc.Objects {
		if o.Name == "" {
			continue
		}
		if !o.InFolder {
			members.add(o.Name, "*")
		}
		switch {
		case o.Name == "CustomObject":
			names, err := listMetadata(ctx, c, apiVersion, o.Name, "")
			if err != nil {
				if e := listFail(o.Name, err); e != nil {
					return res, e
				}
			}
			for _, n := range names {
				members.add(o.Name, n)
			}
		case o.InFolder && folderTypes[o.Name] == nil:
			res.Inaccessible = append(res.Inaccessible, bundle.InaccessibleEntry{
				Area: "metadata", Type: o.Name, Reason: "folder type not supported"})
		case o.InFolder:
			seen := map[string]bool{}
			for _, ft := range folderTypes[o.Name] {
				folders, err := listMetadata(ctx, c, apiVersion, ft, "")
				if err != nil {
					if e := listFail(ft, err); e != nil {
						return res, e
					}
					continue
				}
				for _, f := range folders {
					members.add(ft, f)
					if seen[f] {
						continue
					}
					seen[f] = true
					items, err := listMetadata(ctx, c, apiVersion, o.Name, f)
					if err != nil {
						if e := listFail(o.Name, err); e != nil {
							return res, e
						}
						continue
					}
					for _, it := range items {
						members.add(o.Name, it)
					}
				}
			}
		}
	}

	start := time.Now()
	dirs := map[string]string{}
	for _, o := range desc.Objects {
		if o.Directory != "" && o.Name != "" {
			dirs[o.Directory] = o.Name
		}
	}
	rt := &retriever{c: c, w: w, seen: map[string]bool{}, ver: apiVersion, poll: poll, deadline: deadline, start: start, dirs: dirs}
	rr, err := rt.once(ctx, members.types(""))
	if err != nil {
		if code, ok := retrieveFailCode(err); ok {
			res.Inaccessible = append(res.Inaccessible, retrieveFailedEntry("", code))
			return res, nil
		}
		if !errors.Is(err, errRetrieveLimit) {
			return res, err
		}
		rr = &retrieved{}
		for _, t := range members.types("") {
			one, err := rt.once(ctx, []packageType{t})
			if errors.Is(err, errRetrieveLimit) {
				res.Inaccessible = append(res.Inaccessible, bundle.InaccessibleEntry{
					Area: "metadata", Type: t.Name, Reason: "too many files to retrieve"})
				continue
			}
			if code, ok := retrieveFailCode(err); ok {
				res.Inaccessible = append(res.Inaccessible, retrieveFailedEntry(t.Name, code))
				continue
			}
			if err != nil {
				return res, err
			}
			rr.merge(one)
		}
	}
	res.Inaccessible = append(res.Inaccessible, rr.problems...)
	res.Components = len(rr.files)
	if err := writePackageXML(w, apiVersion, rr.got); err != nil {
		return res, err
	}
	return res, nil
}

// retrieveFailedError is a retrieve that finished with a non-limit failure.
type retrieveFailedError struct{ code string }

func (e retrieveFailedError) Error() string { return "metadata retrieve failed: " + e.code }

// retrieveFailCode returns the code of a describe or retrieve failure that
// becomes an inaccessible entry. A lost session, a request limit,
// cancellation and local failures (deadline, zip, bundle write) abort.
func retrieveFailCode(err error) (string, bool) {
	if err == nil || errors.Is(err, ErrUnauthorized) || errors.Is(err, ErrLimit) {
		return "", false
	}
	var rf retrieveFailedError
	if errors.As(err, &rf) {
		return rf.code, true
	}
	var ae *APIError
	if errors.As(err, &ae) {
		return ae.Code, true
	}
	return "", false
}

func retrieveFailedEntry(typ, code string) bundle.InaccessibleEntry {
	return bundle.InaccessibleEntry{Area: "metadata", Type: typ, Reason: "retrieve failed: " + code}
}

func errCode(err error) string {
	var ae *APIError
	if errors.As(err, &ae) {
		return ae.Code
	}
	return "ERROR"
}

func listMetadata(ctx context.Context, c *Client, ver, typ, folder string) ([]string, error) {
	var out listMetadataResp
	if err := c.SOAP(ctx, listMetadataReq{Queries: listQuery{Type: typ, Folder: folder}, Version: ver}, &out); err != nil {
		return nil, err
	}
	var names []string
	for _, r := range out.Results {
		if r.FullName != "" {
			names = append(names, r.FullName)
		}
	}
	return names, nil
}

var errRetrieveLimit = errors.New("metadata retrieve exceeded a limit")

type retrieved struct {
	got      map[string]map[string]bool
	files    map[string]bool
	problems []bundle.InaccessibleEntry
}

func (r *retrieved) merge(o *retrieved) {
	if r.got == nil {
		r.got = map[string]map[string]bool{}
	}
	for t, ms := range o.got {
		if r.got[t] == nil {
			r.got[t] = map[string]bool{}
		}
		for m := range ms {
			r.got[t][m] = true
		}
	}
	if r.files == nil {
		r.files = map[string]bool{}
	}
	for f := range o.files {
		r.files[f] = true
	}
	r.problems = append(r.problems, o.problems...)
}

// maxRetrieveBytes caps the declared uncompressed size of one retrieve zip.
const maxRetrieveBytes = 4 << 30

type retriever struct {
	c        *Client
	w        *bundle.Writer
	seen     map[string]bool // lowercase bundle paths already written
	ver      string
	poll     time.Duration
	deadline time.Duration
	start    time.Time
	dirs     map[string]string // describeMetadata directoryName -> type
}

// once runs one retrieve, polls it, and writes its files.
func (rt *retriever) once(ctx context.Context, types []packageType) (*retrieved, error) {
	c, ver, poll, deadline, start := rt.c, rt.ver, rt.poll, rt.deadline, rt.start
	var started retrieveResp
	req := retrieveReq{Request: retrieveRequest{APIVersion: ver, SinglePackage: true, Types: types}}
	if err := c.SOAP(ctx, req, &started); err != nil {
		return nil, fmt.Errorf("metadata retrieve: %w", err)
	}
	var st retrieveStatus
	for {
		st = retrieveStatus{}
		if err := c.SOAP(ctx, checkRetrieveStatusReq{ID: started.ID, IncludeZip: true}, &st); err != nil {
			return nil, fmt.Errorf("metadata retrieve status: %w", err)
		}
		if st.Done {
			break
		}
		if time.Since(start) >= deadline {
			return nil, errors.New("metadata retrieve did not finish before the deadline")
		}
		t := time.NewTimer(poll)
		select {
		case <-ctx.Done():
			t.Stop()
			return nil, ctx.Err()
		case <-t.C:
		}
	}
	if !strings.EqualFold(st.Status, "Succeeded") {
		if st.ErrorCode == "LIMIT_EXCEEDED" || strings.Contains(strings.ToLower(st.ErrorMsg), "limit") {
			return nil, errRetrieveLimit
		}
		return nil, retrieveFailedError{safeCode(st.ErrorCode)}
	}
	r := &retrieved{got: map[string]map[string]bool{}, files: map[string]bool{}}
	for _, m := range st.Messages {
		e := bundle.InaccessibleEntry{Area: "metadata", Reason: strings.TrimSpace(m.Problem)}
		if e.Reason == "" {
			e.Reason = "retrieve reported a problem"
		}
		if dir, _, ok := strings.Cut(strings.TrimPrefix(m.FileName, "unpackaged/"), "/"); ok {
			e.Type = rt.dirs[dir]
		}
		r.problems = append(r.problems, e)
	}
	for _, f := range st.Files {
		if f.Type == "Package" || f.Type == "" {
			continue
		}
		if r.got[f.Type] == nil {
			r.got[f.Type] = map[string]bool{}
		}
		r.got[f.Type][f.FullName] = true
		r.files[strings.ToLower(f.FileName)] = true
	}
	zipB64 := st.ZipFile
	st = retrieveStatus{}
	raw, err := decodeBase64(zipB64)
	zipB64 = ""
	if err != nil {
		return nil, errors.New("metadata retrieve returned an invalid zip")
	}
	if err := unzipInto(rt.w, raw, rt.seen); err != nil {
		return nil, err
	}
	return r, nil
}

func decodeBase64(s string) ([]byte, error) {
	buf := bytes.NewBuffer(make([]byte, 0, len(s)*3/4+3))
	if _, err := io.Copy(buf, base64.NewDecoder(base64.StdEncoding, strings.NewReader(s))); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// zipTarget maps an archive entry name to its bundle path, or "" to skip it.
func zipTarget(name string) (string, error) {
	if strings.Contains(name, `\`) || strings.HasPrefix(name, "/") {
		return "", fmt.Errorf("metadata zip entry %q has an unsafe path", name)
	}
	for _, seg := range strings.Split(name, "/") {
		if seg == ".." {
			return "", fmt.Errorf("metadata zip entry %q has an unsafe path", name)
		}
	}
	if strings.HasSuffix(name, "/") {
		return "", nil
	}
	rel := strings.TrimPrefix(name, "unpackaged/")
	rel = path.Clean(rel)
	if strings.EqualFold(rel, "package.xml") || rel == "." {
		return "", nil
	}
	return "metadata/" + rel, nil
}

func unzipInto(w *bundle.Writer, raw []byte, seen map[string]bool) error {
	zr, err := zip.NewReader(bytes.NewReader(raw), int64(len(raw)))
	if err != nil {
		return errors.New("metadata retrieve returned an invalid zip")
	}
	var total uint64
	for _, f := range zr.File {
		total += f.UncompressedSize64
		if total > maxRetrieveBytes {
			return errors.New("metadata retrieve zip is larger than the size limit")
		}
	}
	targets := make([]string, len(zr.File))
	for i, f := range zr.File {
		t, err := zipTarget(f.Name)
		if err != nil {
			return err
		}
		targets[i] = t
	}
	for i, f := range zr.File {
		key := strings.ToLower(targets[i])
		if targets[i] == "" || seen[key] {
			continue
		}
		seen[key] = true
		if err := copyEntry(w, f, targets[i]); err != nil {
			return err
		}
	}
	return nil
}

func copyEntry(w *bundle.Writer, f *zip.File, rel string) error {
	rc, err := f.Open()
	if err != nil {
		return err
	}
	defer rc.Close()
	out, err := w.Create(rel)
	if err != nil {
		return err
	}
	n, err := io.Copy(out, io.LimitReader(rc, int64(f.UncompressedSize64)+1))
	if err == nil && uint64(n) > f.UncompressedSize64 {
		err = fmt.Errorf("metadata zip entry %q is larger than its declared size", f.Name)
	}
	if err != nil {
		out.Close()
		return err
	}
	return out.Close()
}

func writePackageXML(w *bundle.Writer, ver string, got map[string]map[string]bool) error {
	var b bytes.Buffer
	b.WriteString(`<?xml version="1.0" encoding="UTF-8"?>` + "\n" + `<Package xmlns="` + metadataNS + `">` + "\n")
	var types []string
	for t := range got {
		types = append(types, t)
	}
	sort.Strings(types)
	esc := func(s string) string {
		var e bytes.Buffer
		xml.EscapeText(&e, []byte(s))
		return e.String()
	}
	for _, t := range types {
		var ms []string
		for m := range got[t] {
			ms = append(ms, m)
		}
		sort.Strings(ms)
		b.WriteString("    <types>\n")
		for _, m := range ms {
			b.WriteString("        <members>" + esc(m) + "</members>\n")
		}
		b.WriteString("        <name>" + esc(t) + "</name>\n    </types>\n")
	}
	b.WriteString("    <version>" + esc(ver) + "</version>\n</Package>\n")
	out, err := w.Create("metadata/package.xml")
	if err != nil {
		return err
	}
	if _, err := out.Write(b.Bytes()); err != nil {
		out.Close()
		return err
	}
	return out.Close()
}
