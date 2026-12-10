package main

import (
	"bytes"
	"context"
	"reflect"
	"salescompel/internal/extract"
	"salescompel/internal/platform"
	"strings"
	"testing"
)

func TestExportCLI(t *testing.T) {
	var out, progress bytes.Buffer
	const secret = "synthetic-private-session"
	t.Setenv("SALESCOMPEL_SOURCE_TOKEN", secret)
	run := func(ctx context.Context, o platform.ExportOptions) (extract.Summary, error) {
		if o.Tenant != "t" || o.As != "u" || o.Extract.Out != "dir" || o.Extract.APIVersion != "64.0" || !reflect.DeepEqual(o.Extract.Objects, []string{"A", "B"}) || !o.Extract.NoData || !o.Extract.NoMetadata || !o.Extract.NoFiles || !o.Extract.Force {
			t.Fatal("incorrect export options")
		}
		return extract.Summary{Path: "dir"}, nil
	}
	if err := exportCommand(strings.Fields("--tenant t --as u --out dir --api-version 64.0 --objects A,B --no-data --no-metadata --no-files --force"), &out, &progress, run); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out.String()+progress.String(), secret) {
		t.Fatal("session in output")
	}
	if err := exportCommand([]string{"--tenant", "t"}, &out, &progress, run); err == nil || err.Error() != exportUsage {
		t.Fatal("missing usage")
	}
}

func TestExportRequiresMigrationURL(t *testing.T) {
	t.Setenv("MIGRATION_DATABASE_URL", "")
	t.Setenv("DATABASE_URL", "")
	t.Setenv("AUTH_DATABASE_URL", "")
	var out bytes.Buffer
	err := dispatch([]string{"export", "--tenant", "t", "--out", t.TempDir()}, &out)
	if err == nil || !strings.Contains(err.Error(), "MIGRATION_DATABASE_URL") || !strings.Contains(err.Error(), "--no-metadata") || out.Len() != 0 {
		t.Fatalf("expected metadata configuration refusal before runtime access, got %v, stdout %q", err, out.String())
	}
}
