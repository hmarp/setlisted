package pipeline

import (
	"context"
	"errors"
	"reflect"
	"testing"

	"github.com/hmarp/setlisted/internal/matching"
	"github.com/hmarp/setlisted/internal/setlist"
)

// hiRegret is the real case (Steven Wilson, b4b714a): each half's search
// returns only the combined track.
func hiRegret() map[query][]matching.Candidate {
	combined := []matching.Candidate{
		studio("hi", "Home Invasion / Regret #9", band),
		live("hi-live", "Home Invasion / Regret #9", band),
	}
	return map[query][]matching.Candidate{
		{"Home Invasion", band}: combined,
		{"Regret #9", band}:     combined,
		{"Requiem", band}:       {studio("req", "Requiem", band)},
	}
}

func hiTrack() *Track {
	return &Track{ID: "hi", Title: "Home Invasion / Regret #9", Artists: []string{band}, Album: "Album hi"}
}

// COMBINE-3, COMBINE-6, COMBINE-7: a run becomes one row named after its
// entries, with joined notes, using the searches already made, and the
// rows after it are renumbered.
func TestMatchShow_COMBINE6_MergedRow(t *testing.T) {
	sh := show(setlist.SourceSet{Entries: []setlist.SourceEntry{
		{Name: "Home Invasion"},
		{Name: "Regret #9", Note: "extended outro"},
		{Name: "Requiem"},
	}})
	f := &fake{answers: hiRegret()}
	got, err := MatchShow(context.Background(), sh, f, "GB")
	if err != nil {
		t.Fatal(err)
	}
	want := []EntryResult{
		{Position: 1, Name: "Home Invasion / Regret #9", Note: "extended outro", Status: StatusFound, Track: hiTrack(),
			Combined: []string{"Home Invasion", "Regret #9"}},
		{Position: 2, Name: "Requiem", Status: StatusFound,
			Track: &Track{ID: "req", Title: "Requiem", Artists: []string{band}, Album: "Album req"}},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got  %+v\nwant %+v", got, want)
	}
	if len(f.calls) != 3 {
		t.Errorf("searches = %v, want one per entry and no more", f.calls)
	}
}

// COMBINE-6: notes are joined with " / ", skipping empty ones.
func TestMatchShow_COMBINE6_JoinedNotes(t *testing.T) {
	sh := show(setlist.SourceSet{Entries: []setlist.SourceEntry{
		{Name: "Home Invasion", Note: "first time"},
		{Name: "Regret #9", Note: "extended"},
	}})
	got, err := MatchShow(context.Background(), sh, &fake{answers: hiRegret()}, "GB")
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].Note != "first time / extended" {
		t.Errorf("got %+v, want one row with note %q", got, "first time / extended")
	}
}

// COMBINE-3: the combined track may be in only one entry's search.
func TestMatchShow_COMBINE3_EitherEntrysSearch(t *testing.T) {
	for _, in := range []string{"Home Invasion", "Regret #9"} {
		sh := show(setlist.SourceSet{Entries: songs("Home Invasion", "Regret #9")})
		f := &fake{answers: map[query][]matching.Candidate{{in, band}: {studio("hi", "Home Invasion / Regret #9", band)}}}
		got, err := MatchShow(context.Background(), sh, f, "GB")
		if err != nil {
			t.Fatal(err)
		}
		if len(got) != 1 || got[0].Track == nil || got[0].Track.ID != "hi" {
			t.Errorf("combined track only in %q's search: got %+v", in, got)
		}
	}
}

// COMBINE-1: runs never include a found entry (even live), a tape, a
// medley, or span a set, a skipped entry or a change of cover artist.
func TestMatchShow_COMBINE1_NotEligible(t *testing.T) {
	ab := studio("ab", "A / B", band)
	cases := []struct {
		name    string
		sets    []setlist.SourceSet
		answers map[query][]matching.Candidate
	}{
		{"found alone", []setlist.SourceSet{{Entries: songs("A", "B")}},
			map[query][]matching.Candidate{{"A", band}: {studio("a", "A", band), ab}, {"B", band}: {ab}}},
		{"both found alone only live", []setlist.SourceSet{{Entries: songs("A", "B")}},
			map[query][]matching.Candidate{{"A", band}: {live("a", "A", band), ab}, {"B", band}: {live("b", "B", band), ab}}},
		{"tape", []setlist.SourceSet{{Entries: []setlist.SourceEntry{{Name: "A", Tape: true}, {Name: "B"}}}},
			map[query][]matching.Candidate{{"A", band}: {ab}, {"B", band}: {ab}}},
		{"set boundary", []setlist.SourceSet{{Entries: songs("A")}, {Encore: 1, Entries: songs("B")}},
			map[query][]matching.Candidate{{"A", band}: {ab}, {"B", band}: {ab}}},
		{"skipped between", []setlist.SourceSet{{Entries: songs("A", "Drum Solo", "B")}},
			map[query][]matching.Candidate{{"A", band}: {ab}, {"B", band}: {ab}}},
		{"cover artist differs", []setlist.SourceSet{{Entries: []setlist.SourceEntry{{Name: "A", CoverArtist: "Diamond Head"}, {Name: "B"}}}},
			map[query][]matching.Candidate{{"A", band}: {ab}, {"B", band}: {ab}}},
		{"medley neighbour", []setlist.SourceSet{{Entries: songs("A", "Old Songs Medley", "B")}},
			map[query][]matching.Candidate{{"A", band}: {ab}, {"B", band}: {ab}}},
	}
	for _, c := range cases {
		got, err := MatchShow(context.Background(), show(c.sets...), &fake{answers: c.answers}, "GB")
		if err != nil {
			t.Fatal(err)
		}
		for _, r := range got {
			if r.Combined != nil {
				t.Errorf("%s: merged %+v", c.name, r)
			}
		}
	}
}

// COMBINE-1, COMBINE-4: a cover run uses the band pass, then the original
// artist's, giving cover_fallback.
func TestMatchShow_COMBINE4_CoverRun(t *testing.T) {
	sh := show(setlist.SourceSet{Entries: []setlist.SourceEntry{
		{Name: "The Hellion", CoverArtist: "Judas Priest"},
		{Name: "Electric Eye", CoverArtist: "Judas Priest"},
	}})
	he := studio("he", "The Hellion / Electric Eye", "Judas Priest")
	f := &fake{answers: map[query][]matching.Candidate{
		{"The Hellion", band}:            {he}, // wrong artist for the band pass
		{"Electric Eye", "Judas Priest"}: {he},
	}}
	got, err := MatchShow(context.Background(), sh, f, "GB")
	if err != nil {
		t.Fatal(err)
	}
	want := []EntryResult{{Position: 1, Name: "The Hellion / Electric Eye", OriginalArtist: "Judas Priest",
		Status: StatusCoverFallback, Combined: []string{"The Hellion", "Electric Eye"},
		Track: &Track{ID: "he", Title: "The Hellion / Electric Eye", Artists: []string{"Judas Priest"}, Album: "Album he"}}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got  %+v\nwant %+v", got, want)
	}
}

// COMBINE-4: a live-only combined track merges the run as live.
func TestMatchShow_COMBINE4_LiveOnly(t *testing.T) {
	sh := show(setlist.SourceSet{Entries: songs("A", "B")})
	f := &fake{answers: map[query][]matching.Candidate{{"A", band}: {live("ab-live", "A / B", band)}}}
	got, err := MatchShow(context.Background(), sh, f, "GB")
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].Status != StatusLive || !got[0].Live || got[0].Combined == nil {
		t.Errorf("got %+v, want one live merged row", got)
	}
}

// COMBINE-5: the longest run starting at an entry wins, and a run can start
// after a not-found entry that has none.
func TestMatchShow_COMBINE5_Runs(t *testing.T) {
	sh := show(setlist.SourceSet{Entries: songs("A", "B", "C", "D", "E")})
	f := &fake{answers: map[query][]matching.Candidate{
		{"A", band}: {studio("ab", "A / B", band), studio("abc", "A / B / C", band)},
		{"D", band}: {studio("de", "D / E", band)},
	}}
	got, err := MatchShow(context.Background(), sh, f, "GB")
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, r := range got {
		names = append(names, r.Name)
	}
	if want := []string{"A / B / C", "D / E"}; !reflect.DeepEqual(names, want) {
		t.Errorf("rows = %q, want %q", names, want)
	}

	sh = show(setlist.SourceSet{Entries: songs("A", "B", "C")})
	f = &fake{answers: map[query][]matching.Candidate{{"B", band}: {studio("bc", "B / C", band)}}}
	got, err = MatchShow(context.Background(), sh, f, "GB")
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0].Name != "A" || got[0].Status != StatusNotFound || got[1].Name != "B / C" || got[1].Position != 2 {
		t.Errorf("got %+v, want A not found then B / C as #2", got)
	}
}

// COMBINE-8, COMBINE-9: a merged row counts once and adds its track once.
func TestMatchShow_COMBINE8_COMBINE9_Counting(t *testing.T) {
	sh := show(setlist.SourceSet{Entries: songs("Home Invasion", "Regret #9", "Requiem")})
	got, err := MatchShow(context.Background(), sh, &fake{answers: hiRegret()}, "GB")
	if err != nil {
		t.Fatal(err)
	}
	if found, matchable := Tally(got); found != 2 || matchable != 2 {
		t.Errorf("Tally = %d, %d; want 2, 2", found, matchable)
	}
	if ids, want := TrackIDs(got), []string{"hi", "req"}; !reflect.DeepEqual(ids, want) {
		t.Errorf("TrackIDs = %v, want %v", ids, want)
	}
}

// ERR-1: a failed search still fails the whole match with runs present.
func TestMatchShow_COMBINE_SearchFails(t *testing.T) {
	boom := errors.New("boom")
	sh := show(setlist.SourceSet{Entries: songs("Home Invasion", "Regret #9")})
	f := &fake{answers: hiRegret(), hook: func(_ context.Context, q query) error {
		if q.track == "Regret #9" {
			return boom
		}
		return nil
	}}
	got, err := MatchShow(context.Background(), sh, f, "GB")
	if !errors.Is(err, boom) || got != nil {
		t.Errorf("got %+v, %v; want nil, boom", got, err)
	}
}
