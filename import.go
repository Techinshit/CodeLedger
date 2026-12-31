// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0
// Required Notice: Copyright Techinshit (https://github.com/Techinshit)

package main

import (
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/xuri/excelize/v2"
)

// importWorkbook loads a previously exported "전체기록" sheet into the ledger
// so that codes from before CodeLedger was introduced can still be found as
// past duplicate history.
func importWorkbook(path string, ledger *Ledger, now time.Time) (added, skipped, rowsRead int, err error) {
	f, err := excelize.OpenFile(path)
	if err != nil {
		return 0, 0, 0, fmt.Errorf("엑셀 파일을 열지 못했습니다(%s): %w", path, err)
	}
	defer f.Close()

	const sheetName = "전체기록"
	rows, gerr := f.GetRows(sheetName)
	if gerr != nil || len(rows) == 0 {
		return 0, 0, 0, fmt.Errorf("%s 파일에서 '전체기록' 시트를 찾지 못했습니다. CodeLedger가 내보낸 전체기록 엑셀을 사용하세요", path)
	}
	header := map[string]int{}
	for i, h := range rows[0] {
		header[strings.TrimSpace(h)] = i
	}
	if _, ok := header["코드"]; !ok {
		return 0, 0, 0, fmt.Errorf("%s 파일의 '전체기록' 시트에 '코드' 열이 없습니다", path)
	}
	if _, ok := header["댓글번호"]; !ok {
		return 0, 0, 0, fmt.Errorf("%s 파일의 '전체기록' 시트에 '댓글번호' 열이 없습니다", path)
	}

	idx := make(map[string]int, len(ledger.Records))
	for i, r := range ledger.Records {
		idx[r.Key()] = i
	}

	get := func(row []string, name string) string {
		i, ok := header[name]
		if !ok || i >= len(row) {
			return ""
		}
		v := strings.TrimSpace(row[i])
		if v == "-" {
			return ""
		}
		return v
	}

	for _, row := range rows[1:] {
		if len(row) == 0 {
			continue
		}
		commentNo := get(row, "댓글번호")
		codesCell := get(row, "코드")
		if commentNo == "" || codesCell == "" {
			continue
		}
		judge := get(row, "판정")
		if judge == JudgeDeleted || judge == JudgeNoCode {
			continue
		}
		rowsRead++

		postURL := get(row, "게시글 URL")
		var ref galleryRef
		if postURL != "" {
			if u, perr := url.Parse(postURL); perr == nil {
				ref = parseGalleryRef(u)
			}
		}
		postTitle := get(row, "게시글 제목")
		kind := get(row, "식별자 구분")
		identifier := get(row, "식별자")
		nickname := get(row, "작성자 닉네임")
		ip := get(row, "IP")
		date := get(row, "작성일시")
		text := get(row, "댓글 내용")
		parentNo := get(row, "부모댓글번호")
		isReply := get(row, "구분") == "대댓글" || parentNo != ""

		authorKey := ""
		userID := ""
		switch kind {
		case "식별코드":
			authorKey = "id:" + identifier
			userID = identifier
		case "IP":
			authorKey = "ip:" + identifier
			ip = identifier
		default:
			if identifier != "" {
				authorKey = "id:" + identifier
				userID = identifier
				kind = "식별코드"
			} else if ip != "" {
				authorKey = "ip:" + ip
				kind = "IP"
			} else {
				authorKey = "unknown:" + nickname
				kind = "-"
			}
		}
		// Older exports stored a masked display (e.g. "abc12**"). Identifiers
		// are displayed in full now, so derive the display from the key.
		display := IdentifierValue(authorKey)

		for _, rawCode := range strings.FieldsFunc(codesCell, func(r rune) bool {
			return r == ',' || r == '\n' || r == '\r'
		}) {
			code := strings.TrimSpace(rawCode)
			if code == "" {
				continue
			}
			ck := codeKey(code)
			rec := Record{
				CodeKey:       ck,
				Code:          code,
				PostURL:       postURL,
				PostTitle:     postTitle,
				GalleryID:     ref.ID,
				PostNo:        ref.No,
				CommentNo:     commentNo,
				ParentNo:      parentNo,
				IsReply:       isReply,
				AuthorKind:    kind,
				AuthorKey:     authorKey,
				AuthorDisplay: display,
				Nickname:      nickname,
				UserID:        userID,
				IP:            ip,
				Date:          date,
				Text:          text,
				FirstSeenAt:   now,
				LastSeenAt:    now,
				SeenRuns:      1,
			}
			k := rec.Key()
			if _, exists := idx[k]; exists {
				skipped++
				continue
			}
			idx[k] = len(ledger.Records)
			ledger.Records = append(ledger.Records, rec)
			added++
		}
	}
	return added, skipped, rowsRead, nil
}

// importPreviewRow is a sample of a record that would be added by an import.
type importPreviewRow struct {
	Code          string `json:"code"`
	GalleryID     string `json:"gallery_id"`
	PostNo        string `json:"post_no"`
	CommentNo     string `json:"comment_no"`
	AuthorKind    string `json:"author_kind"`
	AuthorDisplay string `json:"author_display"`
	Nickname      string `json:"nickname,omitempty"`
	Date          string `json:"date,omitempty"`
	PostTitle     string `json:"post_title,omitempty"`
}

type importPreview struct {
	File          string             `json:"file"`
	RowsRead      int                `json:"rows_read"`
	Added         int                `json:"added"`
	Skipped       int                `json:"skipped"`
	ExistingTotal int                `json:"existing_total"`
	LedgerTotal   int                `json:"ledger_total"`
	Sample        []importPreviewRow `json:"sample"`
}

// previewImportWorkbook simulates an import against a copy of the ledger's
// record slice so the caller can show a preview before writing anything.
func previewImportWorkbook(path string, ledger *Ledger, now time.Time) (*importPreview, error) {
	origLen := len(ledger.Records)
	clone := &Ledger{Records: append([]Record(nil), ledger.Records...)}
	added, skipped, rowsRead, err := importWorkbook(path, clone, now)
	if err != nil {
		return nil, err
	}
	pv := &importPreview{
		File:          filepath.Base(path),
		RowsRead:      rowsRead,
		Added:         added,
		Skipped:       skipped,
		ExistingTotal: origLen,
		LedgerTotal:   len(clone.Records),
		Sample:        make([]importPreviewRow, 0, 12),
	}
	for _, r := range clone.Records[origLen:] {
		if len(pv.Sample) >= 12 {
			break
		}
		pv.Sample = append(pv.Sample, importPreviewRow{
			Code:          r.Code,
			GalleryID:     r.GalleryID,
			PostNo:        r.PostNo,
			CommentNo:     r.CommentNo,
			AuthorKind:    r.AuthorKind,
			AuthorDisplay: r.AuthorDisplay,
			Nickname:      r.Nickname,
			Date:          r.Date,
			PostTitle:     r.PostTitle,
		})
	}
	return pv, nil
}

func importRecordID(now time.Time, l *Ledger) string {
	base := fmt.Sprintf("i%x", now.UnixNano())
	id := base
	for n := 2; ; n++ {
		taken := false
		for _, rec := range l.Imports {
			if rec.ID == id {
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

func removeBackupFile(targetPath, name string) {
	if name == "" {
		return
	}
	_ = os.Remove(filepath.Join(backupDirFor(targetPath), name))
}

// applyImportFiles merges one or more workbooks into ledger, records the
// import history, writes a pre-import backup, and saves the ledger. The backup
// is created from the in-memory pre-import state even when ledger.json did not
// exist yet.
func applyImportFiles(dirs *appDirs, ledger *Ledger, paths, displayNames []string, now time.Time) (ImportRecord, error) {
	if len(paths) == 0 {
		return ImportRecord{}, fmt.Errorf("가져올 엑셀 파일이 없습니다")
	}
	preKeys := make(map[string]bool, len(ledger.Records))
	for _, r := range ledger.Records {
		preKeys[r.Key()] = true
	}
	backupName, err := backupValue(dirs.ledgerPath(), ledger)
	if err != nil {
		return ImportRecord{}, fmt.Errorf("가져오기 전 백업 실패: %w", err)
	}
	ok := false
	defer func() {
		if !ok {
			removeBackupFile(dirs.ledgerPath(), backupName)
		}
	}()

	totalAdded, totalSkipped, totalRows := 0, 0, 0
	files := make([]string, 0, len(displayNames))
	for i, path := range paths {
		added, skipped, rowsRead, ierr := importWorkbook(path, ledger, now)
		if ierr != nil {
			return ImportRecord{}, ierr
		}
		totalAdded += added
		totalSkipped += skipped
		totalRows += rowsRead
		name := filepath.Base(path)
		if i < len(displayNames) && strings.TrimSpace(displayNames[i]) != "" {
			name = filepath.Base(strings.TrimSpace(displayNames[i]))
		}
		files = append(files, name)
	}
	if totalAdded == 0 {
		return ImportRecord{RowsRead: totalRows, Added: 0, Skipped: totalSkipped, Files: files}, nil
	}
	var addedKeys []string
	for _, r := range ledger.Records {
		if !preKeys[r.Key()] {
			addedKeys = append(addedKeys, r.Key())
		}
	}
	rec := ImportRecord{
		ID:         importRecordID(now, ledger),
		At:         now,
		Files:      files,
		RowsRead:   totalRows,
		Added:      totalAdded,
		Skipped:    totalSkipped,
		BackupName: backupName,
		AddedKeys:  addedKeys,
	}
	ledger.Imports = append(ledger.Imports, rec)
	ledger.UpdatedAt = now
	if err := writeLedgerRaw(dirs.ledgerPath(), ledger); err != nil {
		return ImportRecord{}, err
	}
	ok = true
	return rec, nil
}

// undoLastImport removes the records added by the most recent import while
// keeping any later collections, sanctions, or notes intact.
func undoLastImport(dirs *appDirs, ledger *Ledger, now time.Time) (ImportRecord, error) {
	if len(ledger.Imports) == 0 {
		return ImportRecord{}, fmt.Errorf("되돌릴 가져오기 이력이 없습니다")
	}
	rec := ledger.Imports[len(ledger.Imports)-1]
	if len(rec.AddedKeys) == 0 {
		return ImportRecord{}, fmt.Errorf("이 가져오기 기록에는 되돌릴 레코드 정보가 없습니다. 백업 복원을 사용하세요")
	}
	remove := make(map[string]bool, len(rec.AddedKeys))
	for _, k := range rec.AddedKeys {
		remove[k] = true
	}
	kept := make([]Record, 0, len(ledger.Records))
	removed := 0
	for _, r := range ledger.Records {
		if remove[r.Key()] {
			removed++
			continue
		}
		kept = append(kept, r)
	}
	ledger.Records = kept
	ledger.Imports = ledger.Imports[:len(ledger.Imports)-1]
	ledger.UpdatedAt = now
	if err := saveLedger(dirs.ledgerPath(), ledger); err != nil {
		return ImportRecord{}, err
	}
	rec.Added = removed
	return rec, nil
}
