// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0
// Required Notice: Copyright Techinshit (https://github.com/Techinshit)

package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// appDirs describes the folder layout. Everything the program controls lives
// inside BaseDir so that deleting the folder (or data/ + exports/) removes all
// traces of the program.
type appDirs struct {
	Base    string
	Data    string
	Exports string
}

func newAppDirs(base string) *appDirs {
	return &appDirs{
		Base:    base,
		Data:    filepath.Join(base, "data"),
		Exports: filepath.Join(base, "exports"),
	}
}

func (a *appDirs) ledgerPath() string   { return filepath.Join(a.Data, "ledger.json") }
func (a *appDirs) snapshotPath() string { return filepath.Join(a.Data, "snapshot.json") }
func (a *appDirs) backupsDir() string   { return filepath.Join(a.Data, "backups") }

// resolveBaseDir decides where data/ and exports/ live:
//  1. --dir flag
//  2. CODELEDGER_DIR environment variable
//  3. the folder that contains the executable
//  4. the current working directory (used for `go run`, where the binary sits
//     in a temporary build folder)
func resolveBaseDir(flagDir string) (string, error) {
	if s := strings.TrimSpace(flagDir); s != "" {
		return filepath.Abs(s)
	}
	if s := strings.TrimSpace(os.Getenv("CODELEDGER_DIR")); s != "" {
		return filepath.Abs(s)
	}
	if exe, err := os.Executable(); err == nil {
		if real, err2 := filepath.EvalSymlinks(exe); err2 == nil {
			exe = real
		}
		dir := filepath.Dir(exe)
		slash := filepath.ToSlash(dir)
		if !strings.Contains(slash, "/go-build") {
			return dir, nil
		}
	}
	return os.Getwd()
}

func writeJSONAtomic(path string, v any) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	b = append(b, '\n')
	tmp, err := os.CreateTemp(dir, "."+filepath.Base(path)+".tmp-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			os.Remove(tmpName)
		}
	}()
	if _, err := tmp.Write(b); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpName, path); err != nil {
		return err
	}
	cleanup = false
	return nil
}

// loadLedger reads data/ledger.json. A missing file yields an empty ledger.
func loadLedger(path string) (*Ledger, error) {
	l := &Ledger{Version: 1}
	b, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return l, nil
	}
	if err != nil {
		return nil, fmt.Errorf("장부 파일을 읽지 못했습니다: %w", err)
	}
	if len(bytes.TrimSpace(b)) == 0 {
		return l, nil
	}
	if err := json.Unmarshal(b, l); err != nil {
		return nil, fmt.Errorf("장부 파일(%s) 형식이 올바르지 않습니다: %w", path, err)
	}
	if l.Version == 0 {
		l.Version = 1
	}
	// Normalize records so older or hand-edited files still work.
	seen := make(map[string]bool, len(l.Records))
	out := make([]Record, 0, len(l.Records))
	for _, r := range l.Records {
		r.Code = strings.TrimSpace(r.Code)
		if r.CodeKey == "" {
			r.CodeKey = codeKey(r.Code)
		}
		if r.Code == "" {
			r.Code = r.CodeKey
		}
		r.GalleryID = strings.TrimSpace(r.GalleryID)
		r.PostNo = strings.TrimSpace(r.PostNo)
		if (r.GalleryID == "" || r.PostNo == "") && r.PostURL != "" {
			if u, perr := url.Parse(r.PostURL); perr == nil {
				ref := parseGalleryRef(u)
				if r.GalleryID == "" {
					r.GalleryID = ref.ID
				}
				if r.PostNo == "" {
					r.PostNo = ref.No
				}
			}
		}
		if r.AuthorKey == "" {
			switch {
			case r.UserID != "":
				r.AuthorKey = "id:" + r.UserID
			case r.IP != "":
				r.AuthorKey = "ip:" + r.IP
			default:
				r.AuthorKey = "unknown:" + r.Nickname
			}
		}
		if r.AuthorKind == "" {
			switch {
			case strings.HasPrefix(r.AuthorKey, "id:"):
				r.AuthorKind = "식별코드"
			case strings.HasPrefix(r.AuthorKey, "ip:"):
				r.AuthorKind = "IP"
			default:
				r.AuthorKind = "-"
			}
		}
		// Identifiers are shown in full (user ID / partial IP). Older ledgers
		// stored a masked display such as "abc12**", so always derive the
		// display value from the author key.
		r.AuthorDisplay = IdentifierValue(r.AuthorKey)
		if r.FirstSeenAt.IsZero() {
			r.FirstSeenAt = r.LastSeenAt
		}
		if r.LastSeenAt.IsZero() {
			r.LastSeenAt = r.FirstSeenAt
		}
		if r.SeenRuns <= 0 {
			r.SeenRuns = 1
		}
		k := r.Key()
		if r.CodeKey == "" || seen[k] {
			continue
		}
		seen[k] = true
		out = append(out, r)
	}
	l.Records = out
	normalizeSanctions(l)
	normalizeExclusions(l)
	normalizeImports(l)
	if l.Version < 2 {
		l.Version = 2
	}
	return l, nil
}

// normalizeExclusions repairs hand-edited or older exclusion records.
func normalizeExclusions(l *Ledger) {
	out := make([]Exclusion, 0, len(l.Exclusions))
	seenID := map[string]bool{}
	seenKey := map[string]bool{}
	for _, e := range l.Exclusions {
		e.ID = strings.TrimSpace(e.ID)
		e.Kind = strings.ToLower(strings.TrimSpace(e.Kind))
		e.GalleryID = strings.TrimSpace(e.GalleryID)
		e.PostNo = strings.TrimSpace(e.PostNo)
		e.CommentNo = strings.TrimSpace(e.CommentNo)
		e.TargetKind = strings.ToLower(strings.TrimSpace(e.TargetKind))
		e.TargetKey = strings.TrimSpace(e.TargetKey)
		e.Memo = sanitizeNote(e.Memo)
		var key string
		switch e.Kind {
		case ExclusionHistory:
			if e.GalleryID == "" || e.PostNo == "" || e.CommentNo == "" {
				continue
			}
			e.TargetKind, e.TargetKey = "", ""
			key = e.Kind + "\x1f" + commentID(e.GalleryID, e.PostNo, e.CommentNo)
		case ExclusionSanction:
			switch e.TargetKind {
			case SanctionTargetCode:
				e.TargetKey = codeKey(e.TargetKey)
			case SanctionTargetIdentifier:
				e.TargetKey = strings.TrimSpace(e.TargetKey)
			default:
				continue
			}
			if e.TargetKey == "" {
				continue
			}
			e.GalleryID, e.PostNo, e.CommentNo = "", "", ""
			key = e.Kind + "\x1f" + sanctionHitKey(e.TargetKind, e.TargetKey)
		default:
			continue
		}
		if e.ID == "" {
			e.ID = fmt.Sprintf("x-legacy-%d", len(out)+1)
		}
		for seenID[e.ID] {
			e.ID += "x"
		}
		if seenKey[key] {
			continue
		}
		seenID[e.ID] = true
		seenKey[key] = true
		out = append(out, e)
	}
	l.Exclusions = out
}

func normalizeImports(l *Ledger) {
	out := make([]ImportRecord, 0, len(l.Imports))
	seen := map[string]bool{}
	for _, rec := range l.Imports {
		rec.ID = strings.TrimSpace(rec.ID)
		if rec.ID == "" {
			rec.ID = fmt.Sprintf("i-legacy-%d", len(out)+1)
		}
		for seen[rec.ID] {
			rec.ID += "x"
		}
		seen[rec.ID] = true
		files := make([]string, 0, len(rec.Files))
		for _, f := range rec.Files {
			f = strings.TrimSpace(f)
			if f != "" {
				files = append(files, filepath.Base(f))
			}
		}
		rec.Files = files
		rec.BackupName = filepath.Base(strings.TrimSpace(rec.BackupName))
		if rec.BackupName == "." || rec.BackupName == "" {
			rec.BackupName = ""
		}
		keys := make([]string, 0, len(rec.AddedKeys))
		for _, k := range rec.AddedKeys {
			if k = strings.TrimSpace(k); k != "" {
				keys = append(keys, k)
			}
		}
		rec.AddedKeys = keys
		out = append(out, rec)
	}
	l.Imports = out
}

func writeLedgerRaw(path string, l *Ledger) error {
	if l.Version < 2 {
		l.Version = 2
	}
	if err := writeJSONAtomic(path, l); err != nil {
		return fmt.Errorf("장부 저장 실패: %w", err)
	}
	return nil
}

func saveLedger(path string, l *Ledger) error {
	if _, err := backupExistingFile(path); err != nil {
		return fmt.Errorf("장부 백업 실패: %w", err)
	}
	return writeLedgerRaw(path, l)
}

func saveSnapshot(path string, s *Snapshot) error {
	if _, err := backupExistingFile(path); err != nil {
		return fmt.Errorf("스냅샷 백업 실패: %w", err)
	}
	if err := writeJSONAtomic(path, s); err != nil {
		return fmt.Errorf("스냅샷 저장 실패: %w", err)
	}
	return nil
}

func loadSnapshot(path string) (*Snapshot, error) {
	b, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, errors.New("저장된 스냅샷이 없습니다. 먼저 `codeledger collect <게시글 URL>`을 실행하세요")
	}
	if err != nil {
		return nil, fmt.Errorf("스냅샷 파일을 읽지 못했습니다: %w", err)
	}
	var s Snapshot
	if err := json.Unmarshal(b, &s); err != nil {
		return nil, fmt.Errorf("스냅샷 파일(%s) 형식이 올바르지 않습니다: %w", path, err)
	}
	return &s, nil
}

// updateLedgerFromSnapshot records every code occurrence of the snapshot in
// the ledger. Existing records are refreshed (LastSeenAt, SeenRuns) while new
// ones are appended. It returns how many records were added and refreshed.
func updateLedgerFromSnapshot(l *Ledger, snap *Snapshot, now time.Time) (added, refreshed int) {
	idx := make(map[string]int, len(l.Records))
	for i, r := range l.Records {
		idx[r.Key()] = i
	}
	p := snap.Post
	for _, c := range snap.Comments {
		if c.Deleted || len(c.Codes) == 0 {
			continue
		}
		kind, akey, display := c.Identity()
		seenKeys := map[string]bool{}
		for _, code := range c.Codes {
			ck := codeKey(code)
			if ck == "" || seenKeys[ck] {
				continue
			}
			seenKeys[ck] = true
			rec := Record{
				CodeKey:       ck,
				Code:          code,
				PostURL:       p.URL,
				PostTitle:     p.Title,
				GalleryID:     p.GalleryID,
				GalleryName:   p.GalleryName,
				PostNo:        p.PostNo,
				CommentNo:     c.No,
				ParentNo:      c.ParentNo,
				IsReply:       c.IsReply,
				AuthorKind:    kind,
				AuthorKey:     akey,
				AuthorDisplay: display,
				Nickname:      c.Nickname,
				UserID:        c.UserID,
				IP:            c.IP,
				Date:          c.Date,
				Text:          c.Text,
			}
			k := rec.Key()
			if i, ok := idx[k]; ok {
				old := l.Records[i]
				rec.FirstSeenAt = old.FirstSeenAt
				if rec.FirstSeenAt.IsZero() {
					rec.FirstSeenAt = now
				}
				rec.LastSeenAt = now
				rec.SeenRuns = old.SeenRuns + 1
				l.Records[i] = rec
				refreshed++
			} else {
				rec.FirstSeenAt = now
				rec.LastSeenAt = now
				rec.SeenRuns = 1
				idx[k] = len(l.Records)
				l.Records = append(l.Records, rec)
				added++
			}
		}
	}
	l.UpdatedAt = now
	l.Version = 2
	return added, refreshed
}
