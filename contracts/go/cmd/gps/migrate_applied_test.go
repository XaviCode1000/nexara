package main

import (
	"crypto/sha256"
	"testing"
)

func TestCheckApplied(t *testing.T) {
	body := []byte("select 1;\n")
	file := migration{version: 1, name: "0001_init.sql", sql: string(body), hash: sha256.Sum256(body), compatible: true}
	changedHash := sha256.Sum256([]byte("select 2;\n"))
	cases := []struct {
		name    string
		applied []appliedMigration
		files   []migration
		wantErr string
	}{
		{
			name:    "matching applied file passes",
			applied: []appliedMigration{{version: 1, name: file.name, hash: file.hash[:], compatible: true}},
			files:   []migration{file},
		},
		{
			name:    "modified applied hash is refused",
			applied: []appliedMigration{{version: 1, name: file.name, hash: changedHash[:], compatible: true}},
			files:   []migration{file},
			wantErr: "migration 0001_init.sql was modified after it was applied",
		},
		{
			name:    "renamed applied file is refused",
			applied: []appliedMigration{{version: 1, name: "0001_other.sql", hash: file.hash[:], compatible: true}},
			files:   []migration{file},
			wantErr: "migration 0001_other.sql was modified after it was applied",
		},
		{
			name:    "missing applied file is refused",
			applied: []appliedMigration{{version: 1, name: file.name, hash: file.hash[:], compatible: true}},
			wantErr: "applied migration 0001_init.sql is missing from sql/migrations",
		},
		{
			name: "later compatible migration is tolerated",
			applied: []appliedMigration{
				{version: 1, name: file.name, hash: file.hash[:], compatible: true},
				{version: 3, name: "0003_later.sql", hash: file.hash[:], compatible: true},
			},
			files: []migration{file},
		},
		{
			name:    "later incompatible migration is refused",
			applied: []appliedMigration{{version: 3, name: "0003_contract.sql", hash: file.hash[:], compatible: false}},
			files:   []migration{file},
			wantErr: "database has an incompatible migration 0003_contract.sql (version 3) later than this binary's schema version 2; refusing to start",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := checkApplied(tc.applied, tc.files)
			if tc.wantErr == "" {
				if err != nil {
					t.Fatalf("checkApplied(...) = %v, want nil", err)
				}
				return
			}
			if err == nil || err.Error() != tc.wantErr {
				t.Fatalf("checkApplied(...) = %v, want %q", err, tc.wantErr)
			}
		})
	}
}
