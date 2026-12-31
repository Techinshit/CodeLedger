// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0
// Required Notice: Copyright Techinshit (https://github.com/Techinshit)

package main

import (
	"testing"
	"time"
)

func TestHistoryExclusionSuppressesDuplicateAndCanBeRemoved(t *testing.T) {
	now := time.Date(2026, 12, 30, 12, 0, 0, 0, time.UTC)
	old := now.Add(-72 * time.Hour)
	snap := &Snapshot{
		Post:     testPost("eft", "1"),
		Comments: []Comment{codeComment("11", testCode(1), "alice", "앨리스")},
	}
	ledger := &Ledger{Records: []Record{{
		Code: testCode(1), CodeKey: codeKey(testCode(1)),
		GalleryID: "eft", PostNo: "1", CommentNo: "10",
		AuthorKind: "식별코드", AuthorKey: "id:other", AuthorDisplay: "other",
		FirstSeenAt: old, LastSeenAt: old, SeenRuns: 1,
	}}}

	an := analyze(snap, ledger, now)
	if !an.Items[0].DupHistory || an.Summary.DupHistory != 1 || an.Items[0].HistoryExcluded {
		t.Fatalf("baseline analysis = item %+v summary %+v", an.Items[0], an.Summary)
	}

	// Exclusions are keyed by the *current* snapshot comment.
	e, ok := addHistoryExclusion(ledger, " eft ", " 1 ", " 11 ", "  본인 재업로드  ", now)
	if !ok || e.ID == "" || e.Kind != ExclusionHistory || e.Memo != "본인 재업로드" {
		t.Fatalf("addHistoryExclusion = %+v, %v", e, ok)
	}
	if _, ok := addHistoryExclusion(ledger, "", "1", "11", "x", now); ok {
		t.Fatal("missing gallery id should be rejected")
	}
	// Re-adding updates the memo without adding a duplicate.
	e2, ok := addHistoryExclusion(ledger, "eft", "1", "11", "수정 메모", now)
	if !ok || e2.ID != e.ID || len(ledger.Exclusions) != 1 || e2.Memo != "수정 메모" {
		t.Fatalf("re-add = %+v, exclusions=%+v", e2, ledger.Exclusions)
	}

	an = analyze(snap, ledger, now)
	it := an.Items[0]
	if it.DupHistory || !it.HistoryExcluded || it.ExclusionMemo != "수정 메모" || len(it.HistoryMatches) != 0 {
		t.Fatalf("after exclusion item = %+v", it)
	}
	if an.Summary.DupHistory != 0 || an.Summary.HistoryExcluded != 1 {
		t.Fatalf("after exclusion summary = %+v", an.Summary)
	}

	if !removeHistoryExclusion(ledger, "eft", "1", "11", now) {
		t.Fatal("removeHistoryExclusion returned false")
	}
	if removeHistoryExclusion(ledger, "eft", "1", "11", now) {
		t.Fatal("second remove should return false")
	}
	an = analyze(snap, ledger, now)
	if !an.Items[0].DupHistory || an.Summary.HistoryExcluded != 0 {
		t.Fatalf("after removing exclusion item=%+v summary=%+v", an.Items[0], an.Summary)
	}
}

func TestSanctionExclusionSuppressesHitsAndReappearance(t *testing.T) {
	now := time.Date(2026, 12, 30, 12, 0, 0, 0, time.UTC)
	snap := &Snapshot{
		Post:     testPost("eft", "1"),
		Comments: []Comment{codeComment("10", testCode(1), "alice", "앨리스")},
	}
	ledger := &Ledger{Sanctions: []Sanction{
		{ID: "s1", TargetKind: SanctionTargetCode, TargetKey: codeKey(testCode(1)), Target: testCode(1), CreatedAt: now},
	}}

	an := analyze(snap, ledger, now)
	if len(an.Items[0].SanctionHits) != 1 || an.Summary.SanctionHitComments != 1 || an.Summary.SanctionExcludedTargets != 0 {
		t.Fatalf("baseline summary=%+v hits=%+v", an.Summary, an.Items[0].SanctionHits)
	}

	e, ok := addSanctionExclusion(ledger, "code", "  "+testCode(1)+"  ", " 오탐 ", now)
	if !ok || e.TargetKey != codeKey(testCode(1)) || e.Kind != ExclusionSanction || e.Memo != "오탐" {
		t.Fatalf("addSanctionExclusion = %+v, %v", e, ok)
	}
	if _, ok := addSanctionExclusion(ledger, "bogus", "x", "", now); ok {
		t.Fatal("bogus target kind should be rejected")
	}
	// Normalization dedupes case-insensitive code keys.
	e2, ok := addSanctionExclusion(ledger, "CODE", codeKey(testCode(1)), "메모2", now)
	if !ok || e2.ID != e.ID || len(ledger.Exclusions) != 1 {
		t.Fatalf("normalized re-add = %+v exclusions=%+v", e2, ledger.Exclusions)
	}

	an = analyze(snap, ledger, now)
	if len(an.Items[0].SanctionHits) != 0 || an.Summary.SanctionHitComments != 0 || an.Summary.SanctionExcludedTargets != 1 {
		t.Fatalf("after exclusion summary=%+v hits=%+v", an.Summary, an.Items[0].SanctionHits)
	}
	targets, _ := buildSanctionSummaries(ledger, snap)
	if len(targets) != 1 || !targets[0].Excluded || targets[0].ExclusionMemo != "메모2" || targets[0].Reappeared {
		t.Fatalf("sanction summaries = %+v", targets)
	}
	// Excluded targets are still present and survive reload normalization.
	ledger.Exclusions = append(ledger.Exclusions, Exclusion{ID: "x-keep", Kind: ExclusionSanction, TargetKind: SanctionTargetIdentifier, TargetKey: "id:alice", Memo: "id"})
	normalizeExclusions(ledger)
	if len(ledger.Exclusions) != 2 {
		t.Fatalf("normalized exclusions = %+v", ledger.Exclusions)
	}
	if !removeSanctionExclusion(ledger, "code", testCode(1), now) {
		t.Fatal("removeSanctionExclusion returned false")
	}
	if removeSanctionExclusion(ledger, "code", testCode(1), now) {
		t.Fatal("second removeSanctionExclusion should return false")
	}
	an = analyze(snap, ledger, now)
	if len(an.Items[0].SanctionHits) != 1 || an.Summary.SanctionExcludedTargets != 0 {
		t.Fatalf("after remove exclusion summary=%+v hits=%+v", an.Summary, an.Items[0].SanctionHits)
	}
}

func TestRemoveExclusionByID(t *testing.T) {
	now := time.Date(2026, 12, 30, 12, 0, 0, 0, time.UTC)
	l := &Ledger{}
	a, _ := addHistoryExclusion(l, "eft", "1", "10", "a", now)
	b, _ := addSanctionExclusion(l, SanctionTargetIdentifier, "id:alice", "b", now)
	if a.ID == b.ID {
		t.Fatalf("exclusion IDs collided: %q", a.ID)
	}
	if !removeExclusionByID(l, b.ID, now) || len(l.Exclusions) != 1 || l.Exclusions[0].ID != a.ID {
		t.Fatalf("after remove by id = %+v", l.Exclusions)
	}
	if removeExclusionByID(l, "missing", now) {
		t.Fatal("removeExclusionByID(missing) = true")
	}
}
