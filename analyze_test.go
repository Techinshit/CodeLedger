// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0
// Required Notice: Copyright Techinshit (https://github.com/Techinshit)

package main

import (
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestHistoryDuplicateGraceRules(t *testing.T) {
	base := time.Date(2026, 12, 30, 11, 0, 0, 0, time.Local) // matches codeComment's Date in time.Local
	mkRecord := func(postNo, authorKey string, lastSeen time.Time) Record {
		kind := "IP"
		if strings.HasPrefix(authorKey, "id:") {
			kind = "식별코드"
		}
		return Record{
			Code:          testCode(1),
			CodeKey:       codeKey(testCode(1)),
			GalleryID:     "eft",
			PostNo:        postNo,
			CommentNo:     "old",
			AuthorKind:    kind,
			AuthorKey:     authorKey,
			AuthorDisplay: IdentifierValue(authorKey),
			FirstSeenAt:   lastSeen.Add(-time.Hour),
			LastSeenAt:    lastSeen,
			SeenRuns:      1,
		}
	}

	cases := []struct {
		name        string
		userID      string // empty -> anonymous IP comment (123.45)
		oldPostNo   string
		oldAuthor   string
		lastSeen    time.Time
		wantHistory bool
	}{
		{"other author long gap same post", "user1", "1", "id:other", base.Add(-2*time.Hour - time.Second), true},
		{"other author exactly 2h same post", "user1", "1", "id:other", base.Add(-2 * time.Hour), false},
		{"other author 30m gap same post", "user1", "1", "id:other", base.Add(-30 * time.Minute), false},
		{"other author 10m gap other post", "user1", "2", "id:other", base.Add(-10 * time.Minute), true},
		{"new comment older than last seen", "user1", "1", "id:other", base.Add(10 * time.Minute), true},
		{"same fixed id author long gap same post", "user1", "1", "id:user1", base.Add(-48 * time.Hour), false},
		{"same fixed id author other post", "user1", "2", "id:user1", base.Add(-48 * time.Hour), false},
		{"same ip author long gap still flagged", "", "1", "ip:123.45", base.Add(-5 * time.Hour), true},
		{"ip author short gap same post uses 2h rule", "", "1", "ip:123.45", base.Add(-30 * time.Minute), false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			snap := &Snapshot{
				Post:     testPost("eft", "1"),
				Comments: []Comment{codeComment("1", testCode(1), tc.userID, "nick")},
			}
			ledger := &Ledger{Records: []Record{mkRecord(tc.oldPostNo, tc.oldAuthor, tc.lastSeen)}}
			an := analyze(snap, ledger, base)
			it := an.Items[0]
			if it.DupHistory != tc.wantHistory {
				t.Fatalf("DupHistory = %v, want %v (judge=%s matches=%d)", it.DupHistory, tc.wantHistory, it.Judge, len(it.HistoryMatches))
			}
			if tc.wantHistory {
				if it.Judge != JudgeDupHistory {
					t.Fatalf("Judge = %q, want %q", it.Judge, JudgeDupHistory)
				}
				if len(it.HistoryMatches) != 1 || it.HistoryMatches[0].AuthorKey != tc.oldAuthor {
					t.Fatalf("HistoryMatches = %+v", it.HistoryMatches)
				}
				if len(an.DuplicateCodes) != 1 || an.DuplicateCodes[0].PastCount != 1 || an.DuplicateCodes[0].TotalCount != 2 {
					t.Fatalf("DuplicateCodes = %+v", an.DuplicateCodes)
				}
				if an.Summary.DupHistory != 1 {
					t.Fatalf("Summary.DupHistory = %d, want 1", an.Summary.DupHistory)
				}
			} else {
				if it.Judge != JudgeNormal || len(it.HistoryMatches) != 0 {
					t.Fatalf("Judge = %q, matches = %+v; want normal with no history", it.Judge, it.HistoryMatches)
				}
				if len(an.DuplicateCodes) != 0 || an.Summary.DupHistory != 0 {
					t.Fatalf("DuplicateCodes = %+v, Summary.DupHistory = %d; want none", an.DuplicateCodes, an.Summary.DupHistory)
				}
			}
		})
	}
}

func TestHistoryExemptionMixedMatches(t *testing.T) {
	base := time.Date(2026, 12, 30, 11, 0, 0, 0, time.Local)
	mkRecord := func(commentNo, authorKey string, lastSeen time.Time) Record {
		return Record{
			Code:          testCode(1),
			CodeKey:       codeKey(testCode(1)),
			GalleryID:     "eft",
			PostNo:        "1",
			CommentNo:     commentNo,
			AuthorKind:    "식별코드",
			AuthorKey:     authorKey,
			AuthorDisplay: IdentifierValue(authorKey),
			FirstSeenAt:   lastSeen.Add(-time.Hour),
			LastSeenAt:    lastSeen,
			SeenRuns:      1,
		}
	}
	// The current comment is by user1. One old record is by the same author,
	// one is a quick re-upload in the same post, and one is a genuine repost.
	ledger := &Ledger{Records: []Record{
		mkRecord("a", "id:user1", base.Add(-time.Hour)),
		mkRecord("b", "id:other1", base.Add(-10*time.Minute)),
		mkRecord("c", "id:other2", base.Add(-10*time.Hour)),
	}}
	snap := &Snapshot{
		Post:     testPost("eft", "1"),
		Comments: []Comment{codeComment("1", testCode(1), "user1", "nick")},
	}
	an := analyze(snap, ledger, base)
	it := an.Items[0]
	if !it.DupHistory || it.Judge != JudgeDupHistory {
		t.Fatalf("DupHistory = %v, Judge = %q", it.DupHistory, it.Judge)
	}
	if len(it.HistoryMatches) != 1 || it.HistoryMatches[0].AuthorKey != "id:other2" {
		t.Fatalf("HistoryMatches = %+v, want only id:other2", it.HistoryMatches)
	}
	if len(an.DuplicateCodes) != 1 || an.DuplicateCodes[0].PastCount != 1 || an.DuplicateCodes[0].TotalCount != 2 {
		t.Fatalf("DuplicateCodes = %+v", an.DuplicateCodes)
	}
}

func TestFullIdentifierDisplayAndNormalization(t *testing.T) {
	c := Comment{No: "1", UserID: "fulluser123", MaskedID: "fullus**", Nickname: "nick"}
	kind, key, display := c.Identity()
	if kind != "식별코드" || key != "id:fulluser123" || display != "fulluser123" {
		t.Fatalf("Identity = %q, %q, %q", kind, key, display)
	}

	base := time.Date(2026, 12, 30, 11, 0, 0, 0, time.Local)
	lastSeen := base.Add(-10 * time.Hour)
	path := filepath.Join(t.TempDir(), "data", "ledger.json")
	legacy := &Ledger{
		Records: []Record{{
			Code:          testCode(1),
			CodeKey:       codeKey(testCode(1)),
			GalleryID:     "eft",
			PostNo:        "1",
			CommentNo:     "old",
			AuthorKind:    "식별코드",
			AuthorKey:     "id:fulluser123",
			AuthorDisplay: "fullus**",
			UserID:        "fulluser123",
			FirstSeenAt:   lastSeen.Add(-time.Hour),
			LastSeenAt:    lastSeen,
			SeenRuns:      1,
		}},
		Sanctions: []Sanction{{
			ID:         "s1",
			TargetKind: SanctionTargetIdentifier,
			TargetKey:  "id:fulluser123",
			Target:     "fullus**",
			CreatedAt:  lastSeen,
		}},
	}
	if err := saveLedger(path, legacy); err != nil {
		t.Fatal(err)
	}
	l, err := loadLedger(path)
	if err != nil {
		t.Fatal(err)
	}
	if l.Records[0].AuthorDisplay != "fulluser123" {
		t.Fatalf("record display after load = %q, want fulluser123", l.Records[0].AuthorDisplay)
	}
	if l.Sanctions[0].Target != "fulluser123" {
		t.Fatalf("sanction target after load = %q, want fulluser123", l.Sanctions[0].Target)
	}

	// A genuine repost by another author shows the full ID in history matches too.
	snap := &Snapshot{
		Post:     testPost("eft", "1"),
		Comments: []Comment{codeComment("1", testCode(1), "otheruser", "other")},
	}
	an := analyze(snap, l, base)
	it := an.Items[0]
	if it.AuthorDisplay != "otheruser" || strings.Contains(it.AuthorDisplay, "*") {
		t.Fatalf("comment display = %q, want full otheruser", it.AuthorDisplay)
	}
	if !it.DupHistory || len(it.HistoryMatches) != 1 || it.HistoryMatches[0].AuthorDisplay != "fulluser123" {
		t.Fatalf("history match display = %+v", it.HistoryMatches)
	}

	// Tables show the full ID, while the legacy masked form remains accepted
	// for snapshots collected before this change.
	snapLegacy := &Snapshot{Comments: []Comment{{UserID: "fulluser123", MaskedID: "fullus**"}}}
	for _, tok := range []string{"fulluser123", "id:fulluser123", "fullus**"} {
		tg, ok := resolveIdentifierTarget(l, snapLegacy, tok)
		if !ok || tg.Key != "id:fulluser123" || tg.Value != "fulluser123" {
			t.Fatalf("resolve(%q) = %+v, %v", tok, tg, ok)
		}
	}
}
