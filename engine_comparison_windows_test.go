//go:build transferbench

package main

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"testing"
	"time"
)

// A persistent process lets the same driver time different revisions without charging
// process startup to either engine. Each request runs the normal transfer entry point.
func TestEngineComparisonWorker(t *testing.T) {
	if os.Getenv("DEZIRO_ENGINE_WORKER") != "1" {
		t.Skip("run through compare_engines.py")
	}
	input := bufio.NewScanner(os.Stdin)
	input.Buffer(make([]byte, 4096), 16<<20)
	for input.Scan() {
		var q struct {
			Paths               []string
			Destination, Engine string
			Move                bool
		}
		if err := json.Unmarshal(input.Bytes(), &q); err != nil {
			t.Fatal(err)
		}
		ctx := context.WithValue(t.Context(), progressKey{}, &copyMeter{})
		start := time.Now()
		job := newTransferJob(q.Paths, q.Destination, q.Engine, "rename")
		job.Move = q.Move
		update := func(j *transferJob) { job = *j }
		if q.Engine == "matched-c" {
			job.runWithBatch(ctx, update, smartComparisonBatch)
		} else {
			job.run(ctx, update)
		}
		elapsed := time.Since(start)
		count, _, _ := job.counts()
		if count != len(q.Paths) {
			t.Fatal(job.Items)
		}
		fmt.Printf("{\"ms\":%.6f,\"peak\":%d}\n", float64(elapsed)/float64(time.Millisecond), job.PeakWorkers)
	}
	if err := input.Err(); err != nil {
		t.Fatal(err)
	}
}
