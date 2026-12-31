// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0
// Required Notice: Copyright Techinshit (https://github.com/Techinshit)

package main

import (
	"fmt"
	"net"
	"sort"
	"strings"
	"time"
)

// Wipe detection thresholds. A collection is treated as "comments were wiped"
// when the previous snapshot had at least wipeMinComments live code comments
// and either none of their code records survived, or at least wipeMinRatio of
// them disappeared.
const (
	wipeMinComments = 3
	wipeMinRatio    = 0.8
)

// ---------------------------------------------------------------------------
// Persistence helpers
// ---------------------------------------------------------------------------

func sanitizeNote(s string) string {
	s = strings.TrimSpace(s)
	const maxRunes = 300
	r := []rune(s)
	if len(r) > maxRunes {
		s = string(r[:maxRunes])
	}
	return s
}

// quickSanctionSource is the Source marker stored on entries created by a
// comment's quick-record button. It stays stable when the memo is edited, so
// the same comment cannot be quick-recorded twice.
func quickSanctionSource(commentNo string) string {
	return "comment:" + strings.TrimSpace(commentNo)
}

// quickSanctionNote is the default memo of a quick record from one comment.
func quickSanctionNote(commentNo string) string {
	return "댓글 #" + strings.TrimSpace(commentNo) + "에서 빠른 기록"
}

// normalizeSanctions repairs hand-edited or older ledger files in place. It is
// called from loadLedger so the rest of the program can rely on valid entries.
func normalizeSanctions(l *Ledger) {
	out := make([]Sanction, 0, len(l.Sanctions))
	seen := map[string]bool{}
	for _, s := range l.Sanctions {
		s.ID = strings.TrimSpace(s.ID)
		s.RoundID = strings.TrimSpace(s.RoundID)
		s.TargetKind = strings.ToLower(strings.TrimSpace(s.TargetKind))
		s.TargetKey = strings.TrimSpace(s.TargetKey)
		s.Target = strings.TrimSpace(s.Target)
		s.Nickname = strings.TrimSpace(s.Nickname)
		s.Note = sanitizeNote(s.Note)
		s.Source = strings.TrimSpace(s.Source)
		if s.TargetKey == "" {
			continue
		}
		switch s.TargetKind {
		case SanctionTargetCode:
			s.TargetKey = codeKey(s.TargetKey)
			if s.TargetKey == "" {
				continue
			}
			if s.Target == "" {
				s.Target = s.TargetKey
			}
		case SanctionTargetIdentifier:
			// Show the full user ID / partial IP, upgrading older masked values.
			s.Target = IdentifierValue(s.TargetKey)
		default:
			continue
		}
		if s.ID == "" {
			s.ID = fmt.Sprintf("s-legacy-%d", len(out)+1)
		}
		for seen[s.ID] {
			s.ID += "x"
		}
		seen[s.ID] = true
		out = append(out, s)
	}
	l.Sanctions = out

	rout := make([]SanctionRound, 0, len(l.Rounds))
	rseen := map[string]bool{}
	for _, r := range l.Rounds {
		r.ID = strings.TrimSpace(r.ID)
		if r.ID == "" || rseen[r.ID] {
			continue
		}
		if strings.TrimSpace(r.Kind) == "" {
			r.Kind = SanctionRoundWipe
		}
		rseen[r.ID] = true
		rout = append(rout, r)
	}
	l.Rounds = rout
}

// ---------------------------------------------------------------------------
// Target helpers
// ---------------------------------------------------------------------------

type sanctionTarget struct {
	Kind     string
	Key      string
	Value    string
	Nickname string
}

func sanctionHitKey(kind, key string) string {
	return kind + "\x1f" + key
}

func nextRoundID(now time.Time, l *Ledger) string {
	base := "r" + fmt.Sprintf("%x", now.UnixNano())
	id := base
	for n := 2; ; n++ {
		taken := false
		for _, r := range l.Rounds {
			if r.ID == id {
				taken = true
				break
			}
		}
		if !taken {
			return id
		}
		id = fmt.Sprintf("%s-%d", base, n)
	}
}

// addSanctionEntries appends one sanction entry per distinct target. Targets
// that already have an entry in roundID (when non-empty) or with the same
// source marker (when non-empty, e.g. a comment's quick-record button) are
// skipped. Manual calls pass roundID="" and source="" so repeated moderation
// of the same target is recorded with an increasing count.
func addSanctionEntries(l *Ledger, targets []sanctionTarget, roundID, note, source string, now time.Time) (added, skipped int) {
	source = strings.TrimSpace(source)
	existing := map[string]bool{}
	ids := map[string]bool{}
	for _, s := range l.Sanctions {
		ids[s.ID] = true
		if roundID != "" && s.RoundID == roundID {
			existing[sanctionHitKey(s.TargetKind, s.TargetKey)] = true
		}
		if source != "" && s.Source == source {
			existing[sanctionHitKey(s.TargetKind, s.TargetKey)] = true
		}
	}
	batch := map[string]bool{}
	note = sanitizeNote(note)
	seq := 0
	for _, t := range targets {
		t.Kind = strings.TrimSpace(t.Kind)
		t.Key = strings.TrimSpace(t.Key)
		t.Value = strings.TrimSpace(t.Value)
		if t.Kind == SanctionTargetCode {
			if v := matchedCodeFromToken(t.Value); v != "" {
				t.Value = v
			}
			t.Key = codeKey(t.Key)
			if t.Key == "" {
				t.Key = codeKey(t.Value)
			}
		}
		if t.Key == "" || (t.Kind != SanctionTargetCode && t.Kind != SanctionTargetIdentifier) {
			skipped++
			continue
		}
		if t.Value == "" {
			if t.Kind == SanctionTargetCode {
				t.Value = t.Key
			} else {
				t.Value = IdentifierValue(t.Key)
			}
		}
		k := sanctionHitKey(t.Kind, t.Key)
		if existing[k] || batch[k] {
			skipped++
			continue
		}
		batch[k] = true
		seq++
		id := fmt.Sprintf("s%x-%d", now.UnixNano(), seq)
		for ids[id] {
			seq++
			id = fmt.Sprintf("s%x-%d", now.UnixNano(), seq)
		}
		ids[id] = true
		l.Sanctions = append(l.Sanctions, Sanction{
			ID:         id,
			RoundID:    roundID,
			TargetKind: t.Kind,
			TargetKey:  t.Key,
			Target:     t.Value,
			Nickname:   strings.TrimSpace(t.Nickname),
			Note:       note,
			Source:     source,
			CreatedAt:  now,
		})
		added++
	}
	if added > 0 {
		l.UpdatedAt = now
	}
	return added, skipped
}

// updateSanctionNote changes the memo of one sanction entry. It returns the
// updated entry and false when no entry has the given id.
func updateSanctionNote(l *Ledger, id, note string, now time.Time) (*Sanction, bool) {
	id = strings.TrimSpace(id)
	if id == "" {
		return nil, false
	}
	note = sanitizeNote(note)
	for i := range l.Sanctions {
		if l.Sanctions[i].ID != id {
			continue
		}
		l.Sanctions[i].Note = note
		l.UpdatedAt = now
		out := l.Sanctions[i]
		return &out, true
	}
	return nil, false
}

// deleteSanctions removes sanction entries selected by entry id, round id, or
// target (kind + key). Rounds that no longer own any entry are pruned as well.
func deleteSanctions(l *Ledger, id, roundID, kind, key string, now time.Time) int {
	id = strings.TrimSpace(id)
	roundID = strings.TrimSpace(roundID)
	kind = strings.TrimSpace(kind)
	key = strings.TrimSpace(key)
	if kind == SanctionTargetCode {
		key = codeKey(key)
	}
	if id == "" && roundID == "" && (key == "" || (kind != SanctionTargetCode && kind != SanctionTargetIdentifier)) {
		return 0
	}
	kept := make([]Sanction, 0, len(l.Sanctions))
	removed := 0
	for _, s := range l.Sanctions {
		var match bool
		switch {
		case id != "":
			match = s.ID == id
		case roundID != "":
			match = s.RoundID == roundID
		default:
			match = s.TargetKind == kind && s.TargetKey == key
		}
		if match {
			removed++
			continue
		}
		kept = append(kept, s)
	}
	if removed == 0 {
		return 0
	}
	l.Sanctions = kept
	used := map[string]bool{}
	for _, s := range l.Sanctions {
		if s.RoundID != "" {
			used[s.RoundID] = true
		}
	}
	rkept := make([]SanctionRound, 0, len(l.Rounds))
	for _, r := range l.Rounds {
		if used[r.ID] {
			rkept = append(rkept, r)
		}
	}
	l.Rounds = rkept
	l.UpdatedAt = now
	return removed
}

// ---------------------------------------------------------------------------
// Identifier resolution
// ---------------------------------------------------------------------------

func appendUnique(list []string, s string) []string {
	for _, v := range list {
		if v == s {
			return list
		}
	}
	return append(list, s)
}

func looksLikeIPMask(s string) bool {
	if net.ParseIP(s) != nil {
		return true
	}
	if !strings.Contains(s, ".") {
		return false
	}
	for _, r := range s {
		if (r < '0' || r > '9') && r != '.' {
			return false
		}
	}
	return true
}

// resolveIdentifierTarget maps a user-supplied identifier token (full author
// key, identifier value, or a legacy masked display) to an author key. Unknown
// tokens fall back to "id:<token>" (or "ip:<token>" for IPv4-like values) so
// identifiers that have no records yet can still be recorded.
func resolveIdentifierTarget(l *Ledger, snap *Snapshot, token string) (sanctionTarget, bool) {
	tok := strings.TrimSpace(token)
	if tok == "" {
		return sanctionTarget{}, false
	}
	known := map[string]string{}   // author key -> identifier value
	display := map[string]string{} // author key -> display value (legacy masked form for snapshots)
	nick := map[string]string{}
	addAuthor := func(kind, akey, disp, nickname string) {
		if kind != "식별코드" && kind != "IP" {
			return
		}
		if _, ok := known[akey]; !ok {
			known[akey] = IdentifierValue(akey)
		}
		if disp != "" {
			display[akey] = disp
		}
		if nickname != "" {
			nick[akey] = nickname
		}
	}
	if l != nil {
		for _, r := range l.Records {
			addAuthor(r.AuthorKind, r.AuthorKey, r.AuthorDisplay, r.Nickname)
		}
	}
	if snap != nil {
		for _, c := range snap.Comments {
			kind, akey, d := c.Identity()
			addAuthor(kind, akey, d, c.Nickname)
			// Keep accepting the masked form from older snapshots, even though
			// tables now display the full identifier.
			if c.MaskedID != "" && (kind == "식별코드" || kind == "IP") {
				display[akey] = c.MaskedID
			}
		}
	}
	mk := func(key string) sanctionTarget {
		v := known[key]
		if v == "" {
			v = IdentifierValue(key)
		}
		return sanctionTarget{Kind: SanctionTargetIdentifier, Key: key, Value: v, Nickname: nick[key]}
	}
	if _, ok := known[tok]; ok {
		return mk(tok), true
	}
	for _, pref := range []string{"id:", "ip:"} {
		if _, ok := known[pref+tok]; ok {
			return mk(pref + tok), true
		}
	}
	for key, v := range known {
		if strings.EqualFold(v, tok) {
			return mk(key), true
		}
	}
	// Legacy masked display from older snapshots/ledgers.
	var matches []string
	for key, d := range display {
		if d != "" && strings.EqualFold(d, tok) {
			matches = append(matches, key)
		}
	}
	if len(matches) > 1 {
		// Try the identifier value among the matches first.
		for _, key := range matches {
			if strings.EqualFold(known[key], tok) {
				return mk(key), true
			}
		}
		return sanctionTarget{}, false
	}
	if len(matches) == 1 {
		return mk(matches[0]), true
	}
	key := "id:" + tok
	if looksLikeIPMask(tok) {
		key = "ip:" + tok
	}
	return mk(key), true
}

// matchedCodeFromToken returns only the code portion matched by the default
// code pattern inside one token: the value after "code=" in a sharing URL, or
// a bare 16-24 character alphanumeric token ending in "aU". It returns "" for
// non-code tokens such as identifiers or nicknames.
func matchedCodeFromToken(tok string) string {
	tok = strings.TrimSpace(tok)
	if tok == "" {
		return ""
	}
	if m := defaultCodeRE.FindStringSubmatch(tok); len(m) > 1 {
		for i := 1; i < len(m); i++ {
			if m[i] != "" {
				return m[i]
			}
		}
	}
	// Fall through for code= values that contain characters outside
	// [A-Za-z0-9_-] so that extractCodeFromInput's wider stripping applies.
	if i := strings.Index(strings.ToLower(tok), "code="); i >= 0 {
		v := tok[i+5:]
		if j := strings.IndexAny(v, "&#? \t\r\n\"'<>"); j >= 0 {
			v = v[:j]
		}
		if v = strings.TrimSpace(v); v != "" {
			return v
		}
	}
	return ""
}

// codeTargetsFromText extracts codes from free-form lines (code, URL, or any
// text that contains "code=..."). Unlike auto mode it also accepts arbitrary
// bare tokens (for custom code formats) as codes.
func codeTargetsFromText(text string) []sanctionTarget {
	var out []sanctionTarget
	seen := map[string]bool{}
	for _, tok := range splitQueries(text) {
		code := matchedCodeFromToken(tok)
		if code == "" {
			if strings.Contains(strings.ToLower(tok), "code=") {
				continue
			}
			code = strings.TrimSpace(extractCodeFromInput(tok))
		}
		if code == "" {
			continue
		}
		key := codeKey(code)
		if key == "" || seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, sanctionTarget{Kind: SanctionTargetCode, Key: key, Value: code})
	}
	return out
}

// isCodeLikeToken reports whether a free-form token should be treated as a
// code when the caller did not specify a kind: either it carries a code=
// parameter (e.g. a sharing URL) or it contains a bare code matching the
// default code pattern (16-24 alphanumerics ending in "aU").
func isCodeLikeToken(tok string) bool {
	return matchedCodeFromToken(tok) != ""
}

// autoTargetsFromText splits free-form text into code targets (when a token
// looks like a code) and identifier targets (everything else). It returns the
// targets plus the number of identifier tokens that could not be resolved.
func autoTargetsFromText(l *Ledger, snap *Snapshot, text string) (targets []sanctionTarget, invalid int) {
	seen := map[string]bool{}
	for _, tok := range splitQueries(text) {
		if isCodeLikeToken(tok) {
			code := matchedCodeFromToken(tok)
			k := codeKey(code)
			if k == "" {
				continue
			}
			key := sanctionHitKey(SanctionTargetCode, k)
			if seen[key] {
				continue
			}
			seen[key] = true
			targets = append(targets, sanctionTarget{Kind: SanctionTargetCode, Key: k, Value: code})
			continue
		}
		t, ok := resolveIdentifierTarget(l, snap, tok)
		if !ok || t.Key == "" {
			invalid++
			continue
		}
		key := sanctionHitKey(t.Kind, t.Key)
		if seen[key] {
			continue
		}
		seen[key] = true
		targets = append(targets, t)
	}
	return targets, invalid
}

// identifierTargetsFromText resolves a list of identifier tokens.
func identifierTargetsFromText(l *Ledger, snap *Snapshot, text string) (targets []sanctionTarget, invalid int) {
	seen := map[string]bool{}
	for _, tok := range splitQueries(text) {
		t, ok := resolveIdentifierTarget(l, snap, tok)
		if !ok || t.Key == "" {
			invalid++
			continue
		}
		if seen[t.Key] {
			continue
		}
		seen[t.Key] = true
		targets = append(targets, t)
	}
	return targets, invalid
}

// ---------------------------------------------------------------------------
// Summaries and hits
// ---------------------------------------------------------------------------

// buildSanctionSummaries aggregates sanction entries by target and, when a
// snapshot is given, marks targets that are present again in that snapshot.
func buildSanctionSummaries(l *Ledger, snap *Snapshot) ([]SanctionSummary, map[string]*SanctionSummary) {
	byKey := map[string]*SanctionSummary{}
	var order []string
	if l != nil {
		for _, s := range l.Sanctions {
			k := sanctionHitKey(s.TargetKind, s.TargetKey)
			sum, ok := byKey[k]
			if !ok {
				sum = &SanctionSummary{TargetKind: s.TargetKind, TargetKey: s.TargetKey, Target: s.Target}
				byKey[k] = sum
				order = append(order, k)
			}
			sum.Count++
			if sum.Target == "" {
				sum.Target = s.Target
			}
			if s.Nickname != "" {
				sum.Nickname = s.Nickname
			}
			if sum.FirstAt.IsZero() || (!s.CreatedAt.IsZero() && s.CreatedAt.Before(sum.FirstAt)) {
				sum.FirstAt = s.CreatedAt
			}
			if sum.LastAt.IsZero() || !s.CreatedAt.Before(sum.LastAt) {
				sum.LastAt = s.CreatedAt
				sum.LastNote = s.Note
			}
			if s.RoundID != "" {
				sum.RoundIDs = appendUnique(sum.RoundIDs, s.RoundID)
			}
		}
	}
	// Mark user-confirmed false positives (오탐 제외). Excluded targets stay in
	// the list so the decision can be reviewed/undone, but are never flagged
	// as reappeared.
	exclMemos := sanctionExclusionMap(l)
	for k, sum := range byKey {
		if memo, ok := exclMemos[k]; ok {
			sum.Excluded = true
			sum.ExclusionMemo = memo
		}
	}
	if snap != nil && len(byKey) > 0 {
		codeRefs := map[string][]string{}
		idRefs := map[string][]string{}
		seen := map[string]bool{}
		for _, c := range snap.Comments {
			if c.Deleted {
				continue
			}
			_, akey, _ := c.Identity()
			for _, k := range uniqueCodeKeys(c) {
				rk := "c\x1f" + k + "\x1f" + c.No
				if !seen[rk] {
					seen[rk] = true
					codeRefs[k] = append(codeRefs[k], "#"+c.No)
				}
			}
			rk := "i\x1f" + akey + "\x1f" + c.No
			if !seen[rk] {
				seen[rk] = true
				idRefs[akey] = append(idRefs[akey], "#"+c.No)
			}
		}
		for _, sum := range byKey {
			if sum.Excluded {
				continue
			}
			switch sum.TargetKind {
			case SanctionTargetCode:
				if refs := codeRefs[sum.TargetKey]; len(refs) > 0 {
					sum.Reappeared = true
					sum.CurrentRefs = refs
				}
			case SanctionTargetIdentifier:
				if refs := idRefs[sum.TargetKey]; len(refs) > 0 {
					sum.Reappeared = true
					sum.CurrentRefs = refs
				}
			}
		}
	}
	out := make([]SanctionSummary, 0, len(order))
	for _, k := range order {
		out = append(out, *byKey[k])
	}
	sort.SliceStable(out, func(i, j int) bool {
		a, b := out[i], out[j]
		if a.Reappeared != b.Reappeared {
			return a.Reappeared
		}
		if a.Excluded != b.Excluded {
			return !a.Excluded
		}
		if a.Count != b.Count {
			return a.Count > b.Count
		}
		if !a.LastAt.Equal(b.LastAt) {
			return a.LastAt.After(b.LastAt)
		}
		if a.TargetKind != b.TargetKind {
			return a.TargetKind < b.TargetKind
		}
		return a.TargetKey < b.TargetKey
	})
	return out, byKey
}

func sanctionHitFrom(s *SanctionSummary) SanctionHit {
	return SanctionHit{
		TargetKind: s.TargetKind,
		TargetKey:  s.TargetKey,
		Target:     s.Target,
		Count:      s.Count,
		LastAt:     s.LastAt,
		LastNote:   s.LastNote,
	}
}

// ---------------------------------------------------------------------------
// Wipe detection
// ---------------------------------------------------------------------------

// WipeInfo describes a detected mass deletion between two snapshots of the same
// post. Targets lists the codes and identifiers of the vanished records.
type WipeInfo struct {
	GalleryID        string
	PostNo           string
	PostTitle        string
	PostURL          string
	PrevCollectedAt  time.Time
	PrevLiveComments int
	VanishedComments int
	PrevLiveRecords  int
	SurvivingRecords int
	VanishedRecords  int
	NewLiveComments  int
	NewLiveRecords   int
	Targets          []sanctionTarget
}

// detectWipe compares the previous snapshot with the new one. It returns nil
// unless both snapshots belong to the same post and the previous live code
// comments have (almost) completely disappeared.
func detectWipe(prev, next *Snapshot) *WipeInfo {
	if prev == nil || next == nil {
		return nil
	}
	if prev.Post.GalleryID == "" || prev.Post.PostNo == "" {
		return nil
	}
	if prev.Post.GalleryID != next.Post.GalleryID || prev.Post.PostNo != next.Post.PostNo {
		return nil
	}
	nextLive := map[string]bool{}
	newLiveComments, newLiveRecords := 0, 0
	for _, c := range next.Comments {
		if c.Deleted || len(c.Codes) == 0 {
			continue
		}
		newLiveComments++
		for _, k := range uniqueCodeKeys(c) {
			nextLive[c.No+"\x1f"+k] = true
			newLiveRecords++
		}
	}

	info := &WipeInfo{
		GalleryID:       prev.Post.GalleryID,
		PostNo:          prev.Post.PostNo,
		PostTitle:       next.Post.Title,
		PostURL:         next.Post.URL,
		PrevCollectedAt: prev.Post.CollectedAt,
		NewLiveComments: newLiveComments,
		NewLiveRecords:  newLiveRecords,
	}
	if info.PostTitle == "" {
		info.PostTitle = prev.Post.Title
	}
	if info.PostURL == "" {
		info.PostURL = prev.Post.URL
	}
	codeSeen := map[string]bool{}
	identSeen := map[string]bool{}

	for _, c := range prev.Comments {
		if c.Deleted || len(c.Codes) == 0 {
			continue
		}
		keys := uniqueCodeKeys(c)
		info.PrevLiveComments++
		info.PrevLiveRecords += len(keys)
		survivingKeys := 0
		var vanishedKeys []string
		for _, k := range keys {
			if nextLive[c.No+"\x1f"+k] {
				survivingKeys++
				info.SurvivingRecords++
			} else {
				vanishedKeys = append(vanishedKeys, k)
				info.VanishedRecords++
			}
		}
		if survivingKeys == 0 {
			info.VanishedComments++
		}
		if len(vanishedKeys) == 0 {
			continue
		}
		for _, k := range vanishedKeys {
			if codeSeen[k] {
				continue
			}
			codeSeen[k] = true
			val := k
			for _, code := range c.Codes {
				if codeKey(code) == k {
					val = code
					break
				}
			}
			info.Targets = append(info.Targets, sanctionTarget{Kind: SanctionTargetCode, Key: k, Value: val})
		}
		kind, akey, _ := c.Identity()
		if (kind == "식별코드" || kind == "IP") && !identSeen[akey] {
			identSeen[akey] = true
			info.Targets = append(info.Targets, sanctionTarget{Kind: SanctionTargetIdentifier, Key: akey, Value: IdentifierValue(akey), Nickname: c.Nickname})
		}
	}

	if info.PrevLiveComments < wipeMinComments || info.VanishedRecords == 0 {
		return nil
	}
	if info.SurvivingRecords > 0 && float64(info.VanishedRecords)/float64(info.PrevLiveRecords) < wipeMinRatio {
		return nil
	}
	return info
}

// WipeResult is returned after a detected wipe has been recorded as sanctions.
type WipeResult struct {
	RoundID         string
	Round           SanctionRound
	CodeCount       int
	IdentifierCount int
	SanctionCount   int
}

// applyWipeSanctions records the detected deletion as one sanction round and
// adds sanction entries for every vanished code and identifier.
func applyWipeSanctions(l *Ledger, info *WipeInfo, now time.Time) *WipeResult {
	if info == nil || len(info.Targets) == 0 {
		return nil
	}
	rid := nextRoundID(now, l)
	added, _ := addSanctionEntries(l, info.Targets, rid, "", "", now)
	if added == 0 {
		return nil
	}
	codeCount, idCount := 0, 0
	for _, t := range info.Targets {
		if t.Kind == SanctionTargetCode {
			codeCount++
		} else {
			idCount++
		}
	}
	round := SanctionRound{
		ID:               rid,
		Kind:             SanctionRoundWipe,
		DetectedAt:       now,
		GalleryID:        info.GalleryID,
		PostNo:           info.PostNo,
		PostTitle:        info.PostTitle,
		PostURL:          info.PostURL,
		PrevLiveComments: info.PrevLiveComments,
		VanishedComments: info.VanishedComments,
		PrevLiveRecords:  info.PrevLiveRecords,
		VanishedRecords:  info.VanishedRecords,
		NewLiveComments:  info.NewLiveComments,
		VanishedCodes:    codeCount,
		VanishedIDs:      idCount,
	}
	l.Rounds = append(l.Rounds, round)
	l.UpdatedAt = now
	return &WipeResult{RoundID: rid, Round: round, CodeCount: codeCount, IdentifierCount: idCount, SanctionCount: added}
}
