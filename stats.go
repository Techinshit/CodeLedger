// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0
// Required Notice: Copyright Techinshit (https://github.com/Techinshit)

package main

import (
	"sort"
	"time"
)

// guiReoffendEvent summarizes repeated sanctions for one target: how many
// entries exist and how long the target waited between sanctions.
type guiReoffendEvent struct {
	TargetKind     string    `json:"target_kind"`
	Target         string    `json:"target"`
	TargetKey      string    `json:"target_key"`
	Count          int       `json:"count"`
	FirstAt        string    `json:"first_at,omitempty"`
	LastAt         string    `json:"last_at,omitempty"`
	IntervalsHours []float64 `json:"intervals_hours"`
	AvgIntervalHr  float64   `json:"avg_interval_hours"`
}

// guiCodeRecurrence is a code that appeared multiple times in the ledger.
type guiCodeRecurrence struct {
	Code            string  `json:"code"`
	Count           int     `json:"count"`
	UniqueAuthors   int     `json:"unique_authors"`
	FirstSeen       string  `json:"first_seen"`
	LastSeen        string  `json:"last_seen"`
	AvgIntervalDays float64 `json:"avg_interval_days"`
}

// guiRepeatIdentifier is an author key that returned across posts or submitted
// multiple distinct codes.
type guiRepeatIdentifier struct {
	AuthorKind    string   `json:"author_kind"`
	Identifier    string   `json:"identifier"`
	Display       string   `json:"display"`
	Nicknames     []string `json:"nicknames"`
	Records       int      `json:"records"`
	UniqueCodes   int      `json:"unique_codes"`
	Posts         int      `json:"posts"`
	Comments      int      `json:"comments"`
	SanctionCount int      `json:"sanction_count"`
	FirstSeen     string   `json:"first_seen"`
	LastSeen      string   `json:"last_seen"`
}

// guiPostStat is the per-post collection trend row.
type guiPostStat struct {
	GalleryID     string `json:"gallery_id"`
	GalleryName   string `json:"gallery_name,omitempty"`
	PostNo        string `json:"post_no"`
	PostTitle     string `json:"post_title,omitempty"`
	PostURL       string `json:"post_url,omitempty"`
	Records       int    `json:"records"`
	UniqueCodes   int    `json:"unique_codes"`
	UniqueAuthors int    `json:"unique_authors"`
	Comments      int    `json:"comments"`
	FirstSeen     string `json:"first_seen,omitempty"`
	LastSeen      string `json:"last_seen,omitempty"`
}

// guiDailyStat is one day of first-seen activity for the stats chart.
type guiDailyStat struct {
	Date     string `json:"date"`
	Records  int    `json:"records"`
	Comments int    `json:"comments"`
	Posts    int    `json:"posts"`
}

// guiStats is the JSON payload for the 통계 dashboard tab.
type guiStats struct {
	GeneratedAt           string                `json:"generated_at"`
	TotalSanctionEntries  int                   `json:"total_sanction_entries"`
	TotalSanctionTargets  int                   `json:"total_sanction_targets"`
	SanctionReoffend      []guiReoffendEvent    `json:"sanction_reoffend"`
	AvgReoffendHours      float64               `json:"avg_reoffend_hours"`
	CodeRecurrences       []guiCodeRecurrence   `json:"code_recurrences"`
	RepeatIdentifiers     []guiRepeatIdentifier `json:"repeat_identifiers"`
	Posts                 []guiPostStat         `json:"posts"`
	Daily                 []guiDailyStat        `json:"daily"`
	TotalExclusions       int                   `json:"total_exclusions"`
	HistoryExclusions     int                   `json:"history_exclusions"`
	SanctionExclusions    int                   `json:"sanction_exclusions"`
	TotalRecords          int                   `json:"total_records"`
	TotalUniqueCodes      int                   `json:"total_unique_codes"`
	TotalIdentifiers      int                   `json:"total_identifiers"`
	TotalPosts            int                   `json:"total_posts"`
	TotalDuplicateCodes   int                   `json:"total_duplicate_codes"`
	TotalMultiCodeAuthors int                   `json:"total_multi_code_authors"`
}

func round2(v float64) float64 {
	if v < 0 {
		v = 0
	}
	return float64(int64(v*100+0.5)) / 100
}

func parseRecordTime(r Record) (time.Time, bool) {
	if !r.FirstSeenAt.IsZero() {
		return r.FirstSeenAt, true
	}
	return parseCommentDateValue(r.Date)
}

// buildGUIStats computes the dashboard statistics from the accumulated ledger.
// It is deterministic for a given ledger and time.
func buildGUIStats(ledger *Ledger, now time.Time) guiStats {
	st := guiStats{
		GeneratedAt:       fmtTime(now),
		SanctionReoffend:  []guiReoffendEvent{},
		CodeRecurrences:   []guiCodeRecurrence{},
		RepeatIdentifiers: []guiRepeatIdentifier{},
		Posts:             []guiPostStat{},
		Daily:             []guiDailyStat{},
	}
	if ledger == nil {
		return st
	}
	st.TotalRecords = len(ledger.Records)
	st.TotalSanctionEntries = len(ledger.Sanctions)
	st.TotalExclusions = len(ledger.Exclusions)
	for _, e := range ledger.Exclusions {
		switch e.Kind {
		case ExclusionHistory:
			st.HistoryExclusions++
		case ExclusionSanction:
			st.SanctionExclusions++
		}
	}

	// ---- 제재 재등장 간격 -------------------------------------------------
	type sancGroup struct {
		kind, key, target string
		times             []time.Time
	}
	sgMap := map[string]*sancGroup{}
	var sgOrder []string
	for _, s := range ledger.Sanctions {
		k := sanctionHitKey(s.TargetKind, s.TargetKey)
		g, ok := sgMap[k]
		if !ok {
			g = &sancGroup{kind: s.TargetKind, key: s.TargetKey, target: s.Target}
			sgMap[k] = g
			sgOrder = append(sgOrder, k)
		}
		if g.target == "" {
			g.target = s.Target
		}
		if !s.CreatedAt.IsZero() {
			g.times = append(g.times, s.CreatedAt)
		}
	}
	var allIntervals []float64
	for _, k := range sgOrder {
		g := sgMap[k]
		if len(g.times) < 2 {
			continue
		}
		sort.Slice(g.times, func(i, j int) bool { return g.times[i].Before(g.times[j]) })
		ev := guiReoffendEvent{TargetKind: g.kind, TargetKey: g.key, Target: g.target, Count: len(g.times)}
		var sum float64
		var prev time.Time
		for i, t := range g.times {
			if i == 0 {
				ev.FirstAt = fmtTime(t)
			}
			if i == len(g.times)-1 {
				ev.LastAt = fmtTime(t)
			}
			if i > 0 {
				hrs := t.Sub(prev).Hours()
				if hrs < 0 {
					hrs = 0
				}
				ev.IntervalsHours = append(ev.IntervalsHours, round2(hrs))
				sum += hrs
				allIntervals = append(allIntervals, hrs)
			}
			prev = t
		}
		ev.AvgIntervalHr = round2(sum / float64(len(ev.IntervalsHours)))
		st.SanctionReoffend = append(st.SanctionReoffend, ev)
	}
	st.TotalSanctionTargets = len(sgMap)
	if len(st.SanctionReoffend) > 1 {
		sort.SliceStable(st.SanctionReoffend, func(i, j int) bool {
			a, b := st.SanctionReoffend[i], st.SanctionReoffend[j]
			if a.Count != b.Count {
				return a.Count > b.Count
			}
			if a.AvgIntervalHr != b.AvgIntervalHr {
				return a.AvgIntervalHr < b.AvgIntervalHr
			}
			return a.Target < b.Target
		})
	}
	if len(allIntervals) > 0 {
		var sum float64
		for _, v := range allIntervals {
			sum += v
		}
		st.AvgReoffendHours = round2(sum / float64(len(allIntervals)))
	}

	// ---- 코드 재등장 ------------------------------------------------------
	rows := buildCodeHistoryRows(ledger)
	st.TotalUniqueCodes = len(rows)
	for _, row := range rows {
		if row.Count > 1 {
			st.TotalDuplicateCodes++
		}
	}
	for _, row := range rows {
		if row.Count < 2 {
			continue
		}
		var times []time.Time
		for _, e := range row.Entries {
			if t, ok := parseRecordTime(e); ok {
				times = append(times, t)
			}
		}
		sort.Slice(times, func(i, j int) bool { return times[i].Before(times[j]) })
		var sumDays float64
		n := 0
		for i := 1; i < len(times); i++ {
			d := times[i].Sub(times[i-1]).Hours() / 24
			if d >= 0 {
				sumDays += d
				n++
			}
		}
		avg := 0.0
		if n > 0 {
			avg = round2(sumDays / float64(n))
		}
		st.CodeRecurrences = append(st.CodeRecurrences, guiCodeRecurrence{
			Code: row.Code, Count: row.Count, UniqueAuthors: row.UniqueAuthors,
			FirstSeen: fmtTime(row.FirstSeen), LastSeen: fmtTime(row.LastSeen),
			AvgIntervalDays: avg,
		})
	}
	if len(st.CodeRecurrences) > 100 {
		st.CodeRecurrences = st.CodeRecurrences[:100]
	}

	// ---- 반복 제출 식별자 --------------------------------------------------
	sanctionByID := map[string]int{}
	for _, s := range ledger.Sanctions {
		if s.TargetKind == SanctionTargetIdentifier {
			sanctionByID[s.TargetKey]++
		}
	}
	type idBuilder struct {
		item      guiRepeatIdentifier
		codes     map[string]bool
		posts     map[string]bool
		comments  map[string]bool
		nichSeen  map[string]bool
		firstSeen time.Time
		lastSeen  time.Time
	}
	idMap := map[string]*idBuilder{}
	var idOrder []string
	for _, r := range ledger.Records {
		b, ok := idMap[r.AuthorKey]
		if !ok {
			b = &idBuilder{
				item: guiRepeatIdentifier{
					AuthorKind:    r.AuthorKind,
					Identifier:    IdentifierValue(r.AuthorKey),
					Display:       r.AuthorDisplay,
					Nicknames:     []string{},
					SanctionCount: sanctionByID[r.AuthorKey],
				},
				codes:    map[string]bool{},
				posts:    map[string]bool{},
				comments: map[string]bool{},
				nichSeen: map[string]bool{},
			}
			idMap[r.AuthorKey] = b
			idOrder = append(idOrder, r.AuthorKey)
		}
		b.item.Records++
		b.codes[r.CodeKey] = true
		postKey := r.GalleryID + "/" + r.PostNo
		b.posts[postKey] = true
		b.comments[r.CommentNo] = true
		if r.Nickname != "" && !b.nichSeen[r.Nickname] {
			b.nichSeen[r.Nickname] = true
			b.item.Nicknames = append(b.item.Nicknames, r.Nickname)
		}
		if b.item.Display == "" {
			b.item.Display = r.AuthorDisplay
		}
		if !r.FirstSeenAt.IsZero() && (b.firstSeen.IsZero() || r.FirstSeenAt.Before(b.firstSeen)) {
			b.firstSeen = r.FirstSeenAt
		}
		last := r.LastSeenAt
		if last.IsZero() {
			last = r.FirstSeenAt
		}
		if !last.IsZero() && last.After(b.lastSeen) {
			b.lastSeen = last
		}
	}
	for _, k := range idOrder {
		b := idMap[k]
		b.item.UniqueCodes = len(b.codes)
		b.item.Posts = len(b.posts)
		b.item.Comments = len(b.comments)
		b.item.FirstSeen = fmtTime(b.firstSeen)
		b.item.LastSeen = fmtTime(b.lastSeen)
		if b.item.UniqueCodes < 2 && b.item.Posts < 2 && b.item.SanctionCount == 0 {
			continue
		}
		if b.item.UniqueCodes >= 2 {
			st.TotalMultiCodeAuthors++
		}
		st.RepeatIdentifiers = append(st.RepeatIdentifiers, b.item)
	}
	st.TotalIdentifiers = len(idOrder)
	sort.SliceStable(st.RepeatIdentifiers, func(i, j int) bool {
		a, b := st.RepeatIdentifiers[i], st.RepeatIdentifiers[j]
		if a.SanctionCount != b.SanctionCount {
			return a.SanctionCount > b.SanctionCount
		}
		if a.UniqueCodes != b.UniqueCodes {
			return a.UniqueCodes > b.UniqueCodes
		}
		if a.Posts != b.Posts {
			return a.Posts > b.Posts
		}
		if a.Records != b.Records {
			return a.Records > b.Records
		}
		return a.Identifier < b.Identifier
	})
	if len(st.RepeatIdentifiers) > 100 {
		st.RepeatIdentifiers = st.RepeatIdentifiers[:100]
	}

	// ---- 게시글별 추이 -----------------------------------------------------
	type postBuilder struct {
		item      guiPostStat
		codes     map[string]bool
		authors   map[string]bool
		comments  map[string]bool
		firstSeen time.Time
		lastSeen  time.Time
	}
	postMap := map[string]*postBuilder{}
	var postOrder []string
	for _, r := range ledger.Records {
		pk := r.GalleryID + "/" + r.PostNo
		b, ok := postMap[pk]
		if !ok {
			b = &postBuilder{
				item: guiPostStat{
					GalleryID: r.GalleryID, GalleryName: r.GalleryName,
					PostNo: r.PostNo, PostTitle: r.PostTitle, PostURL: r.PostURL,
				},
				codes:    map[string]bool{},
				authors:  map[string]bool{},
				comments: map[string]bool{},
			}
			postMap[pk] = b
			postOrder = append(postOrder, pk)
		}
		b.item.Records++
		b.codes[r.CodeKey] = true
		b.authors[r.AuthorKey] = true
		b.comments[r.CommentNo] = true
		if b.item.PostTitle == "" {
			b.item.PostTitle = r.PostTitle
		}
		if b.item.PostURL == "" {
			b.item.PostURL = r.PostURL
		}
		if b.item.GalleryName == "" {
			b.item.GalleryName = r.GalleryName
		}
		if !r.FirstSeenAt.IsZero() && (b.firstSeen.IsZero() || r.FirstSeenAt.Before(b.firstSeen)) {
			b.firstSeen = r.FirstSeenAt
		}
		last := r.LastSeenAt
		if last.IsZero() {
			last = r.FirstSeenAt
		}
		if !last.IsZero() && last.After(b.lastSeen) {
			b.lastSeen = last
		}
	}
	st.TotalPosts = len(postOrder)
	for _, pk := range postOrder {
		b := postMap[pk]
		b.item.UniqueCodes = len(b.codes)
		b.item.UniqueAuthors = len(b.authors)
		b.item.Comments = len(b.comments)
		b.item.FirstSeen = fmtTime(b.firstSeen)
		b.item.LastSeen = fmtTime(b.lastSeen)
		st.Posts = append(st.Posts, b.item)
	}
	sort.SliceStable(st.Posts, func(i, j int) bool {
		ti, _ := time.Parse(time.RFC3339, st.Posts[i].LastSeen)
		tj, _ := time.Parse(time.RFC3339, st.Posts[j].LastSeen)
		if !ti.Equal(tj) {
			return ti.After(tj)
		}
		if st.Posts[i].Records != st.Posts[j].Records {
			return st.Posts[i].Records > st.Posts[j].Records
		}
		return st.Posts[i].PostNo > st.Posts[j].PostNo
	})
	if len(st.Posts) > 200 {
		st.Posts = st.Posts[:200]
	}

	// ---- 일별 추이 ---------------------------------------------------------
	type dayBuilder struct {
		records  int
		comments map[string]bool
		posts    map[string]bool
	}
	dayMap := map[string]*dayBuilder{}
	for _, r := range ledger.Records {
		var t time.Time
		if !r.FirstSeenAt.IsZero() {
			t = r.FirstSeenAt
		} else if pt, ok := parseCommentDateValue(r.Date); ok {
			t = pt
		} else {
			continue
		}
		day := t.In(time.Local).Format("2006-01-02")
		b, ok := dayMap[day]
		if !ok {
			b = &dayBuilder{comments: map[string]bool{}, posts: map[string]bool{}}
			dayMap[day] = b
		}
		b.records++
		b.comments[r.GalleryID+"/"+r.PostNo+"/"+r.CommentNo] = true
		b.posts[r.GalleryID+"/"+r.PostNo] = true
	}
	days := make([]string, 0, len(dayMap))
	for d := range dayMap {
		days = append(days, d)
	}
	sort.Strings(days)
	if len(days) > 30 {
		days = days[len(days)-30:]
	}
	for _, d := range days {
		b := dayMap[d]
		st.Daily = append(st.Daily, guiDailyStat{
			Date: d, Records: b.records, Comments: len(b.comments), Posts: len(b.posts),
		})
	}
	return st
}
