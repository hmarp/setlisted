package pipeline

import (
	"slices"
	"strings"

	"github.com/hmarp/setlisted/internal/matching"
	"github.com/hmarp/setlisted/internal/setlist"
)

// row is what the combined-track pass (COMBINE-1 to COMBINE-5) needs to
// know about a result besides the result itself.
type row struct {
	set     int // index of the entry's set in the show
	flat    int // 1-based index in setlist.fm's list, skipped entries included
	kind    setlist.Kind
	artists []string // the entry's expected artists, in pass order
	// pools are the candidates of each pass that was searched, in pass
	// order: for a song, pools[i] is for artists[i]. nil for other kinds.
	pools [][]matching.Candidate
}

// combinedSeparator joins the names and notes of a merged row (COMBINE-6).
const combinedSeparator = " / "

// combine merges each run of consecutive entries that one combined Spotify
// track matches into one row, then renumbers the rows 1…n (COMBINE-5,
// COMBINE-7). It makes no searches: the candidates are those the entries'
// own passes fetched (COMBINE-3). rows is in step with results.
func combine(results []EntryResult, rows []row) []EntryResult {
	eligible := func(i int) bool { // COMBINE-1, for one entry
		return rows[i].kind == setlist.KindSong && !results[i].IsTape && results[i].Status == StatusNotFound
	}
	joins := func(i, j int) bool { // COMBINE-1, for neighbours
		return rows[j].set == rows[i].set && rows[j].flat == rows[i].flat+1 &&
			results[j].OriginalArtist == results[i].OriginalArtist
	}

	out := make([]EntryResult, 0, len(results))
	for i := 0; i < len(results); {
		end := i + 1 // the longest eligible run starting at i is [i, end)
		if eligible(i) {
			for end < len(results) && eligible(end) && joins(end-1, end) {
				end++
			}
		}
		merged := false
		for ; end-i >= 2; end-- { // COMBINE-5: longest run first
			if r, ok := mergeRun(results[i:end], rows[i:end]); ok {
				out = append(out, r)
				i, merged = end, true
				break
			}
		}
		if !merged {
			out = append(out, results[i])
			i++
		}
	}
	for i := range out {
		out[i].Position = i + 1
	}
	return out
}

// mergeRun matches a run of eligible entries to a combined track and
// returns their merged row (COMBINE-4, COMBINE-6). ok is false when no
// candidate matches (MATCH-9).
func mergeRun(results []EntryResult, rows []row) (EntryResult, bool) {
	names := make([]string, len(results))
	var notes []string
	for i, r := range results {
		names[i] = r.Name
		if strings.TrimSpace(r.Note) != "" {
			notes = append(notes, r.Note)
		}
	}
	// COMBINE-3: one pool per pass, the run's entries in order, each track
	// once. Every entry has the same expected artists, as they have the
	// same cover artist (COMBINE-1).
	artists := rows[0].artists
	pools := make([][]matching.Candidate, len(artists))
	for p := range pools {
		var seen []string
		for _, w := range rows {
			if p >= len(w.pools) {
				continue
			}
			for _, c := range w.pools[p] {
				if !slices.Contains(seen, c.ID) {
					seen = append(seen, c.ID)
					pools[p] = append(pools[p], c)
				}
			}
		}
	}
	res := matching.ResolveCombined(names, artists, pools)
	if !res.Found {
		return EntryResult{}, false
	}
	first := results[0]
	r := EntryResult{
		SetHeading:     first.SetHeading,
		Name:           strings.Join(names, combinedSeparator),
		Note:           strings.Join(notes, combinedSeparator),
		OriginalArtist: first.OriginalArtist,
		Combined:       names,
	}
	r.Status, r.Live, r.Track = outcome(res)
	return r, true
}
