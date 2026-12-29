package migrator

import (
	"context"
	"database/sql"
	"fmt"
	"net/url"
	"os"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	_ "github.com/jackc/pgx/v5/stdlib"
)

// newDB cria um banco descartável no servidor de TEST_DATABASE_URL.
func newDB(t *testing.T) *sql.DB {
	t.Helper()
	adminURL := os.Getenv("TEST_DATABASE_URL")
	if adminURL == "" {
		t.Skip("TEST_DATABASE_URL not set")
	}
	admin, err := sql.Open("pgx", adminURL)
	if err != nil {
		t.Fatal(err)
	}
	name := fmt.Sprintf("migrator_test_%d", time.Now().UnixNano())
	exec(t, admin, "CREATE DATABASE "+name)

	u, err := url.Parse(adminURL)
	if err != nil {
		t.Fatal(err)
	}
	u.Path = "/" + name
	db, err := sql.Open("pgx", u.String())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		db.Close()
		if _, err := admin.Exec("DROP DATABASE " + name + " WITH (FORCE)"); err != nil {
			t.Error(err)
		}
		admin.Close()
	})
	return db
}

func exec(t *testing.T, db *sql.DB, query string) {
	t.Helper()
	if _, err := db.Exec(query); err != nil {
		t.Fatal(err)
	}
}

func count(t *testing.T, db *sql.DB, query string) int {
	t.Helper()
	var n int
	if err := db.QueryRow(query).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func legacyDB(t *testing.T, version int, dirty bool) *sql.DB {
	t.Helper()
	db := newDB(t)
	exec(t, db, "CREATE TABLE schema_migrations (version bigint PRIMARY KEY, dirty boolean NOT NULL)")
	exec(t, db, fmt.Sprintf("INSERT INTO schema_migrations VALUES (%d, %t)", version, dirty))
	return db
}

func createTable(name string) *fstest.MapFile {
	return &fstest.MapFile{Data: []byte("-- +goose Up\nCREATE TABLE " + name + " (id int);\n\n-- +goose Down\nDROP TABLE " + name + ";\n")}
}

func TestUpAppliesAllProjectMigrationsFromScratch(t *testing.T) {
	db := newDB(t)
	migrations := os.DirFS("../../../migrations")

	results, err := Up(context.Background(), db, migrations)
	if err != nil {
		t.Fatal(err)
	}
	if len(results) == 0 {
		t.Fatal("expected migrations to be applied")
	}

	results, err = Up(context.Background(), db, migrations)
	if err != nil {
		t.Fatal(err)
	}
	if len(results) != 0 {
		t.Fatalf("second run applied %d migrations, want 0", len(results))
	}
}

func TestUpImportsLegacyHistoryAndRunsLateMigrations(t *testing.T) {
	db := legacyDB(t, 78, false)
	migrations := fstest.MapFS{
		"000075_old.sql":           createTable("old_75"),
		"000076_late.sql":          createTable("late_76"),
		"000078_old.sql":           createTable("old_78"),
		"20270102000000_newer.sql": createTable("newer"),
	}

	results, err := Up(context.Background(), db, migrations)
	if err != nil {
		t.Fatal(err)
	}
	if len(results) != 2 {
		t.Fatalf("applied %d migrations, want 2 (76 and the new one)", len(results))
	}
	if n := count(t, db, "SELECT count(*) FROM pg_tables WHERE tablename IN ('old_75', 'old_78')"); n != 0 {
		t.Fatal("migrations already applied by golang-migrate ran again")
	}
	if n := count(t, db, "SELECT count(*) FROM schema_migrations WHERE version = 78"); n != 1 {
		t.Fatal("schema_migrations should be left untouched")
	}

	// Outra branch, com timestamp menor, é mergeada depois
	migrations["20270101000000_older.sql"] = createTable("older")
	results, err = Up(context.Background(), db, migrations)
	if err != nil {
		t.Fatal(err)
	}
	if len(results) != 1 {
		t.Fatalf("applied %d migrations, want 1", len(results))
	}
}

func TestUpBaselinesOnlyUpToTheLegacyVersion(t *testing.T) {
	db := legacyDB(t, 75, false)

	results, err := Up(context.Background(), db, fstest.MapFS{
		"000075_old.sql":     createTable("old_75"),
		"000077_pending.sql": createTable("pending_77"),
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(results) != 1 {
		t.Fatalf("applied %d migrations, want 1", len(results))
	}
}

func TestUpRefusesUnsafeLegacyState(t *testing.T) {
	tests := map[string]struct {
		version int
		dirty   bool
		want    string
	}{
		"dirty":                 {78, true, "dirty"},
		"unmerged branch ahead": {79, false, "unmerged branch"},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			db := legacyDB(t, tt.version, tt.dirty)
			_, err := Up(context.Background(), db, fstest.MapFS{"000078_old.sql": createTable("old_78")})
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("got error %v, want it to mention %q", err, tt.want)
			}
			if n := count(t, db, "SELECT count(*) FROM pg_tables WHERE tablename = 'goose_db_version'"); n != 0 {
				t.Fatal("goose_db_version should not be created")
			}
		})
	}
}
