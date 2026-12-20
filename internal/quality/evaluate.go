package quality

import (
	"context"
	"fmt"
	"slices"

	"github.com/hmarp/setlisted/internal/normalize"
	"github.com/hmarp/setlisted/internal/pipeline"
)

// Report is one setlist's quality result.
type Report struct {
	SetlistID string
	Band      string
	Date      string
	Found     int // shown entries with a found status
	Matchable int // songs, counted as pipeline.Tally does (MEDLEY-6)
	// WrongArtist lists found tracks none of whose credited artists is the
	// expected artist (MATCH-3), checked here independently of the matcher.
	WrongArtist []string
	// Mismatches lists entries whose status, labels or track differ from
	// expected.json, and problems with expected.json itself.
	Mismatches []string
	Results    []pipeline.EntryResult
}

// Ratio is Found / Matchable (1 when nothing is matchable).
func (r Report) Ratio() float64 {
	if r.Matchable == 0 {
		return 1
	}
	return float64(r.Found) / float64(r.Matchable)
}

// Evaluate runs the pipeline offline on f and compares the results with
// f.Expected. An error means the fixture couldn't be run at all (e.g. a
// missing recording); quality problems are in the report.
func Evaluate(ctx context.Context, f Fixture) (Report, error) {
	show := f.Setlist.Show()
	r := Report{SetlistID: show.ID, Band: show.Band, Date: show.Date}

	s, err := NewSearcher(f.Searches)
	if err != nil {
		return r, err
	}
	if s.Market() == "" {
		return r, fmt.Errorf("quality: %s has no market", SearchesFile)
	}
	results, err := pipeline.MatchShow(ctx, show, s, s.Market())
	if err != nil {
		return r, err
	}
	r.Results = results

	for _, res := range results {
		want := show.Band
		if res.Status == pipeline.StatusCoverFallback {
			want = res.OriginalArtist
		}
		r.WrongArtist = append(r.WrongArtist, wrongArtist(fmt.Sprintf("#%d %q", res.Position, res.Name), res.Status, res.Track, want)...)
		for i, p := range res.Parts {
			want := show.Band
			if p.Status == pipeline.StatusCoverFallback {
				want = res.OriginalArtist // inherited (MEDLEY-4)
			}
			r.WrongArtist = append(r.WrongArtist, wrongArtist(fmt.Sprintf("#%d %q part %d %q", res.Position, res.Name, i+1, p.Name), p.Status, p.Track, want)...)
		}
	}
	r.Found, r.Matchable = pipeline.Tally(results)

	if f.Expected == nil {
		r.Mismatches = append(r.Mismatches, "no "+ExpectedFile)
		return r, nil
	}
	r.Mismatches = append(r.Mismatches, compare(*f.Expected, show.ID, results)...)
	return r, nil
}

// wrongArtist checks one found track (an entry's or a medley part's)
// against the artist it should credit (MATCH-3), and describes the problem,
// if any. what names the entry or part.
func wrongArtist(what string, st pipeline.Status, t *pipeline.Track, want string) []string {
	switch {
	case !st.Found():
		return nil
	case t == nil:
		return []string{what + ": found with no track"}
	case !credits(t.Artists, want):
		return []string{fmt.Sprintf("%s: track %s %q is by %v, expected %q", what, t.ID, t.Title, t.Artists, want)}
	}
	return nil
}

// credits reports whether one of artists has the same normalised name as
// want (MATCH-3), using normalize.Name directly rather than the matcher.
func credits(artists []string, want string) bool {
	w := normalize.Name(want)
	if w == "" {
		return false
	}
	return slices.ContainsFunc(artists, func(a string) bool { return normalize.Name(a) == w })
}

func compare(exp Expected, setlistID string, results []pipeline.EntryResult) []string {
	var out []string
	add := func(format string, a ...any) { out = append(out, fmt.Sprintf(format, a...)) }

	if exp.SetlistID != setlistID {
		add("%s: setlistId %q, but the setlist is %q", ExpectedFile, exp.SetlistID, setlistID)
	}
	for _, e := range exp.Entries {
		if e.Status.Found() != (e.TrackID != "") {
			add("%s #%d %q: a trackId is needed exactly for the found statuses", ExpectedFile, e.Position, e.Name)
		}
		if e.Status == pipeline.StatusLive && !e.Live {
			add("%s #%d %q: status live needs live: true", ExpectedFile, e.Position, e.Name)
		}
		if len(e.Combined) > 0 && !e.Status.Found() {
			add("%s #%d %q: combined is only for the found statuses", ExpectedFile, e.Position, e.Name)
		}
		if (e.Status == pipeline.StatusMedley) != (len(e.Parts) > 0) {
			add("%s #%d %q: parts are needed exactly for status medley", ExpectedFile, e.Position, e.Name)
		}
		for _, p := range e.Parts {
			if p.Status.Found() != (p.TrackID != "") {
				add("%s #%d %q part %q: a trackId is needed exactly for the found statuses", ExpectedFile, e.Position, e.Name, p.Name)
			}
			if p.Status == pipeline.StatusLive && !p.Live {
				add("%s #%d %q part %q: status live needs live: true", ExpectedFile, e.Position, e.Name, p.Name)
			}
		}
	}
	if len(exp.Entries) != len(results) {
		add("%s has %d entries, the pipeline gave %d", ExpectedFile, len(exp.Entries), len(results))
	}
	for i := range min(len(exp.Entries), len(results)) {
		e, r := exp.Entries[i], results[i]
		if e.Position != r.Position || e.Name != r.Name {
			add("entry %d: expected #%d %q, got #%d %q", i+1, e.Position, e.Name, r.Position, r.Name)
			continue
		}
		diffs := outcomeDiffs(e.Status, e.Live, e.TrackID, r.Status, r.Live, r.Track)
		if e.Tape != r.IsTape {
			diffs = append(diffs, fmt.Sprintf("tape %t, got %t", e.Tape, r.IsTape))
		}
		if !slices.Equal(e.Combined, r.Combined) {
			diffs = append(diffs, fmt.Sprintf("combined %q, got %q", e.Combined, r.Combined))
		}
		if len(diffs) > 0 {
			add("#%d %q: %v", e.Position, e.Name, diffs)
		}
		if e.Status != pipeline.StatusMedley || r.Status != pipeline.StatusMedley {
			continue
		}
		if len(e.Parts) != len(r.Parts) {
			add("#%d %q: expected %d parts, the pipeline gave %d", e.Position, e.Name, len(e.Parts), len(r.Parts))
		}
		for j := range min(len(e.Parts), len(r.Parts)) {
			ep, rp := e.Parts[j], r.Parts[j]
			if ep.Name != rp.Name {
				add("#%d %q part %d: expected %q, got %q", e.Position, e.Name, j+1, ep.Name, rp.Name)
				continue
			}
			if d := outcomeDiffs(ep.Status, ep.Live, ep.TrackID, rp.Status, rp.Live, rp.Track); len(d) > 0 {
				add("#%d %q part %d %q: %v", e.Position, e.Name, j+1, ep.Name, d)
			}
		}
	}
	return out
}

// outcomeDiffs describes how an actual status, live label and track differ
// from the expected ones.
func outcomeDiffs(status pipeline.Status, live bool, trackID string, gotStatus pipeline.Status, gotLive bool, got *pipeline.Track) []string {
	var diffs []string
	if status != gotStatus {
		diffs = append(diffs, fmt.Sprintf("status %s, got %s", status, gotStatus))
	}
	if live != gotLive {
		diffs = append(diffs, fmt.Sprintf("live %t, got %t", live, gotLive))
	}
	id, desc := "", "none"
	if got != nil {
		id, desc = got.ID, fmt.Sprintf("%s (%q on %q)", got.ID, got.Title, got.Album)
	}
	if trackID != id {
		diffs = append(diffs, fmt.Sprintf("track %q, got %s", trackID, desc))
	}
	return diffs
}
