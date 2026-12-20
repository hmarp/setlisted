// Package pipeline matches a classified show (step 06) against Spotify: it
// runs the searches each entry needs, applies the matching rules (step 07)
// and returns one result per shown entry, in setlist order, ready for the
// preview (step 10).
package pipeline

import (
	"context"
	"errors"
	"sync"

	"github.com/hmarp/setlisted/internal/matching"
	"github.com/hmarp/setlisted/internal/setlist"
	"github.com/hmarp/setlisted/internal/spotify"
)

// DefaultConcurrency is the most searches run at once for one show
// (ADR-005).
const DefaultConcurrency = 4

// Searcher finds Spotify candidates for one (track, artist) pair in market,
// in Spotify's order. No results is (nil, nil); an error is a real failure.
//
// spotify.Client.WithToken(token) implements it for live calls; step 09's
// fixtures implement it from recorded responses.
type Searcher interface {
	SearchTracks(ctx context.Context, track, artist, market string) ([]matching.Candidate, error)
}

// SearcherFunc adapts a function to Searcher.
type SearcherFunc func(ctx context.Context, track, artist, market string) ([]matching.Candidate, error)

// SearchTracks calls f.
func (f SearcherFunc) SearchTracks(ctx context.Context, track, artist, market string) ([]matching.Candidate, error) {
	return f(ctx, track, artist, market)
}

// Status is an entry's outcome (PREV-4).
type Status string

const (
	StatusFound          Status = "found"
	StatusCoverFallback  Status = "cover_fallback"   // found under the original artist (MATCH-2); Live may also be true
	StatusLive           Status = "live"             // band's own live version (MATCH-6)
	StatusNotFound       Status = "not_found"        // MATCH-9
	StatusNotFoundMedley Status = "not_found_medley" // a medley that doesn't name its songs (MEDLEY-8)
	// StatusMedley is a split medley not matched whole: its outcome is in
	// EntryResult.Parts (MEDLEY-4).
	StatusMedley Status = "medley"
)

// Found reports whether s is one of the three "Found" statuses.
func (s Status) Found() bool {
	return s == StatusFound || s == StatusCoverFallback || s == StatusLive
}

// Track is the matched Spotify track, as the preview shows it.
type Track struct {
	ID      string
	Title   string
	Artists []string // all credited artists, in Spotify's order
	Album   string
}

// EntryResult is one shown entry (skipped entries have none) and its
// outcome.
type EntryResult struct {
	// From the entry (step 06).
	Position       int    // the preview's row number
	SetHeading     string // "" for the main set
	Name           string // as on setlist.fm
	Note           string
	IsTape         bool
	OriginalArtist string // "" unless it's a cover

	Status Status
	// Live is true for any live match: Status == StatusLive, or a cover
	// fallback whose chosen track is a live version (Status ==
	// StatusCoverFallback && Live). The preview shows both labels then.
	Live  bool
	Track *Track // nil unless Status.Found()
	// Parts are a split medley's songs and their outcomes, in order, exactly
	// when Status is StatusMedley (MEDLEY-4, MEDLEY-5); nil otherwise.
	Parts []PartResult
	// Combined are the setlist.fm names of the consecutive entries this row
	// merges, in order, when they were matched to one combined Spotify
	// track (COMBINE-6); nil otherwise. Name and Note are then theirs
	// joined with " / ", and Status is a found one.
	Combined []string
}

// PartResult is one song of a split medley and its outcome. It inherits
// the medley's original artist, if any (MEDLEY-4).
type PartResult struct {
	Name   string
	Status Status // StatusFound, StatusCoverFallback, StatusLive or StatusNotFound
	Live   bool   // as EntryResult.Live
	Track  *Track // nil unless Status.Found()
}

// Tally counts the found and matchable songs of results (MEDLEY-6): every
// entry counts once, except a split medley not matched whole, whose parts
// count one each, and a medley that doesn't name its songs, which doesn't
// count. Skipped entries have no result, so they don't count either. A song
// is found when it has a found status and a track, as in TrackIDs, so found
// always equals len(TrackIDs(results)).
func Tally(results []EntryResult) (found, matchable int) {
	for _, r := range results {
		switch r.Status {
		case StatusNotFoundMedley:
		case StatusMedley:
			for _, p := range r.Parts {
				matchable++
				if isFound(p.Status, p.Track) {
					found++
				}
			}
		default:
			matchable++
			if isFound(r.Status, r.Track) {
				found++
			}
		}
	}
	return found, matchable
}

// isFound reports whether an entry or part has a track for the playlist.
func isFound(s Status, t *Track) bool { return s.Found() && t != nil }

// TrackIDs returns the found tracks' IDs in setlist order, a split medley's
// parts in place, duplicates kept (MEDLEY-7, ENT-7). It's never nil.
func TrackIDs(results []EntryResult) []string {
	ids := []string{}
	add := func(s Status, t *Track) {
		if isFound(s, t) {
			ids = append(ids, t.ID)
		}
	}
	for _, r := range results {
		add(r.Status, r.Track)
		for _, p := range r.Parts {
			add(p.Status, p.Track)
		}
	}
	return ids
}

// MatchShow is MatchShowLimit with DefaultConcurrency.
func MatchShow(ctx context.Context, show setlist.Show, s Searcher, market string) ([]EntryResult, error) {
	return MatchShowLimit(ctx, show, s, market, DefaultConcurrency)
}

// MatchShowLimit matches every entry of show and returns the results in
// setlist order. Skipped entries are dropped; medleys that don't name their
// songs are not_found_medley without a search; songs go through
// matching.Resolve, which searches the original artist of a cover only if
// the band pass found nothing. A split medley is resolved whole first, and
// only if that finds nothing, part by part, in order (MEDLEY-3, MEDLEY-4).
//
// At most limit searches run at once (limit < 1 means 1): each of limit
// workers resolves one entry at a time, and an entry's passes (and a split
// medley's parts) run in sequence. If any search fails, the outstanding ones are cancelled and an
// error is returned unchanged (errors.Is works), with no results: the user
// retries the whole preview (ERR-1). Which error:
//
//   - if ctx itself was cancelled or timed out, ctx's error (context.Cause),
//     even if the searches reported it wrapped in another error, so a
//     client that went away isn't reported as a Spotify failure;
//   - otherwise spotify.ErrUnauthorized if any search returned it, even after
//     another search failed first, so an expired token always leads back to
//     login (AUTH-8);
//   - otherwise the first search error.
func MatchShowLimit(ctx context.Context, show setlist.Show, s Searcher, market string, limit int) ([]EntryResult, error) {
	var results []EntryResult
	var songs []int // indexes into results of entries to resolve
	var entries []setlist.Entry
	var rows []row // what COMBINE-1 needs of each result, in step with results
	flat := 0
	for si, set := range show.Sets {
		for _, e := range set.Entries {
			flat++
			r := EntryResult{
				Position:       e.Position,
				SetHeading:     set.Heading,
				Name:           e.Name,
				Note:           e.Note,
				IsTape:         e.IsTape,
				OriginalArtist: e.OriginalArtist,
			}
			switch e.Kind {
			case setlist.KindSkipped:
				continue
			case setlist.KindMedley:
				r.Status = StatusNotFoundMedley
			default: // songs and split medleys
				songs = append(songs, len(results))
				entries = append(entries, e)
			}
			results = append(results, r)
			rows = append(rows, row{set: si, flat: flat, kind: e.Kind, artists: e.ExpectedArtists})
		}
	}
	if len(songs) == 0 {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		return results, nil
	}

	parent := ctx
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()

	var (
		mu       sync.Mutex
		firstErr error
		next     int
	)
	// take hands out the next entry to resolve, or -1 when there's none
	// left or the match has failed.
	take := func() int {
		mu.Lock()
		defer mu.Unlock()
		if firstErr != nil || next >= len(songs) {
			return -1
		}
		next++
		return next - 1
	}
	fail := func(err error) {
		mu.Lock()
		defer mu.Unlock()
		switch {
		case firstErr == nil:
			firstErr = err
			cancel()
		case errors.Is(err, spotify.ErrUnauthorized) && !errors.Is(firstErr, spotify.ErrUnauthorized):
			firstErr = err
		}
	}

	limit = max(1, min(limit, len(songs)))
	var wg sync.WaitGroup
	for range limit {
		wg.Go(func() {
			for i := take(); i >= 0; i = take() {
				if err := ctx.Err(); err != nil {
					fail(context.Cause(ctx))
					return
				}
				if err := resolve(ctx, s, market, entries[i], &results[songs[i]], &rows[songs[i]]); err != nil {
					fail(err)
					return
				}
			}
		})
	}
	wg.Wait()

	if firstErr != nil {
		if parent.Err() != nil {
			return nil, context.Cause(parent)
		}
		return nil, firstErr
	}
	return combine(results, rows), nil
}

// resolve matches e, a song or a split medley, and sets r's outcome. For a
// song, it keeps the candidates of each pass in w.pools, for COMBINE-3.
func resolve(ctx context.Context, s Searcher, market string, e setlist.Entry, r *EntryResult, w *row) error {
	var pools [][]matching.Candidate
	match := func(name string) (matching.Result, error) {
		song := e
		song.Kind, song.Name = setlist.KindSong, name
		return matching.Resolve(song, func(artist string) ([]matching.Candidate, error) {
			cands, err := s.SearchTracks(ctx, name, artist, market)
			pools = append(pools, cands)
			return cands, err
		})
	}
	if e.Kind != setlist.KindSplitMedley {
		res, err := match(e.Name)
		w.pools = pools
		if err != nil {
			return err
		}
		r.Status, r.Live, r.Track = outcome(res)
		return nil
	}

	res, err := match(e.MatchName) // MEDLEY-3
	if err != nil {
		return err
	}
	if res.Found {
		r.Status, r.Live, r.Track = outcome(res)
		return nil
	}
	parts := make([]PartResult, 0, len(e.Parts)) // MEDLEY-4
	for _, name := range e.Parts {
		if err := ctx.Err(); err != nil {
			return context.Cause(ctx)
		}
		res, err := match(name)
		if err != nil {
			return err
		}
		p := PartResult{Name: name}
		p.Status, p.Live, p.Track = outcome(res)
		parts = append(parts, p)
	}
	r.Status, r.Parts = StatusMedley, parts
	return nil
}

// outcome turns step 07's result into a status, the live flag and the
// track.
func outcome(res matching.Result) (Status, bool, *Track) {
	if !res.Found {
		return StatusNotFound, false, nil
	}
	st := StatusFound
	switch {
	case res.CoverFallback:
		st = StatusCoverFallback
	case res.Live:
		st = StatusLive
	}
	return st, res.Live, &Track{
		ID:      res.Track.ID,
		Title:   res.Track.Title,
		Artists: res.Track.Artists,
		Album:   res.Track.Album,
	}
}
