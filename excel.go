// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0
// Required Notice: Copyright Techinshit (https://github.com/Techinshit)

package main

import (
	"fmt"
	"math"
	"os"
	"strings"

	"github.com/xuri/excelize/v2"
)

// ---------------------------------------------------------------------------
// Styles
// ---------------------------------------------------------------------------

type styleSet struct {
	ids map[string]int
}

func newStyleSet(f *excelize.File) (*styleSet, error) {
	thin := func(color string) []excelize.Border {
		return []excelize.Border{
			{Type: "left", Color: color, Style: 1},
			{Type: "right", Color: color, Style: 1},
			{Type: "top", Color: color, Style: 1},
			{Type: "bottom", Color: color, Style: 1},
		}
	}
	grid := thin("D9D9D9")
	topLeft := &excelize.Alignment{Vertical: "top", Horizontal: "left"}
	topCenter := &excelize.Alignment{Vertical: "top", Horizontal: "center"}
	mk := func(s *excelize.Style) (int, error) { return f.NewStyle(s) }

	defs := map[string]*excelize.Style{
		"body": {
			Font:      &excelize.Font{Size: 10},
			Border:    grid,
			Alignment: topLeft,
		},
		"wrap": {
			Font:      &excelize.Font{Size: 10},
			Border:    grid,
			Alignment: &excelize.Alignment{Vertical: "top", Horizontal: "left", WrapText: true},
		},
		"center": {
			Font:      &excelize.Font{Size: 10},
			Border:    grid,
			Alignment: topCenter,
		},
		"centerWrap": {
			Font:      &excelize.Font{Size: 10},
			Border:    grid,
			Alignment: &excelize.Alignment{Vertical: "top", Horizontal: "center", WrapText: true},
		},
		"bad": {
			Font:      &excelize.Font{Size: 10, Color: "9C0006", Bold: true},
			Fill:      excelize.Fill{Type: "pattern", Pattern: 1, Color: []string{"FDE2E1"}},
			Border:    grid,
			Alignment: &excelize.Alignment{Vertical: "top", Horizontal: "center", WrapText: true},
		},
		"warn": {
			Font:      &excelize.Font{Size: 10, Color: "7F6000", Bold: true},
			Fill:      excelize.Fill{Type: "pattern", Pattern: 1, Color: []string{"FFF2CC"}},
			Border:    grid,
			Alignment: &excelize.Alignment{Vertical: "top", Horizontal: "left", WrapText: true},
		},
		"danger": {
			Font:      &excelize.Font{Size: 10, Color: "9C0006", Bold: true},
			Fill:      excelize.Fill{Type: "pattern", Pattern: 1, Color: []string{"FDE2E1"}},
			Border:    grid,
			Alignment: &excelize.Alignment{Vertical: "top", Horizontal: "left", WrapText: true},
		},
		"muted": {
			Font:      &excelize.Font{Size: 10, Color: "808080"},
			Fill:      excelize.Fill{Type: "pattern", Pattern: 1, Color: []string{"F2F2F2"}},
			Border:    grid,
			Alignment: &excelize.Alignment{Vertical: "top", Horizontal: "center", WrapText: true},
		},
		"link": {
			Font:      &excelize.Font{Size: 10, Color: "0563C1", Underline: "single"},
			Border:    grid,
			Alignment: &excelize.Alignment{Vertical: "top", Horizontal: "left", WrapText: true},
		},
		"header": {
			Font:      &excelize.Font{Size: 10, Bold: true, Color: "FFFFFF"},
			Fill:      excelize.Fill{Type: "pattern", Pattern: 1, Color: []string{"1F3864"}},
			Border:    thin("8EA9DB"),
			Alignment: &excelize.Alignment{Vertical: "center", Horizontal: "center", WrapText: true},
		},
		"sumKey": {
			Font:      &excelize.Font{Size: 10, Bold: true, Color: "1F3864"},
			Fill:      excelize.Fill{Type: "pattern", Pattern: 1, Color: []string{"D9E1F2"}},
			Border:    grid,
			Alignment: &excelize.Alignment{Vertical: "top", Horizontal: "left", WrapText: true},
		},
		"sumVal": {
			Font:      &excelize.Font{Size: 10},
			Border:    grid,
			Alignment: &excelize.Alignment{Vertical: "top", Horizontal: "left", WrapText: true},
		},
	}
	ids := make(map[string]int, len(defs))
	for name, style := range defs {
		id, err := mk(style)
		if err != nil {
			return nil, err
		}
		ids[name] = id
	}
	return &styleSet{ids: ids}, nil
}

func (s *styleSet) id(name string) int {
	if id, ok := s.ids[name]; ok {
		return id
	}
	return s.ids["body"]
}

// ---------------------------------------------------------------------------
// Generic table writer
// ---------------------------------------------------------------------------

type tcell struct {
	v     string
	n     int
	isNum bool
	style string // style name; empty = column default
	link  string // external hyperlink when non-empty
}

func textCell(s string) tcell       { return tcell{v: s} }
func numCell(n int) tcell           { return tcell{n: n, isNum: true} }
func styledCell(s, st string) tcell { return tcell{v: s, style: st} }

type table struct {
	sheet     string
	headers   []string
	widths    []float64
	colStyles []string
	rows      [][]tcell
	freeze    bool
	filter    bool
	note      string
}

func displayWidth(s string) int {
	w := 0
	for _, r := range s {
		if r > 0x2E7F {
			w += 2
		} else {
			w++
		}
	}
	return w
}

func estimateLines(s string, colWidth float64) int {
	if s == "" {
		return 1
	}
	usable := colWidth - 2
	if usable < 4 {
		usable = 4
	}
	total := 0
	for _, seg := range strings.Split(s, "\n") {
		w := displayWidth(seg)
		lines := int(math.Ceil(float64(w) / usable))
		if lines < 1 {
			lines = 1
		}
		total += lines
	}
	if total < 1 {
		total = 1
	}
	return total
}

func isWrapStyle(name string) bool {
	switch name {
	case "wrap", "centerWrap", "bad", "warn", "muted", "link", "sumVal", "sumKey":
		return true
	}
	return false
}

func writeTable(f *excelize.File, st *styleSet, t table) error {
	if len(t.headers) == 0 {
		return nil
	}
	if err := f.SetPanes(t.sheet, &excelize.Panes{
		Freeze:      t.freeze,
		Split:       false,
		XSplit:      0,
		YSplit:      1,
		TopLeftCell: "A2",
		ActivePane:  "bottomLeft",
	}); err != nil {
		return err
	}
	lastCol, err := excelize.ColumnNumberToName(len(t.headers))
	if err != nil {
		return err
	}
	for c, h := range t.headers {
		cell, _ := excelize.CoordinatesToCellName(c+1, 1)
		if err := f.SetCellStr(t.sheet, cell, h); err != nil {
			return err
		}
	}
	if err := f.SetCellStyle(t.sheet, "A1", lastCol+"1", st.id("header")); err != nil {
		return err
	}
	_ = f.SetRowHeight(t.sheet, 1, 26)
	for c, w := range t.widths {
		col, _ := excelize.ColumnNumberToName(c + 1)
		if err := f.SetColWidth(t.sheet, col, col, w); err != nil {
			return err
		}
	}

	for r, row := range t.rows {
		rowIdx := r + 2
		maxLines := 1
		for c := range t.headers {
			var tc tcell
			if c < len(row) {
				tc = row[c]
			}
			cell, _ := excelize.CoordinatesToCellName(c+1, rowIdx)
			styleName := tc.style
			if styleName == "" && c < len(t.colStyles) {
				styleName = t.colStyles[c]
			}
			if tc.link != "" {
				if err := f.SetCellHyperLink(t.sheet, cell, tc.link, "External"); err != nil {
					return err
				}
				styleName = "link"
			}
			if styleName == "" {
				styleName = "body"
			}
			if tc.isNum {
				if err := f.SetCellInt(t.sheet, cell, int64(tc.n)); err != nil {
					return err
				}
			} else if tc.v != "" {
				if err := f.SetCellStr(t.sheet, cell, tc.v); err != nil {
					return err
				}
			}
			if err := f.SetCellStyle(t.sheet, cell, cell, st.id(styleName)); err != nil {
				return err
			}
			if isWrapStyle(styleName) {
				w := 40.0
				if c < len(t.widths) {
					w = t.widths[c]
				}
				if lines := estimateLines(tc.v, w); lines > maxLines {
					maxLines = lines
				}
			}
		}
		if maxLines > 1 {
			h := float64(maxLines)*13.5 + 5
			if h > 200 {
				h = 200
			}
			_ = f.SetRowHeight(t.sheet, rowIdx, h)
		}
	}

	if len(t.rows) == 0 && t.note != "" {
		cell, _ := excelize.CoordinatesToCellName(1, 2)
		if err := f.SetCellStr(t.sheet, cell, t.note); err != nil {
			return err
		}
		if err := f.SetCellStyle(t.sheet, cell, cell, st.id("muted")); err != nil {
			return err
		}
		_ = f.SetRowHeight(t.sheet, 2, 22)
	}

	if t.filter {
		lastRow := len(t.rows) + 1
		if lastRow < 1 {
			lastRow = 1
		}
		if err := f.AutoFilter(t.sheet, fmt.Sprintf("A1:%s%d", lastCol, lastRow), nil); err != nil {
			return err
		}
	}
	return nil
}

func newWorkbook(firstSheet string) (*excelize.File, error) {
	f := excelize.NewFile()
	if err := f.SetSheetName("Sheet1", firstSheet); err != nil {
		return nil, err
	}
	return f, nil
}

func addSheet(f *excelize.File, name string) error {
	_, err := f.NewSheet(name)
	return err
}

// ---------------------------------------------------------------------------
// Sheet content builders
// ---------------------------------------------------------------------------

func dateOrDash(s string) string {
	if strings.TrimSpace(s) == "" {
		return "-"
	}
	return s
}

func dash(s string) string {
	if strings.TrimSpace(s) == "" {
		return "-"
	}
	return s
}

func authorLabel(kind, display, nickname string) string {
	nick := nickname
	if nick == "" {
		nick = "-"
	}
	switch kind {
	case "IP":
		return fmt.Sprintf("%s(IP %s)", nick, display)
	case "식별코드":
		return fmt.Sprintf("%s(%s)", nick, display)
	}
	return nick
}

func formatHistoryMatches(ms []HistoryMatch) string {
	if len(ms) == 0 {
		return ""
	}
	const limit = 8
	var lines []string
	for i, m := range ms {
		if i >= limit {
			lines = append(lines, fmt.Sprintf("… 외 %d건", len(ms)-limit))
			break
		}
		lines = append(lines, fmt.Sprintf("- %s/%s 댓글 %s · %s · 작성 %s · 최초수집 %s (%d회 관측)",
			dash(m.GalleryID), dash(m.PostNo), m.CommentNo,
			authorLabel(m.AuthorKind, m.AuthorDisplay, m.Nickname),
			dateOrDash(m.Date), m.FirstSeenAt.Format("2006-01-02 15:04"),
			m.SeenRuns))
	}
	return strings.Join(lines, "\n")
}

func formatHistoryEntries(records []Record, limit int) string {
	if limit <= 0 {
		limit = 10
	}
	var lines []string
	for i, r := range records {
		if i >= limit {
			lines = append(lines, fmt.Sprintf("… 외 %d건", len(records)-limit))
			break
		}
		lines = append(lines, fmt.Sprintf("- %s/%s 댓글 %s · %s · 작성 %s · 최초수집 %s",
			dash(r.GalleryID), dash(r.PostNo), r.CommentNo,
			authorLabel(r.AuthorKind, r.AuthorDisplay, r.Nickname),
			dateOrDash(r.Date), r.FirstSeenAt.Format("2006-01-02 15:04")))
	}
	return strings.Join(lines, "\n")
}

func summaryPairs(an *Analysis) [][2]string {
	s := an.Summary
	p := an.Post
	gtype := p.GalleryType
	switch gtype {
	case "M":
		gtype = "마이너 갤러리"
	case "G":
		gtype = "일반 갤러리"
	case "mini":
		gtype = "미니 갤러리"
	}
	gallery := p.GalleryID
	if p.GalleryName != "" {
		gallery += " (" + p.GalleryName + ")"
	}
	if gtype != "" {
		gallery += " · " + gtype
	}
	pairs := [][2]string{
		{"보고서 생성 시각", an.GeneratedAt.Format("2006-01-02 15:04:05")},
		{"게시글 제목", p.Title},
		{"게시글 URL", p.URL},
		{"갤러리", gallery},
		{"글 번호", p.PostNo},
		{"수집 시각", p.CollectedAt.Format("2006-01-02 15:04:05")},
		{"API 집계 댓글 수(total_cnt)", fmt.Sprintf("%d", p.TotalCnt)},
		{"수집 댓글 수(광고 제외)", fmt.Sprintf("%d", s.TotalComments)},
		{"  - 일반 댓글", fmt.Sprintf("%d", s.TopLevel)},
		{"  - 대댓글", fmt.Sprintf("%d", s.Replies)},
		{"  - 삭제된 댓글", fmt.Sprintf("%d", s.Deleted)},
		{"  - 코드 없는 댓글", fmt.Sprintf("%d", s.NoCode)},
		{"광고성 댓글(댓글돌이) 제외 수", fmt.Sprintf("%d", s.Ads)},
		{"코드가 있는 댓글 수", fmt.Sprintf("%d", s.CodeComments)},
		{"추출 코드 수(중복 포함)", fmt.Sprintf("%d", s.CodeOccurrences)},
		{"고유 코드 수", fmt.Sprintf("%d", s.UniqueCodes)},
		{"판정 - 정상", fmt.Sprintf("%d", s.Normal)},
		{"판정 - 현재 중복", fmt.Sprintf("%d", s.DupCurrent)},
		{"판정 - 과거 이력 중복", fmt.Sprintf("%d", s.DupHistory)},
		{"판정 - 현재+과거 중복", fmt.Sprintf("%d", s.DupBoth)},
		{"판정 - 복수 코드(중복 없음)", fmt.Sprintf("%d", s.JudgeMulti)},
		{"복수 코드 댓글(중복 여부 무관)", fmt.Sprintf("%d", s.MultiCode)},
		{"현재 스냅샷에서 문제 있는 코드 수(현재/과거 중복)", fmt.Sprintf("%d", len(an.DuplicateCodes))},
		{"식별자 수(식별코드/IP)", fmt.Sprintf("%d", s.Identifiers)},
		{"고유 코드 2개 이상 제출 식별자(1인 1코드 위반 의심)", fmt.Sprintf("%d", s.MultiSubmitIdentifiers)},
		{"누적 장부 기록 수", fmt.Sprintf("%d", s.LedgerRecords)},
		{"누적 고유 코드 수", fmt.Sprintf("%d", s.LedgerUniqueCodes)},
		{"누적 중복 코드 수(장부에 2회 이상 등장)", fmt.Sprintf("%d", s.LedgerDuplicateCodes)},
		{"제재 이력 대상 수(코드+식별자)", fmt.Sprintf("%d", s.SanctionTargets)},
		{"  - 제재 대상 코드", fmt.Sprintf("%d", s.SanctionCodeTargets)},
		{"  - 제재 대상 식별자", fmt.Sprintf("%d", s.SanctionIDTargets)},
		{"제재 이력 재등장 댓글 수", fmt.Sprintf("%d", s.SanctionHitComments)},
		{"자동 감지된 댓글 전체 삭제(제재) 회차 수", fmt.Sprintf("%d", len(an.SanctionRounds))},
	}
	return pairs
}

// summaryCells turns the summary pairs into table rows.
func summaryRows(an *Analysis) [][]tcell {
	pairs := summaryPairs(an)
	rows := make([][]tcell, 0, len(pairs))
	for _, p := range pairs {
		rows = append(rows, []tcell{{v: p[0]}, {v: p[1]}})
	}
	return rows
}

func sanctionKindLabel(kind string) string {
	switch kind {
	case SanctionTargetCode:
		return "코드"
	case SanctionTargetIdentifier:
		return "식별자"
	}
	return kind
}

func formatSanctionHit(h SanctionHit) string {
	recent := ""
	if !h.LastAt.IsZero() {
		recent = " · 최근 " + h.LastAt.Format("2006-01-02")
	}
	return fmt.Sprintf("[%s] %s (제재 %d회%s)", sanctionKindLabel(h.TargetKind), h.Target, h.Count, recent)
}

func sanctionHitsText(hits []SanctionHit) string {
	if len(hits) == 0 {
		return "-"
	}
	lines := make([]string, 0, len(hits))
	for _, h := range hits {
		lines = append(lines, formatSanctionHit(h))
	}
	return strings.Join(lines, "\n")
}

func sanctionCell(hits []SanctionHit) tcell {
	if len(hits) == 0 {
		return textCell("-")
	}
	return styledCell(sanctionHitsText(hits), "danger")
}

func judgeStyle(judge string) string {
	switch judge {
	case JudgeDupCurrent, JudgeDupHistory, JudgeDupBoth:
		return "bad"
	case JudgeMultiCode:
		return "warn"
	case JudgeDeleted:
		return "muted"
	case JudgeNoCode:
		return "centerWrap"
	}
	return "centerWrap"
}

func fullRecordRows(an *Analysis) [][]tcell {
	p := an.Post
	rows := make([][]tcell, 0, len(an.Items))
	for i, it := range an.Items {
		parent := it.ParentNo
		if parent == "" {
			parent = "-"
		}
		kindLabel := "댓글"
		if it.IsReply {
			kindLabel = "대댓글"
		}
		codes := uniqueCodes(it.Comment)
		codeText := strings.Join(codes, ", ")
		if it.MultiCode {
			codeText = strings.Join(codes, "\n")
		}
		ip := it.IP
		if ip == "" {
			ip = "-"
		}
		row := []tcell{
			numCell(i + 1),
			textCell(it.No),
			textCell(parent),
			textCell(kindLabel),
			textCell(dash(it.Nickname)),
			textCell(it.AuthorKind),
			textCell(IdentifierValue(it.AuthorKey)),
			textCell(dash(it.AuthorDisplay)),
			textCell(ip),
			textCell(dateOrDash(it.Date)),
			textCell(codeText),
			styledCell(it.Judge, judgeStyle(it.Judge)),
			sanctionCell(it.SanctionHits),
			textCell(boolMark(it.MultiCode)),
			textCell(strings.Join(it.CurrentMatchNos, ", ")),
			textCell(formatHistoryMatches(it.HistoryMatches)),
			textCell(it.Text),
			textCell(p.Title),
			{v: p.URL, link: p.URL},
		}
		rows = append(rows, row)
	}
	return rows
}

func boolMark(b bool) string {
	if b {
		return "O"
	}
	return ""
}

func groupRows(an *Analysis) [][]tcell {
	rows := make([][]tcell, 0, len(an.Groups))
	for _, g := range an.Groups {
		noteStyle := "wrap"
		if g.Note != "" {
			noteStyle = "warn"
		}
		row := []tcell{
			textCell(g.AuthorKind),
			textCell(dash(g.Identifier)),
			textCell(dash(g.Display)),
			textCell(dash(strings.Join(g.Nicknames, ", "))),
			numCell(g.TotalComments),
			numCell(g.CodeComments),
			numCell(g.UniqueCodes),
			numCell(g.DupCurrent),
			numCell(g.DupHistory),
			numCell(g.MultiCodeComments),
			textCell(strings.Join(g.Codes, "\n")),
			textCell(dateOrDash(g.FirstDate)),
			textCell(dateOrDash(g.LastDate)),
			styledCell(g.Note, noteStyle),
			sanctionCell(g.SanctionHits),
		}
		rows = append(rows, row)
	}
	return rows
}

func duplicateRows(an *Analysis) [][]tcell {
	rows := make([][]tcell, 0)
	for _, it := range an.Items {
		if !it.DupCurrent && !it.DupHistory {
			continue
		}
		parent := it.ParentNo
		if parent == "" {
			parent = "-"
		}
		kindLabel := "댓글"
		if it.IsReply {
			kindLabel = "대댓글"
		}
		ip := it.IP
		if ip == "" {
			ip = "-"
		}
		row := []tcell{
			styledCell(it.Judge, "bad"),
			textCell(strings.Join(it.DupCodes, "\n")),
			textCell(it.No),
			textCell(parent),
			textCell(kindLabel),
			textCell(dash(it.Nickname)),
			textCell(it.AuthorKind),
			textCell(IdentifierValue(it.AuthorKey)),
			textCell(dash(it.AuthorDisplay)),
			textCell(ip),
			textCell(dateOrDash(it.Date)),
			textCell(strings.Join(it.CurrentMatchNos, ", ")),
			textCell(formatHistoryMatches(it.HistoryMatches)),
			sanctionCell(it.SanctionHits),
			textCell(it.Text),
			textCell(an.Post.Title),
			{v: an.Post.URL, link: an.Post.URL},
		}
		rows = append(rows, row)
	}
	return rows
}

func codeHistoryRows(an *Analysis) [][]tcell {
	sanctionCount := map[string]int{}
	for _, t := range an.SanctionTargets {
		if t.TargetKind == SanctionTargetCode {
			sanctionCount[t.TargetKey] = t.Count
		}
	}
	rows := make([][]tcell, 0, len(an.CodeHistory))
	for _, h := range an.CodeHistory {
		dupMark := "-"
		if h.Count > 1 {
			dupMark = "중복"
		}
		sc := sanctionCount[h.CodeKey]
		sanctionMark := "-"
		sanctionStyle := "centerWrap"
		if sc > 0 {
			sanctionMark = fmt.Sprintf("%d회", sc)
			sanctionStyle = "bad"
		}
		row := []tcell{
			textCell(h.Code),
			numCell(h.Count),
			numCell(h.UniqueAuthors),
			styledCell(dupMark, func() string {
				if h.Count > 1 {
					return "bad"
				}
				return "centerWrap"
			}()),
			styledCell(sanctionMark, sanctionStyle),
			textCell(h.FirstSeen.Format("2006-01-02 15:04")),
			textCell(h.LastSeen.Format("2006-01-02 15:04")),
			textCell(formatHistoryEntries(h.Entries, 12)),
		}
		rows = append(rows, row)
	}
	return rows
}

func sanctionTargetRows(an *Analysis) [][]tcell {
	rows := make([][]tcell, 0, len(an.SanctionTargets))
	for _, t := range an.SanctionTargets {
		reapp := "-"
		refs := "-"
		reappStyle := "centerWrap"
		if t.Reappeared {
			reapp = "재등장"
			refs = strings.Join(t.CurrentRefs, ", ")
			reappStyle = "bad"
		}
		first, last := "-", "-"
		if !t.FirstAt.IsZero() {
			first = t.FirstAt.Format("2006-01-02 15:04")
		}
		if !t.LastAt.IsZero() {
			last = t.LastAt.Format("2006-01-02 15:04")
		}
		rows = append(rows, []tcell{
			textCell(sanctionKindLabel(t.TargetKind)),
			textCell(t.Target),
			numCell(t.Count),
			textCell(first),
			textCell(last),
			textCell(dash(t.LastNote)),
			styledCell(reapp, reappStyle),
			textCell(refs),
			textCell(dash(t.Nickname)),
		})
	}
	return rows
}

// ---------------------------------------------------------------------------
// Workbook builders
// ---------------------------------------------------------------------------

func writeSummarySheet(f *excelize.File, st *styleSet, an *Analysis) error {
	t := table{
		sheet:     "요약",
		headers:   []string{"항목", "내용"},
		widths:    []float64{44, 100},
		colStyles: []string{"sumKey", "sumVal"},
		rows:      summaryRows(an),
		freeze:    true,
	}
	return writeTable(f, st, t)
}

func writeFullRecordSheet(f *excelize.File, st *styleSet, an *Analysis) error {
	t := table{
		sheet: "전체기록",
		headers: []string{
			"순번", "댓글번호", "부모댓글번호", "구분", "작성자 닉네임",
			"식별자 구분", "식별자", "표시 식별코드", "IP", "작성일시",
			"코드", "판정", "제재 이력", "복수코드", "현재 중복 상대", "과거 이력",
			"댓글 내용", "게시글 제목", "게시글 URL",
		},
		widths: []float64{6, 11, 12, 8, 14, 10, 18, 14, 13, 18, 28, 13, 30, 8, 16, 46, 46, 28, 46},
		colStyles: []string{
			"center", "center", "center", "center", "body",
			"center", "body", "body", "center", "center",
			"wrap", "centerWrap", "wrap", "center", "wrap", "wrap",
			"wrap", "wrap", "link",
		},
		rows:   fullRecordRows(an),
		freeze: true,
		filter: true,
	}
	return writeTable(f, st, t)
}

func writeGroupSheet(f *excelize.File, st *styleSet, an *Analysis) error {
	t := table{
		sheet: "식별자별정리",
		headers: []string{
			"식별자 구분", "식별자", "표시 식별코드", "닉네임", "전체 댓글 수",
			"코드 제출 수", "고유 코드 수", "현재 중복 댓글", "과거 이력 중복 댓글", "복수코드 댓글",
			"제출 코드 목록", "첫 작성일시", "마지막 작성일시", "특이사항", "제재 이력",
		},
		widths: []float64{10, 20, 15, 18, 10, 10, 10, 11, 13, 11, 42, 19, 19, 52, 30},
		colStyles: []string{
			"center", "body", "body", "wrap", "center",
			"center", "center", "center", "center", "center",
			"wrap", "center", "center", "wrap", "wrap",
		},
		rows:   groupRows(an),
		freeze: true,
		filter: true,
		note:   "식별자 데이터가 없습니다.",
	}
	return writeTable(f, st, t)
}

func writeDuplicateSheet(f *excelize.File, st *styleSet, an *Analysis) error {
	t := table{
		sheet: "중복이력",
		headers: []string{
			"유형", "코드", "댓글번호", "부모댓글번호", "구분", "작성자 닉네임",
			"식별자 구분", "식별자", "표시 식별코드", "IP", "작성일시",
			"현재 중복 상대", "과거 이력 상세", "제재 이력", "댓글 내용", "게시글 제목", "게시글 URL",
		},
		widths: []float64{14, 24, 11, 12, 8, 14, 10, 18, 14, 13, 18, 16, 52, 30, 46, 26, 44},
		colStyles: []string{
			"bad", "wrap", "center", "center", "center", "body",
			"center", "body", "body", "center", "center",
			"wrap", "wrap", "wrap", "wrap", "wrap", "link",
		},
		rows:   duplicateRows(an),
		freeze: true,
		filter: true,
		note:   "중복 이력이 없습니다. (현재 스냅샷 기준)",
	}
	return writeTable(f, st, t)
}

func writeCodeHistorySheet(f *excelize.File, st *styleSet, an *Analysis) error {
	t := table{
		sheet: "코드별이력",
		headers: []string{
			"코드", "총 출현 횟수", "서로 다른 식별자 수", "중복 여부", "제재 횟수",
			"최초 수집", "마지막 수집", "출현 내역",
		},
		widths: []float64{24, 12, 15, 10, 10, 18, 18, 86},
		colStyles: []string{
			"body", "center", "center", "centerWrap", "centerWrap", "center", "center", "wrap",
		},
		rows:   codeHistoryRows(an),
		freeze: true,
		filter: true,
		note:   "누적 장부에 기록된 코드가 없습니다.",
	}
	return writeTable(f, st, t)
}

func writeSanctionSheet(f *excelize.File, st *styleSet, an *Analysis) error {
	t := table{
		sheet: "제재이력",
		headers: []string{
			"대상 구분", "대상", "제재 횟수", "최초 제재일", "최근 제재일",
			"최근 메모", "현재 스냅샷 재등장", "재등장 댓글", "비고(닉네임)",
		},
		widths: []float64{10, 26, 10, 19, 19, 40, 14, 20, 16},
		colStyles: []string{
			"center", "body", "center", "center", "center",
			"wrap", "centerWrap", "wrap", "body",
		},
		rows:   sanctionTargetRows(an),
		freeze: true,
		filter: true,
		note:   "기록된 제재 이력이 없습니다. 댓글 전체 삭제가 감지되거나 직접 제재 이력을 추가하면 여기에 표시됩니다.",
	}
	return writeTable(f, st, t)
}

// buildFullWorkbook writes the full workbook (all records + identifier view +
// duplicate history + code history + sanction history).
func buildFullWorkbook(an *Analysis, outPath string) error {
	f, err := newWorkbook("요약")
	if err != nil {
		return err
	}
	defer f.Close()
	st, err := newStyleSet(f)
	if err != nil {
		return err
	}
	if err := writeSummarySheet(f, st, an); err != nil {
		return err
	}
	for _, name := range []string{"전체기록", "식별자별정리", "중복이력", "코드별이력", "제재이력"} {
		if err := addSheet(f, name); err != nil {
			return err
		}
	}
	if err := writeFullRecordSheet(f, st, an); err != nil {
		return err
	}
	if err := writeGroupSheet(f, st, an); err != nil {
		return err
	}
	if err := writeDuplicateSheet(f, st, an); err != nil {
		return err
	}
	if err := writeCodeHistorySheet(f, st, an); err != nil {
		return err
	}
	if err := writeSanctionSheet(f, st, an); err != nil {
		return err
	}
	f.SetActiveSheet(0)
	if err := f.SaveAs(outPath); err != nil {
		return fmt.Errorf("엑셀 파일 저장 실패: %w", err)
	}
	_ = os.Chmod(outPath, 0o644)
	return nil
}

// buildDuplicatesWorkbook writes a workbook containing only the duplicate
// history plus the summary.
func buildDuplicatesWorkbook(an *Analysis, outPath string) error {
	f, err := newWorkbook("요약")
	if err != nil {
		return err
	}
	defer f.Close()
	st, err := newStyleSet(f)
	if err != nil {
		return err
	}
	if err := writeSummarySheet(f, st, an); err != nil {
		return err
	}
	for _, name := range []string{"중복이력", "제재이력"} {
		if err := addSheet(f, name); err != nil {
			return err
		}
	}
	if err := writeDuplicateSheet(f, st, an); err != nil {
		return err
	}
	if err := writeSanctionSheet(f, st, an); err != nil {
		return err
	}
	f.SetActiveSheet(0)
	if err := f.SaveAs(outPath); err != nil {
		return fmt.Errorf("엑셀 파일 저장 실패: %w", err)
	}
	_ = os.Chmod(outPath, 0o644)
	return nil
}
