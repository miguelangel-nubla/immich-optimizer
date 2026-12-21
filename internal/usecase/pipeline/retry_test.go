package pipeline

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/miguelangel-nubla/immich-optimizer/internal/domain/entity"
)

// fastRetries makes the retry schedule short for a test.
func fastRetries(t *testing.T) {
	t.Helper()
	first, longest, tick := retryFirst, retryMax, retryTick
	retryFirst, retryMax, retryTick = 20*time.Millisecond, 40*time.Millisecond, 5*time.Millisecond
	t.Cleanup(func() { retryFirst, retryMax, retryTick = first, longest, tick })
}

func (f *fakeConverter) calls() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.inputs)
}

func waitUntil(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}
		time.Sleep(2 * time.Millisecond)
	}
}

func drain(t *testing.T, svc *Service) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := svc.Drain(ctx); err != nil {
		t.Fatalf("drain: %v", err)
	}
}

// A file kept because the optimizer could not record or save it is tried
// again by itself: no new event announces a file that is not written to.
func TestPipelineKeptFileIsTriedAgain(t *testing.T) {
	for name, failure := range map[string]error{
		"the audit log cannot be written": entity.ErrAuditUnavailable,
		"the undone folder cannot be written": &entity.ConversionError{Filename: "a.jpg",
			Failure: entity.Failure{Stage: entity.StageConvert, Err: errors.New("x")}, UndoneErr: errors.New("disk full")},
	} {
		t.Run(name, func(t *testing.T) {
			fastRetries(t)
			dir := t.TempDir()
			f := touch(t, dir, "a.jpg")
			conv, up, fs := &fakeConverter{}, &mockUploader{}, &mockFileSystem{}
			conv.convert = func(context.Context, entity.ConvertInput) (*entity.ConvertResult, error) {
				// The first two tries fail; then the cause is gone.
				if conv.calls() <= 2 {
					return nil, failure
				}
				return &entity.ConvertResult{Outcome: entity.OutcomeOptimized, DeliverPath: "/tmp/processed.jxl", DeliverName: "processed.jxl", Release: func() {}}, nil
			}
			svc, events := newSvc(conv, up, fs, dir, 1)
			svc.Start()
			events <- entity.FileEvent{Path: f, Timestamp: time.Now()}
			waitUntil(t, "the file to be uploaded and removed", func() bool { return fs.count() == 1 })
			drain(t, svc)
			if conv.calls() != 3 || up.calls != 1 {
				t.Errorf("%d conversion(s), %d upload(s); want 3 and 1", conv.calls(), up.calls)
			}
			svc.retryMu.Lock()
			defer svc.retryMu.Unlock()
			if len(svc.retries) != 0 {
				t.Errorf("still scheduled after it was delivered: %v", svc.retries)
			}
		})
	}
}

// So is one that was converted but could be neither uploaded nor saved.
func TestPipelineUploadThatCouldNotBeSavedIsTriedAgain(t *testing.T) {
	fastRetries(t)
	dir := t.TempDir()
	f := touch(t, dir, "a.jpg")
	conv := &fakeConverter{saveErr: errors.New("read-only")}
	up := &mockUploader{failMap: map[string]error{"processed.jxl": errors.New("boom")}}
	fs := &mockFileSystem{}
	svc, events := newSvc(conv, up, fs, dir, 1)
	svc.Start()
	events <- entity.FileEvent{Path: f, Timestamp: time.Now()}
	waitUntil(t, "a second try", func() bool { return conv.calls() >= 2 })
	// Immich takes it now.
	up.mu.Lock()
	up.failMap = nil
	up.mu.Unlock()
	waitUntil(t, "the file to be uploaded and removed", func() bool { return fs.count() == 1 })
	drain(t, svc)
}

// A file left where it is because the settings say so (no task takes it, and
// such files are not saved) is not tried again: nothing would change.
func TestPipelineFileKeptOnPurposeIsNotTriedAgain(t *testing.T) {
	fastRetries(t)
	dir := t.TempDir()
	f := touch(t, dir, "a.pdf")
	conv := &fakeConverter{convert: func(_ context.Context, in entity.ConvertInput) (*entity.ConvertResult, error) {
		return nil, &entity.ConversionError{Filename: in.Filename, Failure: entity.Failure{Stage: entity.StageNoTask, Err: entity.ErrNoTask}}
	}}
	fs := &mockFileSystem{}
	svc, events := newSvc(conv, &mockUploader{}, fs, dir, 1)
	svc.Start()
	events <- entity.FileEvent{Path: f, Timestamp: time.Now()}
	waitUntil(t, "the file to be looked at", func() bool { return conv.calls() == 1 })
	time.Sleep(10 * retryFirst)
	drain(t, svc)
	if conv.calls() != 1 || fs.count() != 0 {
		t.Errorf("%d tries, %d removed; want one try and the file left alone", conv.calls(), fs.count())
	}
}

// The wait doubles with every try that fails, up to the longest.
func TestPipelineRetryWaitGrows(t *testing.T) {
	fastRetries(t)
	svc, _ := newSvc(&fakeConverter{}, &mockUploader{}, &mockFileSystem{}, t.TempDir(), 1)
	var waits []time.Duration
	for i := 0; i < 4; i++ {
		svc.retryLater("/watch/a.jpg")
		waits = append(waits, svc.retries["/watch/a.jpg"].wait)
	}
	want := []time.Duration{retryFirst, 2 * retryFirst, retryMax, retryMax}
	for i := range want {
		if waits[i] != want[i] {
			t.Fatalf("waits = %v, want %v", waits, want)
		}
	}
	svc.forgetRetry("/watch/a.jpg")
	if len(svc.retries) != 0 {
		t.Error("not forgotten")
	}
}
