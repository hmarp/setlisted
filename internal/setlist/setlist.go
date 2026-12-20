// Package setlist holds the app's own model of a show's setlist and the
// entry classification rules of spec §5.1–5.3 (ENT-1 to ENT-7), plus the
// expected artists that matching uses (MATCH-1, MATCH-2).
//
// It's pure code with no I/O (ADR-005) and doesn't depend on setlist.fm's
// JSON: setlistfm.Setlist.Show converts a fetched setlist into a Show.
package setlist

import (
	"slices"
	"strconv"
	"strings"
	"unicode"

	"github.com/hmarp/setlisted/internal/normalize"
)

// Kind is how an entry is handled (spec §5).
type Kind string

const (
	// KindSkipped entries (ENT-1) are left out of the preview and the
	// playlist (ENT-2).
	KindSkipped Kind = "skipped"
	// KindMedley entries (ENT-3) are medleys that don't name their songs
	// (no " / "). They're shown as "Not found (medley)" and never matched
	// (ENT-4, MEDLEY-8).
	KindMedley Kind = "medley"
	// KindSplitMedley entries list their songs joined by " / " (MEDLEY-1).
	// They're matched whole first, then song by song (MEDLEY-3, MEDLEY-4).
	KindSplitMedley Kind = "split_medley"
	// KindSong entries are matched (ENT-5): songs, tapes and covers.
	KindSong Kind = "song"
)

// Header is a show's details, as the preview's header shows them (PREV-2).
type Header struct {
	// ID is setlist.fm's setlist ID.
	ID string
	// Band is the performing artist's name.
	Band string
	// Date is the show date as DD Mon YYYY (e.g. "14 Mar 2026").
	Date  string
	Venue string
	City  string
	// Tour is the tour name, or "" when the show has none.
	Tour string
	// URL is the show's page on setlist.fm.
	URL string
}

// Show is a show with its classified entries.
type Show struct {
	Header
	// Sets are in setlist order. Each holds all its entries, skipped ones
	// included, so a set can have no visible entries.
	Sets []Set
}

// Set is one set of a show.
type Set struct {
	// Heading is "" for the first (main) set. Later sets use setlist.fm's
	// set name, else "Encore N" from the encore number, else "Set N" from
	// the set's 1-based position in the show (PREV-3).
	Heading string
	Entries []Entry
}

// Entry is one classified setlist entry.
type Entry struct {
	// Position is the entry's number in the preview: 1…n across the whole
	// show, in setlist order, counting only entries that aren't skipped.
	// It's 0 for skipped entries, which aren't shown (ENT-2, PREV-3).
	Position int
	// Name is the entry's name as on setlist.fm.
	Name string
	// Note is setlist.fm's note on the entry. It's shown but never affects
	// matching (ENT-6).
	Note   string
	IsTape bool
	// OriginalArtist is the artist setlist.fm credits the song to when it's
	// a cover, else "".
	OriginalArtist string
	Kind           Kind
	// ExpectedArtists are the artists to match against, in order: [band]
	// for a song or an unattributed tape (MATCH-1), [band, original artist]
	// for a cover (MATCH-2). A split medley's whole name and parts use them
	// too (MEDLEY-4). Empty for skipped entries and unsplittable medleys.
	ExpectedArtists []string
	// MatchName is, for a split medley, its name with whitespace collapsed
	// and any medley prefix removed (MEDLEY-2): the name matched whole
	// (MEDLEY-3). "" for other kinds.
	MatchName string
	// Parts are a split medley's songs, in order, with skip-like parts
	// dropped (MEDLEY-1). Never empty for a split medley; nil otherwise.
	Parts []string
}

// IsCover reports whether setlist.fm credits the entry to another artist.
func (e Entry) IsCover() bool { return e.OriginalArtist != "" }

// SourceSet is one set as setlist.fm records it, the input to Build.
type SourceSet struct {
	Name string
	// Encore is the encore number (1, 2, …), or 0 for a set that isn't an
	// encore.
	Encore  int
	Entries []SourceEntry
}

// SourceEntry is one entry as setlist.fm records it, the input to Build.
type SourceEntry struct {
	Name string
	Note string
	Tape bool
	// CoverArtist is the name of the original artist setlist.fm gives, or ""
	// when it gives none.
	CoverArtist string
}

// Build classifies every entry of a show and numbers the visible ones.
// Order and duplicates are kept (ENT-7).
func Build(h Header, sets []SourceSet) Show {
	show := Show{Header: h, Sets: make([]Set, 0, len(sets))}
	pos := 0
	for i, src := range sets {
		set := Set{Heading: heading(i, src), Entries: make([]Entry, 0, len(src.Entries))}
		for _, se := range src.Entries {
			e := classifyEntry(h.Band, se)
			if e.Kind != KindSkipped {
				pos++
				e.Position = pos
			}
			set.Entries = append(set.Entries, e)
		}
		show.Sets = append(show.Sets, set)
	}
	return show
}

// heading is the heading of the set at index i (0-based) of a show.
func heading(i int, s SourceSet) string {
	switch {
	case i == 0:
		return ""
	case strings.TrimSpace(s.Name) != "":
		return strings.TrimSpace(s.Name)
	case s.Encore > 0:
		return "Encore " + strconv.Itoa(s.Encore)
	default:
		return "Set " + strconv.Itoa(i+1)
	}
}

func classifyEntry(band string, se SourceEntry) Entry {
	e := Entry{
		Name:   se.Name,
		Note:   se.Note,
		IsTape: se.Tape,
	}
	e.Kind, e.MatchName, e.Parts = classify(se.Name)
	original := strings.TrimSpace(se.CoverArtist)
	if original != "" && normalize.Name(original) != normalize.Name(band) {
		e.OriginalArtist = original
	}
	if e.Kind == KindSong || e.Kind == KindSplitMedley {
		e.ExpectedArtists = []string{band}
		if e.IsCover() {
			e.ExpectedArtists = append(e.ExpectedArtists, e.OriginalArtist)
		}
	}
	return e
}

// Classify gives the kind of an entry from its name. A name with " / " is
// split, and ENT-1 is applied to each part (MEDLEY-1); any other name gets
// spec §5.1, then §5.2, then §5.3. Notes, tapes and covers don't affect the
// kind (ENT-5, ENT-6).
func Classify(name string) Kind {
	k, _, _ := classify(name)
	return k
}

// classify is Classify, plus a split medley's MatchName and Parts.
func classify(name string) (k Kind, whole string, parts []string) {
	if whole, parts, ok := split(name); ok {
		if len(parts) == 0 {
			return KindSkipped, "", nil // every part is skip-like
		}
		return KindSplitMedley, whole, parts
	}
	n := normalize.Name(name)
	switch {
	case isSkipped(n):
		return KindSkipped, "", nil
	case isMedley(n):
		return KindMedley, "", nil
	default:
		return KindSong, "", nil
	}
}

// split applies MEDLEY-1 and MEDLEY-2. ok is false when name, with its
// whitespace collapsed, has no " / ". Otherwise whole is that name without
// a leading medley prefix (a segment up to the first ":", with no "/"
// separator, that has the word "medley"), and parts are its pieces between
// "/" separators, trimmed, without the skip-like ones (ENT-1) or a bare
// "medley". A "/" inside a word (AC/DC) isn't a separator.
func split(name string) (whole string, parts []string, ok bool) {
	whole = strings.Join(strings.Fields(name), " ")
	if !strings.Contains(whole, " / ") {
		return "", nil, false
	}
	if i := strings.Index(whole, ":"); i >= 0 {
		prefix := whole[:i]
		if !slices.Contains(strings.Fields(prefix), "/") && hasMedleyWord(normalize.Name(prefix)) {
			whole = strings.TrimSpace(whole[i+1:])
		}
	}
	var cur []string
	flush := func() {
		p := strings.Join(cur, " ")
		cur = nil
		if n := normalize.Name(p); !isSkipped(n) && n != "medley" {
			parts = append(parts, p)
		}
	}
	for _, w := range strings.Fields(whole) {
		if w == "/" {
			flush()
			continue
		}
		cur = append(cur, w)
	}
	flush()
	return whole, parts, true
}

// isSkipped applies ENT-1 to a normalised name: no name, or a whole name
// that is "solo", "… solo", "jam" or "improvisation".
func isSkipped(n string) bool {
	switch n {
	case "", "solo", "jam", "improvisation":
		return true
	}
	return strings.HasSuffix(n, " solo")
}

// isMedley applies ENT-3 to a normalised name: it contains the word
// "medley", or " / " between song names.
func isMedley(n string) bool {
	return strings.Contains(n, " / ") || hasMedleyWord(n)
}

// hasMedleyWord reports whether a normalised name has the word "medley".
func hasMedleyWord(n string) bool {
	words := strings.FieldsFunc(n, func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r)
	})
	for _, w := range words {
		if w == "medley" {
			return true
		}
	}
	return false
}

// Entries returns every entry of the show in setlist order, skipped ones
// included.
func (s Show) Entries() []Entry {
	var all []Entry
	for _, set := range s.Sets {
		all = append(all, set.Entries...)
	}
	return all
}
