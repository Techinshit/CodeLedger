// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0
// Required Notice: Copyright Techinshit (https://github.com/Techinshit)

package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func testRecord(code, gallery, post, comment, author string) Record {
	return Record{
		CodeKey:       codeKey(code),
		Code:          code,
		GalleryID:     gallery,
		PostNo:        post,
		CommentNo:     comment,
		AuthorKind:    "식별코드",
		AuthorKey:     author,
		AuthorDisplay: IdentifierValue(author),
		FirstSeenAt:   time.Date(2026, 12, 30, 10, 0, 0, 0, time.UTC),
		LastSeenAt:    time.Date(2026, 12, 30, 10, 0, 0, 0, time.UTC),
		SeenRuns:      1,
	}
}

func TestSaveCreatesBackupsAndRotation(t *testing.T) {
	base := t.TempDir()
	dirs := newAppDirs(base)

	l := &Ledger{}
	if err := saveLedger(dirs.ledgerPath(), l); err != nil {
		t.Fatal(err)
	}
	if got := listBackupFiles(dirs.Data); len(got) != 0 {
		t.Fatalf("first save should not create a backup, got %d", len(got))
	}

	l.Records = append(l.Records, testRecord(testCode(1), "eft", "1", "10", "id:alice"))
	if err := saveLedger(dirs.ledgerPath(), l); err != nil {
		t.Fatal(err)
	}
	backups := listBackupFiles(dirs.Data)
	if len(backups) != 1 || backups[0].Kind != "ledger" {
		t.Fatalf("backups after second save = %+v, want 1 ledger backup", backups)
	}
	raw, err := os.ReadFile(filepath.Join(dirs.backupsDir(), backups[0].Name))
	if err != nil {
		t.Fatal(err)
	}
	var prev Ledger
	if err := json.Unmarshal(raw, &prev); err != nil {
		t.Fatal(err)
	}
	if len(prev.Records) != 0 {
		t.Fatalf("backup should contain pre-save ledger (0 records), got %d", len(prev.Records))
	}

	snap := &Snapshot{Post: testPost("eft", "1"), Comments: []Comment{codeComment("10", testCode(1), "alice", "nick")}}
	if err := saveSnapshot(dirs.snapshotPath(), snap); err != nil {
		t.Fatal(err)
	}
	if got := listBackupFiles(dirs.Data); len(got) != 1 {
		t.Fatalf("first snapshot save should not create backup, got %d total", len(got))
	}
	snap.Post.Title = "changed"
	if err := saveSnapshot(dirs.snapshotPath(), snap); err != nil {
		t.Fatal(err)
	}
	var ledgerB, snapB int
	for _, b := range listBackupFiles(dirs.Data) {
		switch b.Kind {
		case "ledger":
			ledgerB++
		case "snapshot":
			snapB++
		}
	}
	if ledgerB != 1 || snapB != 1 {
		t.Fatalf("backups by kind = ledger %d snapshot %d, want 1/1", ledgerB, snapB)
	}

	// Rotation keeps only the newest 30 per kind.
	for i := 0; i < backupKeepPerKind+8; i++ {
		if err := saveLedger(dirs.ledgerPath(), l); err != nil {
			t.Fatal(err)
		}
	}
	ledgerB, snapB = 0, 0
	for _, b := range listBackupFiles(dirs.Data) {
		switch b.Kind {
		case "ledger":
			ledgerB++
		case "snapshot":
			snapB++
		}
	}
	if ledgerB != backupKeepPerKind || snapB != 1 {
		t.Fatalf("after rotation ledger=%d snapshot=%d, want %d/1", ledgerB, snapB, backupKeepPerKind)
	}
}

func TestRestoreBackupAndPreRestoreBackup(t *testing.T) {
	base := t.TempDir()
	dirs := newAppDirs(base)
	now := time.Date(2026, 12, 30, 12, 0, 0, 0, time.UTC)

	// Build two versions of the ledger; saving v2 leaves a backup of v1.
	l1 := &Ledger{Records: []Record{testRecord(testCode(1), "eft", "1", "10", "id:alice")}}
	if err := writeLedgerRaw(dirs.ledgerPath(), l1); err != nil {
		t.Fatal(err)
	}
	backupName, err := backupExistingFile(dirs.ledgerPath())
	if err != nil || backupName == "" {
		t.Fatalf("backupExistingFile = %q, %v", backupName, err)
	}
	l2 := &Ledger{
		Records: []Record{
			testRecord(testCode(1), "eft", "1", "10", "id:alice"),
			testRecord(testCode(2), "eft", "1", "11", "id:bob"),
		},
		UpdatedAt: now,
	}
	l2.Exclusions = []Exclusion{{ID: "x1", Kind: ExclusionHistory, GalleryID: "eft", PostNo: "1", CommentNo: "10", Memo: "memo", CreatedAt: now}}
	if err := writeLedgerRaw(dirs.ledgerPath(), l2); err != nil {
		t.Fatal(err)
	}
	if err := saveLedger(dirs.ledgerPath(), l2); err != nil {
		t.Fatal(err)
	}

	kind, err := restoreBackup(dirs, backupName)
	if err != nil || kind != "ledger" {
		t.Fatalf("restoreBackup = %q, %v", kind, err)
	}
	restored, err := loadLedger(dirs.ledgerPath())
	if err != nil {
		t.Fatal(err)
	}
	if len(restored.Records) != 1 || restored.Records[0].Code != testCode(1) {
		t.Fatalf("restored ledger = %+v, want only first record", restored.Records)
	}
	// Restoring v1 backed up v2 first, so both versions remain recoverable.
	var foundV2 bool
	for _, b := range listBackupFiles(dirs.Data) {
		if b.Kind != "ledger" {
			continue
		}
		path := filepath.Join(dirs.backupsDir(), b.Name)
		if b.Name == backupName {
			continue
		}
		l, lerr := loadLedger(path)
		if lerr == nil && len(l.Records) == 2 {
			foundV2 = true
		}
	}
	if !foundV2 {
		t.Fatal("expected a pre-restore backup containing the 2-record ledger")
	}

	// Snapshot restore follows the same path.
	s1 := &Snapshot{Post: testPost("eft", "1"), Comments: []Comment{codeComment("10", testCode(1), "alice", "n")}}
	if err := writeJSONAtomic(dirs.snapshotPath(), s1); err != nil {
		t.Fatal(err)
	}
	snapBackup, err := backupExistingFile(dirs.snapshotPath())
	if err != nil || snapBackup == "" {
		t.Fatalf("snapshot backup = %q, %v", snapBackup, err)
	}
	s2 := &Snapshot{Post: testPost("eft", "1"), Comments: []Comment{codeComment("10", testCode(2), "bob", "n"), codeComment("11", testCode(3), "carol", "n")}}
	if err := writeJSONAtomic(dirs.snapshotPath(), s2); err != nil {
		t.Fatal(err)
	}
	if kind, err := restoreBackup(dirs, snapBackup); err != nil || kind != "snapshot" {
		t.Fatalf("snapshot restore = %q, %v", kind, err)
	}
	got, err := loadSnapshot(dirs.snapshotPath())
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Comments) != 1 || got.Comments[0].Codes[0] != testCode(1) {
		t.Fatalf("restored snapshot = %+v", got.Comments)
	}
}

func TestBackupNameValidationAndList(t *testing.T) {
	for _, name := range []string{"ledger-20261231-000000.000.json", "snapshot-20261231-000000.000-2.json"} {
		if !validBackupName(name) {
			t.Errorf("validBackupName(%q) = false, want true", name)
		}
	}
	for _, name := range []string{"", "../ledger-1.json", "ledger-1.json/evil", "other.json", "ledger-1.txt", "data/ledger-1.json"} {
		if validBackupName(name) {
			t.Errorf("validBackupName(%q) = true, want false", name)
		}
	}
	base := t.TempDir()
	dirs := newAppDirs(base)
	if _, err := restoreBackup(dirs, "../ledger-1.json"); err == nil {
		t.Fatal("restoreBackup accepted path traversal")
	}
	if _, err := restoreBackup(dirs, "ledger-missing.json"); err == nil {
		t.Fatal("restoreBackup accepted missing file")
	}
	if got := listBackupFiles(dirs.Data); len(got) != 0 {
		t.Fatalf("empty dir backups = %v", got)
	}
	if _, err := backupCurrentData(dirs); err == nil {
		t.Fatal("backupCurrentData should fail when no data files exist")
	}
}

func TestLoadLedgerNormalizesExclusionsAndImports(t *testing.T) {
	base := t.TempDir()
	dirs := newAppDirs(base)
	raw := `{
  "version": 2,
  "exclusions": [
    {"id":"a","kind":"HISTORY","gallery_id":" eft ","post_no":"1","comment_no":"2","memo":"  ok  "},
    {"id":"a","kind":"history","gallery_id":"eft","post_no":"1","comment_no":"2","memo":"dup"},
    {"kind":"sanction","target_kind":"code","target_key":" testcode01aaaaaaaau ","memo":"x"},
    {"kind":"weird","target_kind":"code","target_key":"x"},
    {"kind":"history","gallery_id":"","post_no":"1","comment_no":"2"}
  ],
  "imports": [
    {"id":"","files":["/tmp/a.xlsx","b.xlsx"],"backup_name":"ledger-1.json","added_keys":["k1"," "]}
  ]
}`
	if err := os.MkdirAll(dirs.Data, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(dirs.ledgerPath(), []byte(raw), 0o600); err != nil {
		t.Fatal(err)
	}
	l, err := loadLedger(dirs.ledgerPath())
	if err != nil {
		t.Fatal(err)
	}
	if len(l.Exclusions) != 2 {
		t.Fatalf("normalized exclusions = %+v, want 2", l.Exclusions)
	}
	if l.Exclusions[1].TargetKey != "TESTCODE01AAAAAAAAU" {
		t.Fatalf("sanction target key normalized to %q", l.Exclusions[1].TargetKey)
	}
	if len(l.Imports) != 1 || l.Imports[0].ID == "" || len(l.Imports[0].Files) != 2 || len(l.Imports[0].AddedKeys) != 1 {
		t.Fatalf("normalized imports = %+v", l.Imports)
	}
	if validBackupName(l.Imports[0].BackupName) != true {
		t.Fatalf("normalized backup name = %q", l.Imports[0].BackupName)
	}
}
