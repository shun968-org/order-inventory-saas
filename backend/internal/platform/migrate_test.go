package platform

import (
	"context"
	"errors"
	"io/fs"
	"strings"
	"testing"
)

// expectedMigrationVersions は、埋め込まれたマイグレーションのバージョンをファイル名順に返す。
func expectedMigrationVersions(t *testing.T) []string {
	t.Helper()
	entries, err := fs.ReadDir(migrationFiles, "migrations")
	if err != nil {
		t.Fatalf("マイグレーションを読めない: %v", err)
	}
	var versions []string
	for _, entry := range entries {
		name := entry.Name()
		if entry.IsDir() || !strings.HasSuffix(name, ".sql") {
			continue
		}
		versions = append(versions, strings.TrimSuffix(name, ".sql"))
	}
	return versions
}

// fakeMigrationDB は MigrationDB のフェイク。適用したバージョンを記録する。
type fakeMigrationDB struct {
	applied      map[string]bool
	calls        []string
	bodies       map[string]string
	ensureErr    error
	appliedErr   error
	applyErr     error
	ensureCalls  int
	appliedCalls int
}

func newFakeMigrationDB() *fakeMigrationDB {
	return &fakeMigrationDB{
		applied: map[string]bool{},
		bodies:  map[string]string{},
	}
}

func (f *fakeMigrationDB) EnsureSchemaMigrations(_ context.Context) error {
	f.ensureCalls++
	return f.ensureErr
}

func (f *fakeMigrationDB) AppliedVersions(_ context.Context) (map[string]bool, error) {
	f.appliedCalls++
	if f.appliedErr != nil {
		return nil, f.appliedErr
	}
	out := map[string]bool{}
	for k, v := range f.applied {
		out[k] = v
	}
	return out, nil
}

func (f *fakeMigrationDB) ApplyMigration(_ context.Context, version, sql string) error {
	f.calls = append(f.calls, version)
	if f.applyErr != nil {
		return f.applyErr
	}
	f.applied[version] = true
	f.bodies[version] = sql
	return nil
}

func TestApplyMigrationsRecordsAndSkipsApplied(t *testing.T) {
	// Arrange
	ctx := context.Background()
	db := newFakeMigrationDB()

	// Act: 1 回目は未適用のマイグレーションを適用する。
	if err := ApplyMigrations(ctx, db); err != nil {
		t.Fatalf("1 回目のマイグレーション適用に失敗した: %v", err)
	}
	firstCalls := append([]string(nil), db.calls...)

	// Assert: 埋め込まれたマイグレーションがファイル名順に 1 回ずつ適用され、記録される。
	wantVersions := expectedMigrationVersions(t)
	if len(wantVersions) == 0 {
		t.Fatal("マイグレーションが 1 件以上あるはず")
	}
	if strings.Join(firstCalls, ",") != strings.Join(wantVersions, ",") {
		t.Fatalf("マイグレーションがファイル名順に適用されるはず: want=%v got=%v", wantVersions, firstCalls)
	}
	for _, version := range wantVersions {
		if !db.applied[version] {
			t.Fatalf("適用済みのバージョン %s が記録されるはず", version)
		}
	}
	body := db.bodies["0001_initial"]
	for _, want := range []string{"CREATE TABLE tenants", "CREATE TABLE users", "CREATE TABLE audit_logs"} {
		if !strings.Contains(body, want) {
			t.Fatalf("0001_initial.sql に %q が含まれるはず", want)
		}
	}
	if db.ensureCalls != 1 {
		t.Fatalf("schema_migrations の用意は 1 回のはず: got %d", db.ensureCalls)
	}

	// Act: 2 回目(再起動を想定)は適用済みなので何も適用しない。
	if err := ApplyMigrations(ctx, db); err != nil {
		t.Fatalf("2 回目のマイグレーション適用に失敗した: %v", err)
	}

	// Assert: 二重に適用しない。
	if len(db.calls) != len(wantVersions) {
		t.Fatalf("適用済みのマイグレーションは二重に適用しないはず: got %v", db.calls)
	}
}

func TestApplyMigrationsErrors(t *testing.T) {
	boom := errors.New("テスト用のエラー")

	cases := []struct {
		name    string
		db      *fakeMigrationDB
		wantErr string
	}{
		{
			name:    "schema_migrations の用意に失敗する",
			db:      func() *fakeMigrationDB { d := newFakeMigrationDB(); d.ensureErr = boom; return d }(),
			wantErr: "schema_migrations テーブルの作成に失敗した",
		},
		{
			name:    "適用済みの取得に失敗する",
			db:      func() *fakeMigrationDB { d := newFakeMigrationDB(); d.appliedErr = boom; return d }(),
			wantErr: "適用済みのマイグレーションの取得に失敗した",
		},
		{
			name:    "マイグレーションの適用に失敗する",
			db:      func() *fakeMigrationDB { d := newFakeMigrationDB(); d.applyErr = boom; return d }(),
			wantErr: "マイグレーション 0001_initial.sql の適用に失敗した",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			// Act
			err := ApplyMigrations(context.Background(), tc.db)

			// Assert
			if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
				t.Fatalf("%q を含むエラーになるはず: got %v", tc.wantErr, err)
			}
		})
	}
}

func TestApplyMigrationsSkipsAlreadyAppliedVersion(t *testing.T) {
	// Arrange: 0001_initial がすでに適用済みの DB。
	ctx := context.Background()
	db := newFakeMigrationDB()
	db.applied["0001_initial"] = true

	// Act
	if err := ApplyMigrations(ctx, db); err != nil {
		t.Fatalf("マイグレーション適用に失敗した: %v", err)
	}

	// Assert: 適用済みのバージョンは呼ばれない。
	for _, v := range db.calls {
		if v == "0001_initial" {
			t.Fatalf("適用済みの 0001_initial を二重に適用してはいけない: got %v", db.calls)
		}
	}
}
