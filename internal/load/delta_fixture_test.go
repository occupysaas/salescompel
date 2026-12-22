package load

import (
	"io"
	"strings"
	"testing"
	"time"

	"salescompel/internal/bundle"
)

func baseInput(t *testing.T, data map[string]string) *bundle.Input {
	t.Helper()
	src := bundle.ManifestSource{Kind: "salesforce", OrgID: sfID("00D000000000001")}
	return bundleInput(t, src, time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC), nil, data, nil)
}

func deltaInput(t *testing.T, base *bundle.Input, data, deleted map[string]string, mutate func(*bundle.ManifestDelta)) *bundle.Input {
	t.Helper()
	m := base.Manifest
	created, err := time.Parse(time.RFC3339, m.CreatedAt)
	if err != nil {
		t.Fatal(err)
	}
	d := &bundle.ManifestDelta{Since: m.Until(), Base: &bundle.ManifestBase{
		CreatedAt: m.CreatedAt, OrgID: m.Source.OrgID, ManifestSHA256: base.ManifestSHA256,
	}}
	if mutate != nil {
		mutate(d)
	}
	return bundleInput(t, m.Source, created.Add(time.Hour), d, data, deleted)
}

// bundleInput accepts object names, CSV filenames and files/<sha256> bodies.
func bundleInput(t *testing.T, src bundle.ManifestSource, created time.Time, delta *bundle.ManifestDelta, data, deleted map[string]string) *bundle.Input {
	t.Helper()
	w, err := bundle.NewWriter(t.TempDir(), src, created)
	if err != nil {
		t.Fatal(err)
	}
	w.Update(func(m *bundle.Manifest) { m.Delta = delta })
	for dir, files := range map[string]map[string]string{"data": data, "deleted": deleted} {
		for name, csv := range files {
			if hash, ok := strings.CutPrefix(name, "files/"); ok {
				if got, _, err := w.AddFile(strings.NewReader(csv)); err != nil || got != hash {
					t.Fatalf("add %s: got %s, %v", name, got, err)
				}
				continue
			}
			f, err := w.Create(dir + "/" + strings.TrimSuffix(name, ".csv") + ".csv")
			if err != nil {
				t.Fatal(err)
			}
			if _, err := io.WriteString(f, strings.TrimLeft(csv, "\n")); err != nil {
				t.Fatal(err)
			}
			if err := f.Close(); err != nil {
				t.Fatal(err)
			}
		}
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	in, err := bundle.Open([]string{w.Dir()}, bundle.Limits{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { in.Close() })
	if in.Manifest == nil || in.ManifestSHA256 == "" || len(in.Problems) != 0 {
		t.Fatalf("invalid test bundle: %+v", in.Problems)
	}
	return in
}
