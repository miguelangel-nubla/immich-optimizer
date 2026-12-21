package library

import (
	"context"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"github.com/miguelangel-nubla/immich-optimizer/internal/logger"
	"log"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/miguelangel-nubla/immich-optimizer/internal/audit"
	"github.com/miguelangel-nubla/immich-optimizer/internal/domain/entity"
	"github.com/miguelangel-nubla/immich-optimizer/internal/domain/port"
)

func init() {
	settleDelay = 10 * time.Millisecond
	retryDelay = 10 * time.Millisecond
}

// fakeEvents stands in for Immich's websocket.
type fakeEvents struct {
	mu sync.Mutex
	h  *port.LibraryEventHandlers
}

func (e *fakeEvents) Listen(ctx context.Context, h port.LibraryEventHandlers) {
	e.mu.Lock()
	e.h = &h
	e.mu.Unlock()
	h.Connected()
	<-ctx.Done()
}

func (e *fakeEvents) handlers(t *testing.T) port.LibraryEventHandlers {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for {
		e.mu.Lock()
		h := e.h
		e.mu.Unlock()
		if h != nil {
			return *h
		}
		if time.Now().After(deadline) {
			t.Fatal("Serve never started listening")
		}
		time.Sleep(5 * time.Millisecond)
	}
}

// addLive adds an asset while Serve may be reading the fake.
func (f *fakeImmich) addLive(name string, data []byte) *fakeAsset {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.add(name, data)
}

// serve runs Serve until the test ends.
func (h *harness) serve() *fakeEvents {
	h.t.Helper()
	j, err := audit.Open(h.logPath)
	if err != nil {
		h.t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	ev := &fakeEvents{}
	done := make(chan error, 1)
	go func() { done <- New(h.cfg, h.im, h.conv, j, nil).Serve(ctx, ev) }()
	h.t.Cleanup(func() {
		cancel()
		if err := <-done; err != nil {
			h.t.Errorf("Serve returned %v", err)
		}
		j.Close()
	})
	return ev
}

// waitFor polls the fake under its lock until check passes.
func (h *harness) waitFor(what string, check func() bool) {
	h.t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for {
		h.im.mu.Lock()
		ok := check()
		h.im.mu.Unlock()
		if ok {
			return
		}
		if time.Now().After(deadline) {
			h.t.Fatalf("timed out waiting for %s", what)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

// eventCount counts an event in the audit log.
func (h *harness) eventCount(name string) int {
	n := 0
	for _, e := range h.events() {
		if e == name {
			n++
		}
	}
	return n
}

func TestServeReadsTheWholeLibraryOnlyWhenTheLogKnowsNothing(t *testing.T) {
	h := tagged(t)
	h.im.add("IMG_1.jpg", photo(1))
	h.serve()
	h.waitFor("the full read", func() bool { return h.im.lists == 1 })
	h.waitFor("the full read to be logged", func() bool {
		h.im.mu.Unlock()
		defer h.im.mu.Lock()
		return h.eventCount(eventFullRead) == 1
	})

	// Started again: the log now knows the library was read.
	h2 := &harness{t: t, im: h.im, conv: h.conv, logPath: h.logPath, cfg: h.cfg}
	h2.serve()
	time.Sleep(100 * time.Millisecond)
	h.im.mu.Lock()
	lists := h.im.lists
	h.im.mu.Unlock()
	if lists != 1 {
		t.Errorf("the library was listed %d times, want once", lists)
	}
}

func TestServeConvertsWhatIsTagged(t *testing.T) {
	h := tagged(t)
	writeLog(t, h.logPath, `{"source":"library","event":"full_read"}`+"\n")
	a := h.im.add("IMG_1.jpg", photo(1))
	ev := h.serve()
	hs := ev.handlers(t)

	h.im.mu.Lock()
	h.im.tags[TagConvert] = "tag-convert"
	a.TagIDs = append(a.TagIDs, "tag-convert")
	h.im.mu.Unlock()
	hs.AssetUpdated(a.ID, []string{TagConvert})
	h.waitFor("the tagged photo to be converted", func() bool { return a.IsTrashed })

	// An update that is not about the optimizer's tags starts nothing.
	b := h.im.addLive("IMG_2.jpg", photo(2))
	hs.AssetUpdated(b.ID, []string{"holiday"})
	time.Sleep(100 * time.Millisecond)
	h.im.mu.Lock()
	defer h.im.mu.Unlock()
	if b.IsTrashed || h.im.lists != 0 {
		t.Errorf("an unrelated update did something: trashed %v, listings %d", b.IsTrashed, h.im.lists)
	}
}

// A tag set while nothing was listening is found when the connection is
// made again.
func TestServeLooksForTagsOnEveryConnection(t *testing.T) {
	h := tagged(t)
	writeLog(t, h.logPath, `{"source":"library","event":"full_read"}`+"\n")
	ev := h.serve()
	hs := ev.handlers(t)
	a := h.im.addLive("IMG_1.jpg", photo(1))
	h.im.mu.Lock()
	h.im.tags[TagConvert] = "tag-convert"
	a.TagIDs = append(a.TagIDs, "tag-convert")
	h.im.mu.Unlock()
	hs.Connected()
	h.waitFor("the photo tagged while disconnected", func() bool { return a.IsTrashed })
}

// An interrupted replacement is found through the log, without reading the
// library.
func TestServeFinishesAnInterruptedReplacementFromTheLog(t *testing.T) {
	h := tagged(t)
	old := h.im.add("IMG_1.jpg", photo(1))
	old.IsTrashed = true
	n := pendingCopy(h, old)
	writeLog(t, h.logPath, `{"source":"library","event":"uploaded","asset":"`+old.ID+`","new_asset":"`+n.ID+`"}`+"\n")
	h.serve()
	h.waitFor("the unfinished copy to be completed", func() bool {
		var m entity.Marker
		return json.Unmarshal(n.metadata[entity.MarkerKey], &m) == nil && m.State == ""
	})
	h.im.mu.Lock()
	defer h.im.mu.Unlock()
	if h.im.lists != 0 {
		t.Errorf("the library was listed %d times", h.im.lists)
	}
}

func b64(hexSHA string) string {
	raw, _ := hex.DecodeString(hexSHA)
	return base64.StdEncoding.EncodeToString(raw)
}

// An upload of a file the log knows as a converted original is a second
// copy, and goes to the trash at once.
func TestServeTrashesASecondCopyWhenItIsUploaded(t *testing.T) {
	h := newHarness(t)
	data := photo(1)
	old, conv := convertOne(t, h, data) // its log has the conversion
	h.im.convertAll = false
	old.deleted = true
	ev := h.serve()
	hs := ev.handlers(t)

	again := h.im.addLive("IMG_1.jpg", data)
	hs.Uploaded(again.ID, b64(again.Checksum))
	h.waitFor("the second copy to go to the trash", func() bool { return again.IsTrashed })
	h.im.mu.Lock()
	trashed := conv.IsTrashed
	h.im.mu.Unlock()
	if trashed {
		t.Error("the converted asset was trashed")
	}

	// Anything else that is uploaded is left alone, and costs no reads.
	other := h.im.addLive("IMG_2.jpg", photo(2))
	hs.Uploaded(other.ID, b64(other.Checksum))
	hs.Uploaded(other.ID, "not base64!")
	time.Sleep(100 * time.Millisecond)
	h.im.mu.Lock()
	defer h.im.mu.Unlock()
	if other.IsTrashed {
		t.Error("an unrelated upload was trashed")
	}
}

// Started while Immich cannot be reached, it tries again.
func TestServeRetriesUntilImmichAnswers(t *testing.T) {
	h := tagged(t)
	writeLog(t, h.logPath, `{"source":"library","event":"full_read"}`+"\n")
	h.im.failCall["CurrentUser"] = errRefused
	ev := h.serve()
	time.Sleep(50 * time.Millisecond)
	h.im.mu.Lock()
	delete(h.im.failCall, "CurrentUser")
	h.im.mu.Unlock()
	// Serve listens for events only once it has started.
	ev.handlers(t)
}

var errRefused = &refusedErr{}

type refusedErr struct{}

func (*refusedErr) Error() string { return "connection refused" }

// Library entries say whose they are; a file that is another user's
// converted original is converted like any other.
func TestServeWithAnotherUsersConversionInTheLog(t *testing.T) {
	h := tagged(t)
	data := photo(1)
	sum := sha(data)
	writeLog(t, h.logPath, `{"source":"library","user":"someone-else","event":"replaced","asset":"x","new_asset":"their-copy","original_sha1":"`+sum+`"}`+"\n"+
		`{"source":"proxy","event":"uploaded","asset":"not-mine-either","outcome":"optimized","original_sha1":"`+sum+`"}`+"\n")
	a := h.im.add("IMG_1.jpg", data)
	h.im.tag(a, TagConvert)
	h.serve()
	h.waitFor("the photo to be converted", func() bool { return a.IsTrashed })
	h.waitFor("the replacement to be logged with its user", func() bool {
		h.im.mu.Unlock()
		defer h.im.mu.Lock()
		for _, e := range h.entries() {
			if e.Event == "replaced" && e.Asset == a.ID {
				return e.User == me
			}
		}
		return false
	})
}

// lockedBuffer collects log output from several goroutines.
type lockedBuffer struct {
	mu sync.Mutex
	b  strings.Builder
}

func (l *lockedBuffer) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.Write(p)
}

func (l *lockedBuffer) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.String()
}

// With several keys, a worker's lines name its key only until its user is
// known, and from then on the user's id, which does not change with the key.
func TestServeLogNamesTheUser(t *testing.T) {
	h := tagged(t)
	writeLog(t, h.logPath, `{"source":"library","event":"full_read"}`+"\n")
	h.im.failCall["CurrentUser"] = errRefused
	out := &lockedBuffer{}
	h.cfg.Label = "key 2 of 2"
	j, err := audit.Open(h.logPath)
	if err != nil {
		t.Fatal(err)
	}
	defer j.Close()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	ev := &fakeEvents{}
	go func() {
		done <- New(h.cfg, h.im, h.conv, j, logger.New(log.New(out, "", 0), "")).Serve(ctx, ev)
	}()
	deadline := time.Now().Add(5 * time.Second)
	for !strings.Contains(out.String(), "[key 2 of 2]") && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	h.im.mu.Lock()
	delete(h.im.failCall, "CurrentUser")
	h.im.mu.Unlock()
	ev.handlers(t)
	cancel()
	<-done
	text := out.String()
	if !strings.Contains(text, "[key 2 of 2]") || !strings.Contains(text, "identifying the API key's user") {
		t.Errorf("before the user is known, the key is not named:\n%s", text)
	}
	if !strings.Contains(text, "[user "+me+"] Library: working for Test <test@example.com> (user "+me+")") {
		t.Errorf("the user is not named once known:\n%s", text)
	}
	after := text[strings.Index(text, "working for"):]
	if strings.Contains(after, "[key 2 of 2]") {
		t.Errorf("the key is still named after the user is known:\n%s", after)
	}
}

// A tag is in use by every asset that has it, also the ones library mode
// does not act on: in the trash, or hidden.
func TestServeKeepsAnUnusedTagThatOnlyTrashedOrHiddenAssetsHave(t *testing.T) {
	h := tagged(t)
	writeLog(t, h.logPath, `{"source":"library","event":"full_read"}`+"\n")
	if _, err := h.im.UpsertTags(context.Background(), []string{TagPrefix + "convert/trashed", TagPrefix + "convert/hidden", TagPrefix + "redo"}); err != nil {
		t.Fatal(err)
	}
	trashed := h.im.add("IMG_1.jpg", photo(1))
	h.im.tag(trashed, TagPrefix+"convert/trashed")
	trashed.IsTrashed = true
	hidden := h.im.add("IMG_2.mov", photo(2))
	h.im.tag(hidden, TagPrefix+"convert/hidden")
	hidden.Visibility = "hidden"
	ev := h.serve()
	ev.handlers(t)
	h.waitFor("the unused tag to be deleted", func() bool { return h.im.tags[TagPrefix+"redo"] == "" })
	h.im.mu.Lock()
	defer h.im.mu.Unlock()
	for _, v := range []string{TagPrefix + "convert/trashed", TagPrefix + "convert/hidden"} {
		if h.im.tags[v] == "" {
			t.Errorf("%s was deleted, though an asset has it", v)
		}
	}
}

// At start, the tags under immich-optimizer/ that are not used are deleted,
// unless assets still carry them.
func TestServeTidiesTheOptimizersTags(t *testing.T) {
	h := tagged(t)
	writeLog(t, h.logPath, `{"source":"library","event":"full_read"}`+"\n")
	if _, err := h.im.UpsertTags(context.Background(), []string{TagPrefix + "redo", TagPrefix + "convert/gone", TagFailed, TagReview, "holiday"}); err != nil {
		t.Fatal(err)
	}
	a := h.im.add("IMG_1.jpg", photo(1))
	h.im.tag(a, TagPrefix+"convert/gone")
	ev := h.serve()
	ev.handlers(t) // started: tidied, and its own tags created
	h.waitFor("the unused tag to be deleted", func() bool { return h.im.tags[TagPrefix+"redo"] == "" })
	h.im.mu.Lock()
	defer h.im.mu.Unlock()
	for _, v := range []string{TagPrefix + "convert/gone", TagFailed, TagReview, "holiday", TagConvert, TagKeep} {
		if h.im.tags[v] == "" {
			t.Errorf("%s was deleted", v)
		}
	}
	if !h.im.hasTag(a, TagPrefix+"convert/gone") {
		t.Error("an asset lost a tag it had")
	}
	h.im.mu.Unlock()
	deleted := false
	for _, e := range h.entries() {
		deleted = deleted || e.Event == "tag_deleted" && e.Detail == TagPrefix+"redo"
	}
	h.im.mu.Lock()
	if !deleted {
		t.Error("the deletion is not in the audit log")
	}
}

// Immich announces an upload only to a listener that is connected. What was
// uploaded while library mode was stopped, or while its connection was down,
// is looked for: from when the log says library mode last ran, not the whole
// library.
func TestServeFindsSecondCopiesUploadedWhileItWasAway(t *testing.T) {
	h := newHarness(t)
	data := photo(1)
	old, conv := convertOne(t, h, data) // its log has the conversion
	h.im.convertAll = false
	old.deleted = true
	began := time.Now()
	stopped := h.im.add("IMG_1.jpg", data) // uploaded while nothing ran
	before := len(h.im.sinceCalls)

	ev := h.serve()
	hs := ev.handlers(t)
	h.waitFor("the copy uploaded while stopped to go to the trash", func() bool { return stopped.IsTrashed })
	h.waitFor("the check to be logged", func() bool { return h.eventCount("uploads_checked") == 1 })
	h.im.mu.Lock()
	first := h.im.sinceCalls[before]
	h.im.mu.Unlock()
	if first.IsZero() || first.After(began) || began.Sub(first) > uploadCheckMargin+time.Minute {
		t.Errorf("looked for uploads since %v, want shortly before %v", first, began)
	}

	// The connection was lost and is back: no event came for this one.
	away := h.im.addLive("IMG_1.jpg", data)
	hs.Connected()
	h.waitFor("the copy uploaded while disconnected to go to the trash", func() bool { return away.IsTrashed })
	h.im.mu.Lock()
	defer h.im.mu.Unlock()
	if conv.IsTrashed {
		t.Error("the converted asset was trashed")
	}
}

// An interruption between an upload and its log entry leaves a copy the log
// only knows by the converted file's checksum. The next start finds it among
// the recent uploads and settles it: here the original is still in place, so
// the half-made copy is removed.
func TestServeFindsACopyWhoseUploadWasNotLogged(t *testing.T) {
	h := tagged(t)
	old := h.im.add("IMG_1.jpg", photo(1))
	n := pendingCopy(h, old)
	other := h.im.add("mine.jpg", photo(2)) // the person's own, untouched
	at := time.Now().Add(-time.Minute).UTC().Format(time.RFC3339Nano)
	writeLog(t, h.logPath, `{"event":"full_read"}`+"\n"+
		`{"time":"`+at+`","source":"library","event":"converted","asset":"`+old.ID+`","converted_sha1":"`+n.Checksum+`"}`+"\n")
	h.serve()
	h.waitFor("the unlogged copy to be removed", func() bool { return n.deleted })
	h.im.mu.Lock()
	defer h.im.mu.Unlock()
	if old.IsTrashed || old.deleted || other.deleted || other.IsTrashed {
		t.Errorf("original trashed %v, other changed %v", old.IsTrashed, other.deleted || other.IsTrashed)
	}
	if h.im.lists != 0 {
		t.Errorf("the library was listed %d times", h.im.lists)
	}
}

// Two keys of one user is a setting that cannot work: the second Serve
// gives up with an error instead of trying again forever, so the program
// stops and says why.
func TestServeRefusesASecondKeyOfTheSameUser(t *testing.T) {
	h := tagged(t)
	h.cfg.Users = NewUsers()
	writeLog(t, h.logPath, `{"event":"full_read"}`+"\n")
	h.serve() // the first key's worker
	h.waitFor("the first worker to start", func() bool { return h.eventCount("uploads_checked") == 1 })

	j, err := audit.Open(h.logPath)
	if err != nil {
		t.Fatal(err)
	}
	defer j.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	err = New(h.cfg, h.im, h.conv, j, nil).Serve(ctx, &fakeEvents{})
	var conf *errConfig
	if !errors.As(err, &conf) || !strings.Contains(err.Error(), me) {
		t.Fatalf("second key of the same user: %v, want a settings error naming the user", err)
	}
	if ctx.Err() != nil {
		t.Fatal("Serve kept trying instead of giving up")
	}
}

// A conversion whose upload failed leaves no "uploaded" entry. The safety
// pass looks for its copy among the recent uploads once; it does not search
// from that conversion onwards on every later pass for the rest of the run.
func TestPendingPassStopsLookingForAFailedUpload(t *testing.T) {
	h := tagged(t)
	at := time.Now().Add(-2 * uploadSettle).UTC().Format(time.RFC3339Nano)
	writeLog(t, h.logPath, `{"event":"full_read"}`+"\n"+
		`{"time":"`+at+`","source":"library","event":"converted","asset":"a1","converted_sha1":"00ff"}`+"\n")
	j, err := audit.Open(h.logPath)
	if err != nil {
		t.Fatal(err)
	}
	defer j.Close()
	s := New(h.cfg, h.im, h.conv, j, nil)
	s.idx = newLogIndex(h.logPath, me)
	for range 3 {
		if err := s.pendingPass(context.Background(), me); err != nil {
			t.Fatal(err)
		}
	}
	h.im.mu.Lock()
	defer h.im.mu.Unlock()
	if len(h.im.sinceCalls) != 1 {
		t.Errorf("recent uploads searched %d times over 3 passes, want once: %v", len(h.im.sinceCalls), h.im.sinceCalls)
	}
}
