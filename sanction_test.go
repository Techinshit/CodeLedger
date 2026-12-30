// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0
// Required Notice: Copyright Techinshit (https://github.com/Techinshit)

package main

import (
	"fmt"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/xuri/excelize/v2"
)

func testCode(i int) string {
	return fmt.Sprintf("TESTCODE%02dAAAAAAaU", i)
}

func testPost(gallery, no string) PostInfo {
	return PostInfo{
		GalleryID:   gallery,
		GalleryType: "mgallery",
		PostNo:      no,
		Title:       "test post",
		URL:         fmt.Sprintf("https://gall.dcinside.com/mgallery/board/view/?id=%s&no=%s", gallery, no),
		CollectedAt: time.Date(2026, 12, 30, 12, 0, 0, 0, time.UTC),
	}
}

func codeComment(no, code, userID, nickname string) Comment {
	c := Comment{
		No:       no,
		Nickname: nickname,
		Date:     "2026-12-30 11:00:00",
		Text:     "code=" + code,
		Codes:    []string{code},
	}
	if userID != "" {
		c.UserID = userID
		c.MaskedID = "mask" + userID
	} else {
		c.IP = "123.45"
	}
	return c
}

func TestDetectWipeFullAndPartial(t *testing.T) {
	prev := &Snapshot{Post: testPost("eft", "1")}
	for i := 1; i <= 3; i++ {
		prev.Comments = append(prev.Comments, codeComment(fmt.Sprintf("%d", i), testCode(i), fmt.Sprintf("user%d", i), "nick"))
	}
	// A no-code comment must not count as a code comment.
	prev.Comments = append(prev.Comments, Comment{No: "9", Nickname: "talker", Text: "hello"})

	// Full wipe: no comments at all in the new collection.
	empty := &Snapshot{Post: testPost("eft", "1")}
	info := detectWipe(prev, empty)
	if info == nil {
		t.Fatal("expected full wipe to be detected")
	}
	if info.PrevLiveComments != 3 || info.VanishedComments != 3 || info.SurvivingRecords != 0 || info.VanishedRecords != 3 {
		t.Fatalf("unexpected wipe info: %+v", info)
	}
	if info.NewLiveComments != 0 || info.NewLiveRecords != 0 {
		t.Fatalf("unexpected new counts: %+v", info)
	}
	var codes, ids int
	for _, tg := range info.Targets {
		switch tg.Kind {
		case SanctionTargetCode:
			codes++
		case SanctionTargetIdentifier:
			ids++
		}
	}
	if codes != 3 || ids != 3 {
		t.Fatalf("targets = %d codes / %d identifiers, want 3/3", codes, ids)
	}
	// Located by special prefix keys.
	found := map[string]bool{}
	for _, tg := range info.Targets {
		found[tg.Kind+":"+tg.Key] = true
	}
	if !found["code:"+strings.ToUpper(testCode(1))] || !found["identifier:id:user1"] {
		t.Fatalf("missing expected targets: %v", found)
	}

	// Wipe detected when old comments are gone and new ones appeared.
	replaced := &Snapshot{Post: testPost("eft", "1"), Comments: []Comment{
		codeComment("100", testCode(100), "user100", "new"),
		codeComment("101", testCode(101), "user101", "new"),
	}}
	info = detectWipe(prev, replaced)
	if info == nil || info.NewLiveComments != 2 || info.NewLiveRecords != 2 {
		t.Fatalf("expected wipe with 2 new live comments, got %+v", info)
	}

	// Not enough previous comments.
	small := &Snapshot{Post: testPost("eft", "1"), Comments: prev.Comments[:2]}
	if got := detectWipe(small, empty); got != nil {
		t.Fatalf("2 previous code comments must not trigger, got %+v", got)
	}
	// Different post.
	other := &Snapshot{Post: testPost("eft", "2")}
	if got := detectWipe(prev, other); got != nil {
		t.Fatal("different post must not trigger wipe")
	}
	if got := detectWipe(nil, empty); got != nil {
		t.Fatal("nil previous snapshot must not trigger wipe")
	}

	// Partial: 1 of 5 survives = 80% vanished -> triggers.
	five := &Snapshot{Post: testPost("eft", "10")}
	for i := 1; i <= 5; i++ {
		five.Comments = append(five.Comments, codeComment(fmt.Sprintf("%d", i), testCode(i), fmt.Sprintf("u%d", i), "n"))
	}
	oneLeft := &Snapshot{Post: testPost("eft", "10"), Comments: []Comment{five.Comments[0]}}
	info = detectWipe(five, oneLeft)
	if info == nil || info.VanishedRecords != 4 || info.SurvivingRecords != 1 || info.VanishedComments != 4 {
		t.Fatalf("expected 80%% wipe trigger, got %+v", info)
	}
	// Partial: 2 of 5 survive = 60% vanished -> no trigger.
	twoLeft := &Snapshot{Post: testPost("eft", "10"), Comments: []Comment{five.Comments[0], five.Comments[1]}}
	if got := detectWipe(five, twoLeft); got != nil {
		t.Fatalf("60%% vanished must not trigger, got %+v", got)
	}
}

func TestWipeSanctionsReappearAndAnalysis(t *testing.T) {
	now := time.Date(2026, 12, 30, 13, 0, 0, 0, time.UTC)
	ledger := &Ledger{}
	info := &WipeInfo{
		GalleryID:        "eft",
		PostNo:           "1",
		PostTitle:        "test post",
		PostURL:          "https://gall.dcinside.com/mgallery/board/view/?id=eft&no=1",
		PrevLiveComments: 3,
		VanishedComments: 3,
		PrevLiveRecords:  3,
		VanishedRecords:  3,
		Targets: []sanctionTarget{
			{Kind: SanctionTargetCode, Key: codeKey(testCode(1)), Value: testCode(1)},
			{Kind: SanctionTargetCode, Key: codeKey(testCode(2)), Value: testCode(2)},
			{Kind: SanctionTargetIdentifier, Key: "id:user1", Value: "user1", Nickname: "nick1"},
			{Kind: SanctionTargetIdentifier, Key: "id:user2", Value: "user2", Nickname: "nick2"},
		},
	}
	res := applyWipeSanctions(ledger, info, now)
	if res == nil || res.RoundID == "" || res.CodeCount != 2 || res.IdentifierCount != 2 || res.SanctionCount != 4 {
		t.Fatalf("unexpected wipe result: %+v", res)
	}
	if len(ledger.Rounds) != 1 || len(ledger.Sanctions) != 4 {
		t.Fatalf("rounds=%d sanctions=%d", len(ledger.Rounds), len(ledger.Sanctions))
	}
	for _, s := range ledger.Sanctions {
		if s.RoundID != res.RoundID {
			t.Fatalf("sanction %s not linked to round", s.ID)
		}
	}

	// Manual second sanction on the same code increments the count.
	added, skipped := addSanctionEntries(ledger, []sanctionTarget{{Kind: SanctionTargetCode, Key: codeKey(testCode(1)), Value: testCode(1)}}, "", "2차 제재", now.Add(time.Hour))
	if added != 1 || skipped != 0 {
		t.Fatalf("manual add = %d/%d", added, skipped)
	}

	// Snapshot where old code 1 is posted again by old user1 (different comment no).
	snap := &Snapshot{Post: testPost("eft", "1"), Comments: []Comment{
		codeComment("50", testCode(1), "user1", "nick1"),
		codeComment("51", testCode(3), "user3", "nick3"),
	}}
	sums, _ := buildSanctionSummaries(ledger, snap)
	if len(sums) != 4 {
		t.Fatalf("targets = %d, want 4", len(sums))
	}
	reapp := 0
	for _, s := range sums {
		if s.Reappeared {
			reapp++
			if s.TargetKind == SanctionTargetCode && s.TargetKey == codeKey(testCode(1)) && s.Count != 2 {
				t.Fatalf("code1 count = %d, want 2", s.Count)
			}
			if len(s.CurrentRefs) != 1 || s.CurrentRefs[0] != "#50" {
				t.Fatalf("unexpected refs for %s: %v", s.Target, s.CurrentRefs)
			}
		}
	}
	if reapp != 2 {
		t.Fatalf("reappeared = %d, want 2 (code1 + user1)", reapp)
	}

	an := analyze(snap, ledger, now)
	if an.Summary.SanctionTargets != 4 || an.Summary.SanctionCodeTargets != 2 || an.Summary.SanctionIDTargets != 2 {
		t.Fatalf("unexpected sanction summary: %+v", an.Summary)
	}
	if an.Summary.SanctionHitComments != 1 {
		t.Fatalf("sanction hit comments = %d, want 1", an.Summary.SanctionHitComments)
	}
	if len(an.Items[0].SanctionHits) != 2 {
		t.Fatalf("item #50 should hit code + identifier, got %+v", an.Items[0].SanctionHits)
	}
	if len(an.Items[1].SanctionHits) != 0 {
		t.Fatalf("item #51 should have no hits, got %+v", an.Items[1].SanctionHits)
	}
	var groupHits int
	for _, g := range an.Groups {
		if g.AuthorKey == "id:user1" {
			groupHits = len(g.SanctionHits)
		}
	}
	if groupHits != 2 {
		t.Fatalf("user1 group sanction hits = %d, want 2", groupHits)
	}
	if len(an.SanctionRounds) != 1 {
		t.Fatalf("analysis rounds = %d, want 1", len(an.SanctionRounds))
	}
}

func TestSanctionAddDeleteAndNormalization(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "data", "ledger.json")
	now := time.Now()

	// Hand-edited ledger with messy entries must be repaired on load.
	legacy := &Ledger{Version: 1, Sanctions: []Sanction{
		{ID: "", TargetKind: "CODE", TargetKey: " abc123 ", Note: strings.Repeat("가", 400)},
		{ID: "", TargetKind: "identifier", TargetKey: "id:user1", Target: "", CreatedAt: now},
		{ID: "dup", TargetKind: "code", TargetKey: "XYZ", Target: "XYZ"},
		{ID: "dup", TargetKind: "code", TargetKey: "QQQ", Target: "QQQ"},
		{ID: "bad", TargetKind: "unknown", TargetKey: "zzz"},
	}}
	if err := saveLedger(path, legacy); err != nil {
		t.Fatal(err)
	}
	l, err := loadLedger(path)
	if err != nil {
		t.Fatal(err)
	}
	if l.Version != 2 {
		t.Fatalf("version = %d, want 2", l.Version)
	}
	if len(l.Sanctions) != 4 {
		t.Fatalf("sanctions = %d, want 4 (invalid dropped, duplicate id split)", len(l.Sanctions))
	}
	ids := map[string]bool{}
	for _, s := range l.Sanctions {
		if ids[s.ID] || s.ID == "" {
			t.Fatalf("bad id %q", s.ID)
		}
		ids[s.ID] = true
		if len([]rune(s.Note)) > 300 {
			t.Fatalf("note not truncated: %d runes", len([]rune(s.Note)))
		}
		if s.TargetKind == SanctionTargetCode && s.Target == "abc123" && s.TargetKey != "ABC123" {
			t.Fatalf("code key not normalized: %q", s.TargetKey)
		}
		if s.TargetKind == SanctionTargetIdentifier && s.Target != "user1" {
			t.Fatalf("identifier display = %q", s.Target)
		}
	}

	// Manual add: repeated entries are allowed and counted.
	l = &Ledger{}
	targets := []sanctionTarget{
		{Kind: SanctionTargetCode, Key: codeKey(testCode(1)), Value: testCode(1)},
		{Kind: SanctionTargetIdentifier, Key: "id:user1", Value: "user1", Nickname: "n"},
	}
	if a, _ := addSanctionEntries(l, targets, "", "1차", now); a != 2 {
		t.Fatalf("first add = %d, want 2", a)
	}
	if a, _ := addSanctionEntries(l, targets, "", "2차", now.Add(time.Minute)); a != 2 {
		t.Fatalf("second add = %d, want 2", a)
	}
	if a, _ := addSanctionEntries(l, targets[:1], "r1", "", now); a != 1 {
		t.Fatalf("round add = %d, want 1", a)
	}
	if a, _ := addSanctionEntries(l, targets[:1], "r1", "", now); a != 0 {
		t.Fatalf("duplicate in same round should be skipped, got %d", a)
	}
	l.Rounds = append(l.Rounds, SanctionRound{ID: "r1", Kind: SanctionRoundWipe, DetectedAt: now})
	sums, _ := buildSanctionSummaries(l, nil)
	for _, s := range sums {
		if s.TargetKind == SanctionTargetCode && s.Count != 3 {
			t.Fatalf("code count = %d, want 3", s.Count)
		}
		if s.TargetKind == SanctionTargetIdentifier && s.Count != 2 {
			t.Fatalf("id count = %d, want 2", s.Count)
		}
	}
	if sums[0].LastNote != "2차" && sums[0].TargetKind == SanctionTargetCode {
		t.Fatalf("last note = %q, want 2차", sums[0].LastNote)
	}

	// Delete one entry by id leaves the rest.
	removed := deleteSanctions(l, l.Sanctions[0].ID, "", "", "", now)
	if removed != 1 || len(l.Sanctions) != 4 {
		t.Fatalf("delete by id removed %d, left %d", removed, len(l.Sanctions))
	}
	// (5 entries were added: 2 + 2 manual + 1 round entry.)
	// Delete the round: removes its entry and prunes the round.
	removed = deleteSanctions(l, "", "r1", "", "", now)
	if removed != 1 || len(l.Sanctions) != 3 || len(l.Rounds) != 0 {
		t.Fatalf("delete round removed %d, left sanctions=%d rounds=%d", removed, len(l.Sanctions), len(l.Rounds))
	}
	// Delete by target.
	removed = deleteSanctions(l, "", "", SanctionTargetCode, codeKey(testCode(1)), now)
	if removed != 1 || len(l.Sanctions) != 2 {
		t.Fatalf("delete by target removed %d, left %d", removed, len(l.Sanctions))
	}
	if got := deleteSanctions(l, "", "", SanctionTargetCode, "NOPE", now); got != 0 {
		t.Fatalf("deleting missing target = %d", got)
	}
}

func TestTargetParsing(t *testing.T) {
	code := testCode(1)
	url := "https://example.com/share?code=" + code + "&x=1"
	got := codeTargetsFromText(url + "\n" + code + "\n" + strings.ToLower(code))
	if len(got) != 1 || got[0].Key != strings.ToUpper(code) || got[0].Value != code {
		t.Fatalf("codeTargetsFromText = %+v", got)
	}
	pathURL := "https://example.com/share/" + code
	got = codeTargetsFromText(pathURL)
	if len(got) != 1 || got[0].Key != strings.ToUpper(code) {
		t.Fatalf("codeTargetsFromText(path URL) = %+v", got)
	}
	// Explicit code kind accepts non-standard short tokens too.
	got = codeTargetsFromText("shortcode1")
	if len(got) != 1 || got[0].Key != "SHORTCODE1" {
		t.Fatalf("codeTargetsFromText(short) = %+v", got)
	}
	// Auto mode only extracts the code portion from a URL-path code.
	auto, _ := autoTargetsFromText(nil, nil, pathURL)
	if len(auto) != 1 || auto[0].Kind != SanctionTargetCode || auto[0].Value != code {
		t.Fatalf("autoTargetsFromText(path URL) = %+v", auto)
	}
	// A short bare token is not a standard code, so auto mode records it as an
	// identifier; use explicit 코드 mode for custom code formats.
	auto, _ = autoTargetsFromText(nil, nil, "shorttoken")
	if len(auto) != 1 || auto[0].Kind != SanctionTargetIdentifier || auto[0].Key != "id:shorttoken" {
		t.Fatalf("autoTargetsFromText(short) = %+v", auto)
	}

	l := &Ledger{Records: []Record{
		{Code: testCode(2), CodeKey: codeKey(testCode(2)), AuthorKind: "식별코드", AuthorKey: "id:abc123", AuthorDisplay: "zz99yy", Nickname: "nick"},
		{Code: testCode(3), CodeKey: codeKey(testCode(3)), AuthorKind: "IP", AuthorKey: "ip:123.45", AuthorDisplay: "123.45"},
	}}
	// Auto mode: URL/code token -> code, masked id / IP -> identifier.
	targets, invalid := autoTargetsFromText(l, nil, url+"\nzz99yy\n123.45\n")
	if invalid != 0 || len(targets) != 3 {
		t.Fatalf("auto targets = %+v invalid=%d", targets, invalid)
	}
	if targets[0].Kind != SanctionTargetCode || targets[1].Key != "id:abc123" || targets[2].Key != "ip:123.45" {
		t.Fatalf("unexpected auto targets: %+v", targets)
	}
	// Resolve by raw id, prefixed key, identifier value, masked display, and unknown.
	for _, tok := range []string{"abc123", "id:abc123", "id:abc123", "zz99yy"} {
		tg, ok := resolveIdentifierTarget(l, nil, tok)
		if !ok || tg.Key != "id:abc123" {
			t.Fatalf("resolve(%q) = %+v ok=%v", tok, tg, ok)
		}
	}
	if tg, _ := resolveIdentifierTarget(l, nil, "999.88"); tg.Key != "ip:999.88" || tg.Value != "999.88" {
		t.Fatalf("unknown ip resolve = %+v", tg)
	}
	if tg, _ := resolveIdentifierTarget(l, nil, "newuser"); tg.Key != "id:newuser" {
		t.Fatalf("unknown id resolve = %+v", tg)
	}
}

func TestSanctionWorkbookSheets(t *testing.T) {
	now := time.Date(2026, 12, 30, 14, 0, 0, 0, time.UTC)
	snap := &Snapshot{Post: testPost("eft", "1"), Comments: []Comment{
		codeComment("1", testCode(1), "user1", "nick1"),
		codeComment("2", testCode(2), "user2", "nick2"),
	}}
	ledger := &Ledger{}
	updateLedgerFromSnapshot(ledger, snap, now)
	addSanctionEntries(ledger, []sanctionTarget{
		{Kind: SanctionTargetCode, Key: codeKey(testCode(1)), Value: testCode(1)},
		{Kind: SanctionTargetIdentifier, Key: "id:user2", Value: "maskuser2", Nickname: "nick2"},
	}, "", "메모", now)
	an := analyze(snap, ledger, now)

	dir := t.TempDir()
	full := filepath.Join(dir, "full.xlsx")
	if err := buildFullWorkbook(an, full); err != nil {
		t.Fatal(err)
	}
	dup := filepath.Join(dir, "dup.xlsx")
	if err := buildDuplicatesWorkbook(an, dup); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		path    string
		sheets  []string
		rowCols map[string]string // sheet -> header cell that must exist
	}{
		{full, []string{"요약", "전체기록", "식별자별정리", "중복이력", "코드별이력", "제재이력"}, map[string]string{"전체기록": "M1=제재 이력", "식별자별정리": "O1=제재 이력", "중복이력": "N1=제재 이력", "코드별이력": "E1=제재 횟수"}},
		{dup, []string{"요약", "중복이력", "제재이력"}, map[string]string{"중복이력": "N1=제재 이력"}},
	} {
		f, err := excelize.OpenFile(tc.path)
		if err != nil {
			t.Fatal(err)
		}
		list := f.GetSheetList()
		for _, want := range tc.sheets {
			found := false
			for _, s := range list {
				if s == want {
					found = true
				}
			}
			if !found {
				t.Fatalf("%s missing sheet %s (have %v)", tc.path, want, list)
			}
		}
		for sheet, spec := range tc.rowCols {
			parts := strings.SplitN(spec, "=", 2)
			v, _ := f.GetCellValue(sheet, parts[0])
			if v != parts[1] {
				t.Fatalf("%s %s/%s = %q, want %q", tc.path, sheet, parts[0], v, parts[1])
			}
		}
		// 제재이력 sheet has one row per target (code + identifier here).
		rows, err := f.GetRows("제재이력")
		if err != nil {
			t.Fatal(err)
		}
		if len(rows) != 3 {
			t.Fatalf("%s 제재이력 rows = %d, want 3 (header + 2 targets)", tc.path, len(rows))
		}
		f.Close()
	}
}
