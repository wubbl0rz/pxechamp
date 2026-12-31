//go:build slim

package server

import (
	"database/sql"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func testDB(t *testing.T) *sql.DB {
	t.Helper()
	db, err := openDB(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	return db
}

func TestSlimImages(t *testing.T) {
	entries, err := loadEntries("")
	if err != nil {
		t.Fatal(err)
	}
	var ids []string
	for _, e := range entries {
		if e.Windows {
			t.Errorf("%s is a Windows", e.ID)
		}
		ids = append(ids, e.ID)
	}
	slices.Sort(ids)
	if !slices.Equal(ids, kept) {
		t.Errorf("images: %v\nwant: %v", ids, kept)
	}
}

func TestSlimRefusesWindowsISO(t *testing.T) {
	info := isoInfo{Windows: &winInfo{Build: 26100}}
	info.withoutWindows()
	if info.Windows != nil || info.starts() || info.Problem == "" {
		t.Errorf("a Windows ISO can still start: %+v", info)
	}
}

func TestSlimHasNoShare(t *testing.T) {
	app := &webApp{share: newWinShare(t.TempDir())}
	app.syncShare() // would need a database
	if app.share.srv != nil {
		t.Error("the Windows share runs")
	}
}

func TestSlimExamples(t *testing.T) {
	p := &plugins{dir: t.TempDir(), upd: &updater{db: testDB(t)}}
	if err := p.addExamples(); err != nil {
		t.Fatal(err)
	}
	if list, _ := os.ReadDir(p.dir); len(list) > 0 {
		t.Errorf("copied into the data folder: %v", list)
	}
}
