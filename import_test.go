// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0
// Required Notice: Copyright Techinshit (https://github.com/Techinshit)

package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/xuri/excelize/v2"
)

func writeTestWorkbook(t *testing.T, rows [][]string) string {
	t.Helper()
	f := excelize.NewFile()
	defer f.Close()
	idx, err := f.NewSheet("전체기록")
	if err != nil {
		t.Fatal(err)
	}
	f.SetActiveSheet(idx)
	for i, row := range rows {
		cell, _ := excelize.CoordinatesToCellName(1, i+1)
		vals := make([]interface{}, len(row))
		for j, v := range row {
			vals[j] = v
		}
		if err := f.SetSheetRow("전체기록", cell, &vals); err != nil {
			t.Fatal(err)
		}
	}
	path := filepath.Join(t.TempDir(), "records.xlsx")
	if err := f.SaveAs(path); err != nil {
		t.Fatal(err)
	}
	return path
}

func testImportRows() [][]string {
	return [][]string{
		{"코드", "댓글번호", "게시글 URL", "게시글 제목", "식별자 구분", "식별자", "작성자 닉네임", "IP", "작성일시", "댓글 내용", "부모댓글번호", "구분", "판정"},
		{testCode(1), "10", "https://gall.dcinside.com/mgallery/board/view/?id=eft&no=1", "post one", "식별코드", "alice", "앨리스", "", "2026-12-30 11:00:00", "code=" + testCode(1), "", "댓글", "정상"},
		{testCode(2) + ", " + testCode(3), "11", "https://gall.dcinside.com/mgallery/board/view/?id=eft&no=1", "post one", "IP", "123.45", "ipnick", "123.45", "2026-12-30 11:01:00", "two codes", "", "댓글", "정상"},
		{testCode(4), "12", "", "", "식별코드", "bob", "밥", "", "", "", "", "댓글", JudgeDeleted},
		{"", "13", "", "", "", "", "", "", "", "", "", "댓글", "정상"},
	}
}

func TestImportPreviewDoesNotMutateAndApplyRecordsHistory(t *testing.T) {
	base := t.TempDir()
	dirs := newAppDirs(base)
	now := time.Date(2026, 12, 30, 12, 0, 0, 0, time.UTC)
	path := writeTestWorkbook(t, testImportRows())

	ledger := &Ledger{Records: []Record{{
		CodeKey: codeKey(testCode(1)), Code: testCode(1), GalleryID: "eft", PostNo: "1", CommentNo: "10",
		AuthorKind: "식별코드", AuthorKey: "id:alice", AuthorDisplay: "alice", FirstSeenAt: now, LastSeenAt: now, SeenRuns: 1,
	}}}
	before := len(ledger.Records)

	pv, err := previewImportWorkbook(path, ledger, now)
	if err != nil {
		t.Fatalf("previewImportWorkbook: %v", err)
	}
	if pv.RowsRead != 2 || pv.Added != 2 || pv.Skipped != 1 {
		t.Fatalf("preview counts = rows %d added %d skipped %d, want 2/2/1", pv.RowsRead, pv.Added, pv.Skipped)
	}
	if len(ledger.Records) != before || len(ledger.Imports) != 0 {
		t.Fatalf("preview mutated ledger: records=%d imports=%d", len(ledger.Records), len(ledger.Imports))
	}
	if len(pv.Sample) != 2 || pv.Sample[0].Code != testCode(2) || pv.Sample[0].GalleryID != "eft" ||
		pv.Sample[0].PostNo != "1" || pv.Sample[0].CommentNo != "11" || pv.Sample[0].AuthorKind != "IP" ||
		pv.Sample[0].AuthorDisplay != "123.45" || pv.Sample[0].Nickname != "ipnick" {
		t.Fatalf("preview sample = %+v", pv.Sample)
	}
	if pv.ExistingTotal != 1 || pv.LedgerTotal != 3 {
		t.Fatalf("preview totals existing=%d ledger=%d, want 1/3", pv.ExistingTotal, pv.LedgerTotal)
	}

	rec, err := applyImportFiles(dirs, ledger, []string{path}, []string{"old-export.xlsx"}, now)
	if err != nil {
		t.Fatalf("applyImportFiles: %v", err)
	}
	if rec.Added != 2 || rec.Skipped != 1 || rec.RowsRead != 2 || rec.ID == "" || rec.BackupName == "" {
		t.Fatalf("import record = %+v", rec)
	}
	if len(rec.Files) != 1 || rec.Files[0] != "old-export.xlsx" {
		t.Fatalf("import files = %v", rec.Files)
	}
	if len(rec.AddedKeys) != 2 || len(ledger.Imports) != 1 || len(ledger.Records) != 3 {
		t.Fatalf("after apply: addedKeys=%d imports=%d records=%d", len(rec.AddedKeys), len(ledger.Imports), len(ledger.Records))
	}
	// The pre-import backup holds the ledger as it was before the merge.
	backupPath := filepath.Join(dirs.backupsDir(), rec.BackupName)
	raw, err := os.ReadFile(backupPath)
	if err != nil {
		t.Fatalf("pre-import backup missing: %v", err)
	}
	var backupLedger Ledger
	if err := json.Unmarshal(raw, &backupLedger); err != nil {
		t.Fatal(err)
	}
	if len(backupLedger.Records) != 1 || backupLedger.Records[0].Code != testCode(1) {
		t.Fatalf("pre-import backup ledger = %+v", backupLedger.Records)
	}
	// Verify imported record fields were derived from the worksheet.
	loaded, err := loadLedger(dirs.ledgerPath())
	if err != nil {
		t.Fatal(err)
	}
	if len(loaded.Records) != 3 || len(loaded.Imports) != 1 || loaded.Imports[0].ID != rec.ID {
		t.Fatalf("saved ledger = records %d imports %+v", len(loaded.Records), loaded.Imports)
	}
	var ipRec *Record
	for i := range loaded.Records {
		if loaded.Records[i].Code == testCode(2) {
			ipRec = &loaded.Records[i]
		}
	}
	if ipRec == nil || ipRec.AuthorKind != "IP" || ipRec.AuthorKey != "ip:123.45" || ipRec.PostURL == "" || ipRec.PostTitle != "post one" {
		t.Fatalf("imported record = %+v", ipRec)
	}

	// Importing the same file again adds nothing and leaves no import history.
	backupsBefore := len(listBackupFiles(dirs.Data))
	rec2, err := applyImportFiles(dirs, loaded, []string{path}, []string{"old-export.xlsx"}, now)
	if err != nil {
		t.Fatal(err)
	}
	if rec2.Added != 0 || rec2.Skipped != 3 || len(loaded.Imports) != 1 {
		t.Fatalf("repeat import = %+v imports=%d", rec2, len(loaded.Imports))
	}
	if got := len(listBackupFiles(dirs.Data)); got != backupsBefore {
		t.Fatalf("no-op import should remove its provisional backup: %d -> %d", backupsBefore, got)
	}
}

func TestUndoLastImportKeepsLaterRecords(t *testing.T) {
	base := t.TempDir()
	dirs := newAppDirs(base)
	now := time.Date(2026, 12, 30, 12, 0, 0, 0, time.UTC)
	path := writeTestWorkbook(t, testImportRows())

	ledger := &Ledger{}
	if _, err := applyImportFiles(dirs, ledger, []string{path}, []string{"records.xlsx"}, now); err != nil {
		t.Fatal(err)
	}
	loaded, err := loadLedger(dirs.ledgerPath())
	if err != nil {
		t.Fatal(err)
	}
	if len(loaded.Records) != 3 {
		t.Fatalf("after import records = %d, want 3", len(loaded.Records))
	}
	// A record collected/added after the import must survive the undo.
	later := testRecord(testCode(9), "eft", "2", "99", "id:later")
	loaded.Records = append(loaded.Records, later)
	if err := saveLedger(dirs.ledgerPath(), loaded); err != nil {
		t.Fatal(err)
	}

	rec, err := undoLastImport(dirs, loaded, now.Add(time.Hour))
	if err != nil {
		t.Fatalf("undoLastImport: %v", err)
	}
	if rec.Added != 3 || len(loaded.Imports) != 0 || len(loaded.Records) != 1 || loaded.Records[0].Code != testCode(9) {
		t.Fatalf("after undo rec=%+v imports=%d records=%+v", rec, len(loaded.Imports), loaded.Records)
	}
	after, err := loadLedger(dirs.ledgerPath())
	if err != nil {
		t.Fatal(err)
	}
	if len(after.Records) != 1 || after.Records[0].Code != testCode(9) || len(after.Imports) != 0 {
		t.Fatalf("reloaded after undo = %+v", after)
	}
	if _, err := undoLastImport(dirs, after, now.Add(2*time.Hour)); err == nil {
		t.Fatal("second undo should fail when no import history remains")
	}
}

func TestImportErrors(t *testing.T) {
	base := t.TempDir()
	dirs := newAppDirs(base)
	now := time.Now()
	ledger := &Ledger{}

	if _, err := previewImportWorkbook(filepath.Join(base, "missing.xlsx"), ledger, now); err == nil {
		t.Fatal("expected error for missing workbook")
	}
	wrongSheet := filepath.Join(base, "wrong-sheet.xlsx")
	wf := excelize.NewFile()
	_ = wf.SetSheetRow("Sheet1", "A1", &[]interface{}{"코드", "댓글번호"})
	if err := wf.SaveAs(wrongSheet); err != nil {
		t.Fatal(err)
	}
	wf.Close()
	if _, err := previewImportWorkbook(wrongSheet, ledger, now); err == nil {
		t.Fatal("expected error for wrong sheet name")
	}
	missingCol := filepath.Join(base, "missing-col.xlsx")
	mf := excelize.NewFile()
	mi, err := mf.NewSheet("전체기록")
	if err != nil {
		t.Fatal(err)
	}
	mf.SetActiveSheet(mi)
	_ = mf.SetSheetRow("전체기록", "A1", &[]interface{}{"코드", "댓글내용"})
	if err := mf.SaveAs(missingCol); err != nil {
		t.Fatal(err)
	}
	mf.Close()
	if _, err := previewImportWorkbook(missingCol, ledger, now); err == nil || !strings.Contains(err.Error(), "댓글번호") {
		t.Fatalf("missing comment column error = %v", err)
	}
	// `bad` points at the missing-column workbook for the rollback test.
	bad := missingCol
	if _, err := applyImportFiles(dirs, ledger, nil, nil, now); err == nil {
		t.Fatal("applyImportFiles with no files should fail")
	}
	// A malformed second workbook rolls back the first and removes the backup.
	good := writeTestWorkbook(t, testImportRows())
	beforeBackups := len(listBackupFiles(dirs.Data))
	if _, err := applyImportFiles(dirs, ledger, []string{good, bad}, []string{"good.xlsx", "bad.xlsx"}, now); err == nil {
		t.Fatal("expected applyImportFiles to fail on the bad workbook")
	}
	if len(ledger.Imports) != 0 {
		t.Fatalf("failed multi-file import should not record history: %+v", ledger.Imports)
	}
	if got := len(listBackupFiles(dirs.Data)); got != beforeBackups {
		t.Fatalf("failed import should clean its backup: %d -> %d", beforeBackups, got)
	}
}
