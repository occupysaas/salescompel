package main

import (
	"io"
	"testing"
)

func TestMetadataWorkerArguments(t *testing.T) {
	for _, args := range [][]string{{"metadata"}, {"metadata", "other"}, {"metadata", "worker", "extra"}} {
		if e := dispatch(args, io.Discard); e == nil || e.Error() != "usage: salescompel metadata worker" {
			t.Fatal(args, e)
		}
	}
}
