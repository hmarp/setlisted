//go:build live

package main

import (
	"reflect"
	"testing"

	"github.com/hmarp/setlisted/internal/setlist"
)

func TestSetlistID(t *testing.T) {
	ok := map[string]string{
		"63ab5e1f": "63ab5e1f",
		"https://www.setlist.fm/setlist/metallica/2024/olympiastadion-munich-germany-13a9e2e3.html": "13a9e2e3",
		"https://www.setlist.fm/setlist/iron-maiden/2025/o2-arena-london-england-5bb4d7f8.html?x=1": "5bb4d7f8",
	}
	for in, want := range ok {
		if got, err := setlistID(in); err != nil || got != want {
			t.Errorf("setlistID(%q) = %q, %v; want %q", in, got, err, want)
		}
	}
	// An artist's page isn't a setlist, though its name ends in an ID too.
	for _, in := range []string{"", "not an id", "https://example.com/setlist/x-13a9e2e3.html", "https://www.setlist.fm/setlists/metallica-3bd6bc5c.html"} {
		if got, err := setlistID(in); err == nil {
			t.Errorf("setlistID(%q) = %q, want an error", in, got)
		}
	}
}

func TestSearchPlan_MEDLEY3_MEDLEY4(t *testing.T) {
	show := setlist.Build(setlist.Header{Band: "BMTH"}, []setlist.SourceSet{{Entries: []setlist.SourceEntry{
		{Name: "Shadow Moses"},
		{Name: "Drum Solo"},
		{Name: "Old Songs Medley"},
		{Name: "Medley: Pray for Plagues / Shadow Moses"},
		{Name: "Happy Song", CoverArtist: "Someone"},
		{Name: "A / B", CoverArtist: "Someone"},
		{Name: "Shadow Moses"},
	}}})
	want := []searchKey{
		{"Shadow Moses", "BMTH"},
		{"Pray for Plagues / Shadow Moses", "BMTH"},
		{"Pray for Plagues", "BMTH"},
		{"Happy Song", "BMTH"}, {"Happy Song", "Someone"},
		{"A / B", "BMTH"}, {"A / B", "Someone"},
		{"A", "BMTH"}, {"A", "Someone"},
		{"B", "BMTH"}, {"B", "Someone"},
	}
	if got := searchPlan(show); !reflect.DeepEqual(got, want) {
		t.Errorf("searchPlan =\n%v\nwant\n%v", got, want)
	}
}
