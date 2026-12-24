package store

import (
	"strings"
	"testing"
	"testing/fstest"
)

func files(names ...string) fstest.MapFS {
	fsys := fstest.MapFS{}
	for _, n := range names {
		fsys["migrations/"+n] = &fstest.MapFile{Data: []byte("select 1; -- " + n)}
	}
	return fsys
}

func TestLoadMigrationsRejectsBadSets(t *testing.T) {
	for name, fsys := range map[string]fstest.MapFS{
		"gap":              files("0001_a.sql", "0003_c.sql"),
		"does not start 1": files("0002_b.sql"),
		"duplicate number": files("0001_a.sql", "0001_b.sql"),
		"bad name":         files("0001_a.sql", "2_b.sql"),
		"other file":       files("0001_a.sql", "README.md"),
	} {
		if _, err := loadMigrations(fsys); err == nil {
			t.Errorf("%s: no error", name)
		}
	}
}

func TestEmbeddedMigrationsLoad(t *testing.T) {
	all, err := loadMigrations(embeddedMigrations)
	if err != nil {
		t.Fatal(err)
	}
	if len(all) == 0 {
		t.Fatal("no migrations are embedded")
	}
	for _, m := range all {
		if strings.Contains(m.sql, "\r") {
			t.Errorf("migration %04d_%s has CR line endings, so its checksum depends on the platform", m.version, m.name)
		}
	}
}

func TestPendingMigrations(t *testing.T) {
	all, err := loadMigrations(files("0001_a.sql", "0002_b.sql"))
	if err != nil {
		t.Fatal(err)
	}
	row := func(i int) appliedMigration {
		return appliedMigration{all[i].version, all[i].name, all[i].checksum}
	}
	edited, renamed := row(0), row(0)
	edited.checksum = strings.Repeat("0", 64)
	renamed.name = "other"

	tests := []struct {
		name    string
		applied []appliedMigration
		pending int
		wantErr string
	}{
		{"fresh database", nil, 2, ""},
		{"one behind", []appliedMigration{row(0)}, 1, ""},
		{"current", []appliedMigration{row(0), row(1)}, 0, ""},
		{"edited", []appliedMigration{edited}, 0, "changed after it was applied"},
		{"renamed", []appliedMigration{renamed}, 0, "is expected"},
		{"hole", []appliedMigration{row(1)}, 0, "is expected"},
		{"newer database", []appliedMigration{row(0), row(1), {3, "c", "x"}}, 0, "does not know"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			pending, err := pendingMigrations(all, tt.applied)
			if tt.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
					t.Fatalf("err = %v, want %q", err, tt.wantErr)
				}
				return
			}
			if err != nil || len(pending) != tt.pending {
				t.Errorf("pending = %d, err = %v; want %d", len(pending), err, tt.pending)
			}
		})
	}
}
