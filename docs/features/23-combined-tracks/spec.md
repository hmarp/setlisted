# Match consecutive entries to one combined Spotify track (#23)

## Problem

Sometimes setlist.fm lists two or more consecutive songs as separate entries, but Spotify only has them as one combined track whose title joins them with `" / "`. For example, at Steven Wilson's show in the quality set (`b4b714a`), #1 "Home Invasion" and #2 "Regret #9" are only on Spotify as "Home Invasion / Regret #9" (on "Hand Cannot Erase"). Each entry is matched alone, so both are Not found and the show sits at 8 of 10.

Each entry's own search already returns the combined track. The recorded searches for "Home Invasion" and for "Regret #9" both contain "Home Invasion / Regret #9" (studio and live). So the rule can use the candidates the pipeline already has, with no extra Spotify calls.

## Behaviour

Terms: a **combined title** is a candidate's title that, after its version suffixes are removed (as `matching.Title` does) and whitespace is collapsed, contains `" / "`. Its **parts** are the pieces between the `" / "` separators, trimmed. A **run** is two or more entries that the preview would otherwise show as consecutive rows.

- **COMBINE-1: Eligible entries.** An entry can be in a run only if all of these hold:
  - it's a song (`setlist.KindSong`), so not a split or unsplittable medley;
  - it's not a tape;
  - it's Not found on its own, after the usual rules (MATCH-1 to MATCH-9, including the cover fallback).

  The entries of a run must also:
  - be adjacent in setlist.fm's list, so a skipped entry between them breaks the run;
  - be in the same set;
  - have the same `OriginalArtist`: all `""` (the band's own songs), or all the same covered artist.
- **COMBINE-2: Combined candidate.** A candidate matches a run of k entries (k ≥ 2) when:
  - its artists include the pass's expected artist (MATCH-3);
  - its combined title has exactly k parts;
  - each part equals the matching entry's name, in order, under `matching.Title` (MATCH-4).

  Version suffixes are removed from the whole title before splitting. So "Home Invasion / Regret #9 - Live" is a live version whose parts are "Home Invasion" and "Regret #9". It's not a title with a third part. A `" / "` inside a removed suffix ("Raining Blood - Live At The Lakeland Coliseum / 1991") is not a separator.
- **COMBINE-3: Candidate pool.** The candidates for a run are the search results the pipeline already fetched for the run's entries: the band pass first, entries in run order, duplicates (same track ID) removed. For a cover run, the original-artist pass results come next, also in run order. No new searches are made.
- **COMBINE-4: Choosing.** The usual rules pick among the matching candidates:
  - excluded versions are dropped (MATCH-5);
  - studio is preferred to live (MATCH-6);
  - album, then single/EP, then compilation (MATCH-7);
  - then the earliest release (MATCH-8), with remaining ties kept in pool order.

  Band-pass candidates are chosen from first. Only if none matches are the original-artist candidates of a cover run tried, which gives `cover_fallback` (MATCH-2). If nothing matches, nothing changes (MATCH-9).
- **COMBINE-5: Finding runs.** The preview rows are scanned in order. At each eligible entry, the longest run starting there that has a matching candidate is merged, and the scan resumes after it. If there's none, the scan moves to the next entry. An entry is in at most one run.
- **COMBINE-6: Preview row.** A run becomes **one row** in the place of its first entry, with:
  - **name:** the entries' setlist.fm names joined by `" / "`;
  - **note:** their non-empty notes joined by `" / "` (`null` if none);
  - **status:** `found`, `live` or `cover_fallback` as usual, with `live`, `originalArtist` (the run's shared cover artist or `null`) and `track`;
  - **label:** a **"Combined track"** label next to the status label(s).
- **COMBINE-7: Numbering.** Row numbers are 1…n over the rows actually shown, so the rows after a run are renumbered. For Steven Wilson the merged row is #1 and "Requiem for a Village" becomes #2.
- **COMBINE-8: Counting.** A merged row counts as **one** matchable song and **one** found song, like any found row. Steven Wilson goes from 8 of 10 to 9 of 9. `summary.found` still equals `trackIds`' length.
- **COMBINE-9: Playlist.** The combined track goes into `trackIds` once, at the run's place. Duplicates elsewhere are kept as usual (ENT-7).

## Edge cases and errors

- **One half found alone.** If either entry is found alone, no run includes it, and the other entry stays Not found. Example: "Home Invasion" has its own track, so only "Regret #9" could be combined. No combining with a found neighbour, because that would add the found song twice.
- **Judas Priest (`3343e88d`).** #17 "The Hellion" (a tape) and #18 "Electric Eye" are each found alone as studio tracks on "Screaming For Vengeance". Spotify also has a studio "The Hellion / Electric Eye" single (2013) and a live one (Houston 1986), but they stay two separate rows (COMBINE-1). #17 being a tape would also prevent it.
- **Halves found only live.** If the entries are each found alone only as live versions, they stay split as two `live` rows, even if a studio combined track exists. Entries found alone, with any Found status, are never combined.
- **Combined track only live.** If the entries are each Not found alone and the only matching combined track is live, the run is merged with that live track. The row shows "Live version" and "Combined track", as MATCH-6 allows a live version when there's no studio one.
- **Wrong order.** A combined title whose parts are in a different order than the entries (e.g. setlist.fm lists "Regret #9" before "Home Invasion") doesn't match.
- **Extra or missing songs.** A combined title with more parts than the run (e.g. "A / B / C" when only A and B were played) doesn't match: k must equal the number of parts. Neither does one with fewer parts.
- **Longest run wins (COMBINE-5).** For A, B, C all Not found, with both "A / B / C" and "A / B" on Spotify, A–C is one row. With only "B / C", A stays its own Not found row and B–C is merged.
- **Mixed entries.** A run never spans a tape, a medley, a skipped entry, a set boundary or a change of cover artist. A split medley matched whole (MEDLEY-3) is unaffected.
- **Searches and errors.** No new searches are made, so the rate limit, call budget (ADR-005) and error handling (ERR-1) are unchanged. Merging runs after every entry has been matched, only when matching succeeded.

## API changes

`GET /api/shows/{id}/preview` (`docs/api.md` must be updated in the same PR):

- New field **`entries[].combined`**: the setlist.fm names of the merged entries, in order, for a merged row (COMBINE-6), e.g. `["Home Invasion", "Regret #9"]`. It's `null` on every other entry. A merged row always has a Found status and a `track`, and `parts: null`.
- `entries[].position` is the row number over the rows shown, so merged rows shift the numbers after them (COMBINE-7). Document that it's the preview's row number, not setlist.fm's.
- `name` and `note` of a merged row are joined with `" / "` (COMBINE-6).
- `summary.matchable` / `summary.found`: a merged row counts once (COMBINE-8). `trackIds` holds its track once (COMBINE-9).
- The status table/labels text gains "Combined track", shown with the status label(s) when `combined` is not `null`. Add a short "How combined tracks are handled" paragraph next to the medley one.

Example:

```json
{ "position": 1, "name": "Home Invasion / Regret #9", "note": null, "tape": false, "status": "found", "live": false,
  "originalArtist": null, "combined": ["Home Invasion", "Regret #9"],
  "track": { "id": "1a6uHU6uqREaMMgkrKijLC", "title": "Home Invasion / Regret #9", "artists": ["Steven Wilson"], "album": "Hand Cannot Erase" },
  "parts": null }
```

`POST /api/playlists` is unchanged.

## UI changes

- `web/static/app.js` `entryRow`: when `e.combined` is not `null`, add a "Combined track" label after the status label(s). Nothing else changes: the name, note and track render as for any found row.
- `docs/manual-test-checklist.md` §5: add a check for a combined row. It shows one row with both names, Found and "Combined track", the rows after it numbered without a gap, and the playlist's track count equal to "found".
- `README.md`: mention the "Combined track" label where the labels are listed.

## Out of scope

- Searching the joined names (`"A / B"`) as a new search. It would catch combined tracks that neither half's search returns, but it costs extra calls and fixture re-recording. Revisit if a real show needs it.
- Combining with an entry that was found alone (see Edge cases).
- Separators other than `" / "` in Spotify titles (`" - "`, `"+"`, `"&"`, "into"). `" - "` is already a version-suffix separator.
- Runs including tapes, medleys or entries across sets.
- Changing any other matching rule.

## How to verify

**Unit tests** (named after the requirement IDs, ADR-006):

- `internal/matching` (or wherever the pure rule lives): COMBINE-2 and COMBINE-4.
  - Splitting after suffix removal: "A / B - Live" is live with 2 parts, and "A - Live At X / 1991" is not combined.
  - Exact part count and order.
  - Artist check, with exclusions and studio/live/album-type/date ranking.
  - Band-pass before original-artist pass.
- `internal/pipeline`:
  - COMBINE-1: a found neighbour, a tape, a medley, a set boundary, a skipped entry between, or a different cover artist means no merge.
  - COMBINE-1: two entries found alone only as live versions stay split even if a studio combined track exists.
  - COMBINE-4: a live-only combined track merges the run as `live`.
  - COMBINE-3: candidates from either entry's search are used, and no extra searches are made (count calls).
  - COMBINE-5: longest run, one run per entry.
  - COMBINE-6/7: merged name, joined notes, renumbering.
  - COMBINE-8/9: `Tally` and `TrackIDs`.
  - Error and cancellation behaviour is unchanged.
- `internal/httpapi`: the preview JSON's `combined` field (`null` elsewhere), positions, `summary` and `trackIds` with a merged row.

**Quality test:**

- No re-recording is needed: `b4b714a`'s searches already contain the combined track, and `cmd/recordfixtures` is unchanged.
- `internal/quality`: `expected.json` entries gain an optional `combined` list (`fixture.go`). The evaluator compares it with the pipeline's, and `-quality.draft` writes it.
- The implementing session drafts `testdata/quality/b4b714a/expected.json`:
  - #1 becomes "Home Invasion / Regret #9", `found`, track `1a6uHU6uqREaMMgkrKijLC` (the "Hand Cannot Erase" studio album track; it ties with the Super Deluxe one and comes first), with `combined: ["Home Invasion", "Regret #9"]`;
  - the old #2 row is gone, and #3–#10 become #2–#9;
  - the comments are updated.

  The owner reviews and approves the change (CLAUDE.md quality rule). If any other fixture's result changes, flag it to the owner rather than updating it silently. None is expected: "The Hellion / Electric Eye" in `3343e88d` must stay as two found rows.
- `TestMatchingQuality` passes, and the overall found / matchable stays ≥ 90% (it rises).

**Manual:** the owner runs `docs/manual-test-checklist.md` (updated as above), on a phone and a laptop, with Steven Wilson's show `b4b714a` (or another with a combined track).

## Decisions

- **Reuse each entry's search results** rather than searching joined names. The real case's own searches already return the combined track, so it costs no extra Spotify calls, keeps ADR-005's call budget and needs no fixture re-recording.
- **One merged row** (the owner's choice) rather than keeping the second entry as an "in the track above" row. The row is named with the setlist.fm names joined by `" / "`.
- **Renumber the rows after a run** (the owner's choice): the merged row takes the first entry's number and the next row follows on, with no gap.
- **A run counts once** in found/matchable, like a medley matched whole. This keeps "found" equal to the playlist's track count.
- **Conditions (the owner's choice):** every entry is Not found alone, in the same set, with the same cover status, and none is a tape.
- **Separate tracks beat a combined one (the owner's choice).** Entries found alone, even only as live versions, stay split. A studio combined track doesn't replace them.
- **A live-only combined track is used (the owner's choice)** when the entries are Not found alone, consistent with MATCH-6.
- **Notes are joined** with `" / "` (the owner's choice), so nothing is hidden.
- **Decided by Claude while writing the spec:**
  - the "Combined track" label;
  - the `combined` field as a list of names (it mirrors `parts` and spares the UI from re-splitting the name);
  - a skipped entry between two entries breaks a run;
  - the longest run wins;
  - the candidate pool order and the band pass before the original-artist pass.
- **No ADR needed:** no new dependency, service or call pattern. It's a matching-rule change within ADR-005, applied after the existing searches.
- Open: none.
