package applenotes

import (
	"fmt"
	"log/slog"

	"github.com/73ai/openbotkit/internal/obkmacos"
	"github.com/73ai/openbotkit/store"
)

func Sync(db *store.DB, opts SyncOptions) (*SyncResult, error) {
	if err := Migrate(db); err != nil {
		return nil, fmt.Errorf("migrate schema: %w", err)
	}

	notes, folders, noteToFolder, err := FetchIndex()
	if err != nil {
		return nil, fmt.Errorf("fetch notes: %w", err)
	}
	return saveChanged(db, opts, notes, folders, noteToFolder, obkmacos.FetchNoteBodies)
}

func saveChanged(db *store.DB, opts SyncOptions, notes []Note, folders []Folder, noteToFolder map[string]Folder,
	fetchBodies func([]string) (map[string]string, error)) (*SyncResult, error) {
	savedFolders, err := folderIndex(db)
	if err != nil {
		return nil, err
	}
	for i := range folders {
		if savedFolders[folders[i].AppleID] == folders[i] {
			continue
		}
		if err := SaveFolder(db, &folders[i]); err != nil {
			slog.Error("applenotes: save folder", "folder", folders[i].Name, "error", err)
		}
	}

	savedNotes, err := noteIndex(db)
	if err != nil {
		return nil, err
	}
	result := &SyncResult{}
	var changed []Note
	var needBody []string
	for _, n := range notes {
		if f, ok := noteToFolder[n.AppleID]; ok {
			n.Folder, n.FolderID, n.Account = f.Name, f.AppleID, f.Account
		}
		if saved, ok := savedNotes[n.AppleID]; ok && !opts.Full && sameIndex(saved, n) {
			result.Skipped++
			continue
		}
		changed = append(changed, n)
		if !n.PasswordProtected {
			needBody = append(needBody, n.AppleID)
		}
	}
	if len(changed) == 0 {
		return result, nil
	}

	bodies, err := fetchBodies(needBody)
	if err != nil {
		return nil, fmt.Errorf("fetch note bodies: %w", err)
	}
	for i := range changed {
		n := &changed[i]
		body, ok := bodies[n.AppleID]
		if !ok && !n.PasswordProtected {
			slog.Error("applenotes: note body missing", "title", n.Title)
			result.Errors++
			continue
		}
		n.Body = body
		if err := SaveNote(db, n); err != nil {
			slog.Error("applenotes: save note", "title", n.Title, "error", err)
			result.Errors++
			continue
		}
		result.Synced++
	}
	return result, nil
}

func sameIndex(a, b Note) bool {
	return a.ModifiedAt.Equal(b.ModifiedAt) && a.Title == b.Title && a.FolderID == b.FolderID &&
		a.Folder == b.Folder && a.Account == b.Account && a.PasswordProtected == b.PasswordProtected
}
