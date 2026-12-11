package app

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"

	"douyin/internal/plugin"
)

// Jobs are owned by the UI thread. A worker publishes its result by closing
// done. Only descriptors are kept; native decoders belong to the visible post.
type xhsStreamJob struct {
	note              string
	authorURL, author string // UI-thread metadata for the cached public note.
	created           time.Time
	done              chan struct{}
	cancel            context.CancelFunc
	stream            plugin.ResolvedStream
	err               error
}

func (j *xhsStreamJob) ready() bool {
	select {
	case <-j.done:
		return true
	default:
		return false
	}
}

func (j *xhsStreamJob) wait(ctx context.Context) (plugin.ResolvedStream, error) {
	select {
	case <-j.done:
		return j.stream, j.err
	case <-ctx.Done():
		return plugin.ResolvedStream{}, ctx.Err()
	}
}

type xhsStreams struct{ jobs []*xhsStreamJob }

func (s *xhsStreams) clear() {
	for _, j := range s.jobs {
		j.cancel()
	}
	s.jobs = nil
}

// Retain a short window for adjacent swipes and going back. Signed URLs stay in
// memory only; failures and expired results are never reused.
func (s *xhsStreams) lookup(note string, resolve func(context.Context, string) (plugin.ResolvedStream, error)) *xhsStreamJob {
	now := time.Now()
	var found *xhsStreamJob
	s.jobs = slices.DeleteFunc(s.jobs, func(j *xhsStreamJob) bool {
		ready := j.ready()
		if now.Sub(j.created) >= 45*time.Second || (ready && j.err != nil) || (!ready && j.note != note) {
			j.cancel()
			return true
		}
		if j.note == note {
			found = j
			return true
		}
		return false
	})
	if found != nil {
		s.jobs = append(s.jobs, found)
		return found
	}
	// Two recent posts, the visible one, and its prefetched neighbour.
	if len(s.jobs) >= 4 {
		s.jobs = s.jobs[1:]
	}
	ctx, cancel := context.WithTimeout(context.Background(), pluginRequestTimeout)
	j := &xhsStreamJob{note: note, created: now, done: make(chan struct{}), cancel: cancel}
	s.jobs = append(s.jobs, j)
	go func() {
		defer cancel()
		j.stream, j.err = resolve(ctx, note)
		close(j.done)
	}()
	return j
}

func (s *xhsStreams) discard(job *xhsStreamJob) {
	s.jobs = slices.DeleteFunc(s.jobs, func(j *xhsStreamJob) bool { return j == job })
}

func (a *app) xhsLookup(p *pluginApp, note string) *xhsStreamJob {
	inst := p.inst
	window := a.win != nil
	return p.xhsStreams.lookup(note, func(ctx context.Context, id string) (plugin.ResolvedStream, error) {
		// Anonymous website HTML and the plugin can publish the same stream in
		// different regions. Start both without making one wait on the other.
		if !window {
			return inst.ResolvePlayable(ctx, id, "")
		}
		ctx, cancel := context.WithCancel(ctx)
		defer cancel()
		type result struct {
			stream plugin.ResolvedStream
			err    error
		}
		results := make(chan result, 2)
		go func() {
			stream, article, err := a.xhsPublicStream(ctx, id)
			if err == nil && article.AuthorURL != "" {
				a.post(func() {
					if !a.pluginAlive(p) {
						return
					}
					for _, job := range p.xhsStreams.jobs {
						if job.note == id {
							job.authorURL, job.author = article.AuthorURL, article.Author
							break
						}
					}
					if pl := p.player; pl != nil && pl.card.ID == id {
						xhsApplyAuthor(&pl.card, article.AuthorURL, article.Author)
					}
				})
			}
			results <- result{stream, err}
		}()
		go func() {
			stream, err := inst.ResolvePlayable(ctx, id, "")
			results <- result{stream, err}
		}()
		for range 2 {
			select {
			case r := <-results:
				if r.err == nil && strings.TrimSpace(r.stream.StreamURL) != "" {
					return r.stream, nil
				}
			case <-ctx.Done():
				return plugin.ResolvedStream{}, ctx.Err()
			}
		}
		return plugin.ResolvedStream{}, errors.New("这篇笔记未公开可播放的视频")
	})
}

func (a *app) xhsWarmNext(p *pluginApp) {
	if p.xhsNativeSocial() {
		return
	}
	top := p.top()
	if top == nil || top.feed == nil {
		return
	}
	f := top.feed
	if f.index+1 < len(f.cards) {
		next := f.cards[f.index+1]
		if next.ContentKind == "video" && xhsSiteURL(next.ID) {
			a.xhsLookup(p, next.ID)
		}
	}
}
