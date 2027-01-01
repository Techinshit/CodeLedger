// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0
// Required Notice: Copyright Techinshit (https://github.com/Techinshit)

package main

import (
	"bytes"
	"encoding/json"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func setupTestGUIServer(t *testing.T, withData bool) (*guiServer, *httptest.Server, *Snapshot, *Ledger) {
	t.Helper()
	base := t.TempDir()
	srv := newGUIServer(base)
	now := time.Date(2026, 12, 30, 12, 0, 0, 0, time.UTC)
	snap := &Snapshot{Post: testPost("eft", "1"), Comments: []Comment{
		codeComment("10", testCode(1), "alice", "앨리스"),
		codeComment("11", testCode(2), "bob", "밥"),
	}}
	ledger := &Ledger{}
	updateLedgerFromSnapshot(ledger, snap, now)
	ledger.Sanctions = []Sanction{
		{ID: "s1", TargetKind: SanctionTargetCode, TargetKey: codeKey(testCode(1)), Target: testCode(1), Note: "1차", CreatedAt: now},
		{ID: "s2", TargetKind: SanctionTargetIdentifier, TargetKey: "id:alice", Target: "alice", Note: "2차", CreatedAt: now},
	}
	if withData {
		if err := saveSnapshot(srv.dirs.snapshotPath(), snap); err != nil {
			t.Fatal(err)
		}
		if err := saveLedger(srv.dirs.ledgerPath(), ledger); err != nil {
			t.Fatal(err)
		}
	}
	ts := httptest.NewServer(srv.handler())
	t.Cleanup(ts.Close)
	return srv, ts, snap, ledger
}

func newJSONRequest(t *testing.T, method, url string, body any, apiHeader bool) *http.Request {
	t.Helper()
	var r io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		r = bytes.NewReader(b)
	}
	req, err := http.NewRequest(method, url, r)
	if err != nil {
		t.Fatal(err)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if apiHeader {
		req.Header.Set("X-CodeLedger", "1")
	}
	return req
}

func doReq(t *testing.T, req *http.Request) (int, []byte) {
	t.Helper()
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	return resp.StatusCode, b
}

func multipartFileRequest(t *testing.T, url, filename string, content []byte, apiHeader bool) *http.Request {
	t.Helper()
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	fw, err := mw.CreateFormFile("file", filename)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := fw.Write(content); err != nil {
		t.Fatal(err)
	}
	if err := mw.Close(); err != nil {
		t.Fatal(err)
	}
	req, err := http.NewRequest(http.MethodPost, url, &buf)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", mw.FormDataContentType())
	if apiHeader {
		req.Header.Set("X-CodeLedger", "1")
	}
	return req
}

func readTestFile(t *testing.T, path string) []byte {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestGUIStateStatsAndSecurity(t *testing.T) {
	srv, ts, _, ledger := setupTestGUIServer(t, true)
	if _, err := backupCurrentData(srv.dirs); err != nil {
		t.Fatal(err)
	}
	ledger.Exclusions = append(ledger.Exclusions, Exclusion{ID: "xh1", Kind: ExclusionHistory, GalleryID: "eft", PostNo: "1", CommentNo: "11", Memo: "memo", CreatedAt: time.Now()})
	if err := saveLedger(srv.dirs.ledgerPath(), ledger); err != nil {
		t.Fatal(err)
	}

	status, body := doReq(t, newJSONRequest(t, http.MethodGet, ts.URL+"/api/state", nil, false))
	if status != http.StatusOK {
		t.Fatalf("GET /api/state = %d: %s", status, body)
	}
	var st guiState
	if err := json.Unmarshal(body, &st); err != nil {
		t.Fatal(err)
	}
	if st.Version != appVersion || !st.HasSnapshot || !st.HasLedger || st.Analysis == nil {
		t.Fatalf("state header = version %q snapshot %v ledger %v analysis %v", st.Version, st.HasSnapshot, st.HasLedger, st.Analysis != nil)
	}
	if len(st.Backups) == 0 || len(st.Exclusions) != 1 || st.Stats.TotalRecords != len(ledger.Records) || st.Stats.TotalSanctionEntries != 2 {
		t.Fatalf("state extras: backups=%d exclusions=%d stats=%+v", len(st.Backups), len(st.Exclusions), st.Stats)
	}
	if len(st.Analysis.Items) != 2 || st.Analysis.Summary.TotalComments != 2 {
		t.Fatalf("analysis items = %+v", st.Analysis.Items)
	}

	status, body = doReq(t, newJSONRequest(t, http.MethodGet, ts.URL+"/api/stats", nil, false))
	if status != http.StatusOK || !strings.Contains(string(body), `"total_records":2`) {
		t.Fatalf("GET /api/stats = %d: %s", status, body)
	}

	status, body = doReq(t, newJSONRequest(t, http.MethodGet, ts.URL+"/api/ping", nil, false))
	if status != http.StatusOK || !strings.Contains(string(body), appVersion) {
		t.Fatalf("GET /api/ping = %d: %s", status, body)
	}

	// POST without the custom header is rejected.
	status, _ = doReq(t, newJSONRequest(t, http.MethodPost, ts.URL+"/api/backup/create", map[string]any{}, false))
	if status != http.StatusForbidden {
		t.Fatalf("POST without X-CodeLedger = %d, want 403", status)
	}
	// Wrong HTTP method is rejected by the handler.
	status, _ = doReq(t, newJSONRequest(t, http.MethodGet, ts.URL+"/api/backup/create", nil, false))
	if status != http.StatusMethodNotAllowed {
		t.Fatalf("GET /api/backup/create = %d, want 405", status)
	}
	// Non-loopback Host header is rejected.
	req := newJSONRequest(t, http.MethodGet, ts.URL+"/api/state", nil, false)
	req.Host = "evil.example"
	status, _ = doReq(t, req)
	if status != http.StatusForbidden {
		t.Fatalf("evil host = %d, want 403", status)
	}
}

func TestGUIBackupRoutes(t *testing.T) {
	srv, ts, _, ledger := setupTestGUIServer(t, true)

	status, body := doReq(t, newJSONRequest(t, http.MethodPost, ts.URL+"/api/backup/create", map[string]any{}, true))
	if status != http.StatusOK {
		t.Fatalf("backup create = %d: %s", status, body)
	}
	var created struct {
		Created []string `json:"created"`
	}
	if err := json.Unmarshal(body, &created); err != nil {
		t.Fatal(err)
	}
	var ledgerBackup string
	for _, name := range created.Created {
		if strings.HasPrefix(name, "ledger-") {
			ledgerBackup = name
		}
	}
	if ledgerBackup == "" {
		t.Fatalf("created backups = %v, want ledger backup", created.Created)
	}

	// Update the live ledger after the backup.
	loaded, err := loadLedger(srv.dirs.ledgerPath())
	if err != nil {
		t.Fatal(err)
	}
	loaded.Records = append(loaded.Records, testRecord(testCode(3), "eft", "2", "20", "id:carol"))
	if err := saveLedger(srv.dirs.ledgerPath(), loaded); err != nil {
		t.Fatal(err)
	}

	status, body = doReq(t, newJSONRequest(t, http.MethodPost, ts.URL+"/api/backup/restore", map[string]string{"name": ledgerBackup}, true))
	if status != http.StatusOK {
		t.Fatalf("backup restore = %d: %s", status, body)
	}
	restored, err := loadLedger(srv.dirs.ledgerPath())
	if err != nil {
		t.Fatal(err)
	}
	if len(restored.Records) != len(ledger.Records) {
		t.Fatalf("restored records = %d, want %d", len(restored.Records), len(ledger.Records))
	}
	// Restoring a bad or traversal backup name is rejected.
	for _, name := range []string{"", "../ledger-x.json", "nope-1.json"} {
		status, _ = doReq(t, newJSONRequest(t, http.MethodPost, ts.URL+"/api/backup/restore", map[string]string{"name": name}, true))
		if status != http.StatusBadRequest {
			t.Fatalf("restore %q = %d, want 400", name, status)
		}
	}
	// List returns the newly created backups.
	status, body = doReq(t, newJSONRequest(t, http.MethodGet, ts.URL+"/api/backup/list", nil, false))
	if status != http.StatusOK || !strings.Contains(string(body), ledgerBackup) {
		t.Fatalf("backup list = %d: %s", status, body)
	}
}

func TestGUIExclusionRoutes(t *testing.T) {
	srv, ts, _, _ := setupTestGUIServer(t, true)

	// History exclusion.
	status, body := doReq(t, newJSONRequest(t, http.MethodPost, ts.URL+"/api/exclusion/add", map[string]string{
		"kind": "history", "gallery_id": "eft", "post_no": "1", "comment_no": "11", "memo": "본인 재업로드",
	}, true))
	if status != http.StatusOK {
		t.Fatalf("add history exclusion = %d: %s", status, body)
	}
	var addResp struct {
		Exclusion Exclusion `json:"exclusion"`
	}
	if err := json.Unmarshal(body, &addResp); err != nil || addResp.Exclusion.ID == "" || addResp.Exclusion.Memo != "본인 재업로드" {
		t.Fatalf("add history response = %s (%v)", body, err)
	}
	historyID := addResp.Exclusion.ID

	// Sanction exclusion normalizes the code key.
	status, body = doReq(t, newJSONRequest(t, http.MethodPost, ts.URL+"/api/exclusion/add", map[string]string{
		"kind": "sanction", "target_kind": "code", "target_key": strings.ToLower(testCode(1)), "memo": "오탐",
	}, true))
	if status != http.StatusOK {
		t.Fatalf("add sanction exclusion = %d: %s", status, body)
	}
	var sancResp struct {
		Exclusion Exclusion `json:"exclusion"`
	}
	if err := json.Unmarshal(body, &sancResp); err != nil || sancResp.Exclusion.TargetKey != codeKey(testCode(1)) {
		t.Fatalf("add sanction response = %s (%v)", body, err)
	}

	ledger, err := loadLedger(srv.dirs.ledgerPath())
	if err != nil || len(ledger.Exclusions) != 2 {
		t.Fatalf("ledger exclusions = %+v, err=%v", ledger, err)
	}

	// The sanction exclusion suppresses reappearance in analysis/state.
	status, body = doReq(t, newJSONRequest(t, http.MethodGet, ts.URL+"/api/state", nil, false))
	if status != http.StatusOK {
		t.Fatalf("state = %d", status)
	}
	var st guiState
	if err := json.Unmarshal(body, &st); err != nil {
		t.Fatal(err)
	}
	if st.Analysis.Summary.SanctionExcludedTargets != 1 {
		t.Fatalf("summary excluded targets = %d, want 1", st.Analysis.Summary.SanctionExcludedTargets)
	}
	for _, it := range st.Analysis.Items {
		for _, h := range it.SanctionHits {
			if h.TargetKind == SanctionTargetCode && h.TargetKey == codeKey(testCode(1)) {
				t.Fatalf("excluded sanction target still hit item %s", it.No)
			}
		}
	}

	// Delete by ID and by target.
	status, body = doReq(t, newJSONRequest(t, http.MethodPost, ts.URL+"/api/exclusion/delete", map[string]string{"id": historyID}, true))
	if status != http.StatusOK || !strings.Contains(string(body), `"removed":true`) {
		t.Fatalf("delete exclusion by id = %d: %s", status, body)
	}
	status, _ = doReq(t, newJSONRequest(t, http.MethodPost, ts.URL+"/api/exclusion/delete", map[string]string{
		"kind": "sanction", "target_kind": "code", "target_key": codeKey(testCode(1)),
	}, true))
	if status != http.StatusOK {
		t.Fatalf("delete sanction exclusion = %d", status)
	}
	status, _ = doReq(t, newJSONRequest(t, http.MethodPost, ts.URL+"/api/exclusion/delete", map[string]string{"id": "missing"}, true))
	if status != http.StatusNotFound {
		t.Fatalf("delete missing exclusion = %d, want 404", status)
	}
	// Validation errors.
	badCases := []map[string]string{
		{"kind": "bogus"},
		{"kind": "history", "gallery_id": "eft", "post_no": "1"},
		{"kind": "sanction", "target_kind": "bogus", "target_key": "x"},
	}
	for _, payload := range badCases {
		status, _ = doReq(t, newJSONRequest(t, http.MethodPost, ts.URL+"/api/exclusion/add", payload, true))
		if status != http.StatusBadRequest {
			t.Fatalf("add %v = %d, want 400", payload, status)
		}
	}
}

func TestGUIImportPreviewApplyUndoRoutes(t *testing.T) {
	srv, ts, _, _ := setupTestGUIServer(t, false)
	path := writeTestWorkbook(t, testImportRows())
	content := readTestFile(t, path)

	// Preview does not write a ledger.
	status, body := doReq(t, multipartFileRequest(t, ts.URL+"/api/import/preview", "old.xlsx", content, true))
	if status != http.StatusOK {
		t.Fatalf("import preview = %d: %s", status, body)
	}
	var pvResp struct {
		Preview importPreview `json:"preview"`
	}
	if err := json.Unmarshal(body, &pvResp); err != nil {
		t.Fatal(err)
	}
	if pvResp.Preview.Added != 3 || pvResp.Preview.Skipped != 0 || pvResp.Preview.File != "old.xlsx" {
		t.Fatalf("preview = %+v", pvResp.Preview)
	}
	if _, err := os.Stat(srv.dirs.ledgerPath()); !os.IsNotExist(err) {
		t.Fatalf("preview must not create ledger.json (err=%v)", err)
	}

	// Missing header / wrong extension / missing file are rejected.
	status, _ = doReq(t, multipartFileRequest(t, ts.URL+"/api/import/preview", "old.xlsx", content, false))
	if status != http.StatusForbidden {
		t.Fatalf("preview without header = %d, want 403", status)
	}
	status, _ = doReq(t, multipartFileRequest(t, ts.URL+"/api/import/preview", "old.txt", content, true))
	if status != http.StatusBadRequest {
		t.Fatalf("preview non-xlsx = %d, want 400", status)
	}
	badContent := []byte("not an xlsx")
	status, _ = doReq(t, multipartFileRequest(t, ts.URL+"/api/import/preview", "broken.xlsx", badContent, true))
	if status != http.StatusBadRequest {
		t.Fatalf("preview corrupt xlsx = %d, want 400", status)
	}

	// Apply.
	status, body = doReq(t, multipartFileRequest(t, ts.URL+"/api/import", "old.xlsx", content, true))
	if status != http.StatusOK {
		t.Fatalf("import apply = %d: %s", status, body)
	}
	var applyResp map[string]any
	if err := json.Unmarshal(body, &applyResp); err != nil {
		t.Fatal(err)
	}
	if applyResp["added"] != float64(3) || applyResp["backup_name"] == "" {
		t.Fatalf("apply response = %v", applyResp)
	}
	ledger, err := loadLedger(srv.dirs.ledgerPath())
	if err != nil || len(ledger.Records) != 3 || len(ledger.Imports) != 1 {
		t.Fatalf("ledger after import: records=%d imports=%d err=%v", len(ledger.Records), len(ledger.Imports), err)
	}

	// State exposes import history as undoable.
	status, body = doReq(t, newJSONRequest(t, http.MethodGet, ts.URL+"/api/state", nil, false))
	if status != http.StatusOK {
		t.Fatalf("state = %d", status)
	}
	var st guiState
	if err := json.Unmarshal(body, &st); err != nil {
		t.Fatal(err)
	}
	if len(st.Imports) != 1 || !st.Imports[0].Undoable || st.Imports[0].Added != 3 {
		t.Fatalf("state imports = %+v", st.Imports)
	}

	// Undo.
	status, body = doReq(t, newJSONRequest(t, http.MethodPost, ts.URL+"/api/import/undo", map[string]any{}, true))
	if status != http.StatusOK {
		t.Fatalf("import undo = %d: %s", status, body)
	}
	ledger, err = loadLedger(srv.dirs.ledgerPath())
	if err != nil || len(ledger.Records) != 0 || len(ledger.Imports) != 0 {
		t.Fatalf("ledger after undo: records=%d imports=%d err=%v", len(ledger.Records), len(ledger.Imports), err)
	}
	// Second undo has nothing left.
	status, _ = doReq(t, newJSONRequest(t, http.MethodPost, ts.URL+"/api/import/undo", map[string]any{}, true))
	if status != http.StatusBadRequest {
		t.Fatalf("second undo = %d, want 400", status)
	}
	// Backups made before and during undo still exist.
	if backups := listBackupFiles(srv.dirs.Data); len(backups) == 0 {
		t.Fatal("expected backups to remain after undo")
	}
}

func TestGUISanctionBulkDeleteAndCollectValidation(t *testing.T) {
	srv, ts, _, _ := setupTestGUIServer(t, true)

	// Record an extra sanction through the API, then bulk delete both code records.
	status, body := doReq(t, newJSONRequest(t, http.MethodPost, ts.URL+"/api/sanction", map[string]any{
		"items": []map[string]string{{"target_kind": "code", "target_key": testCode(2), "target": testCode(2)}},
		"note":  "bulk test",
	}, true))
	if status != http.StatusOK || !strings.Contains(string(body), `"added":1`) {
		t.Fatalf("add sanction = %d: %s", status, body)
	}
	status, body = doReq(t, newJSONRequest(t, http.MethodPost, ts.URL+"/api/sanction/delete", map[string]any{
		"items": []map[string]string{
			{"target_kind": "code", "target_key": codeKey(testCode(1))},
			{"target_kind": "code", "target_key": codeKey(testCode(2))},
		},
	}, true))
	if status != http.StatusOK || !strings.Contains(string(body), `"removed":2`) {
		t.Fatalf("bulk sanction delete = %d: %s", status, body)
	}
	ledger, err := loadLedger(srv.dirs.ledgerPath())
	if err != nil {
		t.Fatal(err)
	}
	if len(ledger.Sanctions) != 1 || ledger.Sanctions[0].TargetKind != SanctionTargetIdentifier {
		t.Fatalf("remaining sanctions = %+v", ledger.Sanctions)
	}
	status, _ = doReq(t, newJSONRequest(t, http.MethodPost, ts.URL+"/api/sanction/delete", map[string]any{
		"items": []map[string]string{{"target_kind": "code", "target_key": "NOPE"}},
	}, true))
	if status != http.StatusNotFound {
		t.Fatalf("delete non-matching bulk = %d, want 404", status)
	}

	// Collect input validation (no network is attempted for invalid requests).
	badBodies := []map[string]any{
		{},
		{"urls": []string{"https://a/1"}, "code_regex": "("},
		{"urls": []string{"https://a/1"}, "sort": "X"},
		{"urls": []string{"https://a/1"}, "cookie": strings.Repeat("x", maxCookieInputSize+1)},
	}
	for _, payload := range badBodies {
		status, _ = doReq(t, newJSONRequest(t, http.MethodPost, ts.URL+"/api/collect", payload, true))
		if status != http.StatusBadRequest {
			t.Fatalf("collect %v = %d, want 400", payload, status)
		}
	}
	tooMany := make([]string, maxCollectURLs+1)
	for i := range tooMany {
		tooMany[i] = "https://gall.dcinside.com/mgallery/board/view/?id=eft&no=" + string(rune('A'+i%26)) + string(rune('0'+i/26))
	}
	status, _ = doReq(t, newJSONRequest(t, http.MethodPost, ts.URL+"/api/collect", map[string]any{"urls": tooMany}, true))
	if status != http.StatusBadRequest {
		t.Fatalf("collect too many = %d, want 400", status)
	}
	// A running job makes other mutating endpoints return 409.
	srv.mu.Lock()
	srv.job = &collectJob{id: "busy", running: true, startedAt: time.Now()}
	srv.mu.Unlock()
	status, _ = doReq(t, newJSONRequest(t, http.MethodPost, ts.URL+"/api/backup/create", map[string]any{}, true))
	if status != http.StatusConflict {
		t.Fatalf("backup create while busy = %d, want 409", status)
	}
	status, _ = doReq(t, newJSONRequest(t, http.MethodPost, ts.URL+"/api/import/undo", map[string]any{}, true))
	if status != http.StatusConflict {
		t.Fatalf("import undo while busy = %d, want 409", status)
	}
	srv.mu.Lock()
	srv.job = nil
	srv.mu.Unlock()
	_ = filepath.Separator
}

func TestCollectJobViewFields(t *testing.T) {
	now := time.Date(2026, 12, 30, 12, 0, 0, 0, time.UTC)
	j := &collectJob{
		id: "j1", running: false, done: true, stage: 8, total: 8, url: "https://b/2",
		urlIndex: 2, urlTotal: 2, failed: 1, reappeared: []string{"코드 X"}, startedAt: now, finishedAt: now,
	}
	v := j.view()
	if v.URLIndex != 2 || v.URLTotal != 2 || v.Failed != 1 || len(v.Reappeared) != 1 || v.Reappeared[0] != "코드 X" {
		t.Fatalf("job view = %+v", v)
	}
	// nonNilStrings guarantees empty arrays rather than null in JSON.
	empty := (&collectJob{id: "j2"}).view()
	if empty.Reappeared == nil || len(empty.Reappeared) != 0 {
		t.Fatalf("empty reappeared = %#v, want non-nil empty slice", empty.Reappeared)
	}
}
