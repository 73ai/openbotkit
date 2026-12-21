package applenotes

import (
	"slices"
	"testing"
	"time"
)

func TestSaveChangedFetchesOnlyBodiesThatChanged(t *testing.T) {
	db := openTestDB(t)
	at := time.Date(2026, 12, 20, 9, 30, 0, 0, time.UTC)
	work := Folder{AppleID: "f1", Name: "Work", Account: "iCloud"}
	home := Folder{AppleID: "f2", Name: "Home", Account: "iCloud"}
	folders := []Folder{work, home}
	inFolder := map[string]Folder{"n1": work, "n2": work, "locked": work}
	notes := []Note{
		{AppleID: "n1", Title: "Standup", CreatedAt: at, ModifiedAt: at},
		{AppleID: "n2", Title: "Rent", CreatedAt: at, ModifiedAt: at},
		{AppleID: "locked", Title: "Bank", PasswordProtected: true, CreatedAt: at, ModifiedAt: at},
	}
	inNotes := map[string]string{"n1": "ship the fix", "n2": "due on the 5th"}
	var asked []string
	sync := func() *SyncResult {
		t.Helper()
		asked = nil
		result, err := saveChanged(db, SyncOptions{}, notes, folders, inFolder, func(ids []string) (map[string]string, error) {
			asked = ids
			bodies := map[string]string{}
			for _, id := range ids {
				if body, ok := inNotes[id]; ok {
					bodies[id] = body
				}
			}
			return bodies, nil
		})
		if err != nil {
			t.Fatal(err)
		}
		return result
	}

	if r := sync(); r.Synced != 3 || !slices.Equal(asked, []string{"n1", "n2"}) {
		t.Fatalf("first sync: %+v, asked for %v", r, asked)
	}
	if r := sync(); r.Synced != 0 || r.Skipped != 3 || asked != nil {
		t.Fatalf("unchanged sync: %+v, asked for %v", r, asked)
	}

	notes[0].ModifiedAt = at.Add(time.Minute)
	inNotes["n1"] = "shipped"
	inFolder["n2"] = home
	if r := sync(); r.Synced != 2 || r.Skipped != 1 || !slices.Equal(asked, []string{"n1", "n2"}) {
		t.Fatalf("after an edit and a move: %+v, asked for %v", r, asked)
	}
	edited, _ := GetNote(db, "n1")
	moved, _ := GetNote(db, "n2")
	if edited.Body != "shipped" || moved.Folder != "Home" || moved.Body != "due on the 5th" {
		t.Fatalf("saved %+v and %+v", edited, moved)
	}

	notes[0].ModifiedAt = at.Add(2 * time.Minute)
	delete(inNotes, "n1")
	if r := sync(); r.Errors != 1 || r.Synced != 0 {
		t.Fatalf("body missing: %+v", r)
	}
	if kept, _ := GetNote(db, "n1"); kept.Body != "shipped" {
		t.Fatalf("a failed read replaced the body with %q", kept.Body)
	}
	inNotes["n1"] = "shipped again"
	if r := sync(); r.Synced != 1 {
		t.Fatalf("retry after a failed read: %+v", r)
	}
}
