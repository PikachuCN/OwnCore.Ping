package spool

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	// DefaultMaxBytes is the default maximum total spool disk usage (32 MiB).
	DefaultMaxBytes int64 = 32 << 20
	// DefaultSegmentBytes is the default maximum size per JSONL segment file (1 MiB).
	DefaultSegmentBytes int64 = 1 << 20

	segmentPrefix = "seg-"
	segmentSuffix = ".jsonl"
	cursorFile    = "cursor.json"
)

var (
	ErrEmptyBatchID   = errors.New("spool: batch_id is required")
	ErrInvalidPayload = errors.New("spool: payload must be valid JSON")
	ErrRecordTooLarge = errors.New("spool: record exceeds spool max bytes")
	ErrClosed         = errors.New("spool: spool is closed")
)

// Options configures a bounded segmented JSONL disk spool.
type Options struct {
	Dir          string
	MaxBytes     int64
	SegmentBytes int64
	SyncWrites   bool
}

// Record represents a single durable batch stored in the spool.
type Record struct {
	BatchID   string          `json:"batch_id"`
	CreatedAt int64           `json:"created_at"`
	Payload   json.RawMessage `json:"payload"`
}

type entryMeta struct {
	batchID   string
	createdAt int64
	offset    int64
	length    int64
	acked     bool
}

type segmentMeta struct {
	id      uint64
	path    string
	size    int64
	entries []entryMeta
	acked   int
}

type entryRef struct {
	segID uint64
	index int
}

type cursorState struct {
	AckedIDs []string `json:"acked_ids"`
}

// Spool is a lightweight, crash-resilient, bounded segmented JSONL disk queue
// designed for offline probe buffering without SQLite or CGO dependencies.
type Spool struct {
	mu sync.Mutex

	dir          string
	maxBytes     int64
	segmentBytes int64
	syncWrites   bool
	closed       bool

	segments     []*segmentMeta
	byID         map[string]entryRef
	nextSegID    uint64
	activeSeg    *segmentMeta
	activeFile   *os.File
	totalBytes   int64
	pendingCount int
	evictedCount uint64
}

// Open initializes or recovers a durable disk spool in dir capped at maxBytes.
func Open(dir string, maxBytes int64) (*Spool, error) {
	return OpenWithOptions(Options{
		Dir:        dir,
		MaxBytes:   maxBytes,
		SyncWrites: true,
	})
}

// OpenWithOptions initializes or recovers a durable disk spool using explicit options.
func OpenWithOptions(opts Options) (*Spool, error) {
	dir := strings.TrimSpace(opts.Dir)
	if dir == "" {
		return nil, errors.New("spool: directory is required")
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, fmt.Errorf("spool: create dir %s: %w", dir, err)
	}

	maxBytes := opts.MaxBytes
	if maxBytes <= 0 {
		maxBytes = DefaultMaxBytes
	}

	segBytes := opts.SegmentBytes
	if segBytes <= 0 {
		segBytes = DefaultSegmentBytes
	}
	// Keep segment size bounded relative to maxBytes so eviction removes granular slices.
	if quarter := maxBytes / 4; quarter > 0 && segBytes > quarter {
		segBytes = quarter
	}
	if segBytes < 512 {
		segBytes = maxBytes
	}

	s := &Spool{
		dir:          dir,
		maxBytes:     maxBytes,
		segmentBytes: segBytes,
		syncWrites:   opts.SyncWrites,
		byID:         make(map[string]entryRef),
		nextSegID:    1,
	}

	if err := s.recover(); err != nil {
		return nil, err
	}
	return s, nil
}

// Enqueue durably appends a JSON payload keyed by batchID to the disk spool.
// Enqueue is idempotent: if batchID is already pending, it returns nil.
func (s *Spool) Enqueue(batchID string, payload []byte) error {
	batchID = strings.TrimSpace(batchID)
	if batchID == "" {
		return ErrEmptyBatchID
	}
	trimmed := bytes.TrimSpace(payload)
	if len(trimmed) == 0 || !json.Valid(trimmed) {
		return ErrInvalidPayload
	}

	rec := Record{
		BatchID:   batchID,
		CreatedAt: time.Now().Unix(),
		Payload:   json.RawMessage(trimmed),
	}
	line, err := json.Marshal(rec)
	if err != nil {
		return fmt.Errorf("spool: marshal record: %w", err)
	}
	line = append(line, '\n')
	lineLen := int64(len(line))

	s.mu.Lock()
	defer s.mu.Unlock()

	if s.closed {
		return ErrClosed
	}
	if lineLen > s.maxBytes {
		return fmt.Errorf("%w: %d > %d", ErrRecordTooLarge, lineLen, s.maxBytes)
	}
	if _, exists := s.byID[batchID]; exists {
		return nil
	}

	// Rotate segment before eviction check if active segment is full.
	if s.activeSeg != nil && s.activeSeg.size > 0 && s.activeSeg.size+lineLen > s.segmentBytes {
		if err := s.closeActiveLocked(); err != nil {
			return err
		}
	}

	// Enforce maxBytes cap by evicting oldest segments.
	if err := s.evictForSpaceLocked(lineLen); err != nil {
		return err
	}

	if s.activeSeg == nil {
		if err := s.openNewSegmentLocked(); err != nil {
			return err
		}
	}

	offset := s.activeSeg.size
	if _, err := s.activeFile.Write(line); err != nil {
		return fmt.Errorf("spool: write segment %d: %w", s.activeSeg.id, err)
	}
	if s.syncWrites {
		if err := s.activeFile.Sync(); err != nil {
			return fmt.Errorf("spool: sync segment %d: %w", s.activeSeg.id, err)
		}
	}

	idx := len(s.activeSeg.entries)
	s.activeSeg.entries = append(s.activeSeg.entries, entryMeta{
		batchID:   batchID,
		createdAt: rec.CreatedAt,
		offset:    offset,
		length:    lineLen,
		acked:     false,
	})
	s.activeSeg.size += lineLen
	s.totalBytes += lineLen
	s.pendingCount++
	s.byID[batchID] = entryRef{segID: s.activeSeg.id, index: idx}
	return nil
}

// Peek returns up to limit oldest unacknowledged records in FIFO order without removing them.
// If limit <= 0, all pending records are returned.
func (s *Spool) Peek(limit int) ([]Record, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.closed {
		return nil, ErrClosed
	}
	if s.pendingCount == 0 {
		return nil, nil
	}
	want := s.pendingCount
	if limit > 0 && limit < want {
		want = limit
	}

	out := make([]Record, 0, want)
	for _, seg := range s.segments {
		if len(out) >= want {
			break
		}
		if seg.acked >= len(seg.entries) {
			continue
		}

		var f *os.File
		var closeFile bool
		if s.activeSeg != nil && seg.id == s.activeSeg.id && s.activeFile != nil {
			f = s.activeFile
		} else {
			opened, err := os.Open(seg.path)
			if err != nil {
				return nil, fmt.Errorf("spool: open segment %d for read: %w", seg.id, err)
			}
			f = opened
			closeFile = true
		}

		for _, entry := range seg.entries {
			if entry.acked {
				continue
			}
			rec, err := readRecordAt(f, entry.offset, entry.length)
			if err != nil {
				if closeFile {
					_ = f.Close()
				}
				return nil, fmt.Errorf("spool: read record %s from segment %d: %w", entry.batchID, seg.id, err)
			}
			out = append(out, rec)
			if len(out) >= want {
				break
			}
		}

		if closeFile {
			_ = f.Close()
		}
	}
	return out, nil
}

// PeekOne returns the single oldest unacknowledged record if present.
func (s *Spool) PeekOne() (Record, bool, error) {
	recs, err := s.Peek(1)
	if err != nil || len(recs) == 0 {
		return Record{}, false, err
	}
	return recs[0], true, nil
}

// Get retrieves a specific pending record by its batch_id without acknowledging it.
func (s *Spool) Get(batchID string) (Record, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.closed {
		return Record{}, false, ErrClosed
	}
	ref, ok := s.byID[strings.TrimSpace(batchID)]
	if !ok {
		return Record{}, false, nil
	}
	seg := s.findSegmentLocked(ref.segID)
	if seg == nil || ref.index < 0 || ref.index >= len(seg.entries) {
		return Record{}, false, nil
	}
	entry := seg.entries[ref.index]
	if entry.acked {
		return Record{}, false, nil
	}

	if s.activeSeg != nil && seg.id == s.activeSeg.id && s.activeFile != nil {
		rec, err := readRecordAt(s.activeFile, entry.offset, entry.length)
		if err != nil {
			return Record{}, false, err
		}
		return rec, true, nil
	}
	f, err := os.Open(seg.path)
	if err != nil {
		return Record{}, false, err
	}
	defer f.Close()
	rec, err := readRecordAt(f, entry.offset, entry.length)
	if err != nil {
		return Record{}, false, err
	}
	return rec, true, nil
}

// Pop returns up to limit oldest unacknowledged records and immediately commits them.
func (s *Spool) Pop(limit int) ([]Record, error) {
	recs, err := s.Peek(limit)
	if err != nil || len(recs) == 0 {
		return recs, err
	}
	ids := make([]string, len(recs))
	for i, r := range recs {
		ids[i] = r.BatchID
	}
	if err := s.AckMany(ids); err != nil {
		return nil, err
	}
	return recs, nil
}

// Ack commits a single batch_id and reclaims any fully acknowledged segments.
// Ack is idempotent for unknown or already-committed batch IDs.
func (s *Spool) Ack(batchID string) error {
	return s.AckMany([]string{batchID})
}

// AckMany commits a set of batch IDs, updates the persistent cursor, and deletes
// any segment files whose records have all been acknowledged.
func (s *Spool) AckMany(batchIDs []string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.closed {
		return ErrClosed
	}

	changed := false
	for _, raw := range batchIDs {
		id := strings.TrimSpace(raw)
		if id == "" {
			continue
		}
		ref, ok := s.byID[id]
		if !ok {
			continue
		}
		seg := s.findSegmentLocked(ref.segID)
		if seg != nil && ref.index >= 0 && ref.index < len(seg.entries) && !seg.entries[ref.index].acked {
			seg.entries[ref.index].acked = true
			seg.acked++
			s.pendingCount--
			changed = true
		}
		delete(s.byID, id)
	}

	if !changed {
		return nil
	}

	if err := s.reclaimAckedSegmentsLocked(); err != nil {
		return err
	}
	return s.saveCursorLocked()
}

// PendingCount returns the number of unacknowledged records currently buffered on disk.
func (s *Spool) PendingCount() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.pendingCount
}

// SizeBytes returns the total disk size in bytes occupied by live segment files.
func (s *Spool) SizeBytes() int64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.totalBytes
}

// EvictedCount returns the cumulative count of unacknowledged records dropped due to MaxBytes eviction.
func (s *Spool) EvictedCount() uint64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.evictedCount
}

// Close flushes and closes the active segment file handle.
func (s *Spool) Close() error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.closed {
		return nil
	}
	s.closed = true
	return s.closeActiveLocked()
}

func (s *Spool) recover() error {
	ackedSet, err := s.loadCursorLocked()
	if err != nil {
		return err
	}

	entries, err := os.ReadDir(s.dir)
	if err != nil {
		return fmt.Errorf("spool: read dir %s: %w", s.dir, err)
	}

	type segFile struct {
		id   uint64
		path string
	}
	var found []segFile
	for _, de := range entries {
		if de.IsDir() {
			continue
		}
		name := de.Name()
		if !strings.HasPrefix(name, segmentPrefix) || !strings.HasSuffix(name, segmentSuffix) {
			continue
		}
		numStr := strings.TrimSuffix(strings.TrimPrefix(name, segmentPrefix), segmentSuffix)
		id, parseErr := strconv.ParseUint(numStr, 10, 64)
		if parseErr != nil {
			continue
		}
		found = append(found, segFile{id: id, path: filepath.Join(s.dir, name)})
	}

	sort.Slice(found, func(i, j int) bool { return found[i].id < found[j].id })

	for _, sf := range found {
		if sf.id >= s.nextSegID {
			s.nextSegID = sf.id + 1
		}
		seg, scanErr := scanSegmentFile(sf.id, sf.path, ackedSet)
		if scanErr != nil {
			return scanErr
		}
		if len(seg.entries) == 0 || seg.acked >= len(seg.entries) {
			_ = os.Remove(seg.path)
			continue
		}
		s.segments = append(s.segments, seg)
		s.totalBytes += seg.size
		for idx, e := range seg.entries {
			if !e.acked {
				s.byID[e.batchID] = entryRef{segID: seg.id, index: idx}
				s.pendingCount++
			}
		}
	}

	// Enforce maxBytes immediately in case the cap was lowered across restarts.
	if s.totalBytes > s.maxBytes {
		if err := s.evictForSpaceLocked(0); err != nil {
			return err
		}
	}

	// Re-open the newest segment for appending if it still has room.
	if len(s.segments) > 0 {
		last := s.segments[len(s.segments)-1]
		if last.size < s.segmentBytes {
			f, openErr := os.OpenFile(last.path, os.O_RDWR|os.O_APPEND, 0o644)
			if openErr != nil {
				return fmt.Errorf("spool: reopen segment %d: %w", last.id, openErr)
			}
			s.activeSeg = last
			s.activeFile = f
		}
	}

	return s.saveCursorLocked()
}

func scanSegmentFile(id uint64, path string, ackedSet map[string]struct{}) (*segmentMeta, error) {
	f, err := os.OpenFile(path, os.O_RDWR, 0o644)
	if err != nil {
		return nil, fmt.Errorf("spool: open segment %s: %w", path, err)
	}
	defer f.Close()

	seg := &segmentMeta{
		id:   id,
		path: path,
	}

	reader := bufio.NewReaderSize(f, 64*1024)
	var offset int64
	var validEnd int64
	truncatedTail := false

	for {
		line, readErr := reader.ReadBytes('\n')
		if len(line) > 0 {
			lineLen := int64(len(line))
			trimmed := bytes.TrimSpace(line)
			if len(trimmed) == 0 {
				offset += lineLen
				validEnd = offset
			} else {
				var rec Record
				if jsonErr := json.Unmarshal(trimmed, &rec); jsonErr != nil || rec.BatchID == "" || len(rec.Payload) == 0 {
					// Partial or corrupted trailing record from an unclean shutdown: truncate here.
					truncatedTail = true
					break
				}
				_, isAcked := ackedSet[rec.BatchID]
				seg.entries = append(seg.entries, entryMeta{
					batchID:   rec.BatchID,
					createdAt: rec.CreatedAt,
					offset:    offset,
					length:    lineLen,
					acked:     isAcked,
				})
				if isAcked {
					seg.acked++
				}
				offset += lineLen
				validEnd = offset
			}
		}
		if readErr == io.EOF {
			break
		}
		if readErr != nil {
			return nil, fmt.Errorf("spool: scan segment %s: %w", path, readErr)
		}
	}

	if truncatedTail {
		if err := f.Truncate(validEnd); err != nil {
			return nil, fmt.Errorf("spool: truncate corrupt tail of %s: %w", path, err)
		}
	}
	seg.size = validEnd
	return seg, nil
}

func (s *Spool) openNewSegmentLocked() error {
	id := s.nextSegID
	s.nextSegID++
	path := filepath.Join(s.dir, fmt.Sprintf("%s%012d%s", segmentPrefix, id, segmentSuffix))
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR|os.O_APPEND, 0o644)
	if err != nil {
		return fmt.Errorf("spool: create segment %s: %w", path, err)
	}
	seg := &segmentMeta{
		id:   id,
		path: path,
	}
	s.segments = append(s.segments, seg)
	s.activeSeg = seg
	s.activeFile = f
	return nil
}

func (s *Spool) closeActiveLocked() error {
	if s.activeFile == nil {
		s.activeSeg = nil
		return nil
	}
	f := s.activeFile
	s.activeFile = nil
	s.activeSeg = nil
	if s.syncWrites {
		_ = f.Sync()
	}
	return f.Close()
}

func (s *Spool) evictForSpaceLocked(incomingBytes int64) error {
	evictedAny := false
	for len(s.segments) > 0 && s.totalBytes+incomingBytes > s.maxBytes {
		oldest := s.segments[0]
		if s.activeSeg != nil && s.activeSeg.id == oldest.id {
			if err := s.closeActiveLocked(); err != nil {
				return err
			}
		}
		if err := os.Remove(oldest.path); err != nil && !errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("spool: evict segment %s: %w", oldest.path, err)
		}
		s.totalBytes -= oldest.size
		if s.totalBytes < 0 {
			s.totalBytes = 0
		}
		for _, e := range oldest.entries {
			if !e.acked {
				delete(s.byID, e.batchID)
				s.pendingCount--
				s.evictedCount++
			}
		}
		s.segments = s.segments[1:]
		evictedAny = true
	}
	if evictedAny {
		return s.saveCursorLocked()
	}
	return nil
}

func (s *Spool) reclaimAckedSegmentsLocked() error {
	kept := s.segments[:0]
	for _, seg := range s.segments {
		if len(seg.entries) > 0 && seg.acked >= len(seg.entries) {
			if s.activeSeg != nil && s.activeSeg.id == seg.id {
				if err := s.closeActiveLocked(); err != nil {
					return err
				}
			}
			if err := os.Remove(seg.path); err != nil && !errors.Is(err, os.ErrNotExist) {
				return fmt.Errorf("spool: remove acked segment %s: %w", seg.path, err)
			}
			s.totalBytes -= seg.size
			if s.totalBytes < 0 {
				s.totalBytes = 0
			}
			continue
		}
		kept = append(kept, seg)
	}
	s.segments = kept
	return nil
}

func (s *Spool) findSegmentLocked(id uint64) *segmentMeta {
	for _, seg := range s.segments {
		if seg.id == id {
			return seg
		}
	}
	return nil
}

func (s *Spool) cursorPath() string {
	return filepath.Join(s.dir, cursorFile)
}

func (s *Spool) loadCursorLocked() (map[string]struct{}, error) {
	out := make(map[string]struct{})
	data, err := os.ReadFile(s.cursorPath())
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return out, nil
		}
		return nil, fmt.Errorf("spool: read cursor: %w", err)
	}
	if len(bytes.TrimSpace(data)) == 0 {
		return out, nil
	}
	var st cursorState
	if err := json.Unmarshal(data, &st); err != nil {
		// Corrupted cursor file is non-fatal; treat as empty so no data is silently lost.
		return out, nil
	}
	for _, id := range st.AckedIDs {
		if id != "" {
			out[id] = struct{}{}
		}
	}
	return out, nil
}

func (s *Spool) saveCursorLocked() error {
	var acked []string
	for _, seg := range s.segments {
		if seg.acked == 0 {
			continue
		}
		for _, e := range seg.entries {
			if e.acked {
				acked = append(acked, e.batchID)
			}
		}
	}

	path := s.cursorPath()
	if len(acked) == 0 {
		if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("spool: remove empty cursor: %w", err)
		}
		return nil
	}

	data, err := json.Marshal(cursorState{AckedIDs: acked})
	if err != nil {
		return fmt.Errorf("spool: marshal cursor: %w", err)
	}
	tmpPath := path + ".tmp"
	if err := os.WriteFile(tmpPath, data, 0o644); err != nil {
		return fmt.Errorf("spool: write cursor tmp: %w", err)
	}
	if err := os.Rename(tmpPath, path); err != nil {
		// Windows fallback if destination exists.
		_ = os.Remove(path)
		if err2 := os.Rename(tmpPath, path); err2 != nil {
			_ = os.Remove(tmpPath)
			return fmt.Errorf("spool: replace cursor: %w", err2)
		}
	}
	return nil
}

func readRecordAt(r io.ReaderAt, offset, length int64) (Record, error) {
	buf := make([]byte, length)
	n, err := r.ReadAt(buf, offset)
	if err != nil && !errors.Is(err, io.EOF) {
		return Record{}, err
	}
	trimmed := bytes.TrimSpace(buf[:n])
	var rec Record
	if err := json.Unmarshal(trimmed, &rec); err != nil {
		return Record{}, err
	}
	return rec, nil
}
