# Split medleys into their songs (#22)

## Problem

A medley is shown as "Not found (medley)" and never searched (MVP ENT-3/ENT-4), so none of its songs reach the playlist. setlist.fm usually writes a medley as one entry whose name lists the songs joined by `" / "`. For example, Bring Me the Horizon's old-songs medley in the quality set (`3b97d8a4`, #10) is `The Comedown / (I Used to Make Out With) Medusa / Diamonds Aren't Forever / Re: They Have No Reflections`, with the note "Old Songs Medley". Those songs are often on Spotify and belong in the playlist.

Some `" / "` names are really one Spotify track (e.g. Steven Wilson's "Home Invasion / Regret #9"), so the whole name is tried first.

## Behaviour

Terms: a **splittable medley** is an entry whose name, after removing a medley prefix (MEDLEY-2), contains `" / "`. Its **parts** are the pieces between the `" / "` separators, trimmed. Other medleys (ENT-3: the word "medley" with no `" / "`, e.g. "Medley", "Old Songs Medley") are **unsplittable**.

- **MEDLEY-1: Classification.** An entry whose name contains `" / "` is classified per part. ENT-1 (skip) is applied to each part instead of to the whole name, and skip-like parts (empty, "solo", "… solo", "jam", "improvisation") are dropped. If every part is dropped, the entry is skipped as today (not shown, no number). Otherwise it's a splittable medley with the remaining parts, in order. Names without `" / "` are classified exactly as today (ENT-1, then ENT-3).
- **MEDLEY-2: Medley prefix.** A leading segment up to the first `":"` is removed before the whole-name search and before splitting, if it contains the word "medley" (as ENT-3 detects it). For example, `Medley: A / B` becomes `A / B` and `Old Songs Medley: A / B` becomes `A / B`. A colon segment without the word "medley" is kept: `Re: They Have No Reflections` is unchanged.
- **MEDLEY-3: Whole name first.** A splittable medley is first resolved as one song, using the prefix-stripped name and the usual rules (MATCH-1 to MATCH-9, including the cover fallback). If that finds a track, the entry is a **normal song row** (`found`, `live` or `cover_fallback`, with the track). It has no parts and counts as 1 matchable song.
- **MEDLEY-4: Then split.** If the whole name finds nothing, each part is resolved as its own song with the same rules. Parts inherit the entry's cover artist, so their expected artists are the band, then the original artist for a cover (MATCH-2). The note never affects matching (ENT-6). Each part gets its own status: `found`, `live`, `cover_fallback` or `not_found`.
- **MEDLEY-5: Preview row.** A split medley is **one numbered row** with its name as on setlist.fm, its note, a **"Medley"** label and, when setlist.fm marks it a tape, a "Tape" label. Each part is listed under it, in order, with its name, its status label(s) (as PREV-4 for a song row: Found / Live version / Cover → ‹artist› / Not found) and, when found, its track's title, artist(s) and album. Parts are listed even if none is found. Parts don't take row numbers, so numbering is unchanged.
- **MEDLEY-6: Counting.** Each part of a split medley counts as one matchable song, and each found part as one found song. A medley matched whole counts as one of each (MEDLEY-3). Dropped parts (MEDLEY-1) don't count. Unsplittable medleys still count as nothing. `matchable` therefore depends on the match results, not only on the classification.
- **MEDLEY-7: Playlist.** Found parts' tracks go into `trackIds` at the medley's place in setlist order, in part order. Duplicates are kept (ENT-7), including a part that is also played as a separate song. `summary.found` still equals `trackIds`' length.
- **MEDLEY-8: Unsplittable medleys** are unchanged: "Not found (medley)", not searched, not counted.

## Edge cases and errors

- `A / Drum Solo / B` gives a medley with parts A and B. `Battery / Drum Solo` gives a medley with one part, Battery (today it is skipped entirely). `Guitar Solo / Jam` is skipped, as today.
- A medley with a single remaining part is still a medley row with one part, after the whole-name attempt.
- `Medley: Battery` (prefix but no `" / "`) is unsplittable: "Not found (medley)", as today.
- Whitespace is collapsed before splitting (as `normalize.Name` does), so `A  /  B` splits. A `/` without spaces on both sides (e.g. `AC/DC`, `1/2`) is not a separator.
- A part that is itself the word "medley" (e.g. `Medley / A`) is dropped like a skip-like part.
- Search failures behave as today: any failed search fails the whole preview (ERR-1). A rate-limit wait applies per search. A typical medley costs 1 whole-name search plus 1 per part (plus cover fallbacks). That stays within ADR-005's call budget and the 50 s preview budget.
- A cover medley whose whole name fails under the band also tries the original artist (MATCH-2) before splitting. Each part then gets its own band-then-original passes.

## API changes

`GET /api/shows/{id}/preview` (`docs/api.md` must be updated in the same PR):

- New entry `status` value **`medley`**, for a split medley (MEDLEY-4). Such an entry has `track: null`, `live: false`, and `originalArtist` as for any entry (setlist.fm's cover artist or `null`).
- New field **`entries[].parts`**: for `status: "medley"`, an array of `{ "name", "status", "live", "originalArtist", "track" }` in part order. Part `status` is one of `found`, `live`, `cover_fallback`, `not_found`. `live`, `originalArtist` and `track` mean the same as on an entry. `parts` is `null` on every other entry.
- `not_found_medley` now means an **unsplittable** medley only.
- A medley matched whole (MEDLEY-3) is an ordinary `found` / `live` / `cover_fallback` entry with `parts: null`.
- `summary.matchable`: entries that aren't skipped or medleys, plus the parts of split medleys (MEDLEY-6). `summary.found` includes found parts.
- `trackIds` includes found parts' track IDs in place (MEDLEY-7).
- The status table gains a row: `medley`, `false`, "Medley", with its parts listed under the row.

`POST /api/playlists` is unchanged.

Example:

```json
{ "position": 10, "name": "The Comedown / (I Used to Make Out With) Medusa / Diamonds Aren't Forever / Re: They Have No Reflections",
  "note": "Old Songs Medley", "tape": false, "status": "medley", "live": false, "originalArtist": null, "track": null,
  "parts": [
    { "name": "The Comedown", "status": "found", "live": false, "originalArtist": null,
      "track": { "id": "…", "title": "The Comedown", "artists": ["Bring Me The Horizon"], "album": "Count Your Blessings" } },
    { "name": "Re: They Have No Reflections", "status": "not_found", "live": false, "originalArtist": null, "track": null }
  ] }
```

## UI changes

- `web/static/app.js` `entryRow`: handle `status: "medley"` by adding a "Medley" label to the row and rendering `parts` as a nested list under it. Each part shows its name, its status label(s) (same mapping as a song row: "Cover → ‹originalArtist›" only for `cover_fallback`, plus "Live version" when `live`) and its track details when found. Small CSS for the nested list, readable on a phone.
- `docs/manual-test-checklist.md` §5: replace "Not found (medley) for a medley" with checks for a split medley (a "Medley" row with parts, each with its own status and track) and an unsplittable one ("Not found (medley)"). Check that the playlist's track count equals "found".
- `README.md` line on labels: mention "Medley" with its songs listed.

## Out of scope

- Medleys setlist.fm records as **separate entries** (e.g. each marked "medley" in the note): they're already matched as songs.
- Guessing parts of unsplittable medleys (`Bohemian Rhapsody Medley`, `Old Songs Medley`).
- Splitting on other separators (`-`, `+`, `,`, `&`, "into").
- The reverse case, where setlist.fm lists two entries that Spotify has as one combined track (Steven Wilson `b4b714a` #1–2): it stays Not found.
- Per-part notes, tape flags or cover artists. setlist.fm doesn't provide them.
- Caching, extra Spotify result pages or any other matching-rule change.

## How to verify

**Unit tests** (named after the requirement IDs, ADR-006):

- `internal/setlist`: MEDLEY-1/2. Splitting, trimming, prefix removal (`Medley:`, `Old Songs Medley:`, not `Re:`), skip-like parts dropped, all-skipped → skipped, `Battery / Drum Solo` → one part, no split on `AC/DC`, unsplittable medleys unchanged. Update `TestEntry_ENT3_*` / `TestEntry_ENT1_*` cases that now behave differently.
- `internal/pipeline`: MEDLEY-3 (the whole name found → normal row, parts not searched), MEDLEY-4 (whole name not found → each part searched with inherited expected artists, statuses per part, cover fallback per part), MEDLEY-6/7 (counts and track order), MEDLEY-8, and error/cancellation behaviour unchanged with medleys present.
- `internal/httpapi`: the preview JSON for `medley` entries (`parts`, `null` elsewhere), `summary` and `trackIds`.

**Quality test:**

- Update `cmd/recordfixtures` to also record the whole-name search (prefix stripped) and each part's searches for splittable medleys (both artists for covers, as for songs), and to print a part count.
- The quality evaluator (`internal/quality/evaluate.go`) takes `matchable` from the results (MEDLEY-6), not `Show.Matchable()`. It compares each part's status and track, and applies the wrong-artist check to parts. `expected.json` gains a `parts` list for medley entries (`fixture.go`), and `-quality.draft` writes it.
- The owner re-records `3b97d8a4` locally (`go run -tags live ./cmd/recordfixtures 3b97d8a4`) and commits `setlist.json` and `searches.json`. The implementing session then drafts entry #10 of `expected.json` with its parts and checks every part by hand. The owner reviews and approves the change (CLAUDE.md quality rule). If re-recording changes any other entry's result, flag it to the owner rather than updating it silently.
- `TestMatchingQuality` passes, with the overall found / matchable still ≥ 90%.

**Manual:** the owner runs `docs/manual-test-checklist.md` (updated as above), on a phone and a laptop, with a show that has a `" / "` medley.

## Decisions

- **Nested parts under one row** (not flattened rows or sub-numbers): keeps setlist.fm's numbering and the medley's grouping.
- **Each part counts** in found/matchable: the summary counts songs, and "found" keeps equalling the playlist's track count.
- **Split only on `" / "`**: those names list their parts. Names that are only the word "medley" don't, and guessing would break MATCH-9's "no guesses".
- **Whole name first, then split**: it catches combined tracks like "Home Invasion / Regret #9", for one extra search per medley. A whole-name match is shown as a normal song row with no "Medley" label.
- **Parts inherit cover and tape**: setlist.fm's flags apply to the whole entry. "Tape" is shown once, on the medley row.
- **Skip-like parts are dropped**, consistent with ENT-1 for entries. Applying ENT-1 per part also changes `Battery / Drum Solo` from skipped to a medley with one part. Decided by Claude while writing the spec, following the owner's "drop odd parts" answer.
- **All parts not found**: the row still lists every part as Not found, so the user sees what was tried.
- **Medley prefix removal (MEDLEY-2)**: decided by Claude while writing the spec, so `Medley: A / B` isn't searched with the prefix.
- **API**: a new `medley` status with `parts`, not sibling entries. `not_found_medley` keeps its label for unsplittable medleys.
- **Fixtures**: the owner records live data (keys stay local). The implementing session drafts `expected.json`, and the owner approves it. No new fixture for now.
- **No ADR needed**: no new dependency or design change. It's a rule change within ADR-005, with the same call pattern (field-filtered searches per song, at most 4 in parallel).
- Open: none.
