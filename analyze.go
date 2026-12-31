// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0
// Required Notice: Copyright Techinshit (https://github.com/Techinshit)

package main

import (
	"fmt"
	"sort"
	"strings"
	"time"
)

func commentID(galleryID, postNo, commentNo string) string {
	return galleryID + "\x1f" + postNo + "\x1f" + commentNo
}

// uniqueCodeKeys returns the distinct comparison keys of a comment's codes in
// first-seen order.
func uniqueCodeKeys(c Comment) []string {
	var keys []string
	seen := map[string]bool{}
	for _, code := range c.Codes {
		k := codeKey(code)
		if k == "" || seen[k] {
			continue
		}
		seen[k] = true
		keys = append(keys, k)
	}
	return keys
}

// uniqueCodes mirrors uniqueCodeKeys but keeps the original code spelling.
func uniqueCodes(c Comment) []string {
	var codes []string
	seen := map[string]bool{}
	for _, code := range c.Codes {
		k := codeKey(code)
		if k == "" || seen[k] {
			continue
		}
		seen[k] = true
		codes = append(codes, code)
	}
	return codes
}

// historyGapExemption is how soon after a prior comment was last seen alive a
// new comment with the same code may appear in the same post before it is
// treated as the author re-uploading rather than a past-history duplicate.
const historyGapExemption = 2 * time.Hour

// historyMatchIgnored reports whether a ledger record outside the current
// snapshot should not count as a past-history duplicate for the current
// comment. Two cases are treated as the same author re-uploading their code:
//   - the record belongs to the same fixed user id ("id:") author, regardless
//     of elapsed time (partial IPs are shared by many people, so IP authors are
//     never matched by author);
//   - the record is from the same gallery/post and the new comment was written
//     between 0 and 2 hours after the record was last seen alive. LastSeenAt is
//     only a lower bound on when the old comment was deleted, so the actual
//     delete-to-reupload gap is guaranteed to be within 2 hours.
func historyMatchIgnored(post PostInfo, authorKey string, commentDate time.Time, commentDateOK bool, r Record) bool {
	if strings.HasPrefix(r.AuthorKey, "id:") && r.AuthorKey == authorKey {
		return true
	}
	if !commentDateOK || r.GalleryID != post.GalleryID || r.PostNo != post.PostNo {
		return false
	}
	if r.LastSeenAt.IsZero() {
		return false
	}
	gap := commentDate.Sub(r.LastSeenAt)
	return gap >= 0 && gap <= historyGapExemption
}

func parseCommentDateValue(s string) (time.Time, bool) {
	t, err := time.ParseInLocation("2006-01-02 15:04:05", strings.TrimSpace(s), time.Local)
	if err != nil {
		return time.Time{}, false
	}
	return t, true
}

// analyze compares the current snapshot with the persistent ledger.
//
// Duplicate semantics:
//   - 현재 중복: the same code appears 2+ times inside the current snapshot.
//   - 과거 이력 중복: the same code exists in the ledger outside the current
//     snapshot (a comment that has since been deleted/changed, or another post).
//     A record from the same fixed user id author, or from the same post when
//     the new comment was written within 2 hours after the record was last seen
//     alive, is treated as the author re-uploading and ignored.
//   - 복수 코드: one comment contains 2+ distinct codes.
//
// A ledger record that belongs to a comment still present in the snapshot is
// never treated as "past history" for that snapshot, so re-collecting the same
// post does not produce false positives.
func analyze(snapshot *Snapshot, ledger *Ledger, generatedAt time.Time) *Analysis {
	an := &Analysis{Post: snapshot.Post, GeneratedAt: generatedAt}
	n := len(snapshot.Comments)
	sanctionSummaries, sanctionByKey := buildSanctionSummaries(ledger, snapshot)
	histExclMemos := historyExclusionMap(ledger)

	// Quick records created from a comment carry Source "comment:<no>". Index
	// them by comment number so each comment's hits can report whether its
	// codes and identifier were already recorded from that comment.
	quickRecorded := map[string]map[string]bool{}
	for _, s := range ledger.Sanctions {
		if !strings.HasPrefix(s.Source, "comment:") {
			continue
		}
		cno := strings.TrimPrefix(s.Source, "comment:")
		if cno == "" {
			continue
		}
		m := quickRecorded[cno]
		if m == nil {
			m = map[string]bool{}
			quickRecorded[cno] = m
		}
		m[sanctionHitKey(s.TargetKind, s.TargetKey)] = true
	}

	byCode := map[string][]int{}
	commentIDs := map[string]bool{}
	for i, c := range snapshot.Comments {
		if c.Deleted {
			continue
		}
		commentIDs[commentID(snapshot.Post.GalleryID, snapshot.Post.PostNo, c.No)] = true
		for _, k := range uniqueCodeKeys(c) {
			byCode[k] = append(byCode[k], i)
		}
	}

	// Ledger records outside the current snapshot, grouped by code key.
	pastByCode := map[string][]Record{}
	for _, r := range ledger.Records {
		if commentIDs[commentID(r.GalleryID, r.PostNo, r.CommentNo)] {
			continue
		}
		pastByCode[r.CodeKey] = append(pastByCode[r.CodeKey], r)
	}
	// Past records that survived the re-upload exemptions, kept per code so
	// the duplicate-code summary matches the per-comment 판정.
	keptPastByCode := map[string][]Record{}
	keptPastSeen := map[string]bool{}

	items := make([]AnalyzedComment, n)
	for i, c := range snapshot.Comments {
		kind, akey, display := c.Identity()
		it := AnalyzedComment{Comment: c, AuthorKind: kind, AuthorKey: akey, AuthorDisplay: display}
		keys := uniqueCodeKeys(c)
		live := !c.Deleted && len(keys) > 0
		quickSet := quickRecorded[c.No]
		commentHitFrom := func(s *SanctionSummary) SanctionHit {
			h := sanctionHitFrom(s)
			if quickSet[sanctionHitKey(h.TargetKind, h.TargetKey)] {
				h.QuickRecorded = true
			}
			return h
		}
		if live {
			it.MultiCode = len(keys) > 1
			orig := make(map[string]string, len(keys))
			for _, code := range c.Codes {
				k := codeKey(code)
				if _, ok := orig[k]; !ok {
					orig[k] = code
				}
			}
			commentDate, commentDateOK := parseCommentDateValue(c.Date)
			histMemo, histExcluded := histExclMemos[commentID(snapshot.Post.GalleryID, snapshot.Post.PostNo, c.No)]
			histSuppressed := false
			matchSet := map[string]bool{}
			histSeen := map[string]bool{}
			dupSeen := map[string]bool{}
			addDup := func(k string) {
				if !dupSeen[k] {
					dupSeen[k] = true
					it.DupCodes = append(it.DupCodes, orig[k])
				}
			}
			for _, k := range keys {
				if s, ok := sanctionByKey[sanctionHitKey(SanctionTargetCode, k)]; ok && !s.Excluded {
					it.SanctionHits = append(it.SanctionHits, commentHitFrom(s))
				}
				if len(byCode[k]) > 1 {
					it.DupCurrent = true
					addDup(k)
					for _, j := range byCode[k] {
						if j == i {
							continue
						}
						no := snapshot.Comments[j].No
						if !matchSet[no] {
							matchSet[no] = true
							it.CurrentMatchNos = append(it.CurrentMatchNos, no)
						}
					}
				}
				for _, r := range pastByCode[k] {
					rk := r.Key()
					if histSeen[rk] {
						continue
					}
					if historyMatchIgnored(snapshot.Post, it.AuthorKey, commentDate, commentDateOK, r) {
						continue
					}
					if histExcluded {
						histSuppressed = true
						continue
					}
					histSeen[rk] = true
					it.HistoryMatches = append(it.HistoryMatches, recordToHistoryMatch(r))
					it.DupHistory = true
					addDup(k)
					kk := k + "\x1f" + rk
					if !keptPastSeen[kk] {
						keptPastSeen[kk] = true
						keptPastByCode[k] = append(keptPastByCode[k], r)
					}
				}
			}
			if histSuppressed {
				it.HistoryExcluded = true
				it.ExclusionMemo = histMemo
			}
			if kind == "식별코드" || kind == "IP" {
				if s, ok := sanctionByKey[sanctionHitKey(SanctionTargetIdentifier, akey)]; ok && !s.Excluded {
					it.SanctionHits = append(it.SanctionHits, commentHitFrom(s))
				}
			}
			sort.SliceStable(it.HistoryMatches, func(a, b int) bool {
				ha, hb := it.HistoryMatches[a], it.HistoryMatches[b]
				if !ha.FirstSeenAt.Equal(hb.FirstSeenAt) {
					return ha.FirstSeenAt.Before(hb.FirstSeenAt)
				}
				if ha.Date != hb.Date {
					return ha.Date < hb.Date
				}
				if ha.PostNo != hb.PostNo {
					return ha.PostNo < hb.PostNo
				}
				return ha.CommentNo < hb.CommentNo
			})
		}
		switch {
		case c.Deleted:
			it.Judge = JudgeDeleted
		case !live:
			it.Judge = JudgeNoCode
		case it.DupCurrent && it.DupHistory:
			it.Judge = JudgeDupBoth
		case it.DupCurrent:
			it.Judge = JudgeDupCurrent
		case it.DupHistory:
			it.Judge = JudgeDupHistory
		case it.MultiCode:
			it.Judge = JudgeMultiCode
		default:
			it.Judge = JudgeNormal
		}
		items[i] = it
	}
	an.Items = items

	// ---- 식별자별 정리 -----------------------------------------------------
	type gbuilder struct {
		g            IdentifierGroup
		nickSeen     map[string]bool
		codeSeen     map[string]bool
		liveComments int
	}
	gmap := map[string]*gbuilder{}
	var gorder []string
	for _, it := range items {
		b, ok := gmap[it.AuthorKey]
		if !ok {
			b = &gbuilder{
				g: IdentifierGroup{
					AuthorKind: it.AuthorKind,
					AuthorKey:  it.AuthorKey,
					Identifier: IdentifierValue(it.AuthorKey),
					Display:    it.AuthorDisplay,
				},
				nickSeen: map[string]bool{},
				codeSeen: map[string]bool{},
			}
			gmap[it.AuthorKey] = b
			gorder = append(gorder, it.AuthorKey)
		}
		g := &b.g
		g.TotalComments++
		if !it.Deleted {
			b.liveComments++
		}
		if it.Nickname != "" && !b.nickSeen[it.Nickname] {
			b.nickSeen[it.Nickname] = true
			g.Nicknames = append(g.Nicknames, it.Nickname)
		}
		if it.Date != "" {
			if g.FirstDate == "" || it.Date < g.FirstDate {
				g.FirstDate = it.Date
			}
			if g.LastDate == "" || it.Date > g.LastDate {
				g.LastDate = it.Date
			}
		}
		if !it.Deleted && len(it.Codes) > 0 {
			codes := uniqueCodes(it.Comment)
			g.CodeComments++
			g.CodeCount += len(codes)
			for _, code := range codes {
				k := codeKey(code)
				if !b.codeSeen[k] {
					b.codeSeen[k] = true
					g.Codes = append(g.Codes, code)
				}
			}
			if it.DupCurrent {
				g.DupCurrent++
			}
			if it.DupHistory {
				g.DupHistory++
			}
			if it.MultiCode {
				g.MultiCodeComments++
			}
		}
	}
	groups := make([]IdentifierGroup, 0, len(gorder))
	multiSubmit := 0
	for _, k := range gorder {
		bg := gmap[k]
		g := bg.g
		g.UniqueCodes = len(g.Codes)
		var notes []string
		if g.UniqueCodes >= 2 {
			multiSubmit++
			notes = append(notes, fmt.Sprintf("고유 코드 %d개 제출(1인 1코드 위반 의심)", g.UniqueCodes))
		}
		if g.DupCurrent > 0 {
			notes = append(notes, fmt.Sprintf("현재 중복 %d건", g.DupCurrent))
		}
		if g.DupHistory > 0 {
			notes = append(notes, fmt.Sprintf("과거 이력 중복 %d건", g.DupHistory))
		}
		if g.MultiCodeComments > 0 {
			notes = append(notes, fmt.Sprintf("복수 코드 댓글 %d건", g.MultiCodeComments))
		}
		// Moderation history hits for this identifier: its own sanction
		// record (only when it still has visible comments) plus every code it
		// submitted that has a sanction record.
		idHits := 0
		if bg.liveComments > 0 {
			if s, ok := sanctionByKey[sanctionHitKey(SanctionTargetIdentifier, g.AuthorKey)]; ok && !s.Excluded {
				g.SanctionHits = append(g.SanctionHits, sanctionHitFrom(s))
				idHits++
			}
		}
		codeHits := 0
		for _, code := range g.Codes {
			if s, ok := sanctionByKey[sanctionHitKey(SanctionTargetCode, codeKey(code))]; ok && !s.Excluded {
				g.SanctionHits = append(g.SanctionHits, sanctionHitFrom(s))
				codeHits++
			}
		}
		if len(g.SanctionHits) > 0 {
			notes = append(notes, fmt.Sprintf("제재 이력 재등장(식별자 %d · 코드 %d)", idHits, codeHits))
		}
		g.Note = strings.Join(notes, " / ")
		groups = append(groups, g)
	}
	sort.SliceStable(groups, func(i, j int) bool {
		a, b := groups[i], groups[j]
		sa := a.UniqueCodes >= 2 || a.DupCurrent > 0 || a.DupHistory > 0 || a.MultiCodeComments > 0 || len(a.SanctionHits) > 0
		sb := b.UniqueCodes >= 2 || b.DupCurrent > 0 || b.DupHistory > 0 || b.MultiCodeComments > 0 || len(b.SanctionHits) > 0
		if sa != sb {
			return sa
		}
		if a.UniqueCodes != b.UniqueCodes {
			return a.UniqueCodes > b.UniqueCodes
		}
		if a.DupCurrent != b.DupCurrent {
			return a.DupCurrent > b.DupCurrent
		}
		if a.CodeComments != b.CodeComments {
			return a.CodeComments > b.CodeComments
		}
		if a.TotalComments != b.TotalComments {
			return a.TotalComments > b.TotalComments
		}
		return a.AuthorKey < b.AuthorKey
	})
	an.Groups = groups

	// ---- 요약 --------------------------------------------------------------
	var s Summary
	s.TotalComments = len(items)
	s.Ads = snapshot.Post.AdCount
	for _, it := range items {
		if it.IsReply {
			s.Replies++
		} else {
			s.TopLevel++
		}
		live := !it.Deleted && len(it.Codes) > 0
		if live {
			codes := uniqueCodes(it.Comment)
			s.CodeComments++
			s.CodeOccurrences += len(codes)
			if it.MultiCode {
				s.MultiCode++
			}
		}
		if it.HistoryExcluded {
			s.HistoryExcluded++
		}
		switch it.Judge {
		case JudgeDeleted:
			s.Deleted++
		case JudgeNoCode:
			s.NoCode++
		case JudgeNormal:
			s.Normal++
		case JudgeDupCurrent:
			s.DupCurrent++
		case JudgeDupHistory:
			s.DupHistory++
		case JudgeDupBoth:
			s.DupBoth++
		case JudgeMultiCode:
			s.JudgeMulti++
		}
	}
	s.UniqueCodes = len(byCode)
	s.Identifiers = len(groups)
	s.MultiSubmitIdentifiers = multiSubmit
	s.SanctionTargets = len(sanctionSummaries)
	for _, ss := range sanctionSummaries {
		switch ss.TargetKind {
		case SanctionTargetCode:
			s.SanctionCodeTargets++
		case SanctionTargetIdentifier:
			s.SanctionIDTargets++
		}
		if ss.Excluded {
			s.SanctionExcludedTargets++
		}
	}
	for _, it := range items {
		if len(it.SanctionHits) > 0 {
			s.SanctionHitComments++
		}
	}

	// ---- 중복 코드 목록 -----------------------------------------------------
	dupKeys := map[string]bool{}
	for k, v := range byCode {
		if len(v) > 1 {
			dupKeys[k] = true
		}
	}
	for k, v := range keptPastByCode {
		if len(v) > 0 && len(byCode[k]) > 0 {
			dupKeys[k] = true
		}
	}
	var dups []DuplicateCode
	for k := range dupKeys {
		cur := byCode[k]
		past := keptPastByCode[k]
		dc := DuplicateCode{PastCount: len(past), TotalCount: len(cur) + len(past)}
		for _, i := range cur {
			dc.CurrentNos = append(dc.CurrentNos, snapshot.Comments[i].No)
			for _, code := range snapshot.Comments[i].Codes {
				if codeKey(code) == k {
					dc.Code = code
					break
				}
			}
		}
		if dc.Code == "" && len(past) > 0 {
			dc.Code = past[0].Code
		}
		if dc.Code == "" {
			dc.Code = k
		}
		dups = append(dups, dc)
	}
	sort.SliceStable(dups, func(i, j int) bool {
		if dups[i].TotalCount != dups[j].TotalCount {
			return dups[i].TotalCount > dups[j].TotalCount
		}
		return dups[i].Code < dups[j].Code
	})
	an.DuplicateCodes = dups

	// ---- 코드별 누적 이력 ---------------------------------------------------
	rows := buildCodeHistoryRows(ledger)
	an.CodeHistory = rows
	s.LedgerRecords = len(ledger.Records)
	s.LedgerUniqueCodes = len(rows)
	for _, r := range rows {
		if r.Count > 1 {
			s.LedgerDuplicateCodes++
		}
	}
	an.Summary = s
	an.SanctionTargets = sanctionSummaries
	if ledger != nil {
		an.SanctionRounds = append([]SanctionRound{}, ledger.Rounds...)
	}
	return an
}

// DuplicateRowCount is the number of comments flagged as duplicates (current
// and/or past) and therefore listed in the 중복이력 sheet.
func (an *Analysis) DuplicateRowCount() int {
	cnt := 0
	for _, it := range an.Items {
		if it.DupCurrent || it.DupHistory {
			cnt++
		}
	}
	return cnt
}

func recordToHistoryMatch(r Record) HistoryMatch {
	return HistoryMatch{
		PostURL:       r.PostURL,
		PostTitle:     r.PostTitle,
		GalleryID:     r.GalleryID,
		GalleryName:   r.GalleryName,
		PostNo:        r.PostNo,
		CommentNo:     r.CommentNo,
		AuthorKind:    r.AuthorKind,
		AuthorKey:     r.AuthorKey,
		AuthorDisplay: r.AuthorDisplay,
		Nickname:      r.Nickname,
		Date:          r.Date,
		FirstSeenAt:   r.FirstSeenAt,
		LastSeenAt:    r.LastSeenAt,
		SeenRuns:      r.SeenRuns,
	}
}

// buildCodeHistoryRows groups all ledger records by code and sorts duplicate
// codes first.
func buildCodeHistoryRows(ledger *Ledger) []CodeHistoryRow {
	if ledger == nil {
		return nil
	}
	m := map[string]*CodeHistoryRow{}
	var order []string
	for _, r := range ledger.Records {
		row, ok := m[r.CodeKey]
		if !ok {
			row = &CodeHistoryRow{CodeKey: r.CodeKey, Code: r.Code}
			m[r.CodeKey] = row
			order = append(order, r.CodeKey)
		}
		row.Entries = append(row.Entries, r)
	}
	rows := make([]CodeHistoryRow, 0, len(order))
	for _, k := range order {
		row := m[k]
		row.Count = len(row.Entries)
		authors := map[string]bool{}
		for _, r := range row.Entries {
			authors[r.AuthorKey] = true
		}
		row.UniqueAuthors = len(authors)
		sort.SliceStable(row.Entries, func(a, b int) bool {
			ea, eb := row.Entries[a], row.Entries[b]
			if !ea.FirstSeenAt.Equal(eb.FirstSeenAt) {
				return ea.FirstSeenAt.Before(eb.FirstSeenAt)
			}
			if ea.Date != eb.Date {
				return ea.Date < eb.Date
			}
			if ea.PostNo != eb.PostNo {
				return ea.PostNo < eb.PostNo
			}
			return ea.CommentNo < eb.CommentNo
		})
		for i, e := range row.Entries {
			if i == 0 || (!e.FirstSeenAt.IsZero() && e.FirstSeenAt.Before(row.FirstSeen)) {
				row.FirstSeen = e.FirstSeenAt
			}
			if e.LastSeenAt.After(row.LastSeen) {
				row.LastSeen = e.LastSeenAt
			}
			if e.FirstSeenAt.After(row.LastSeen) {
				row.LastSeen = e.FirstSeenAt
			}
		}
		if row.Count > 0 {
			row.Code = row.Entries[row.Count-1].Code
		}
		rows = append(rows, *row)
	}
	sort.SliceStable(rows, func(i, j int) bool {
		if rows[i].Count != rows[j].Count {
			return rows[i].Count > rows[j].Count
		}
		if !rows[i].LastSeen.Equal(rows[j].LastSeen) {
			return rows[i].LastSeen.After(rows[j].LastSeen)
		}
		return rows[i].CodeKey < rows[j].CodeKey
	})
	return rows
}
