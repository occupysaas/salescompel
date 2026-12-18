package main

import (
	"io"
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
