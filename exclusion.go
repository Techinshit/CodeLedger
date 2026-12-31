// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0
// Required Notice: Copyright Techinshit (https://github.com/Techinshit)

package main

import (
	"errors"
	"fmt"
	"os"
	"strings"
	"text/tabwriter"
	"time"
)

func historyExclusionKey(galleryID, postNo, commentNo string) string {
	return commentID(strings.TrimSpace(galleryID), strings.TrimSpace(postNo), strings.TrimSpace(commentNo))
}

// historyExclusionMap returns commentID -> memo for all history exclusions.
func historyExclusionMap(l *Ledger) map[string]string {
	out := map[string]string{}
	if l == nil {
		return out
	}
	for _, e := range l.Exclusions {
		if e.Kind == ExclusionHistory {
			out[historyExclusionKey(e.GalleryID, e.PostNo, e.CommentNo)] = e.Memo
		}
	}
	return out
}

// sanctionExclusionMap returns sanctionHitKey -> memo for sanction exclusions.
func sanctionExclusionMap(l *Ledger) map[string]string {
	out := map[string]string{}
	if l == nil {
		return out
	}
	for _, e := range l.Exclusions {
		if e.Kind != ExclusionSanction {
			continue
		}
		kind, key := e.TargetKind, e.TargetKey
		if kind == SanctionTargetCode {
			key = codeKey(key)
		}
		if key == "" {
			continue
		}
		out[sanctionHitKey(kind, key)] = e.Memo
	}
	return out
}

func nextExclusionID(l *Ledger, now time.Time) string {
	base := fmt.Sprintf("x%x", now.UnixNano())
	id := base
	for n := 2; ; n++ {
		taken := false
		for _, e := range l.Exclusions {
			if e.ID == id {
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

// addHistoryExclusion marks one comment as a history-duplicate false positive.
// Re-adding updates the memo.
func addHistoryExclusion(l *Ledger, galleryID, postNo, commentNo, memo string, now time.Time) (Exclusion, bool) {
	galleryID = strings.TrimSpace(galleryID)
	postNo = strings.TrimSpace(postNo)
	commentNo = strings.TrimSpace(commentNo)
	if galleryID == "" || postNo == "" || commentNo == "" {
		return Exclusion{}, false
	}
	memo = sanitizeNote(memo)
	for i := range l.Exclusions {
		e := &l.Exclusions[i]
		if e.Kind == ExclusionHistory && e.GalleryID == galleryID && e.PostNo == postNo && e.CommentNo == commentNo {
			e.Memo = memo
			l.UpdatedAt = now
			return *e, true
		}
	}
	e := Exclusion{
		ID:        nextExclusionID(l, now),
		Kind:      ExclusionHistory,
		GalleryID: galleryID,
		PostNo:    postNo,
		CommentNo: commentNo,
		Memo:      memo,
		CreatedAt: now,
	}
	l.Exclusions = append(l.Exclusions, e)
	l.UpdatedAt = now
	return e, true
}

func removeHistoryExclusion(l *Ledger, galleryID, postNo, commentNo string, now time.Time) bool {
	galleryID = strings.TrimSpace(galleryID)
	postNo = strings.TrimSpace(postNo)
	commentNo = strings.TrimSpace(commentNo)
	kept := make([]Exclusion, 0, len(l.Exclusions))
	removed := false
	for _, e := range l.Exclusions {
		if e.Kind == ExclusionHistory && e.GalleryID == galleryID && e.PostNo == postNo && e.CommentNo == commentNo {
			removed = true
			continue
		}
		kept = append(kept, e)
	}
	if !removed {
		return false
	}
	l.Exclusions = kept
	l.UpdatedAt = now
	return true
}

func normalizeExclusionTarget(kind, key string) (string, string, bool) {
	kind = strings.ToLower(strings.TrimSpace(kind))
	key = strings.TrimSpace(key)
	switch kind {
	case SanctionTargetCode:
		key = codeKey(key)
	case SanctionTargetIdentifier:
		// keep id:/ip: prefix as-is
	default:
		return "", "", false
	}
	if key == "" {
		return "", "", false
	}
	return kind, key, true
}

// addSanctionExclusion marks one sanction target as a false positive.
func addSanctionExclusion(l *Ledger, targetKind, targetKey, memo string, now time.Time) (Exclusion, bool) {
	kind, key, ok := normalizeExclusionTarget(targetKind, targetKey)
	if !ok {
		return Exclusion{}, false
	}
	memo = sanitizeNote(memo)
	for i := range l.Exclusions {
		e := &l.Exclusions[i]
		if e.Kind == ExclusionSanction && e.TargetKind == kind && e.TargetKey == key {
			e.Memo = memo
			l.UpdatedAt = now
			return *e, true
		}
	}
	e := Exclusion{
		ID:         nextExclusionID(l, now),
		Kind:       ExclusionSanction,
		TargetKind: kind,
		TargetKey:  key,
		Memo:       memo,
		CreatedAt:  now,
	}
	l.Exclusions = append(l.Exclusions, e)
	l.UpdatedAt = now
	return e, true
}

func removeSanctionExclusion(l *Ledger, targetKind, targetKey string, now time.Time) bool {
	kind, key, ok := normalizeExclusionTarget(targetKind, targetKey)
	if !ok {
		return false
	}
	kept := make([]Exclusion, 0, len(l.Exclusions))
	removed := false
	for _, e := range l.Exclusions {
		if e.Kind == ExclusionSanction && e.TargetKind == kind && e.TargetKey == key {
			removed = true
			continue
		}
		kept = append(kept, e)
	}
	if !removed {
		return false
	}
	l.Exclusions = kept
	l.UpdatedAt = now
	return true
}

// ---------------------------------------------------------------------------
// CLI: codeledger exclude <list|add|remove>
// ---------------------------------------------------------------------------

func printExcludeUsage() {
	fmt.Println(`사용법: codeledger exclude <하위명령> [옵션]
  list                         오탐 제외(화이트리스트) 목록 보기
  add [--history] --post <갤러리>/<글번호> --comment <댓글번호> [--memo <메모>]
      OR  [--code <코드> | --identifier <식별자> | --sanction <대상>] [--memo <메모>]
                               과거 이력(특정 댓글) 또는 제재 대상 오탐 제외 추가
  remove --id <제외ID>
      OR  [--history] --post <갤러리>/<글번호> --comment <댓글번호>
      OR  [--code <코드> | --identifier <식별자> | --sanction <대상>]
                               오탐 제외 해제

예시:
  codeledger exclude list
  codeledger exclude add --history --post eft/2912795 --comment 123 --memo "본인 재업로드"
  codeledger exclude add --code EXAMPLECODE12345678aU --memo "정상 공유"
  codeledger exclude add --identifier id:user1 --memo "오탐"
  codeledger exclude remove --id x1a2b3c4d5-1`)
}

type excludeCLIFlags struct {
	history    bool
	post       string
	comment    string
	code       string
	identifier string
	sanction   string
	memo       string
	id         string
}

func parseExcludeFlags(args []string) (excludeCLIFlags, error) {
	var f excludeCLIFlags
	next := func(i *int, flag string) (string, error) {
		if *i+1 >= len(args) {
			return "", fmt.Errorf("%s 값이 필요합니다", flag)
		}
		*i++
		return args[*i], nil
	}
	for i := 0; i < len(args); i++ {
		a := args[i]
		switch {
		case a == "--history":
			f.history = true
		case a == "--post" || strings.HasPrefix(a, "--post="):
			if v, ok := cutFlagValue(a, "--post"); ok {
				f.post = v
			} else if v, err := next(&i, "--post"); err == nil {
				f.post = v
			} else {
				return f, err
			}
		case a == "--comment" || strings.HasPrefix(a, "--comment="):
			if v, ok := cutFlagValue(a, "--comment"); ok {
				f.comment = v
			} else if v, err := next(&i, "--comment"); err == nil {
				f.comment = v
			} else {
				return f, err
			}
		case a == "--code" || strings.HasPrefix(a, "--code="):
			if v, ok := cutFlagValue(a, "--code"); ok {
				f.code = v
			} else if v, err := next(&i, "--code"); err == nil {
				f.code = v
			} else {
				return f, err
			}
		case a == "--identifier" || strings.HasPrefix(a, "--identifier="):
			if v, ok := cutFlagValue(a, "--identifier"); ok {
				f.identifier = v
			} else if v, err := next(&i, "--identifier"); err == nil {
				f.identifier = v
			} else {
				return f, err
			}
		case a == "--sanction" || strings.HasPrefix(a, "--sanction="):
			if v, ok := cutFlagValue(a, "--sanction"); ok {
				f.sanction = v
			} else if v, err := next(&i, "--sanction"); err == nil {
				f.sanction = v
			} else {
				return f, err
			}
		case a == "--memo" || strings.HasPrefix(a, "--memo="):
			if v, ok := cutFlagValue(a, "--memo"); ok {
				f.memo = v
			} else if v, err := next(&i, "--memo"); err == nil {
				f.memo = v
			} else {
				return f, err
			}
		case a == "--id" || strings.HasPrefix(a, "--id="):
			if v, ok := cutFlagValue(a, "--id"); ok {
				f.id = v
			} else if v, err := next(&i, "--id"); err == nil {
				f.id = v
			} else {
				return f, err
			}
		default:
			return f, fmt.Errorf("알 수 없는 옵션 또는 인자입니다: %s", a)
		}
	}
	return f, nil
}

func cutFlagValue(arg, name string) (string, bool) {
	if strings.HasPrefix(arg, name+"=") {
		return arg[len(name)+1:], true
	}
	return "", false
}

func splitPostSpec(s string) (galleryID, postNo string) {
	s = strings.TrimSpace(s)
	if i := strings.LastIndexAny(s, "/#"); i > 0 && i < len(s)-1 {
		return strings.TrimSpace(strings.Trim(s[:i], "/")), strings.TrimSpace(s[i+1:])
	}
	return "", ""
}

func cmdExclude(base string, args []string) error {
	if len(args) == 0 || args[0] == "-h" || args[0] == "--help" || args[0] == "help" {
		printExcludeUsage()
		return nil
	}
	dirs := newAppDirs(base)
	sub, rest := args[0], args[1:]
	switch sub {
	case "list", "ls":
		if len(rest) > 0 {
			return fmt.Errorf("알 수 없는 인자입니다: %s", rest[0])
		}
		ledger, err := loadLedger(dirs.ledgerPath())
		if err != nil {
			return err
		}
		if len(ledger.Exclusions) == 0 {
			fmt.Println("등록된 오탐 제외가 없습니다.")
			return nil
		}
		w := tabwriter.NewWriter(os.Stdout, 0, 4, 2, ' ', 0)
		fmt.Fprintln(w, "제외ID\t종류\t대상\t메모\t등록 시각")
		for _, e := range ledger.Exclusions {
			kind, target := exclusionDisplay(e)
			fmt.Fprintf(w, "%s\t%s\t%s\t%s\t%s\n", e.ID, kind, target, dash(e.Memo), e.CreatedAt.Format("2006-01-02 15:04"))
		}
		w.Flush()
		return nil
	case "add":
		f, err := parseExcludeFlags(rest)
		if err != nil {
			return err
		}
		ledger, err := loadLedger(dirs.ledgerPath())
		if err != nil {
			return err
		}
		now := time.Now()
		if f.history || f.post != "" || f.comment != "" {
			g, p := splitPostSpec(f.post)
			if g == "" || p == "" || strings.TrimSpace(f.comment) == "" {
				return fmt.Errorf("과거 이력 오탐 제외에는 --post <갤러리>/<글번호>와 --comment <댓글번호>가 필요합니다")
			}
			e, _ := addHistoryExclusion(ledger, g, p, f.comment, f.memo, now)
			if err := saveLedger(dirs.ledgerPath(), ledger); err != nil {
				return err
			}
			kind, target := exclusionDisplay(e)
			fmt.Printf("오탐 제외를 저장했습니다: [%s] %s (ID %s)\n", kind, target, e.ID)
			return nil
		}
		targets, err := resolveExcludeTargets(ledger, dirs, f)
		if err != nil {
			return err
		}
		var added int
		var first Exclusion
		for _, t := range targets {
			e, ok := addSanctionExclusion(ledger, t.Kind, t.Key, f.memo, now)
			if ok {
				if added == 0 {
					first = e
				}
				added++
			}
		}
		if added == 0 {
			return errors.New("제외할 대상을 찾지 못했습니다")
		}
		if err := saveLedger(dirs.ledgerPath(), ledger); err != nil {
			return err
		}
		if added == 1 {
			kind, target := exclusionDisplay(first)
			fmt.Printf("오탐 제외를 저장했습니다: [%s] %s (ID %s)\n", kind, target, first.ID)
		} else {
			fmt.Printf("오탐 제외를 %d건 저장했습니다.\n", added)
		}
		return nil
	case "remove", "rm", "delete":
		f, err := parseExcludeFlags(rest)
		if err != nil {
			return err
		}
		ledger, err := loadLedger(dirs.ledgerPath())
		if err != nil {
			return err
		}
		now := time.Now()
		removed := 0
		if strings.TrimSpace(f.id) != "" {
			kept := make([]Exclusion, 0, len(ledger.Exclusions))
			for _, e := range ledger.Exclusions {
				if e.ID == strings.TrimSpace(f.id) {
					removed++
					continue
				}
				kept = append(kept, e)
			}
			ledger.Exclusions = kept
		} else if f.history || f.post != "" || f.comment != "" {
			g, p := splitPostSpec(f.post)
			if g == "" || p == "" || strings.TrimSpace(f.comment) == "" {
				return fmt.Errorf("과거 이력 오탐 제외 해제에는 --post와 --comment가 필요합니다")
			}
			if removeHistoryExclusion(ledger, g, p, f.comment, now) {
				removed++
			}
		} else {
			targets, rerr := resolveExcludeTargets(ledger, dirs, f)
			if rerr != nil {
				return rerr
			}
			for _, t := range targets {
				if removeSanctionExclusion(ledger, t.Kind, t.Key, now) {
					removed++
				}
			}
		}
		if removed == 0 {
			fmt.Println("일치하는 오탐 제외가 없습니다.")
			return nil
		}
		if err := saveLedger(dirs.ledgerPath(), ledger); err != nil {
			return err
		}
		fmt.Printf("오탐 제외 %d건을 해제했습니다.\n", removed)
		return nil
	default:
		return fmt.Errorf("알 수 없는 exclude 하위 명령입니다: %s (도움말: codeledger exclude --help)", sub)
	}
}

func resolveExcludeTargets(ledger *Ledger, dirs *appDirs, f excludeCLIFlags) ([]sanctionTarget, error) {
	var targets []sanctionTarget
	if strings.TrimSpace(f.code) != "" {
		targets = append(targets, codeTargetsFromText(f.code)...)
	}
	if strings.TrimSpace(f.identifier) != "" {
		snap, _ := loadSnapshot(dirs.snapshotPath())
		ts, _ := identifierTargetsFromText(ledger, snap, f.identifier)
		targets = append(targets, ts...)
	}
	if strings.TrimSpace(f.sanction) != "" {
		snap, _ := loadSnapshot(dirs.snapshotPath())
		ts, _ := autoTargetsFromText(ledger, snap, f.sanction)
		targets = append(targets, ts...)
	}
	if len(targets) == 0 {
		return nil, errors.New("제외할 대상(--code, --identifier, --sanction)을 입력하세요")
	}
	return targets, nil
}

func exclusionDisplay(e Exclusion) (kind, target string) {
	if e.Kind == ExclusionHistory {
		return "과거 이력", fmt.Sprintf("%s/%s 댓글 #%s", e.GalleryID, e.PostNo, e.CommentNo)
	}
	kindLabel := "제재 코드"
	target = e.TargetKey
	if e.TargetKind == SanctionTargetIdentifier {
		kindLabel = "제재 식별자"
		target = IdentifierValue(e.TargetKey)
	}
	return kindLabel, target
}

func removeExclusionByID(l *Ledger, id string, now time.Time) bool {
	id = strings.TrimSpace(id)
	if id == "" {
		return false
	}
	kept := make([]Exclusion, 0, len(l.Exclusions))
	removed := false
	for _, e := range l.Exclusions {
		if e.ID == id {
			removed = true
			continue
		}
		kept = append(kept, e)
	}
	if !removed {
		return false
	}
	l.Exclusions = kept
	l.UpdatedAt = now
	return true
}
