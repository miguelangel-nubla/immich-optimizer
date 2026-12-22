package library

import (
	"context"
	"fmt"
	"time"

	"github.com/miguelangel-nubla/immich-optimizer/internal/domain/entity"
)

// Immich does not finish a change of an asset's tags in the request that
// makes it. A job then writes the asset's tags to its sidecar file, and a
// second job reads the asset again and takes its tags from that file. A
// change made while the first job runs is lost: the job writes the tags it
// read before that change, and the second job puts them back.
//
// So the optimizer does not change an asset's tags twice in a row without
// letting Immich finish in between. Immich shows when it has: the second job
// moves the asset's updatedAt, and the request that changed the tags does
// not.

// tagSettleTimeout is how long the optimizer waits for that before it goes
// on anyway. An Immich that takes longer has a queue: it has most likely not
// started the first job either, and a job that has not started yet takes
// both changes along.
var tagSettleTimeout = 30 * time.Second

// tagChange is a change of an asset's tags that Immich may not be done with.
type tagChange struct {
	// before is the asset's updatedAt right before the change; "" when it
	// could not be read.
	before string
	at     time.Time
}

// tagMarks reads, right before a change of these assets' tags, what
// tagsChanged needs to tell later whether Immich is done with it. It has to
// be read before: Immich can be done before the request has answered for
// every asset in it.
func (s *Service) tagMarks(ctx context.Context, ids ...string) map[string]string {
	marks := make(map[string]string, len(ids))
	for _, id := range ids {
		marks[id] = ""
		if a, err := s.base.GetAsset(ctx, id); err == nil {
			marks[id] = a.UpdatedAt
		}
	}
	return marks
}

// tagsChanged notes that the optimizer has just changed the tags of the
// assets in changed that have a mark, so that the next change of them waits
// for Immich (tagsSettled). It is for the assets Immich says it changed: a
// request that changed nothing starts no job, and nothing would end the
// wait but its limit.
func (s *Service) tagsChanged(marks map[string]string, changed ...string) {
	now := time.Now()
	s.tagMu.Lock()
	defer s.tagMu.Unlock()
	// What nobody waited for is forgotten once the wait would be over.
	for id, c := range s.tagChanges {
		if now.Sub(c.at) >= tagSettleTimeout {
			delete(s.tagChanges, id)
		}
	}
	for _, id := range changed {
		before, ok := marks[id]
		if !ok {
			continue
		}
		if s.tagChanges == nil {
			s.tagChanges = map[string]tagChange{}
		}
		s.tagChanges[id] = tagChange{before: before, at: now}
	}
}

// tagsSettled waits until Immich is done with the optimizer's last change of
// each of these assets' tags, or until tagSettleTimeout after that change.
// It is called before every change of an asset's tags, and returns at once
// for the assets the optimizer has not just changed.
func (s *Service) tagsSettled(ctx context.Context, ids ...string) error {
	waiting := map[string]tagChange{}
	s.tagMu.Lock()
	for _, id := range ids {
		if c, ok := s.tagChanges[id]; ok {
			waiting[id] = c
			delete(s.tagChanges, id)
		}
	}
	s.tagMu.Unlock()

	pause := min(s.cfg.PollInterval, 50*time.Millisecond)
	for {
		for id, c := range waiting {
			if time.Since(c.at) >= tagSettleTimeout {
				if s.log != nil {
					s.log.Debugf("Library: Immich has not finished with the tags of %s after %s; going on", id, tagSettleTimeout)
				}
				delete(waiting, id)
				continue
			}
			if c.before == "" {
				continue // nothing to compare with: only the limit ends this
			}
			a, err := s.base.GetAsset(ctx, id)
			if err != nil {
				if ctx.Err() != nil {
					return ctx.Err()
				}
				// Gone, or Immich does not answer: the change that follows
				// says so.
				delete(waiting, id)
				continue
			}
			if a.UpdatedAt != c.before {
				delete(waiting, id)
			}
		}
		if len(waiting) == 0 {
			return nil
		}
		if err := sleep(ctx, pause); err != nil {
			return err
		}
		pause = min(pause*2, s.cfg.PollInterval)
	}
}

// Copying an original to its new asset (albums, shared links, stack,
// sidecar) is not finished in the request either. Immich copies the sidecar
// file and then reads the new asset again, in a job: only then does the new
// asset have what the sidecar holds, the original's tags among them. Changing
// the new asset's tags before that would be a change made while Immich is at
// another one, and the tags of the sidecar would land on top of it.

// sidecarReadTimeout is how long the optimizer waits for Immich to read a
// copied sidecar before it goes on anyway. A sidecar that does not hold the
// original's tags never shows that it was read: there is none when Immich
// has not got to writing it yet, right after the person tagged the original.
var sidecarReadTimeout = 30 * time.Second

// sidecarRead waits until the asset has the given tags, which are the ones
// of the original it was just made a copy of: they come from the copied
// sidecar, so they show that Immich has read it. It returns the asset as it
// is then, or as it is after sidecarReadTimeout.
func (s *Service) sidecarRead(ctx context.Context, id string, tags []string) (*entity.LibraryAsset, error) {
	start := time.Now()
	pause := min(s.cfg.PollInterval, 50*time.Millisecond)
	for len(tags) > 0 {
		a, err := s.base.GetAsset(ctx, id)
		if err != nil {
			return nil, fmt.Errorf("reading the new asset: %w", err)
		}
		if len(minus(tags, a.TagIDs)) == 0 {
			break
		}
		if time.Since(start) >= sidecarReadTimeout {
			if s.log != nil {
				s.log.Debugf("Library: the original's tags have not shown on its copy %s after %s; going on", id, sidecarReadTimeout)
			}
			break
		}
		if err := sleep(ctx, pause); err != nil {
			return nil, err
		}
		pause = min(pause*2, s.cfg.PollInterval)
	}
	a, err := s.api.GetAsset(ctx, id)
	if err != nil {
		return nil, fmt.Errorf("reading the new asset: %w", err)
	}
	return a, nil
}
