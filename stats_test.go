// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0
// Required Notice: Copyright Techinshit (https://github.com/Techinshit)

package main

import (
	"testing"
	"time"
)

func TestBuildGUIStats(t *testing.T) {
	t0 := time.Date(2026, 12, 30, 12, 0, 0, 0, time.UTC)
	rec := func(code, gallery, post, comment, author string, at time.Time, nick string) Record {
		r := testRecord(code, gallery, post, comment, author)
		r.Nickname = nick
		r.FirstSeenAt = at
		r.LastSeenAt = at
		return r
	}
	ledger := &Ledger{
		Records: []Record{
			rec(testCode(1), "eft", "1", "10", "id:alice", t0, "앨리스"),
			rec(testCode(2), "eft", "1", "10", "id:alice", t0.Add(time.Hour), "앨리스2"),
			rec(testCode(1), "eft", "2", "20", "id:bob", t0.Add(6*time.Hour), "밥"),
		},
		Sanctions: []Sanction{
			{ID: "s1", TargetKind: SanctionTargetCode, TargetKey: codeKey(testCode(1)), Target: testCode(1), CreatedAt: t0.Add(10 * time.Hour)},
			{ID: "s2", TargetKind: SanctionTargetCode, TargetKey: codeKey(testCode(1)), Target: testCode(1), CreatedAt: t0.Add(12 * time.Hour)},
			{ID: "s3", TargetKind: SanctionTargetIdentifier, TargetKey: "id:alice", Target: "alice", CreatedAt: t0.Add(11 * time.Hour)},
		},
		Exclusions: []Exclusion{
			{ID: "e1", Kind: ExclusionHistory, GalleryID: "eft", PostNo: "1", CommentNo: "10"},
			{ID: "e2", Kind: ExclusionSanction, TargetKind: SanctionTargetCode, TargetKey: codeKey(testCode(2))},
		},
	}

	st := buildGUIStats(ledger, t0.Add(24*time.Hour))
	if st.TotalRecords != 3 || st.TotalUniqueCodes != 2 || st.TotalDuplicateCodes != 1 ||
		st.TotalIdentifiers != 2 || st.TotalPosts != 2 || st.TotalMultiCodeAuthors != 1 {
		t.Fatalf("totals = %+v", st)
	}
	if st.TotalSanctionEntries != 3 || st.TotalSanctionTargets != 2 {
		t.Fatalf("sanction totals entries=%d targets=%d", st.TotalSanctionEntries, st.TotalSanctionTargets)
	}
	if st.TotalExclusions != 2 || st.HistoryExclusions != 1 || st.SanctionExclusions != 1 {
		t.Fatalf("exclusion totals = %+v", st)
	}
	if len(st.SanctionReoffend) != 1 {
		t.Fatalf("reoffend events = %+v, want only code with 2 entries", st.SanctionReoffend)
	}
	ev := st.SanctionReoffend[0]
	if ev.TargetKind != SanctionTargetCode || ev.Count != 2 || len(ev.IntervalsHours) != 1 ||
		ev.IntervalsHours[0] != 2 || ev.AvgIntervalHr != 2 || st.AvgReoffendHours != 2 {
		t.Fatalf("reoffend event = %+v avg=%v", ev, st.AvgReoffendHours)
	}
	if len(st.CodeRecurrences) != 1 {
		t.Fatalf("code recurrences = %+v", st.CodeRecurrences)
	}
	cr := st.CodeRecurrences[0]
	if cr.Code != testCode(1) || cr.Count != 2 || cr.UniqueAuthors != 2 || cr.AvgIntervalDays != 0.25 {
		t.Fatalf("code recurrence = %+v", cr)
	}
	// alice submitted two codes; bob submitted one code on one post and has no sanctions.
	if len(st.RepeatIdentifiers) != 1 {
		t.Fatalf("repeat identifiers = %+v", st.RepeatIdentifiers)
	}
	rid := st.RepeatIdentifiers[0]
	if rid.Identifier != "alice" || rid.UniqueCodes != 2 || rid.Posts != 1 || rid.Comments != 1 ||
		rid.Records != 2 || rid.SanctionCount != 1 || len(rid.Nicknames) != 2 {
		t.Fatalf("repeat identifier = %+v", rid)
	}
	if len(st.Posts) != 2 {
		t.Fatalf("post stats = %+v", st.Posts)
	}
	byPost := map[string]guiPostStat{}
	for _, p := range st.Posts {
		byPost[p.PostNo] = p
	}
	if p1 := byPost["1"]; p1.Records != 2 || p1.UniqueCodes != 2 || p1.UniqueAuthors != 1 || p1.Comments != 1 {
		t.Fatalf("post 1 stats = %+v", p1)
	}
	if p2 := byPost["2"]; p2.Records != 1 || p2.UniqueCodes != 1 || p2.UniqueAuthors != 1 || p2.Comments != 1 {
		t.Fatalf("post 2 stats = %+v", p2)
	}
	// Records at t0 and t0+6h can fall on the same local day or cross local midnight
	// depending on the machine's timezone, so aggregate the per-day buckets.
	if len(st.Daily) == 0 || len(st.Daily) > 2 {
		t.Fatalf("daily buckets = %+v", st.Daily)
	}
	var dailyRecords, dailyComments, dailyPosts int
	for _, d := range st.Daily {
		if d.Date == "" {
			t.Fatalf("daily bucket with empty date: %+v", st.Daily)
		}
		dailyRecords += d.Records
		dailyComments += d.Comments
		dailyPosts += d.Posts
	}
	if dailyRecords != 3 || dailyComments != 2 || dailyPosts != 2 {
		t.Fatalf("daily totals records=%d comments=%d posts=%d (%+v)", dailyRecords, dailyComments, dailyPosts, st.Daily)
	}

	// Nil and empty ledgers return valid zero values with non-nil slices.
	empty := buildGUIStats(nil, t0)
	if empty.TotalRecords != 0 || empty.SanctionReoffend == nil || empty.CodeRecurrences == nil || empty.RepeatIdentifiers == nil || empty.Posts == nil || empty.Daily == nil {
		t.Fatalf("nil ledger stats = %+v", empty)
	}
}
