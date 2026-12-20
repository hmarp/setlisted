package matching

import "strings"

// combinedSeparator separates the songs of a combined title (COMBINE-2).
const combinedSeparator = " / "

// CombinedParts returns the songs of a combined title, such as
// "Home Invasion / Regret #9" (COMBINE-2): the title's version suffixes
// are removed and its whitespace collapsed, and what's left is split on
// " / " and trimmed. A " / " inside a removed suffix ("Raining Blood - Live
// At The Lakeland Coliseum / 1991") isn't a separator. It returns nil when
// the title isn't combined.
func CombinedParts(title string) []string {
	core, _ := splitTitle(title)
	core = strings.Join(strings.Fields(core), " ")
	if !strings.Contains(core, combinedSeparator) {
		return nil
	}
	parts := strings.Split(core, combinedSeparator)
	for i, p := range parts {
		parts[i] = strings.TrimSpace(p)
	}
	return parts
}

// IsCombinedCandidate reports whether c is a combined track for a run of
// consecutive entries named names (COMBINE-2): one of its credited artists
// is the expected artist (MATCH-3), and its combined title has exactly
// len(names) parts, each equal to the matching name under Title (MATCH-4).
// A run has at least two entries. A part with a version suffix of its own
// ("A (Demo) / B") is rejected: Classify only reads the whole title's
// suffixes, so it couldn't exclude it (MATCH-5) or label it live (MATCH-6).
func IsCombinedCandidate(names []string, expectedArtist string, c Candidate) bool {
	if len(names) < 2 || !artistMatches(expectedArtist, c.Artists) {
		return false
	}
	parts := CombinedParts(c.Title)
	if len(parts) != len(names) {
		return false
	}
	for i, n := range names {
		if _, suffixes := splitTitle(parts[i]); len(suffixes) > 0 || !titleMatches(n, parts[i]) {
			return false
		}
	}
	return true
}

// ChooseCombined is Choose for a run of entries: it keeps the combined
// candidates for names (IsCombinedCandidate), then applies MATCH-5 to
// MATCH-8 as Choose does (COMBINE-4).
func ChooseCombined(names []string, expectedArtist string, candidates []Candidate) (c Candidate, isLive bool, ok bool) {
	return choose(func(cand Candidate) bool { return IsCombinedCandidate(names, expectedArtist, cand) }, candidates)
}

// ResolveCombined matches a run of entries named names against the
// candidates already fetched for them (COMBINE-3, COMBINE-4). pools[i] holds
// the candidates for artists[i]; the artists are tried in order, so the band
// before the original artist of a cover (MATCH-2), and a later pass gives a
// CoverFallback result. A missing pool counts as no candidates. It makes no
// searches.
func ResolveCombined(names []string, artists []string, pools [][]Candidate) Result {
	for i, artist := range artists {
		if i >= len(pools) {
			break
		}
		if c, live, ok := ChooseCombined(names, artist, pools[i]); ok {
			return Result{Found: true, Track: c, Artist: artist, CoverFallback: i > 0, Live: live}
		}
	}
	return Result{}
}
