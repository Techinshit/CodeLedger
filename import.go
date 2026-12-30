// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0
// Required Notice: Copyright Techinshit (https://github.com/Techinshit)

package main

import (
	"fmt"
	"net/url"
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
