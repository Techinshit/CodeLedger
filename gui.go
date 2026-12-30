// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0
// Required Notice: Copyright Techinshit (https://github.com/Techinshit)

package main

import (
	"context"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
)

// The GUI is a single-page app embedded in the executable. It is served on
// 127.0.0.1 only, so nothing is exposed to the network.
//
//go:embed web
var webFS embed.FS

const (
	defaultGUIPort = 8765
	examplePostURL = "https://gall.dcinside.com/mgallery/board/view/?id=eft&no=2912795"
)

// ---------------------------------------------------------------------------
// JSON models sent to the browser
// ---------------------------------------------------------------------------

type guiState struct {
	Version     string          `json:"version"`
	BaseDir     string          `json:"base_dir"`
	DataDir     string          `json:"data_dir"`
	ExportsDir  string          `json:"exports_dir"`
	HasSnapshot bool            `json:"has_snapshot"`
	HasLedger   bool            `json:"has_ledger"`
	Analysis    *guiAnalysis    `json:"analysis,omitempty"`
	Ledger      guiLedgerStats  `json:"ledger"`
	Sanctions   *guiSanctions   `json:"sanctions"`
	Exports     []guiExportFile `json:"exports"`
	Job         *guiJobView     `json:"job,omitempty"`
	LastURL     string          `json:"last_url,omitempty"`
	DefaultURL  string          `json:"default_url,omitempty"`
	Warning     string          `json:"warning,omitempty"`
}

type guiSanctionHit struct {
	TargetKind    string `json:"target_kind"`
	TargetKey     string `json:"target_key"`
	Target        string `json:"target"`
	Count         int    `json:"count"`
	LastAt        string `json:"last_at,omitempty"`
	LastNote      string `json:"last_note,omitempty"`
	QuickRecorded bool   `json:"quick_recorded,omitempty"`
}

// guiSanctionEntry is one individual sanction record of a target, shown in
// the 제재이력 tab so its memo can be edited or the record deleted alone.
type guiSanctionEntry struct {
	ID        string `json:"id"`
	RoundID   string `json:"round_id,omitempty"`
	Source    string `json:"source,omitempty"`
	Note      string `json:"note,omitempty"`
	CreatedAt string `json:"created_at,omitempty"`
}

type guiSanctionTarget struct {
	TargetKind  string             `json:"target_kind"`
	TargetKey   string             `json:"target_key"`
	Target      string             `json:"target"`
	Nickname    string             `json:"nickname,omitempty"`
	Count       int                `json:"count"`
	FirstAt     string             `json:"first_at,omitempty"`
	LastAt      string             `json:"last_at,omitempty"`
	LastNote    string             `json:"last_note,omitempty"`
	RoundIDs    []string           `json:"round_ids"`
	Reappeared  bool               `json:"reappeared"`
	CurrentRefs []string           `json:"current_refs"`
	Entries     []guiSanctionEntry `json:"entries"`
}

type guiSanctionRound struct {
	ID               string `json:"id"`
	Kind             string `json:"kind"`
	DetectedAt       string `json:"detected_at"`
	GalleryID        string `json:"gallery_id,omitempty"`
	PostNo           string `json:"post_no,omitempty"`
	PostTitle        string `json:"post_title,omitempty"`
	PostURL          string `json:"post_url,omitempty"`
	PrevLiveComments int    `json:"prev_live_comments"`
	VanishedComments int    `json:"vanished_comments"`
	NewLiveComments  int    `json:"new_live_comments"`
	VanishedCodes    int    `json:"vanished_codes"`
	VanishedIDs      int    `json:"vanished_identifiers"`
	EntryCount       int    `json:"entry_count"`
}

type guiSanctions struct {
	TotalEntries int                 `json:"total_entries"`
	Targets      []guiSanctionTarget `json:"targets"`
	Rounds       []guiSanctionRound  `json:"rounds"`
}

type guiWipeInfo struct {
	RoundID          string `json:"round_id"`
	PrevComments     int    `json:"prev_comments"`
	VanishedComments int    `json:"vanished_comments"`
	NewComments      int    `json:"new_comments"`
	CodeCount        int    `json:"code_count"`
	IdentifierCount  int    `json:"identifier_count"`
	SanctionCount    int    `json:"sanction_count"`
}

type guiAnalysis struct {
	GeneratedAt string         `json:"generated_at"`
	Post        guiPost        `json:"post"`
	Summary     guiSummary     `json:"summary"`
	Items       []guiItem      `json:"items"`
	Groups      []guiGroup     `json:"groups"`
	Duplicates  []guiDuplicate `json:"duplicates"`
}

type guiPost struct {
	GalleryID    string `json:"gallery_id"`
	GalleryName  string `json:"gallery_name,omitempty"`
	GalleryType  string `json:"gallery_type,omitempty"`
	GalleryLabel string `json:"gallery_label"`
	PostNo       string `json:"post_no"`
	Title        string `json:"title"`
	URL          string `json:"url"`
	CollectedAt  string `json:"collected_at"`
	TotalCnt     int    `json:"total_cnt"`
	AdCount      int    `json:"ad_count"`
}

type guiSummary struct {
	TotalComments          int `json:"total_comments"`
	TopLevel               int `json:"top_level"`
	Replies                int `json:"replies"`
	Deleted                int `json:"deleted"`
	NoCode                 int `json:"no_code"`
	Ads                    int `json:"ads"`
	CodeComments           int `json:"code_comments"`
	CodeOccurrences        int `json:"code_occurrences"`
	UniqueCodes            int `json:"unique_codes"`
	Normal                 int `json:"normal"`
	DupCurrent             int `json:"dup_current"`
	DupHistory             int `json:"dup_history"`
	DupBoth                int `json:"dup_both"`
	JudgeMulti             int `json:"judge_multi"`
	MultiCode              int `json:"multi_code"`
	MultiSubmitIdentifiers int `json:"multi_submit_identifiers"`
	Identifiers            int `json:"identifiers"`
	DupRows                int `json:"dup_rows"`
	DuplicateCodes         int `json:"duplicate_codes"`
	SanctionTargets        int `json:"sanction_targets"`
	SanctionCodeTargets    int `json:"sanction_code_targets"`
	SanctionIDTargets      int `json:"sanction_identifier_targets"`
	SanctionHitComments    int `json:"sanction_hit_comments"`
}

type guiItem struct {
	Index           int              `json:"index"`
	No              string           `json:"no"`
	ParentNo        string           `json:"parent_no,omitempty"`
	Kind            string           `json:"kind"`
	Nickname        string           `json:"nickname"`
	AuthorKind      string           `json:"author_kind"`
	AuthorKey       string           `json:"author_key"`
	Identifier      string           `json:"identifier"`
	AuthorDisplay   string           `json:"author_display"`
	IP              string           `json:"ip,omitempty"`
	Date            string           `json:"date,omitempty"`
	DateRaw         string           `json:"date_raw,omitempty"`
	Text            string           `json:"text"`
	Codes           []string         `json:"codes"`
	DupCodes        []string         `json:"dup_codes"`
	MultiCode       bool             `json:"multi_code"`
	DupCurrent      bool             `json:"dup_current"`
	DupHistory      bool             `json:"dup_history"`
	Deleted         bool             `json:"deleted"`
	Judge           string           `json:"judge"`
	CurrentMatchNos []string         `json:"current_match_nos"`
	HistoryMatches  []guiMatch       `json:"history_matches"`
	SanctionHits    []guiSanctionHit `json:"sanction_hits"`
}

type guiMatch struct {
	PostURL       string `json:"post_url"`
	PostTitle     string `json:"post_title,omitempty"`
	GalleryID     string `json:"gallery_id"`
	GalleryName   string `json:"gallery_name,omitempty"`
	PostNo        string `json:"post_no"`
	CommentNo     string `json:"comment_no"`
	AuthorKind    string `json:"author_kind"`
	Identifier    string `json:"identifier"`
	AuthorDisplay string `json:"author_display"`
	Nickname      string `json:"nickname"`
	Date          string `json:"date,omitempty"`
	FirstSeenAt   string `json:"first_seen_at"`
	LastSeenAt    string `json:"last_seen_at"`
	SeenRuns      int    `json:"seen_runs"`
}

type guiGroup struct {
	AuthorKind        string           `json:"author_kind"`
	Identifier        string           `json:"identifier"`
	Display           string           `json:"display"`
	Nicknames         []string         `json:"nicknames"`
	TotalComments     int              `json:"total_comments"`
	CodeComments      int              `json:"code_comments"`
	UniqueCodes       int              `json:"unique_codes"`
	DupCurrent        int              `json:"dup_current"`
	DupHistory        int              `json:"dup_history"`
	MultiCodeComments int              `json:"multi_code_comments"`
	Codes             []string         `json:"codes"`
	FirstDate         string           `json:"first_date,omitempty"`
	LastDate          string           `json:"last_date,omitempty"`
	Note              string           `json:"note,omitempty"`
	SanctionHits      []guiSanctionHit `json:"sanction_hits"`
}

type guiDuplicate struct {
	Code        string   `json:"code"`
	CurrentNos  []string `json:"current_nos"`
	PastCount   int      `json:"past_count"`
	TotalCount  int      `json:"total_count"`
	HistoryOnly bool     `json:"history_only"`
}

type guiCodeHistory struct {
	Code          string     `json:"code"`
	Count         int        `json:"count"`
	UniqueAuthors int        `json:"unique_authors"`
	SanctionCount int        `json:"sanction_count"`
	FirstSeen     string     `json:"first_seen"`
	LastSeen      string     `json:"last_seen"`
	Entries       []guiEntry `json:"entries"`
}

type guiEntry struct {
	PostURL       string `json:"post_url"`
	PostTitle     string `json:"post_title,omitempty"`
	GalleryID     string `json:"gallery_id"`
	GalleryName   string `json:"gallery_name,omitempty"`
	PostNo        string `json:"post_no"`
	CommentNo     string `json:"comment_no"`
	ParentNo      string `json:"parent_no,omitempty"`
	IsReply       bool   `json:"is_reply"`
	AuthorKind    string `json:"author_kind"`
	Identifier    string `json:"identifier"`
	AuthorDisplay string `json:"author_display"`
	Nickname      string `json:"nickname"`
	Date          string `json:"date,omitempty"`
	FirstSeenAt   string `json:"first_seen_at"`
	LastSeenAt    string `json:"last_seen_at"`
	SeenRuns      int    `json:"seen_runs"`
}

type guiLedgerStats struct {
	Records     int    `json:"records"`
	UniqueCodes int    `json:"unique_codes"`
	DupCodes    int    `json:"dup_codes"`
	Identifiers int    `json:"identifiers"`
	Posts       int    `json:"posts"`
	UpdatedAt   string `json:"updated_at,omitempty"`
}

type guiExportFile struct {
	Name    string `json:"name"`
	Kind    string `json:"kind"` // "full" or "dup"
	Size    int64  `json:"size"`
	ModTime string `json:"mod_time"`
	URL     string `json:"url"`
}

type guiJobView struct {
	ID          string       `json:"id"`
	Running     bool         `json:"running"`
	Done        bool         `json:"done"`
	Error       string       `json:"error,omitempty"`
	Stage       int          `json:"stage"`
	Total       int          `json:"total"`
	StageTitle  string       `json:"stage_title"`
	Message     string       `json:"message"`
	Logs        []string     `json:"logs"`
	URL         string       `json:"url"`
	StartedAt   string       `json:"started_at"`
	FinishedAt  string       `json:"finished_at,omitempty"`
	FullPath    string       `json:"full_path,omitempty"`
	DupPath     string       `json:"dup_path,omitempty"`
	FullName    string       `json:"full_name,omitempty"`
	DupName     string       `json:"dup_name,omitempty"`
	FullURL     string       `json:"full_url,omitempty"`
	DupURL      string       `json:"dup_url,omitempty"`
	Added       int          `json:"added"`
	Refreshed   int          `json:"refreshed"`
	LedgerCount int          `json:"ledger_count"`
	Wipe        *guiWipeInfo `json:"wipe,omitempty"`
}

// ---------------------------------------------------------------------------
// Conversion helpers
// ---------------------------------------------------------------------------

func fmtTime(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.Format(time.RFC3339)
}

func nonNilStrings(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}

func galleryTypeLabel(t string) string {
	switch t {
	case "M":
		return "마이너 갤러리"
	case "G":
		return "일반 갤러리"
	case "mini":
		return "미니 갤러리"
	}
	return ""
}

func galleryLabel(p PostInfo) string {
	s := p.GalleryID
	if p.GalleryName != "" {
		s += " (" + p.GalleryName + ")"
	}
	if t := galleryTypeLabel(p.GalleryType); t != "" {
		s += " · " + t
	}
	return s
}

func guiSanctionHitFrom(h SanctionHit) guiSanctionHit {
	return guiSanctionHit{
		TargetKind:    h.TargetKind,
		TargetKey:     h.TargetKey,
		Target:        h.Target,
		Count:         h.Count,
		LastAt:        fmtTime(h.LastAt),
		LastNote:      h.LastNote,
		QuickRecorded: h.QuickRecorded,
	}
}

func guiSanctionHitsFrom(hits []SanctionHit) []guiSanctionHit {
	out := make([]guiSanctionHit, 0, len(hits))
	for _, h := range hits {
		out = append(out, guiSanctionHitFrom(h))
	}
	return out
}

// buildGUISanctions builds the 제재이력 tab data. When snap is nil the
// reappearance flags stay false.
func buildGUISanctions(ledger *Ledger, snap *Snapshot) *guiSanctions {
	targets, _ := buildSanctionSummaries(ledger, snap)
	out := &guiSanctions{
		TotalEntries: len(ledger.Sanctions),
		Targets:      make([]guiSanctionTarget, 0, len(targets)),
		Rounds:       make([]guiSanctionRound, 0, len(ledger.Rounds)),
	}
	targetIdx := make(map[string]int, len(targets))
	for _, t := range targets {
		targetIdx[sanctionHitKey(t.TargetKind, t.TargetKey)] = len(out.Targets)
		out.Targets = append(out.Targets, guiSanctionTarget{
			TargetKind:  t.TargetKind,
			TargetKey:   t.TargetKey,
			Target:      t.Target,
			Nickname:    t.Nickname,
			Count:       t.Count,
			FirstAt:     fmtTime(t.FirstAt),
			LastAt:      fmtTime(t.LastAt),
			LastNote:    t.LastNote,
			RoundIDs:    nonNilStrings(t.RoundIDs),
			Reappeared:  t.Reappeared,
			CurrentRefs: nonNilStrings(t.CurrentRefs),
			Entries:     []guiSanctionEntry{},
		})
	}
	entries := append([]Sanction(nil), ledger.Sanctions...)
	sort.SliceStable(entries, func(i, j int) bool {
		return entries[i].CreatedAt.Before(entries[j].CreatedAt)
	})
	for _, s := range entries {
		i, ok := targetIdx[sanctionHitKey(s.TargetKind, s.TargetKey)]
		if !ok {
			continue
		}
		out.Targets[i].Entries = append(out.Targets[i].Entries, guiSanctionEntry{
			ID:        s.ID,
			RoundID:   s.RoundID,
			Source:    s.Source,
			Note:      s.Note,
			CreatedAt: fmtTime(s.CreatedAt),
		})
	}
	counts := map[string]int{}
	for _, s := range ledger.Sanctions {
		if s.RoundID != "" {
			counts[s.RoundID]++
		}
	}
	rounds := append([]SanctionRound{}, ledger.Rounds...)
	sort.SliceStable(rounds, func(i, j int) bool {
		return rounds[i].DetectedAt.After(rounds[j].DetectedAt)
	})
	for _, r := range rounds {
		out.Rounds = append(out.Rounds, guiSanctionRound{
			ID:               r.ID,
			Kind:             r.Kind,
			DetectedAt:       fmtTime(r.DetectedAt),
			GalleryID:        r.GalleryID,
			PostNo:           r.PostNo,
			PostTitle:        r.PostTitle,
			PostURL:          r.PostURL,
			PrevLiveComments: r.PrevLiveComments,
			VanishedComments: r.VanishedComments,
			NewLiveComments:  r.NewLiveComments,
			VanishedCodes:    r.VanishedCodes,
			VanishedIDs:      r.VanishedIDs,
			EntryCount:       counts[r.ID],
		})
	}
	return out
}

func buildGUIWipe(w *WipeResult) *guiWipeInfo {
	if w == nil {
		return nil
	}
	return &guiWipeInfo{
		RoundID:          w.RoundID,
		PrevComments:     w.Round.PrevLiveComments,
		VanishedComments: w.Round.VanishedComments,
		NewComments:      w.Round.NewLiveComments,
		CodeCount:        w.CodeCount,
		IdentifierCount:  w.IdentifierCount,
		SanctionCount:    w.SanctionCount,
	}
}

func buildGUIAnalysis(an *Analysis) *guiAnalysis {
	s := an.Summary
	p := an.Post
	out := &guiAnalysis{
		GeneratedAt: fmtTime(an.GeneratedAt),
		Post: guiPost{
			GalleryID:    p.GalleryID,
			GalleryName:  p.GalleryName,
			GalleryType:  p.GalleryType,
			GalleryLabel: galleryLabel(p),
			PostNo:       p.PostNo,
			Title:        p.Title,
			URL:          p.URL,
			CollectedAt:  fmtTime(p.CollectedAt),
			TotalCnt:     p.TotalCnt,
			AdCount:      p.AdCount,
		},
		Summary: guiSummary{
			TotalComments:          s.TotalComments,
			TopLevel:               s.TopLevel,
			Replies:                s.Replies,
			Deleted:                s.Deleted,
			NoCode:                 s.NoCode,
			Ads:                    s.Ads,
			CodeComments:           s.CodeComments,
			CodeOccurrences:        s.CodeOccurrences,
			UniqueCodes:            s.UniqueCodes,
			Normal:                 s.Normal,
			DupCurrent:             s.DupCurrent,
			DupHistory:             s.DupHistory,
			DupBoth:                s.DupBoth,
			JudgeMulti:             s.JudgeMulti,
			MultiCode:              s.MultiCode,
			MultiSubmitIdentifiers: s.MultiSubmitIdentifiers,
			Identifiers:            s.Identifiers,
			DupRows:                an.DuplicateRowCount(),
			DuplicateCodes:         len(an.DuplicateCodes),
			SanctionTargets:        s.SanctionTargets,
			SanctionCodeTargets:    s.SanctionCodeTargets,
			SanctionIDTargets:      s.SanctionIDTargets,
			SanctionHitComments:    s.SanctionHitComments,
		},
		Items:      make([]guiItem, 0, len(an.Items)),
		Groups:     make([]guiGroup, 0, len(an.Groups)),
		Duplicates: make([]guiDuplicate, 0, len(an.DuplicateCodes)),
	}
	for i, it := range an.Items {
		kind := "댓글"
		if it.IsReply {
			kind = "대댓글"
		}
		gi := guiItem{
			Index:           i + 1,
			No:              it.No,
			ParentNo:        it.ParentNo,
			Kind:            kind,
			Nickname:        it.Nickname,
			AuthorKind:      it.AuthorKind,
			AuthorKey:       it.AuthorKey,
			Identifier:      IdentifierValue(it.AuthorKey),
			AuthorDisplay:   it.AuthorDisplay,
			IP:              it.IP,
			Date:            it.Date,
			DateRaw:         it.DateRaw,
			Text:            it.Text,
			Codes:           nonNilStrings(uniqueCodes(it.Comment)),
			DupCodes:        nonNilStrings(it.DupCodes),
			MultiCode:       it.MultiCode,
			DupCurrent:      it.DupCurrent,
			DupHistory:      it.DupHistory,
			Deleted:         it.Deleted,
			Judge:           it.Judge,
			CurrentMatchNos: nonNilStrings(it.CurrentMatchNos),
			HistoryMatches:  make([]guiMatch, 0, len(it.HistoryMatches)),
			SanctionHits:    guiSanctionHitsFrom(it.SanctionHits),
		}
		for _, hm := range it.HistoryMatches {
			gi.HistoryMatches = append(gi.HistoryMatches, guiMatch{
				PostURL:       hm.PostURL,
				PostTitle:     hm.PostTitle,
				GalleryID:     hm.GalleryID,
				GalleryName:   hm.GalleryName,
				PostNo:        hm.PostNo,
				CommentNo:     hm.CommentNo,
				AuthorKind:    hm.AuthorKind,
				Identifier:    IdentifierValue(hm.AuthorKey),
				AuthorDisplay: hm.AuthorDisplay,
				Nickname:      hm.Nickname,
				Date:          hm.Date,
				FirstSeenAt:   fmtTime(hm.FirstSeenAt),
				LastSeenAt:    fmtTime(hm.LastSeenAt),
				SeenRuns:      hm.SeenRuns,
			})
		}
		out.Items = append(out.Items, gi)
	}
	for _, g := range an.Groups {
		out.Groups = append(out.Groups, guiGroup{
			AuthorKind:        g.AuthorKind,
			Identifier:        g.Identifier,
			Display:           g.Display,
			Nicknames:         nonNilStrings(g.Nicknames),
			TotalComments:     g.TotalComments,
			CodeComments:      g.CodeComments,
			UniqueCodes:       g.UniqueCodes,
			DupCurrent:        g.DupCurrent,
			DupHistory:        g.DupHistory,
			MultiCodeComments: g.MultiCodeComments,
			Codes:             nonNilStrings(g.Codes),
			FirstDate:         g.FirstDate,
			LastDate:          g.LastDate,
			Note:              g.Note,
			SanctionHits:      guiSanctionHitsFrom(g.SanctionHits),
		})
	}
	for _, d := range an.DuplicateCodes {
		out.Duplicates = append(out.Duplicates, guiDuplicate{
			Code:        d.Code,
			CurrentNos:  nonNilStrings(d.CurrentNos),
			PastCount:   d.PastCount,
			TotalCount:  d.TotalCount,
			HistoryOnly: len(d.CurrentNos) == 0,
		})
	}
	return out
}

func computeLedgerStats(ledger *Ledger) guiLedgerStats {
	stats := guiLedgerStats{Records: len(ledger.Records), UpdatedAt: fmtTime(ledger.UpdatedAt)}
	identifiers := map[string]bool{}
	posts := map[string]bool{}
	for _, r := range ledger.Records {
		identifiers[r.AuthorKey] = true
		posts[r.GalleryID+"/"+r.PostNo] = true
	}
	stats.Identifiers = len(identifiers)
	stats.Posts = len(posts)
	rows := buildCodeHistoryRows(ledger)
	stats.UniqueCodes = len(rows)
	for _, row := range rows {
		if row.Count > 1 {
			stats.DupCodes++
		}
	}
	return stats
}

func buildGUIHistory(ledger *Ledger) (guiLedgerStats, []guiCodeHistory) {
	stats := computeLedgerStats(ledger)
	rows := buildCodeHistoryRows(ledger)
	sanctionTargets, _ := buildSanctionSummaries(ledger, nil)
	sanctionCount := map[string]int{}
	for _, t := range sanctionTargets {
		if t.TargetKind == SanctionTargetCode {
			sanctionCount[t.TargetKey] = t.Count
		}
	}
	out := make([]guiCodeHistory, 0, len(rows))
	for _, row := range rows {
		gh := guiCodeHistory{
			Code:          row.Code,
			Count:         row.Count,
			UniqueAuthors: row.UniqueAuthors,
			SanctionCount: sanctionCount[row.CodeKey],
			FirstSeen:     fmtTime(row.FirstSeen),
			LastSeen:      fmtTime(row.LastSeen),
			Entries:       make([]guiEntry, 0, len(row.Entries)),
		}
		for _, e := range row.Entries {
			gh.Entries = append(gh.Entries, guiEntry{
				PostURL:       e.PostURL,
				PostTitle:     e.PostTitle,
				GalleryID:     e.GalleryID,
				GalleryName:   e.GalleryName,
				PostNo:        e.PostNo,
				CommentNo:     e.CommentNo,
				ParentNo:      e.ParentNo,
				IsReply:       e.IsReply,
				AuthorKind:    e.AuthorKind,
				Identifier:    IdentifierValue(e.AuthorKey),
				AuthorDisplay: e.AuthorDisplay,
				Nickname:      e.Nickname,
				Date:          e.Date,
				FirstSeenAt:   fmtTime(e.FirstSeenAt),
				LastSeenAt:    fmtTime(e.LastSeenAt),
				SeenRuns:      e.SeenRuns,
			})
		}
		out = append(out, gh)
	}
	return stats, out
}

func listExports(exportsDir string) []guiExportFile {
	out := []guiExportFile{}
	entries, err := os.ReadDir(exportsDir)
	if err != nil {
		return out
	}
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		name := e.Name()
		if strings.HasPrefix(name, ".") || !strings.EqualFold(filepath.Ext(name), ".xlsx") {
			continue
		}
		info, ierr := e.Info()
		if ierr != nil {
			continue
		}
		kind := "other"
		switch {
		case strings.HasPrefix(name, "전체기록_"):
			kind = "full"
		case strings.HasPrefix(name, "중복이력_"):
			kind = "dup"
		}
		out = append(out, guiExportFile{
			Name:    name,
			Kind:    kind,
			Size:    info.Size(),
			ModTime: fmtTime(info.ModTime()),
			URL:     "/api/download?name=" + url.QueryEscape(name),
		})
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].ModTime != out[j].ModTime {
			return out[i].ModTime > out[j].ModTime
		}
		return out[i].Name > out[j].Name
	})
	if len(out) > 80 {
		out = out[:80]
	}
	return out
}

func downloadURLFor(path string) string {
	return "/api/download?name=" + url.QueryEscape(filepath.Base(path))
}

// ---------------------------------------------------------------------------
// Server and job management
// ---------------------------------------------------------------------------

type collectJob struct {
	id         string
	running    bool
	done       bool
	errMsg     string
	stage      int
	total      int
	stageTitle string
	message    string
	logs       []string
	url        string
	startedAt  time.Time
	finishedAt time.Time
	added      int
	refreshed  int
	ledgerCnt  int
	fullPath   string
	dupPath    string
	wipe       *WipeResult
}

func (j *collectJob) view() guiJobView {
	v := guiJobView{
		ID:          j.id,
		Running:     j.running,
		Done:        j.done,
		Error:       j.errMsg,
		Stage:       j.stage,
		Total:       j.total,
		StageTitle:  j.stageTitle,
		Message:     j.message,
		Logs:        append([]string{}, j.logs...),
		URL:         j.url,
		StartedAt:   fmtTime(j.startedAt),
		FinishedAt:  fmtTime(j.finishedAt),
		Added:       j.added,
		Refreshed:   j.refreshed,
		LedgerCount: j.ledgerCnt,
		Wipe:        buildGUIWipe(j.wipe),
	}
	if j.fullPath != "" {
		v.FullPath = j.fullPath
		v.FullName = filepath.Base(j.fullPath)
		v.FullURL = downloadURLFor(j.fullPath)
	}
	if j.dupPath != "" {
		v.DupPath = j.dupPath
		v.DupName = filepath.Base(j.dupPath)
		v.DupURL = downloadURLFor(j.dupPath)
	}
	return v
}

type guiServer struct {
	base     string
	dirs     *appDirs
	mu       sync.Mutex
	job      *collectJob
	quitCh   chan struct{}
	quitOnce sync.Once
}

func newGUIServer(base string) *guiServer {
	return &guiServer{
		base:   base,
		dirs:   newAppDirs(base),
		quitCh: make(chan struct{}),
	}
}

func (s *guiServer) triggerQuit() {
	s.quitOnce.Do(func() { close(s.quitCh) })
}

// lockIfIdle acquires s.mu and reports whether no collection job is running.
// When it returns true the caller must unlock s.mu. It serializes exports and
// ledger imports against starting a collection job (and its ledger writes).
func (s *guiServer) lockIfIdle() bool {
	s.mu.Lock()
	if s.job != nil && s.job.running {
		s.mu.Unlock()
		return false
	}
	return true
}

func (s *guiServer) updateJob(j *collectJob, fn func(*collectJob)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	fn(j)
}

func (s *guiServer) validHost(host string) bool {
	h := host
	if hh, _, err := net.SplitHostPort(host); err == nil {
		h = hh
	}
	h = strings.Trim(h, "[]")
	switch strings.ToLower(h) {
	case "127.0.0.1", "localhost", "::1":
		return true
	}
	return false
}

func (s *guiServer) handler() http.Handler {
	staticFS, err := fs.Sub(webFS, "web")
	if err != nil {
		panic(err)
	}
	staticHandler := http.FileServer(http.FS(staticFS))

	mux := http.NewServeMux()
	mux.HandleFunc("/api/ping", s.handlePing)
	mux.HandleFunc("/api/state", s.handleState)
	mux.HandleFunc("/api/job", s.handleJob)
	mux.HandleFunc("/api/collect", s.handleCollect)
	mux.HandleFunc("/api/export", s.handleExport)
	mux.HandleFunc("/api/history", s.handleHistory)
	mux.HandleFunc("/api/check", s.handleCheck)
	mux.HandleFunc("/api/sanction", s.handleSanction)
	mux.HandleFunc("/api/sanction/update", s.handleSanctionUpdate)
	mux.HandleFunc("/api/sanction/delete", s.handleSanctionDelete)
	mux.HandleFunc("/api/import", s.handleImport)
	mux.HandleFunc("/api/download", s.handleDownload)
	mux.HandleFunc("/api/reveal", s.handleReveal)
	mux.HandleFunc("/api/quit", s.handleQuit)
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		staticHandler.ServeHTTP(w, r)
	})

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !s.validHost(r.Host) {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("Referrer-Policy", "no-referrer")
		if strings.HasPrefix(r.URL.Path, "/api/") {
			if r.Method == http.MethodPost && r.Header.Get("X-CodeLedger") != "1" {
				writeJSONError(w, http.StatusForbidden, "요청이 올바르지 않습니다")
				return
			}
			mux.ServeHTTP(w, r)
			return
		}
		// Static assets.
		switch strings.ToLower(filepath.Ext(r.URL.Path)) {
		case ".js":
			w.Header().Set("Content-Type", "text/javascript; charset=utf-8")
		case ".css":
			w.Header().Set("Content-Type", "text/css; charset=utf-8")
		case ".html", ".htm", "":
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
		}
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Content-Security-Policy", "default-src 'self'; img-src 'self' data:; style-src 'self' 'unsafe-inline'; script-src 'self'; connect-src 'self'; base-uri 'none'; form-action 'none'")
		mux.ServeHTTP(w, r)
	})
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeJSONError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]string{"error": msg})
}

func decodeJSONBody(r *http.Request, v any) error {
	dec := json.NewDecoder(io.LimitReader(r.Body, 1<<20))
	if err := dec.Decode(v); err != nil {
		return fmt.Errorf("요청 형식이 올바르지 않습니다: %w", err)
	}
	return nil
}

// ---- /api/ping -------------------------------------------------------------

func (s *guiServer) handlePing(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{"app": "codeledger", "version": appVersion})
}

// ---- /api/state ------------------------------------------------------------

func (s *guiServer) buildState() (*guiState, error) {
	dirs := s.dirs
	st := &guiState{
		Version:    appVersion,
		BaseDir:    dirs.Base,
		DataDir:    dirs.Data,
		ExportsDir: dirs.Exports,
		DefaultURL: examplePostURL,
	}
	ledger, err := loadLedger(dirs.ledgerPath())
	if err != nil {
		return nil, err
	}
	st.Ledger = computeLedgerStats(ledger)
	if _, serr := os.Stat(dirs.ledgerPath()); serr == nil {
		st.HasLedger = true
	}
	var snap *Snapshot
	if _, serr := os.Stat(dirs.snapshotPath()); serr == nil {
		s, lerr := loadSnapshot(dirs.snapshotPath())
		if lerr != nil {
			st.Warning = "저장된 스냅샷을 읽지 못했습니다: " + lerr.Error()
		} else {
			snap = s
			st.HasSnapshot = true
			st.LastURL = snap.Post.URL
			st.Analysis = buildGUIAnalysis(analyze(snap, ledger, time.Now()))
		}
	}
	st.Sanctions = buildGUISanctions(ledger, snap)
	st.Exports = listExports(dirs.Exports)
	s.mu.Lock()
	if s.job != nil {
		v := s.job.view()
		st.Job = &v
	}
	s.mu.Unlock()
	return st, nil
}

func (s *guiServer) handleState(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeJSONError(w, http.StatusMethodNotAllowed, "GET 요청만 허용됩니다")
		return
	}
	st, err := s.buildState()
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, st)
}

// ---- /api/job --------------------------------------------------------------

func (s *guiServer) handleJob(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeJSONError(w, http.StatusMethodNotAllowed, "GET 요청만 허용됩니다")
		return
	}
	id := r.URL.Query().Get("id")
	s.mu.Lock()
	j := s.job
	var v guiJobView
	found := false
	if j != nil && (id == "" || j.id == id) {
		v = j.view()
		found = true
	}
	s.mu.Unlock()
	if !found {
		writeJSONError(w, http.StatusNotFound, "진행 중인 작업을 찾을 수 없습니다")
		return
	}
	writeJSON(w, http.StatusOK, v)
}

// ---- /api/collect ----------------------------------------------------------

type guiCollectRequest struct {
	URL       string `json:"url"`
	Sort      string `json:"sort"`
	CodeRegex string `json:"code_regex"`
	NoExport  bool   `json:"no_export"`
}

func (s *guiServer) handleCollect(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSONError(w, http.StatusMethodNotAllowed, "POST 요청만 허용됩니다")
		return
	}
	var req guiCollectRequest
	if err := decodeJSONBody(r, &req); err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	req.URL = strings.TrimSpace(req.URL)
	if req.URL == "" {
		writeJSONError(w, http.StatusBadRequest, "게시글 주소를 입력하세요")
		return
	}
	sortOrder, err := validateSortOrder(req.Sort)
	if err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	if _, err := newCodePattern(req.CodeRegex); err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}

	s.mu.Lock()
	if s.job != nil && s.job.running {
		s.mu.Unlock()
		writeJSONError(w, http.StatusConflict, "이미 수집이 진행 중입니다. 끝난 뒤 다시 시도하세요")
		return
	}
	job := &collectJob{
		id:        strconv.FormatInt(time.Now().UnixNano(), 36),
		running:   true,
		total:     4,
		url:       req.URL,
		startedAt: time.Now(),
	}
	s.job = job
	view := job.view()
	s.mu.Unlock()

	opts := collectOpts{sortOrder: sortOrder, codeRegex: req.CodeRegex, noExport: req.NoExport}
	go s.runCollectJob(job, req.URL, opts)
	writeJSON(w, http.StatusAccepted, map[string]any{"job": view})
}

func (s *guiServer) runCollectJob(job *collectJob, rawURL string, opts collectOpts) {
	hooks := &collectHooks{
		Step: func(stage, total int, title string) {
			s.updateJob(job, func(j *collectJob) {
				j.stage = stage
				j.total = total
				j.stageTitle = title
				j.message = ""
				j.logs = append(j.logs, fmt.Sprintf("[%d/%d] %s", stage, total, title))
			})
		},
		Detail: func(stage int, line string) {
			s.updateJob(job, func(j *collectJob) {
				j.message = line
				j.logs = append(j.logs, line)
			})
		},
	}
	res, err := executeCollect(s.base, rawURL, opts, hooks)
	s.updateJob(job, func(j *collectJob) {
		j.running = false
		j.done = true
		j.finishedAt = time.Now()
		if err != nil {
			j.errMsg = err.Error()
			return
		}
		j.stage = 4
		j.added = res.Added
		j.refreshed = res.Refreshed
		j.ledgerCnt = res.LedgerCount
		j.fullPath = res.FullPath
		j.dupPath = res.DupPath
		j.stageTitle = "완료"
		j.wipe = res.Wipe
		if an := res.Analysis; an != nil {
			msg := fmt.Sprintf("댓글 %d건 · 고유 코드 %d개 · 중복 %d건 · 장부 신규 %d건 / 갱신 %d건 (누적 %d건)",
				an.Summary.TotalComments, an.Summary.UniqueCodes, an.DuplicateRowCount(), res.Added, res.Refreshed, res.LedgerCount)
			if res.Wipe != nil {
				msg += fmt.Sprintf(" · 댓글 전체 삭제 감지: 코드 %d개 · 식별자 %d명을 제재 이력에 기록", res.Wipe.CodeCount, res.Wipe.IdentifierCount)
			}
			j.message = msg
		}
	})
}

// ---- /api/export -----------------------------------------------------------

type guiExportRequest struct {
	Duplicates bool `json:"duplicates"`
}

func (s *guiServer) handleExport(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSONError(w, http.StatusMethodNotAllowed, "POST 요청만 허용됩니다")
		return
	}
	var req guiExportRequest
	if err := decodeJSONBody(r, &req); err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	if !s.lockIfIdle() {
		writeJSONError(w, http.StatusConflict, "수집이 진행 중입니다. 끝난 뒤 다시 시도하세요")
		return
	}
	res, err := executeExport(s.base, req.Duplicates, "", "", time.Now())
	s.mu.Unlock()
	if err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	an := res.Analysis
	name := filepath.Base(res.Path)
	writeJSON(w, http.StatusOK, map[string]any{
		"name":         name,
		"path":         res.Path,
		"url":          downloadURLFor(res.Path),
		"duplicates":   req.Duplicates,
		"dup_rows":     an.DuplicateRowCount(),
		"total_items":  len(an.Items),
		"dup_current":  an.Summary.DupCurrent,
		"dup_history":  an.Summary.DupHistory,
		"dup_both":     an.Summary.DupBoth,
		"code_history": len(an.CodeHistory),
	})
}

// ---- /api/history ----------------------------------------------------------

func (s *guiServer) handleHistory(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeJSONError(w, http.StatusMethodNotAllowed, "GET 요청만 허용됩니다")
		return
	}
	ledger, err := loadLedger(s.dirs.ledgerPath())
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	stats, rows := buildGUIHistory(ledger)
	writeJSON(w, http.StatusOK, map[string]any{"stats": stats, "rows": rows})
}

// ---- /api/check ------------------------------------------------------------

type guiCheckRequest struct {
	Query string `json:"query"`
}

type guiCheckResult struct {
	Input         string     `json:"input"`
	Code          string     `json:"code"`
	Found         bool       `json:"found"`
	Count         int        `json:"count"`
	UniqueAuthors int        `json:"unique_authors"`
	Entries       []guiEntry `json:"entries"`
}

func splitQueries(q string) []string {
	return strings.FieldsFunc(q, func(r rune) bool {
		return r == ' ' || r == '\t' || r == '\n' || r == '\r' || r == ',' || r == ';'
	})
}

func (s *guiServer) handleCheck(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSONError(w, http.StatusMethodNotAllowed, "POST 요청만 허용됩니다")
		return
	}
	var req guiCheckRequest
	if err := decodeJSONBody(r, &req); err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	tokens := splitQueries(req.Query)
	if len(tokens) == 0 {
		writeJSONError(w, http.StatusBadRequest, "조회할 코드 또는 코드 URL을 입력하세요")
		return
	}
	if len(tokens) > 100 {
		tokens = tokens[:100]
	}
	ledger, err := loadLedger(s.dirs.ledgerPath())
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	_, rows := buildGUIHistory(ledger)
	byKey := make(map[string]guiCodeHistory, len(rows))
	for _, row := range rows {
		byKey[codeKey(row.Code)] = row
	}
	results := make([]guiCheckResult, 0, len(tokens))
	seen := map[string]bool{}
	for _, tok := range tokens {
		code := extractCodeFromInput(tok)
		if code == "" {
			continue
		}
		ck := codeKey(code)
		if seen[ck] {
			continue
		}
		seen[ck] = true
		res := guiCheckResult{Input: tok, Code: code, Entries: []guiEntry{}}
		if row, ok := byKey[ck]; ok {
			res.Found = true
			res.Code = row.Code
			res.Count = row.Count
			res.UniqueAuthors = row.UniqueAuthors
			res.Entries = row.Entries
			if res.Entries == nil {
				res.Entries = []guiEntry{}
			}
		}
		results = append(results, res)
	}
	if len(results) == 0 {
		writeJSONError(w, http.StatusBadRequest, "조회할 코드를 찾지 못했습니다")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"results": results})
}

// ---- /api/sanction ---------------------------------------------------------

type guiSanctionItem struct {
	TargetKind string `json:"target_kind"`
	TargetKey  string `json:"target_key"`
	Target     string `json:"target"`
	Nickname   string `json:"nickname,omitempty"`
}

type guiSanctionRequest struct {
	Kind         string            `json:"kind"` // "code" | "identifier" | "auto" (empty = auto)
	Targets      string            `json:"targets"`
	Items        []guiSanctionItem `json:"items"`
	Note         string            `json:"note"`
	QuickComment string            `json:"quick_comment,omitempty"` // comment number for the comment's quick-record button
}

func (s *guiServer) handleSanction(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSONError(w, http.StatusMethodNotAllowed, "POST 요청만 허용됩니다")
		return
	}
	var req guiSanctionRequest
	if err := decodeJSONBody(r, &req); err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	kind := strings.ToLower(strings.TrimSpace(req.Kind))
	if kind == "" {
		kind = "auto"
	}
	if kind != SanctionTargetCode && kind != SanctionTargetIdentifier && kind != "auto" {
		writeJSONError(w, http.StatusBadRequest, "대상 구분은 code 또는 identifier여야 합니다")
		return
	}
	note := sanitizeNote(req.Note)
	if strings.TrimSpace(req.Targets) == "" && len(req.Items) == 0 {
		writeJSONError(w, http.StatusBadRequest, "제재 이력에 추가할 코드 또는 식별자를 입력하세요")
		return
	}

	if !s.lockIfIdle() {
		writeJSONError(w, http.StatusConflict, "수집이 진행 중입니다. 끝난 뒤 다시 시도하세요")
		return
	}
	resp, status, errMsg := s.applySanctionAdd(kind, req.Targets, req.Items, note, req.QuickComment, time.Now())
	s.mu.Unlock()
	if errMsg != "" {
		writeJSONError(w, status, errMsg)
		return
	}
	writeJSON(w, http.StatusOK, resp)
}

// applySanctionAdd records manual sanctions. When quickComment is non-empty
// the entries belong to that comment's quick-record button: each target is
// recorded at most once per comment, so repeated clicks add nothing. The
// caller must hold s.mu.
func (s *guiServer) applySanctionAdd(kind, targetsText string, items []guiSanctionItem, note, quickComment string, now time.Time) (map[string]any, int, string) {
	ledger, err := loadLedger(s.dirs.ledgerPath())
	if err != nil {
		return nil, http.StatusInternalServerError, err.Error()
	}
	snap, _ := loadSnapshot(s.dirs.snapshotPath())
	quickComment = strings.TrimSpace(quickComment)
	source := ""
	if quickComment != "" {
		source = quickSanctionSource(quickComment)
		if note == "" {
			note = quickSanctionNote(quickComment)
		}
	}
	var targets []sanctionTarget
	invalid := 0
	const maxTargets = 200
	if strings.TrimSpace(targetsText) != "" {
		switch kind {
		case SanctionTargetCode:
			targets = append(targets, codeTargetsFromText(targetsText)...)
		case SanctionTargetIdentifier:
			var ts []sanctionTarget
			ts, invalid = identifierTargetsFromText(ledger, snap, targetsText)
			targets = append(targets, ts...)
		default:
			// Auto: tokens that look like codes become code targets,
			// everything else is treated as an identifier.
			ts, bad := autoTargetsFromText(ledger, snap, targetsText)
			targets = append(targets, ts...)
			invalid += bad
		}
	}
	for _, it := range items {
		ik := strings.ToLower(strings.TrimSpace(it.TargetKind))
		switch ik {
		case SanctionTargetCode:
			key := codeKey(it.TargetKey)
			// Tolerate a URL or "code=..." value passed as the key.
			if m := matchedCodeFromToken(it.TargetKey); m != "" {
				key = codeKey(m)
			}
			if key == "" {
				key = codeKey(matchedCodeFromToken(it.Target))
			}
			if key == "" {
				continue
			}
			val := strings.TrimSpace(it.Target)
			if m := matchedCodeFromToken(val); m != "" {
				val = m
			}
			if val == "" {
				val = key
			}
			targets = append(targets, sanctionTarget{Kind: SanctionTargetCode, Key: key, Value: val})
		case SanctionTargetIdentifier:
			key := strings.TrimSpace(it.TargetKey)
			// Normalize bare keys: "id:..." / "ip:..." are kept; anything else
			// is resolved like free-form identifier input so legacy masked
			// displays map back to the real author key.
			if key == "" || (!strings.HasPrefix(key, "id:") && !strings.HasPrefix(key, "ip:")) {
				tok := key
				if tok == "" {
					tok = it.Target
				}
				t, ok := resolveIdentifierTarget(ledger, snap, tok)
				if !ok {
					continue
				}
				if strings.TrimSpace(it.Nickname) != "" {
					t.Nickname = strings.TrimSpace(it.Nickname)
				}
				targets = append(targets, t)
				continue
			}
			val := strings.TrimSpace(it.Target)
			if val == "" {
				val = IdentifierValue(key)
			}
			targets = append(targets, sanctionTarget{Kind: SanctionTargetIdentifier, Key: key, Value: val, Nickname: strings.TrimSpace(it.Nickname)})
		}
	}
	if len(targets) > maxTargets {
		targets = targets[:maxTargets]
	}
	if len(targets) == 0 {
		if invalid > 0 {
			return nil, http.StatusBadRequest, fmt.Sprintf("추가할 대상을 찾지 못했습니다 (해석하지 못한 값 %d개)", invalid)
		}
		return nil, http.StatusBadRequest, "추가할 코드를 찾지 못했습니다"
	}
	added, skipped := addSanctionEntries(ledger, targets, "", note, source, now)
	if added == 0 {
		msg := "추가된 제재 기록이 없습니다. (유효하지 않은 값)"
		if skipped > 0 {
			if source != "" {
				msg = fmt.Sprintf("이 댓글의 제재 기록은 이미 있습니다 (건너뜀 %d건)", skipped)
			} else {
				msg = fmt.Sprintf("이미 기록된 대상이라 추가하지 않았습니다 (건너뜀 %d건)", skipped)
			}
		}
		return map[string]any{
			"added":   0,
			"skipped": skipped,
			"message": msg,
		}, http.StatusOK, ""
	}
	if err := saveLedger(s.dirs.ledgerPath(), ledger); err != nil {
		return nil, http.StatusInternalServerError, err.Error()
	}
	return map[string]any{
		"added":   added,
		"skipped": skipped,
		"message": fmt.Sprintf("제재 이력에 %d건을 추가했습니다 (건너뜀 %d건)", added, skipped),
	}, http.StatusOK, ""
}

type guiSanctionDeleteRequest struct {
	ID         string `json:"id"`
	RoundID    string `json:"round_id"`
	TargetKind string `json:"target_kind"`
	TargetKey  string `json:"target_key"`
	Target     string `json:"target"`
}

func (s *guiServer) handleSanctionDelete(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSONError(w, http.StatusMethodNotAllowed, "POST 요청만 허용됩니다")
		return
	}
	var req guiSanctionDeleteRequest
	if err := decodeJSONBody(r, &req); err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	req.ID = strings.TrimSpace(req.ID)
	req.RoundID = strings.TrimSpace(req.RoundID)
	req.TargetKind = strings.ToLower(strings.TrimSpace(req.TargetKind))
	req.TargetKey = strings.TrimSpace(req.TargetKey)
	req.Target = strings.TrimSpace(req.Target)
	if req.ID == "" && req.RoundID == "" && req.TargetKey == "" && req.Target == "" {
		writeJSONError(w, http.StatusBadRequest, "삭제할 제재 기록을 지정하세요")
		return
	}
	if !s.lockIfIdle() {
		writeJSONError(w, http.StatusConflict, "수집이 진행 중입니다. 끝난 뒤 다시 시도하세요")
		return
	}
	resp, status, errMsg := s.applySanctionDelete(req, time.Now())
	s.mu.Unlock()
	if errMsg != "" {
		writeJSONError(w, status, errMsg)
		return
	}
	writeJSON(w, http.StatusOK, resp)
}

// applySanctionDelete removes sanctions by entry id, round id, or target. The
// caller must hold s.mu.
func (s *guiServer) applySanctionDelete(req guiSanctionDeleteRequest, now time.Time) (map[string]any, int, string) {
	ledger, err := loadLedger(s.dirs.ledgerPath())
	if err != nil {
		return nil, http.StatusInternalServerError, err.Error()
	}
	var removed int
	switch {
	case req.ID != "":
		removed = deleteSanctions(ledger, req.ID, "", "", "", now)
	case req.RoundID != "":
		removed = deleteSanctions(ledger, "", req.RoundID, "", "", now)
		// Deleting a detected wipe round also removes its round metadata even
		// if every entry of that round had already been deleted individually.
		if removed == 0 {
			kept := make([]SanctionRound, 0, len(ledger.Rounds))
			for _, r := range ledger.Rounds {
				if r.ID != req.RoundID {
					kept = append(kept, r)
				}
			}
			if len(kept) != len(ledger.Rounds) {
				ledger.Rounds = kept
				ledger.UpdatedAt = now
				if err := saveLedger(s.dirs.ledgerPath(), ledger); err != nil {
					return nil, http.StatusInternalServerError, err.Error()
				}
				return map[string]any{"removed": 0, "message": "자동 감지 회차를 삭제했습니다"}, http.StatusOK, ""
			}
		}
	default:
		kind := req.TargetKind
		key := req.TargetKey
		if kind != SanctionTargetCode && kind != SanctionTargetIdentifier {
			if code := extractCodeFromInput(req.Target); code != "" && key == "" {
				kind = SanctionTargetCode
				key = codeKey(code)
			} else {
				kind = ""
			}
		}
		if key == "" && kind != "" {
			if kind == SanctionTargetCode {
				for _, t := range codeTargetsFromText(req.Target) {
					removed += deleteSanctions(ledger, "", "", t.Kind, t.Key, now)
				}
			} else {
				snap, _ := loadSnapshot(s.dirs.snapshotPath())
				ts, _ := identifierTargetsFromText(ledger, snap, req.Target)
				for _, t := range ts {
					removed += deleteSanctions(ledger, "", "", t.Kind, t.Key, now)
				}
			}
		} else if kind != "" && key != "" {
			removed = deleteSanctions(ledger, "", "", kind, key, now)
		}
		if removed == 0 {
			return nil, http.StatusNotFound, "일치하는 제재 기록이 없습니다"
		}
	}
	if removed == 0 {
		return nil, http.StatusNotFound, "일치하는 제재 기록이 없습니다"
	}
	if err := saveLedger(s.dirs.ledgerPath(), ledger); err != nil {
		return nil, http.StatusInternalServerError, err.Error()
	}
	return map[string]any{
		"removed": removed,
		"message": fmt.Sprintf("제재 기록 %d건을 삭제했습니다", removed),
	}, http.StatusOK, ""
}

type guiSanctionUpdateRequest struct {
	ID   string `json:"id"`
	Note string `json:"note"`
}

func (s *guiServer) handleSanctionUpdate(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSONError(w, http.StatusMethodNotAllowed, "POST 요청만 허용됩니다")
		return
	}
	var req guiSanctionUpdateRequest
	if err := decodeJSONBody(r, &req); err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	req.ID = strings.TrimSpace(req.ID)
	if req.ID == "" {
		writeJSONError(w, http.StatusBadRequest, "수정할 제재 기록 ID를 지정하세요")
		return
	}
	if !s.lockIfIdle() {
		writeJSONError(w, http.StatusConflict, "수집이 진행 중입니다. 끝난 뒤 다시 시도하세요")
		return
	}
	resp, status, errMsg := s.applySanctionUpdate(req.ID, req.Note, time.Now())
	s.mu.Unlock()
	if errMsg != "" {
		writeJSONError(w, status, errMsg)
		return
	}
	writeJSON(w, http.StatusOK, resp)
}

// applySanctionUpdate changes the memo of one sanction entry. The caller must
// hold s.mu.
func (s *guiServer) applySanctionUpdate(id, note string, now time.Time) (map[string]any, int, string) {
	ledger, err := loadLedger(s.dirs.ledgerPath())
	if err != nil {
		return nil, http.StatusInternalServerError, err.Error()
	}
	entry, ok := updateSanctionNote(ledger, id, note, now)
	if !ok {
		return nil, http.StatusNotFound, "일치하는 제재 기록이 없습니다"
	}
	if err := saveLedger(s.dirs.ledgerPath(), ledger); err != nil {
		return nil, http.StatusInternalServerError, err.Error()
	}
	msg := "제재 기록 메모를 수정했습니다"
	if entry.Note == "" {
		msg = "제재 기록 메모를 비웠습니다"
	}
	return map[string]any{"id": entry.ID, "note": entry.Note, "message": msg}, http.StatusOK, ""
}

// ---- /api/import -----------------------------------------------------------

func (s *guiServer) handleImport(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSONError(w, http.StatusMethodNotAllowed, "POST 요청만 허용됩니다")
		return
	}
	if err := r.ParseMultipartForm(64 << 20); err != nil {
		writeJSONError(w, http.StatusBadRequest, "업로드를 읽지 못했습니다: "+err.Error())
		return
	}
	file, hdr, err := r.FormFile("file")
	if err != nil {
		writeJSONError(w, http.StatusBadRequest, "가져올 엑셀 파일이 없습니다")
		return
	}
	defer file.Close()
	origName := hdr.Filename
	if !strings.EqualFold(filepath.Ext(origName), ".xlsx") {
		writeJSONError(w, http.StatusBadRequest, ".xlsx 파일만 가져올 수 있습니다")
		return
	}
	if err := os.MkdirAll(s.dirs.Data, 0o755); err != nil {
		writeJSONError(w, http.StatusInternalServerError, "data 폴더를 만들지 못했습니다: "+err.Error())
		return
	}
	tmp, err := os.CreateTemp(s.dirs.Data, "import-*.xlsx")
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, "임시 파일을 만들지 못했습니다: "+err.Error())
		return
	}
	tmpPath := tmp.Name()
	defer os.Remove(tmpPath)
	if _, err := io.Copy(tmp, io.LimitReader(file, 64<<20)); err != nil {
		tmp.Close()
		writeJSONError(w, http.StatusInternalServerError, "파일을 저장하지 못했습니다: "+err.Error())
		return
	}
	if err := tmp.Close(); err != nil {
		writeJSONError(w, http.StatusInternalServerError, "파일을 저장하지 못했습니다: "+err.Error())
		return
	}

	// Serialize the ledger update with collection jobs.
	if !s.lockIfIdle() {
		writeJSONError(w, http.StatusConflict, "수집이 진행 중입니다. 끝난 뒤 다시 시도하세요")
		return
	}
	resp, status, errMsg := s.applyImport(tmpPath, origName, time.Now())
	s.mu.Unlock()
	if errMsg != "" {
		writeJSONError(w, status, errMsg)
		return
	}
	writeJSON(w, http.StatusOK, resp)
}

// applyImport merges the uploaded workbook into the ledger. The caller must
// hold s.mu (acquired through lockIfIdle).
func (s *guiServer) applyImport(tmpPath, origName string, now time.Time) (map[string]any, int, string) {
	ledger, err := loadLedger(s.dirs.ledgerPath())
	if err != nil {
		return nil, http.StatusInternalServerError, err.Error()
	}
	added, skipped, rowsRead, ierr := importWorkbook(tmpPath, ledger, now)
	if ierr != nil {
		return nil, http.StatusBadRequest, ierr.Error()
	}
	if added > 0 {
		ledger.UpdatedAt = now
		if err := saveLedger(s.dirs.ledgerPath(), ledger); err != nil {
			return nil, http.StatusInternalServerError, err.Error()
		}
	}
	return map[string]any{
		"file":         filepath.Base(origName),
		"added":        added,
		"skipped":      skipped,
		"rows_read":    rowsRead,
		"ledger_total": len(ledger.Records),
	}, http.StatusOK, ""
}

// ---- /api/download ---------------------------------------------------------

func (s *guiServer) handleDownload(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeJSONError(w, http.StatusMethodNotAllowed, "GET 요청만 허용됩니다")
		return
	}
	name := r.URL.Query().Get("name")
	if name == "" || name != filepath.Base(name) || strings.ContainsAny(name, `/\`) || name == "." || name == ".." {
		writeJSONError(w, http.StatusBadRequest, "파일 이름이 올바르지 않습니다")
		return
	}
	if !strings.EqualFold(filepath.Ext(name), ".xlsx") {
		writeJSONError(w, http.StatusBadRequest, ".xlsx 파일만 내려받을 수 있습니다")
		return
	}
	full := filepath.Join(s.dirs.Exports, name)
	fi, err := os.Stat(full)
	if err != nil || fi.IsDir() {
		writeJSONError(w, http.StatusNotFound, "파일을 찾을 수 없습니다: "+name)
		return
	}
	w.Header().Set("Content-Type", "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet")
	w.Header().Set("Content-Disposition", "attachment; filename=\"export.xlsx\"; filename*=UTF-8''"+url.PathEscape(name))
	http.ServeFile(w, r, full)
}

// ---- /api/reveal -----------------------------------------------------------

type guiRevealRequest struct {
	Target string `json:"target"`
}

func (s *guiServer) handleReveal(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSONError(w, http.StatusMethodNotAllowed, "POST 요청만 허용됩니다")
		return
	}
	var req guiRevealRequest
	if err := decodeJSONBody(r, &req); err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	var dir string
	switch req.Target {
	case "exports", "":
		dir = s.dirs.Exports
	case "data":
		dir = s.dirs.Data
	default:
		writeJSONError(w, http.StatusBadRequest, "알 수 없는 폴더입니다")
		return
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		writeJSONError(w, http.StatusInternalServerError, "폴더를 만들지 못했습니다: "+err.Error())
		return
	}
	if err := openFolder(dir); err != nil {
		writeJSONError(w, http.StatusInternalServerError, "폴더를 열지 못했습니다: "+err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "path": dir})
}

// ---- /api/quit -------------------------------------------------------------

func (s *guiServer) handleQuit(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSONError(w, http.StatusMethodNotAllowed, "POST 요청만 허용됩니다")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
	go func() {
		time.Sleep(150 * time.Millisecond)
		s.triggerQuit()
	}()
}

// ---------------------------------------------------------------------------
// Launching the GUI
// ---------------------------------------------------------------------------

func openBrowser(u string) error {
	switch runtime.GOOS {
	case "darwin":
		return exec.Command("open", u).Start()
	case "windows":
		return exec.Command("rundll32", "url.dll,FileProtocolHandler", u).Start()
	default:
		return exec.Command("xdg-open", u).Start()
	}
}

func openFolder(dir string) error {
	switch runtime.GOOS {
	case "darwin":
		return exec.Command("open", dir).Start()
	case "windows":
		return exec.Command("explorer", dir).Start()
	default:
		return exec.Command("xdg-open", dir).Start()
	}
}

// isCodeLedgerRunning reports whether another CodeLedger GUI already listens
// on the given port.
func isCodeLedgerRunning(port int) bool {
	client := &http.Client{Timeout: 500 * time.Millisecond}
	resp, err := client.Get(fmt.Sprintf("http://127.0.0.1:%d/api/ping", port))
	if err != nil {
		return false
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return false
	}
	var pong struct {
		App string `json:"app"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 4096)).Decode(&pong); err != nil {
		return false
	}
	return pong.App == "codeledger"
}

func listenGUI(start int, fixed bool) (net.Listener, int, error) {
	ports := []int{start}
	if !fixed {
		for p := start + 1; p <= start+20; p++ {
			ports = append(ports, p)
		}
		ports = append(ports, 0) // let the OS pick a free port
	}
	var lastErr error
	for _, p := range ports {
		ln, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", p))
		if err == nil {
			return ln, ln.Addr().(*net.TCPAddr).Port, nil
		}
		lastErr = err
	}
	if fixed {
		return nil, 0, fmt.Errorf("포트 %d를 사용할 수 없습니다: %v", start, lastErr)
	}
	return nil, 0, lastErr
}

func cmdGUI(base string, args []string) error {
	port := defaultGUIPort
	portSet := false
	noOpen := false
	for i := 0; i < len(args); i++ {
		a := args[i]
		switch {
		case a == "-h" || a == "--help":
			fmt.Println("사용법: codeledger gui [--port <N>] [--no-open]")
			fmt.Println("  브라우저 화면(GUI)을 엽니다. 로컬(127.0.0.1)에서만 동작합니다.")
			fmt.Println("  --port <N>   사용할 포트 (기본 8765, 비어 있으면 다음 빈 포트 자동 선택)")
			fmt.Println("  --no-open    브라우저를 자동으로 열지 않음")
			return nil
		case a == "--no-open":
			noOpen = true
		case a == "--port" || strings.HasPrefix(a, "--port="):
			v, ok := flagValue(a, "--port", args, &i)
			if !ok {
				return errors.New("--port 값이 필요합니다")
			}
			n, perr := strconv.Atoi(strings.TrimSpace(v))
			if perr != nil || n < 1 || n > 65535 {
				return fmt.Errorf("--port 값은 1~65535 사이의 정수여야 합니다: %s", v)
			}
			port = n
			portSet = true
		default:
			return fmt.Errorf("알 수 없는 옵션 또는 인자입니다: %s", a)
		}
	}

	// Reuse an already running instance on the default port instead of
	// starting a second server.
	if !portSet && isCodeLedgerRunning(defaultGUIPort) {
		u := fmt.Sprintf("http://127.0.0.1:%d/", defaultGUIPort)
		fmt.Printf("이미 실행 중인 CodeLedger GUI를 엽니다: %s\n", u)
		if !noOpen {
			if err := openBrowser(u); err != nil {
				fmt.Printf("브라우저를 열지 못했습니다. 직접 여세요: %s\n", u)
			}
		}
		return nil
	}

	ln, port, err := listenGUI(port, portSet)
	if err != nil {
		return fmt.Errorf("GUI 서버를 시작하지 못했습니다: %w", err)
	}
	gs := newGUIServer(base)
	httpSrv := &http.Server{
		Handler:           gs.handler(),
		ReadHeaderTimeout: 10 * time.Second,
	}
	urlStr := fmt.Sprintf("http://127.0.0.1:%d/", port)

	fmt.Printf("CodeLedger GUI v%s 실행 중: %s\n", appVersion, urlStr)
	fmt.Printf("데이터 폴더: %s\n", gs.dirs.Data)
	fmt.Println("종료하려면 이 창에서 Ctrl+C를 누르거나, GUI 오른쪽 위의 [프로그램 종료]를 누르세요.")
	fmt.Println("(이 창을 닫아도 데이터는 그대로 유지됩니다)")
	if !noOpen {
		if err := openBrowser(urlStr); err != nil {
			fmt.Printf("브라우저를 자동으로 열지 못했습니다. 위 주소를 직접 여세요.\n")
		}
	}

	serveErr := make(chan error, 1)
	go func() { serveErr <- httpSrv.Serve(ln) }()

	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, os.Interrupt, syscall.SIGTERM)

	select {
	case <-sigCh:
		fmt.Println("\n종료하는 중...")
	case <-gs.quitCh:
	case err := <-serveErr:
		if err != nil && !errors.Is(err, http.ErrServerClosed) {
			return err
		}
	}

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if err := httpSrv.Shutdown(ctx); err != nil {
		_ = httpSrv.Close()
	}
	fmt.Println("CodeLedger GUI를 종료했습니다. (수집한 데이터는 그대로 유지됩니다)")
	return nil
}
