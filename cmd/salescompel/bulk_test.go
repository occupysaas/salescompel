package main

import (
	"bytes"
	"io"
	"log"
	"strings"
	"testing"
)

func TestBulkCommandUsage(t *testing.T) {
	for _, args := range [][]string{{"bulk"}, {"bulk", "nope"}, {"bulk", "worker", "extra"}} {
		if err := dispatch(args, io.Discard); err == nil || !strings.Contains(err.Error(), "usage: salescompel bulk worker") {
			t.Fatalf("%v: %v", args, err)
		}
	}
}

func TestBulkWorkerRefusesZeroWorkers(t *testing.T) {
	t.Setenv("DATABASE_URL", "")
	for _, args := range [][]string{{"bulk", "worker", "--workers", "0"}, {"bulk", "worker", "--workers=-1"}} {
		if err := dispatch(args, io.Discard); err == nil || !strings.Contains(err.Error(), "--workers must be at least 1") {
			t.Fatalf("%v: %v", args, err)
		}
	}
}

func TestBulkServeFlag(t *testing.T) {
	f, err := parseServeFlags([]string{"--bulk-workers=0"})
	if err != nil || f.bulkWorkers != 0 {
		t.Fatalf("--bulk-workers=0: %+v %v", f, err)
	}
	if f, err = parseServeFlags(nil); err != nil || f.bulkWorkers != 2 {
		t.Fatalf("default: %d %v", f.bulkWorkers, err)
	}
	if _, err = parseServeFlags([]string{"--bulk-workers=-1"}); err == nil {
		t.Fatal("negative bulk workers accepted")
	}
}

func TestSchedulerWorkersFlag(t *testing.T) {
	f, err := parseServeFlags([]string{"--scheduler-workers=0"})
	if err != nil || f.schedulerWorkers != 0 {
		t.Fatalf("disabled workers = %d, err = %v", f.schedulerWorkers, err)
	}
	if f, err = parseServeFlags(nil); err != nil || f.schedulerWorkers != 1 {
		t.Fatalf("default workers = %d, err = %v", f.schedulerWorkers, err)
	}
	if _, err = parseServeFlags([]string{"--scheduler-workers=-1"}); err == nil {
		t.Fatal("negative scheduler workers accepted")
	}
}

func TestServeMailWorkersFlag(t *testing.T) {
	f, err := parseServeFlags([]string{"--mail-workers=0"})
	if err != nil || f.mailWorkers != 0 {
		t.Fatalf("disabled workers = %d, err = %v", f.mailWorkers, err)
	}
	if f, err = parseServeFlags(nil); err != nil || f.mailWorkers != 1 {
		t.Fatalf("default workers = %d, err = %v", f.mailWorkers, err)
	}
	if _, err = parseServeFlags([]string{"--mail-workers=-1"}); err == nil {
		t.Fatal("negative mail workers accepted")
	}
}

// The worker sends flow email itself, so it says whether email is on, as serve does.
func TestBulkWorkerPrintsEmailLine(t *testing.T) {
	var out bytes.Buffer
	old := log.Writer()
	log.SetOutput(&out)
	t.Cleanup(func() { log.SetOutput(old) })
	t.Setenv("DATABASE_URL", "postgres://bad url") // ends the command after the line
	for url, want := range map[string]string{"": "email: off", "smtp://user:secret@mail.example.com:2525": "email: on (SMTP)"} {
		out.Reset()
		t.Setenv("SALESCOMPEL_SMTP_URL", url)
		if err := dispatch([]string{"bulk", "worker"}, io.Discard); err == nil {
			t.Fatal("a bad DATABASE_URL was accepted")
		}
		if got := out.String(); !strings.Contains(got, want) || strings.Contains(got, "secret") {
			t.Fatalf("SMTP URL %q: log %q, want %q", url, got, want)
		}
	}
}
