package processor

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/miguelangel-nubla/immich-optimizer/internal/domain/entity"
)

// Commands for the tests: one that makes the file bigger, one smaller.
const (
	growCommand   = `cat "{{.src_folder}}/{{.name}}.{{.extension}}" "{{.src_folder}}/{{.name}}.{{.extension}}" > "{{.dst_folder}}/{{.name}}.{{.extension}}"`
	shrinkCommand = `head -c 10 "{{.src_folder}}/{{.name}}.{{.extension}}" > "{{.dst_folder}}/{{.name}}.out"`
)

func inputFile(t *testing.T, name string, data []byte) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(p, data, 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

func jpgTask(name, command string) entity.Task {
	return entity.Task{Name: name, Extensions: []string{"jpg"}, Command: command, MotionPhotos: entity.MotionPhotosKeep, GainMaps: entity.GainMapsKeep}
}

// A task whose result is not smaller hands the file to the next task.
func TestNextTaskWhenNotSmaller(t *testing.T) {
	in := inputFile(t, "a.jpg", []byte("a photo of a few dozen bytes, for the tasks to work on"))
	res, err := NewLocalProcessor(nil, "").Process(context.Background(), in, []entity.Task{
		jpgTask("grows", growCommand), jpgTask("shrinks", shrinkCommand),
	})
	if err != nil {
		t.Fatal(err)
	}
	defer res.Cleanup()
	if res.Task != "shrinks" || res.ProcessedSize >= res.OriginalSize {
		t.Errorf("result of %s, %d -> %d bytes", res.Task, res.OriginalSize, res.ProcessedSize)
	}
}

// A task with accept_larger whose result is no larger than that is the
// answer: no later task is tried, and the result says it is accepted.
func TestAcceptLargerResultIsFinal(t *testing.T) {
	in := inputFile(t, "a.jpg", []byte("a photo of a few dozen bytes, for the tasks to work on"))
	for name, larger := range map[string]entity.Allowance{"percent": {Percent: 100}, "size": {Bytes: 1 << 10}} {
		grows := jpgTask("grows", growCommand)
		grows.Larger = larger
		res, err := NewLocalProcessor(nil, "").Process(context.Background(), in, []entity.Task{grows, jpgTask("shrinks", shrinkCommand)})
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if res.Task != "grows" || res.ProcessedSize != 2*res.OriginalSize || !res.Accepted() {
			t.Errorf("%s: result of %s, %d -> %d bytes, accepted %v", name, res.Task, res.OriginalSize, res.ProcessedSize, res.Accepted())
		}
		res.Cleanup()
	}
}

// A result larger than accept_larger allows is handled like any result that
// is not smaller: the next task is tried, and when none does better it is
// the answer, not accepted (the engine then delivers the original).
func TestLargerThanAcceptedGoesToTheNextTask(t *testing.T) {
	in := inputFile(t, "a.jpg", []byte("a photo of a few dozen bytes, for the tasks to work on"))
	grows := jpgTask("grows", growCommand)
	grows.Larger = entity.Allowance{Percent: 50}
	res, err := NewLocalProcessor(nil, "").Process(context.Background(), in, []entity.Task{grows, jpgTask("shrinks", shrinkCommand)})
	if err != nil {
		t.Fatal(err)
	}
	if res.Task != "shrinks" || !res.Accepted() {
		t.Errorf("result of %s, %d -> %d bytes", res.Task, res.OriginalSize, res.ProcessedSize)
	}
	res.Cleanup()

	res, err = NewLocalProcessor(nil, "").Process(context.Background(), in, []entity.Task{grows, jpgTask("fails", "exit 3")})
	if err != nil {
		t.Fatal(err)
	}
	if res.Task != "grows" || res.Accepted() {
		t.Errorf("result of %s, %d -> %d bytes, accepted %v", res.Task, res.OriginalSize, res.ProcessedSize, res.Accepted())
	}
	res.Cleanup()
}

// accept_larger means nothing on a task without a command: the file itself
// is not a result that was accepted.
func TestAcceptLargerDoesNotApplyToPassthrough(t *testing.T) {
	in := inputFile(t, "a.jpg", []byte("a photo of a few dozen bytes, for the tasks to work on"))
	asIs := jpgTask("as-is", "")
	asIs.Larger = entity.Allowance{Percent: 100}
	res, err := NewLocalProcessor(nil, "").Process(context.Background(), in, []entity.Task{asIs})
	if err != nil {
		t.Fatal(err)
	}
	defer res.Cleanup()
	if res.Accepted() {
		t.Errorf("a file passed through (%d -> %d bytes) counts as a conversion", res.OriginalSize, res.ProcessedSize)
	}
}

// When no later task does better, the first result is the answer (the engine
// then delivers the original), not a failure; its file is removed with it.
func TestNotSmallerResultKeptWhenLaterTasksFail(t *testing.T) {
	in := inputFile(t, "a.jpg", []byte("a photo of a few dozen bytes, for the tasks to work on"))
	res, err := NewLocalProcessor(nil, "").Process(context.Background(), in, []entity.Task{
		jpgTask("grows", growCommand), jpgTask("fails", "exit 3"), jpgTask("grows-too", growCommand),
	})
	if err != nil {
		t.Fatalf("a task that worked became a failure: %v", err)
	}
	if res.Task != "grows" || res.ProcessedSize <= res.OriginalSize {
		t.Errorf("result of %s, %d -> %d bytes", res.Task, res.OriginalSize, res.ProcessedSize)
	}
	if _, err := os.Stat(res.ProcessedFilePath); err != nil {
		t.Fatalf("the kept result is gone: %v", err)
	}
	res.Cleanup()
	if _, err := os.Stat(filepath.Dir(res.ProcessedFilePath)); !os.IsNotExist(err) {
		t.Error("the kept result's folder was left behind")
	}
}

// When the tasks are cut short (the time for the file ran out), the result
// kept from an earlier task is not the answer: the task that might have done
// better never finished. That is a failure, and nothing is left behind.
func TestNotSmallerResultIsNotTheAnswerWhenTheTasksAreCutShort(t *testing.T) {
	in := inputFile(t, "a.jpg", []byte("a photo of a few dozen bytes, for the tasks to work on"))
	ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer cancel()
	proc := NewLocalProcessor(nil, "")
	res, err := proc.Process(ctx, in, []entity.Task{
		jpgTask("grows", growCommand), jpgTask("slow", "sleep 30"), jpgTask("never", shrinkCommand),
	})
	var pe *entity.ProcessError
	if res != nil || !errors.As(err, &pe) {
		t.Fatalf("result %+v, err %v; want a failure", res, err)
	}
	if len(pe.Attempts) != 2 || pe.Attempts[0].Err != "" || pe.Attempts[1].Task != "slow" || pe.Attempts[1].Err == "" {
		t.Errorf("attempts = %+v", pe.Attempts)
	}
	if !strings.Contains(err.Error(), "slow was stopped") || !strings.Contains(err.Error(), "grows had worked") {
		t.Errorf("err = %v", err)
	}
}

// A task without a command uploads the file as it is: that is a choice, and
// no later task is tried.
func TestPassthroughIsFinal(t *testing.T) {
	in := inputFile(t, "a.jpg", []byte("a photo of a few dozen bytes, for the tasks to work on"))
	res, err := NewLocalProcessor(nil, "").Process(context.Background(), in, []entity.Task{
		jpgTask("as-is", ""), jpgTask("shrinks", shrinkCommand),
	})
	if err != nil {
		t.Fatal(err)
	}
	defer res.Cleanup()
	if res.Task != "as-is" {
		t.Errorf("result of %s", res.Task)
	}
}

const gainMapFixture = "../motionphoto/testdata/gainmap.jpg"

// gain_maps: skip leaves HDR photos to the next task; other photos are not
// affected.
func TestGainMapsSkip(t *testing.T) {
	hdr, _ := os.ReadFile(gainMapFixture)
	still, _ := os.ReadFile(filepath.Join(motionFixtures, "still.jpg"))
	lossy := jpgTask("lossy", shrinkCommand)
	lossy.GainMaps = entity.GainMapsSkip
	tasks := []entity.Task{lossy, jpgTask("keeps-hdr", "")}
	for name, c := range map[string]struct {
		data []byte
		want string
	}{"HDR": {hdr, "keeps-hdr"}, "ordinary": {still, "lossy"}} {
		res, err := NewLocalProcessor(nil, "").Process(context.Background(), inputFile(t, "a.jpg", c.data), tasks)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if res.Task != c.want {
			t.Errorf("%s photo went to %s, want %s", name, res.Task, c.want)
		}
		res.Cleanup()
	}
	// Every task skipping: an error that says so.
	_, err := NewLocalProcessor(nil, "").Process(context.Background(), inputFile(t, "a.jpg", hdr), []entity.Task{lossy})
	if err == nil || !strings.Contains(err.Error(), "gain_maps: skip") {
		t.Errorf("err = %v", err)
	}
}

// gain_maps: drop hands the task the ordinary photo.
func TestGainMapsDrop(t *testing.T) {
	if _, err := exec.LookPath("exiftool"); err != nil {
		t.Skip("exiftool is not installed")
	}
	hdr, _ := os.ReadFile(gainMapFixture)
	task := jpgTask("t", "")
	task.GainMaps = entity.GainMapsDrop
	res, err := NewLocalProcessor(nil, "").Process(context.Background(), inputFile(t, "a.jpg", hdr), []entity.Task{task})
	if err != nil {
		t.Fatal(err)
	}
	defer res.Cleanup()
	if !res.GainMapDropped || res.ProcessedSize >= int64(len(hdr)) {
		t.Errorf("dropped %v, %d of %d bytes", res.GainMapDropped, res.ProcessedSize, len(hdr))
	}
	// An ordinary photo is not touched.
	still, _ := os.ReadFile(filepath.Join(motionFixtures, "still.jpg"))
	res2, err := NewLocalProcessor(nil, "").Process(context.Background(), inputFile(t, "b.jpg", still), []entity.Task{task})
	if err != nil {
		t.Fatal(err)
	}
	defer res2.Cleanup()
	if res2.GainMapDropped || res2.ProcessedSize != int64(len(still)) {
		t.Errorf("an ordinary photo was changed: dropped %v, %d bytes", res2.GainMapDropped, res2.ProcessedSize)
	}
}

// Download tasks are for compatibility: the first that works is used, also
// when its result is bigger.
func TestDownloadUsesFirstWorkingTask(t *testing.T) {
	in := inputFile(t, "a.jpg", []byte("a photo of a few dozen bytes, for the tasks to work on"))
	ctx := entity.WithTaskInfo(context.Background(), entity.TaskInfo{Source: entity.SourceDownload})
	res, err := NewLocalProcessor(nil, "").Process(ctx, in, []entity.Task{
		jpgTask("grows", growCommand), jpgTask("shrinks", shrinkCommand),
	})
	if err != nil {
		t.Fatal(err)
	}
	defer res.Cleanup()
	if res.Task != "grows" {
		t.Errorf("download used %s, want the first task", res.Task)
	}
}
