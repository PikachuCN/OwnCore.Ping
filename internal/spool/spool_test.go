package spool

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSpoolEnqueuePeekAckAndReclaim(t *testing.T) {
	dir := t.TempDir()
	sp, err := OpenWithOptions(Options{
		Dir:          dir,
		MaxBytes:     1 << 20,
		SegmentBytes: 1024,
		SyncWrites:   true,
	})
	if err != nil {
		t.Fatalf("OpenWithOptions failed: %v", err)
	}
	defer sp.Close()

	// Validation errors
	if err := sp.Enqueue("", []byte(`{}`)); !errors.Is(err, ErrEmptyBatchID) {
		t.Fatalf("expected ErrEmptyBatchID, got %v", err)
	}
	if err := sp.Enqueue("b0", []byte(`not-json`)); !errors.Is(err, ErrInvalidPayload) {
		t.Fatalf("expected ErrInvalidPayload, got %v", err)
	}

	for i := 1; i <= 5; i++ {
		id := fmt.Sprintf("batch-%d", i)
		payload := fmt.Sprintf(`{"seq":%d,"msg":"sample payload"}`, i)
		if err := sp.Enqueue(id, []byte(payload)); err != nil {
			t.Fatalf("Enqueue %s failed: %v", id, err)
		}
	}
	// Duplicate enqueue should be idempotent.
	if err := sp.Enqueue("batch-1", []byte(`{"seq":1}`)); err != nil {
		t.Fatalf("duplicate enqueue failed: %v", err)
	}
	if got := sp.PendingCount(); got != 5 {
		t.Fatalf("PendingCount = %d, want 5", got)
	}

	// Peek preserves FIFO order and does not delete records.
	recs, err := sp.Peek(3)
	if err != nil {
		t.Fatalf("Peek(3) failed: %v", err)
	}
	if len(recs) != 3 || recs[0].BatchID != "batch-1" || recs[2].BatchID != "batch-3" {
		t.Fatalf("unexpected Peek(3) order: %+v", recs)
	}

	// Lookup specific batch by ID.
	rec2, ok, err := sp.Get("batch-2")
	if err != nil || !ok || rec2.BatchID != "batch-2" {
		t.Fatalf("Get(batch-2) = (%+v, %v, %v)", rec2, ok, err)
	}

	// Ack batch-1 and batch-2; next Peek should start at batch-3.
	if err := sp.Ack("batch-1"); err != nil {
		t.Fatalf("Ack(batch-1) failed: %v", err)
	}
	if err := sp.Ack("batch-2"); err != nil {
		t.Fatalf("Ack(batch-2) failed: %v", err)
	}
	// Idempotent re-ack
	if err := sp.Ack("batch-1"); err != nil {
		t.Fatalf("re-ack failed: %v", err)
	}

	one, ok, err := sp.PeekOne()
	if err != nil || !ok || one.BatchID != "batch-3" {
		t.Fatalf("PeekOne = (%+v, %v, %v), want batch-3", one, ok, err)
	}

	// Pop remaining 3 records.
	popped, err := sp.Pop(10)
	if err != nil {
		t.Fatalf("Pop(10) failed: %v", err)
	}
	if len(popped) != 3 || popped[0].BatchID != "batch-3" || popped[2].BatchID != "batch-5" {
		t.Fatalf("unexpected Pop result: %+v", popped)
	}
	if sp.PendingCount() != 0 {
		t.Fatalf("expected PendingCount=0 after full ack, got %d", sp.PendingCount())
	}
	if sp.SizeBytes() != 0 {
		t.Fatalf("expected SizeBytes=0 after segment reclamation, got %d", sp.SizeBytes())
	}
}

func TestSpoolRestartPersistenceAndCorruptTailRecovery(t *testing.T) {
	dir := t.TempDir()
	sp, err := OpenWithOptions(Options{
		Dir:          dir,
		MaxBytes:     1 << 20,
		SegmentBytes: 256,
		SyncWrites:   true,
	})
	if err != nil {
		t.Fatalf("Open failed: %v", err)
	}

	for i := 1; i <= 10; i++ {
		payload := fmt.Sprintf(`{"idx":%d,"pad":"%s"}`, i, strings.Repeat("x", 64))
		if err := sp.Enqueue(fmt.Sprintf("b-%02d", i), []byte(payload)); err != nil {
			t.Fatalf("Enqueue %d failed: %v", i, err)
		}
	}
	// Ack a couple of records (including out-of-order) before closing.
	if err := sp.AckMany([]string{"b-01", "b-03", "b-04"}); err != nil {
		t.Fatalf("AckMany failed: %v", err)
	}
	if err := sp.Close(); err != nil {
		t.Fatalf("Close failed: %v", err)
	}

	// Append a simulated crash-truncated line to the newest segment file.
	matches, err := filepath.Glob(filepath.Join(dir, "seg-*.jsonl"))
	if err != nil || len(matches) == 0 {
		t.Fatalf("expected segment files on disk, got %v (err=%v)", matches, err)
	}
	newest := matches[len(matches)-1]
	f, err := os.OpenFile(newest, os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		t.Fatalf("open newest segment failed: %v", err)
	}
	_, _ = f.WriteString(`{"batch_id":"truncated-crash","payload":{"half":`)
	_ = f.Close()

	// Reopen and verify unacked records survived in exact order and corrupt tail was discarded.
	sp2, err := OpenWithOptions(Options{
		Dir:          dir,
		MaxBytes:     1 << 20,
		SegmentBytes: 256,
		SyncWrites:   true,
	})
	if err != nil {
		t.Fatalf("reopen failed: %v", err)
	}
	defer sp2.Close()

	if got := sp2.PendingCount(); got != 7 {
		t.Fatalf("PendingCount after restart = %d, want 7", got)
	}

	recs, err := sp2.Peek(0)
	if err != nil {
		t.Fatalf("Peek(0) failed: %v", err)
	}
	wantIDs := []string{"b-02", "b-05", "b-06", "b-07", "b-08", "b-09", "b-10"}
	if len(recs) != len(wantIDs) {
		t.Fatalf("got %d records, want %d", len(recs), len(wantIDs))
	}
	for i, want := range wantIDs {
		if recs[i].BatchID != want {
			t.Fatalf("record[%d] = %s, want %s", i, recs[i].BatchID, want)
		}
	}

	// Ensure we can still enqueue cleanly after corrupt-tail truncation.
	if err := sp2.Enqueue("b-11", []byte(`{"idx":11}`)); err != nil {
		t.Fatalf("enqueue after recovery failed: %v", err)
	}
	if sp2.PendingCount() != 8 {
		t.Fatalf("PendingCount = %d, want 8", sp2.PendingCount())
	}
}

func TestSpoolMaxBytesEviction(t *testing.T) {
	dir := t.TempDir()
	const maxCap int64 = 4096
	sp, err := OpenWithOptions(Options{
		Dir:          dir,
		MaxBytes:     maxCap,
		SegmentBytes: 1024,
		SyncWrites:   false,
	})
	if err != nil {
		t.Fatalf("OpenWithOptions failed: %v", err)
	}
	defer sp.Close()

	// Record larger than maxBytes should be rejected cleanly.
	huge := fmt.Sprintf(`{"blob":"%s"}`, strings.Repeat("a", int(maxCap)+100))
	if err := sp.Enqueue("huge", []byte(huge)); !errors.Is(err, ErrRecordTooLarge) {
		t.Fatalf("expected ErrRecordTooLarge, got %v", err)
	}

	payload := fmt.Sprintf(`{"data":"%s"}`, strings.Repeat("z", 300))
	for i := 1; i <= 40; i++ {
		if err := sp.Enqueue(fmt.Sprintf("ev-%02d", i), []byte(payload)); err != nil {
			t.Fatalf("Enqueue %d failed: %v", i, err)
		}
		if sp.SizeBytes() > maxCap {
			t.Fatalf("SizeBytes %d exceeded maxCap %d at step %d", sp.SizeBytes(), maxCap, i)
		}
	}

	if sp.EvictedCount() == 0 {
		t.Fatalf("expected EvictedCount > 0 after writing beyond maxBytes")
	}

	recs, err := sp.Peek(0)
	if err != nil {
		t.Fatalf("Peek failed: %v", err)
	}
	if len(recs) == 0 {
		t.Fatalf("expected newest records to remain in spool")
	}
	if recs[len(recs)-1].BatchID != "ev-40" {
		t.Fatalf("expected newest record ev-40 to be retained, got %s", recs[len(recs)-1].BatchID)
	}
	if recs[0].BatchID == "ev-01" {
		t.Fatalf("expected oldest record ev-01 to have been evicted")
	}
}
