// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0
// Required Notice: Copyright Techinshit (https://github.com/Techinshit)

package main

import "time"

// PostInfo holds metadata about the collected DCInside post.
type PostInfo struct {
	GalleryID    string    `json:"gallery_id"`
	GalleryType  string    `json:"gallery_type,omitempty"`
	GalleryName  string    `json:"gallery_name,omitempty"`
	PostNo       string    `json:"post_no"`
	Title        string    `json:"title"`
	URL          string    `json:"url"`
	CollectedAt  time.Time `json:"collected_at"`
	TotalCnt     int       `json:"total_cnt"` // value of total_cnt returned by the comment API
	AdCount      int       `json:"ad_count"`  // "댓글돌이" advertisement entries that were skipped
	FetchedPages int       `json:"fetched_pages,omitempty"`
	FetchNote    string    `json:"fetch_note,omitempty"` // diagnostic when total_cnt and collected count differ
}

// Comment is a single collected comment or reply.
type Comment struct {
	No       string   `json:"no"`
	ParentNo string   `json:"parent_no,omitempty"`
	Depth    int      `json:"depth"`
	IsReply  bool     `json:"is_reply"`
	Deleted  bool     `json:"deleted"`
	Nickname string   `json:"nickname"`
	Nicktype string   `json:"nicktype"`
	UserID   string   `json:"user_id,omitempty"`
	MaskedID string   `json:"masked_id,omitempty"`
	IP       string   `json:"ip,omitempty"`
	DateRaw  string   `json:"date_raw"`
	Date     string   `json:"date,omitempty"`
	Text     string   `json:"text"`
	Codes    []string `json:"codes,omitempty"`
}

// Identity returns the author classification, a stable grouping key and the
// value shown to users (the full user ID for fixed-nick accounts, the partial
// IP provided by DCInside for anonymous comments).
func (c Comment) Identity() (kind, key, display string) {
	if c.UserID != "" {
		return "식별코드", "id:" + c.UserID, c.UserID
	}
	if c.IP != "" {
		return "IP", "ip:" + c.IP, c.IP
	}
	nick := c.Nickname
	if nick == "" {
		nick = "-"
	}
	return "-", "unknown:" + nick, nick
}

// IdentifierValue strips the internal prefix from AuthorKey for display.
func IdentifierValue(authorKey string) string {
	switch {
	case len(authorKey) > 3 && authorKey[:3] == "id:":
		return authorKey[3:]
	case len(authorKey) > 3 && authorKey[:3] == "ip:":
		return authorKey[3:]
	case len(authorKey) > 8 && authorKey[:8] == "unknown:":
		return authorKey[8:]
	}
	return authorKey
}

// Snapshot is the result of one collection run for a single post.
type Snapshot struct {
	Post     PostInfo  `json:"post"`
	Comments []Comment `json:"comments"`
}

// Record is one code occurrence stored in the persistent ledger.
type Record struct {
	CodeKey       string    `json:"code_key"`
	Code          string    `json:"code"`
	PostURL       string    `json:"post_url"`
	PostTitle     string    `json:"post_title,omitempty"`
	GalleryID     string    `json:"gallery_id"`
	GalleryName   string    `json:"gallery_name,omitempty"`
	PostNo        string    `json:"post_no"`
	CommentNo     string    `json:"comment_no"`
	ParentNo      string    `json:"parent_no,omitempty"`
	IsReply       bool      `json:"is_reply"`
	AuthorKind    string    `json:"author_kind"`
	AuthorKey     string    `json:"author_key"`
	AuthorDisplay string    `json:"author_display"`
	Nickname      string    `json:"nickname"`
	UserID        string    `json:"user_id,omitempty"`
	IP            string    `json:"ip,omitempty"`
	Date          string    `json:"date,omitempty"`
	Text          string    `json:"text,omitempty"`
	FirstSeenAt   time.Time `json:"first_seen_at"`
	LastSeenAt    time.Time `json:"last_seen_at"`
	SeenRuns      int       `json:"seen_runs"`
}

// Key uniquely identifies a record: one code in one comment of one post.
func (r Record) Key() string {
	return recordKey(r.GalleryID, r.PostNo, r.CommentNo, r.CodeKey)
}

func recordKey(galleryID, postNo, commentNo, codeKey string) string {
	return galleryID + "\x1f" + postNo + "\x1f" + commentNo + "\x1f" + codeKey
}

const (
	// SanctionTargetCode / SanctionTargetIdentifier are the two kinds of
	// moderation-history targets.
	SanctionTargetCode       = "code"
	SanctionTargetIdentifier = "identifier"
	// SanctionRoundWipe marks a sanction batch that was created automatically
	// when a collection found that the previous comments had been wiped.
	SanctionRoundWipe = "wipe"
)

// Sanction is one recorded moderation ("제재") action against a shared code or
// the identifier that posted it. Sanctions are looked up when a new collection
// runs so that repeat offenders are flagged immediately.
type Sanction struct {
	ID         string    `json:"id"`
	RoundID    string    `json:"round_id,omitempty"`
	TargetKind string    `json:"target_kind"` // "code" | "identifier"
	TargetKey  string    `json:"target_key"`  // upper-case code key or author key ("id:..." / "ip:...")
	Target     string    `json:"target"`      // display value (code or identifier)
	Nickname   string    `json:"nickname,omitempty"`
	Note       string    `json:"note,omitempty"`
	Source     string    `json:"source,omitempty"` // "comment:<no>" when created by that comment's quick-record button
	CreatedAt  time.Time `json:"created_at"`
}

// SanctionRound groups sanctions that were created by one moderation event.
// Wipe rounds are produced automatically when a previously collected comment
// set has (almost) completely disappeared by the next collection.
type SanctionRound struct {
	ID               string    `json:"id"`
	Kind             string    `json:"kind"` // "wipe"
	DetectedAt       time.Time `json:"detected_at"`
	GalleryID        string    `json:"gallery_id,omitempty"`
	PostNo           string    `json:"post_no,omitempty"`
	PostTitle        string    `json:"post_title,omitempty"`
	PostURL          string    `json:"post_url,omitempty"`
	PrevLiveComments int       `json:"prev_live_comments"`
	VanishedComments int       `json:"vanished_comments"`
	PrevLiveRecords  int       `json:"prev_live_records"`
	VanishedRecords  int       `json:"vanished_records"`
	NewLiveComments  int       `json:"new_live_comments"`
	VanishedCodes    int       `json:"vanished_codes"`
	VanishedIDs      int       `json:"vanished_identifiers"`
}

// SanctionSummary aggregates every sanction entry for one target. When the
// analysis has a snapshot, Reappeared/CurrentRefs tell whether the target is
// visible again in the latest collection.
type SanctionSummary struct {
	TargetKind    string
	TargetKey     string
	Target        string
	Nickname      string
	Count         int
	FirstAt       time.Time
	LastAt        time.Time
	LastNote      string
	RoundIDs      []string
	Reappeared    bool
	CurrentRefs   []string
	Excluded      bool   // marked as a false positive (오탐 제외)
	ExclusionMemo string // reason attached to the exclusion
}

// SanctionHit is the per-comment / per-identifier view of a sanction target.
type SanctionHit struct {
	TargetKind    string
	TargetKey     string
	Target        string
	Count         int
	LastAt        time.Time
	LastNote      string
	QuickRecorded bool // this comment's quick-record already covers the target (per-comment hits only)
}

// Ledger is the persistent history of every code occurrence ever collected,
// plus the moderation (제재) history. Keeping both in one file means that
// deleting data/ resets everything at once.
type Ledger struct {
	Version    int             `json:"version"`
	UpdatedAt  time.Time       `json:"updated_at"`
	Records    []Record        `json:"records"`
	Sanctions  []Sanction      `json:"sanctions,omitempty"`
	Rounds     []SanctionRound `json:"rounds,omitempty"`
	Exclusions []Exclusion     `json:"exclusions,omitempty"`
	Imports    []ImportRecord  `json:"imports,omitempty"`
}

const (
	ExclusionHistory  = "history"
	ExclusionSanction = "sanction"
)

// Exclusion records a user-confirmed false positive. History exclusions apply
// to one comment (all of its past-history matches); sanction exclusions apply
// to one sanction target and stop it from being flagged as reappeared.
type Exclusion struct {
	ID         string    `json:"id"`
	Kind       string    `json:"kind"` // "history" | "sanction"
	GalleryID  string    `json:"gallery_id,omitempty"`
	PostNo     string    `json:"post_no,omitempty"`
	CommentNo  string    `json:"comment_no,omitempty"`
	TargetKind string    `json:"target_kind,omitempty"`
	TargetKey  string    `json:"target_key,omitempty"`
	Memo       string    `json:"memo,omitempty"`
	CreatedAt  time.Time `json:"created_at"`
}

// ImportRecord keeps a short audit trail of workbook imports so the latest
// import can be undone and previous imports remain visible in the GUI.
type ImportRecord struct {
	ID         string    `json:"id"`
	At         time.Time `json:"at"`
	Files      []string  `json:"files"`
	RowsRead   int       `json:"rows_read"`
	Added      int       `json:"added"`
	Skipped    int       `json:"skipped"`
	BackupName string    `json:"backup_name,omitempty"`
	AddedKeys  []string  `json:"added_keys,omitempty"`
}

// HistoryMatch is a previous occurrence of a code that is not part of the
// current snapshot (deleted comment, edited comment, or another post).
type HistoryMatch struct {
	PostURL       string    `json:"post_url"`
	PostTitle     string    `json:"post_title,omitempty"`
	GalleryID     string    `json:"gallery_id"`
	GalleryName   string    `json:"gallery_name,omitempty"`
	PostNo        string    `json:"post_no"`
	CommentNo     string    `json:"comment_no"`
	AuthorKind    string    `json:"author_kind"`
	AuthorKey     string    `json:"author_key"`
	AuthorDisplay string    `json:"author_display"`
	Nickname      string    `json:"nickname"`
	Date          string    `json:"date,omitempty"`
	FirstSeenAt   time.Time `json:"first_seen_at"`
	LastSeenAt    time.Time `json:"last_seen_at"`
	SeenRuns      int       `json:"seen_runs"`
}

// Analysis is the full duplicate report for one snapshot.
type Analysis struct {
	Post            PostInfo
	GeneratedAt     time.Time
	Items           []AnalyzedComment
	Groups          []IdentifierGroup
	DuplicateCodes  []DuplicateCode
	CodeHistory     []CodeHistoryRow
	SanctionTargets []SanctionSummary
	SanctionRounds  []SanctionRound
	Summary         Summary
}

// AnalyzedComment is a Comment with duplicate analysis attached.
type AnalyzedComment struct {
	Comment
	AuthorKind      string
	AuthorKey       string
	AuthorDisplay   string
	Judge           string
	DupCodes        []string // codes that caused a duplicate flag
	DupCurrent      bool
	DupHistory      bool
	MultiCode       bool
	CurrentMatchNos []string
	HistoryMatches  []HistoryMatch
	SanctionHits    []SanctionHit // moderation history matching this comment's codes or author
	HistoryExcluded bool          // past-history duplicate was ignored by an 오탐 제외 entry
	ExclusionMemo   string
}

// IdentifierGroup aggregates all comments written by the same identifier
// (fixed-nick user id or anonymous IP prefix).
type IdentifierGroup struct {
	AuthorKind        string
	AuthorKey         string
	Identifier        string
	Display           string
	Nicknames         []string
	TotalComments     int
	CodeComments      int
	CodeCount         int
	UniqueCodes       int
	DupCurrent        int
	DupHistory        int
	MultiCodeComments int
	Codes             []string
	FirstDate         string
	LastDate          string
	Note              string
	SanctionHits      []SanctionHit
}

// DuplicateCode summarizes a code that is duplicated in or against the current
// snapshot.
type DuplicateCode struct {
	Code         string
	CurrentNos   []string
	PastCount    int
	TotalCount   int
	HistoryOnly  bool
	FirstPastRef string
}

// CodeHistoryRow aggregates every ledger record that carries the same code.
type CodeHistoryRow struct {
	CodeKey       string
	Code          string
	Count         int
	UniqueAuthors int
	FirstSeen     time.Time
	LastSeen      time.Time
	Entries       []Record
}

// Summary contains headline numbers for the 콘솔 출력 and 요약 sheet.
type Summary struct {
	TotalComments           int
	TopLevel                int
	Replies                 int
	Deleted                 int
	NoCode                  int
	Ads                     int
	CodeComments            int
	CodeOccurrences         int
	UniqueCodes             int
	Normal                  int
	DupCurrent              int
	DupHistory              int
	DupBoth                 int
	JudgeMulti              int
	MultiCode               int
	MultiSubmitIdentifiers  int
	Identifiers             int
	LedgerRecords           int
	LedgerUniqueCodes       int
	LedgerDuplicateCodes    int
	SanctionTargets         int
	SanctionCodeTargets     int
	SanctionIDTargets       int
	SanctionHitComments     int
	HistoryExcluded         int
	SanctionExcludedTargets int
}

const (
	JudgeNormal     = "정상"
	JudgeDupCurrent = "현재 중복"
	JudgeDupHistory = "과거 이력 중복"
	JudgeDupBoth    = "현재+과거 중복"
	JudgeMultiCode  = "복수 코드"
	JudgeDeleted    = "삭제됨"
	JudgeNoCode     = "코드없음"
)
