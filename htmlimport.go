// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0
// Required Notice: Copyright Techinshit (https://github.com/Techinshit)

package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	xhtml "golang.org/x/net/html"
)

const maxSavedHTMLBytes = 64 << 20

var (
	reCommentPageLink = regexp.MustCompile(`(?i)(?:comment_list|viewComments)\(\s*(\d+)`)
	rePagingChange    = regexp.MustCompile(`(?i)comment_pagingchange\(\s*['"]?(\d+)`)
	rePagingSummary   = regexp.MustCompile(`(?is)class=["'][^"']*\bpgnum\b[^"']*["'][^>]*>.*?<strong[^>]*>\s*(\d+)\s*</strong>\s*/\s*(\d+)`)
	reRawGalleryQuery = regexp.MustCompile(`(?i)[?&](?:amp;)?id=([A-Za-z0-9_]+)(?:&amp;|&)no=(\d+)`)
	reRawBoardPath    = regexp.MustCompile(`(?i)/(?:mgallery/|mini/)?board/(?:view/)?([A-Za-z0-9_]+)/(\d+)`)
	reURLInHTML       = regexp.MustCompile(`(?i)https?://[^\s"'<>]+`)
	reInputID         = regexp.MustCompile(`(?i)<input[^>]*\bname=["']id["'][^>]*\bvalue=["']([^"']+)["']`)
	reInputNo         = regexp.MustCompile(`(?i)<input[^>]*\bname=["']no["'][^>]*\bvalue=["'](\d+)["']`)
)

// htmlCommentParse is the result of parsing a mobile comment response or a
// saved gallery page.
type htmlCommentParse struct {
	Comments    []Comment
	TotalCnt    int
	CurrentPage int
	MaxPage     int
	AdCount     int
}

func parseHTMLDocument(data []byte) (*xhtml.Node, error) {
	doc, err := xhtml.Parse(bytes.NewReader(data))
	if err != nil {
		return nil, fmt.Errorf("HTML을 해석하지 못했습니다: %w", err)
	}
	return doc, nil
}

func nodeClassTokens(n *xhtml.Node) []string {
	if n == nil {
		return nil
	}
	for _, a := range n.Attr {
		if strings.EqualFold(a.Key, "class") {
			return strings.Fields(a.Val)
		}
	}
	return nil
}

func nodeHasClass(n *xhtml.Node, class string) bool {
	for _, c := range nodeClassTokens(n) {
		if c == class {
			return true
		}
	}
	return false
}

func nodeHasAnyClass(n *xhtml.Node, classes ...string) bool {
	for _, c := range nodeClassTokens(n) {
		for _, want := range classes {
			if c == want {
				return true
			}
		}
	}
	return false
}

func nodeAttr(n *xhtml.Node, names ...string) string {
	if n == nil {
		return ""
	}
	for _, a := range n.Attr {
		for _, name := range names {
			if strings.EqualFold(a.Key, name) {
				return strings.TrimSpace(a.Val)
			}
		}
	}
	return ""
}

func walkNodes(n *xhtml.Node, visit func(*xhtml.Node)) {
	if n == nil {
		return
	}
	visit(n)
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		walkNodes(c, visit)
	}
}

func findFirstDescendant(root *xhtml.Node, match func(*xhtml.Node) bool) *xhtml.Node {
	var found *xhtml.Node
	var visit func(*xhtml.Node)
	visit = func(n *xhtml.Node) {
		if found != nil || n == nil {
			return
		}
		if n != root && match(n) {
			found = n
			return
		}
		for c := n.FirstChild; c != nil && found == nil; c = c.NextSibling {
			visit(c)
		}
	}
	visit(root)
	return found
}

func findFirstByClass(root *xhtml.Node, classes ...string) *xhtml.Node {
	return findFirstDescendant(root, func(n *xhtml.Node) bool {
		return n.Type == xhtml.ElementNode && nodeHasAnyClass(n, classes...)
	})
}

func nodeText(n *xhtml.Node) string {
	var b strings.Builder
	var walk func(*xhtml.Node)
	walk = func(cur *xhtml.Node) {
		if cur == nil {
			return
		}
		if cur.Type == xhtml.TextNode {
			b.WriteString(cur.Data)
			return
		}
		if cur.Type == xhtml.ElementNode {
			switch strings.ToLower(cur.Data) {
			case "script", "style", "noscript":
				return
			}
		}
		for c := cur.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
	}
	walk(n)
	return strings.TrimSpace(b.String())
}

func nodeTextExcluding(n *xhtml.Node, skipClasses ...string) string {
	var b strings.Builder
	var walk func(*xhtml.Node)
	walk = func(cur *xhtml.Node) {
		if cur == nil {
			return
		}
		if cur.Type == xhtml.TextNode {
			b.WriteString(cur.Data)
			return
		}
		if cur.Type == xhtml.ElementNode {
			if cur != n && nodeHasAnyClass(cur, skipClasses...) {
				return
			}
			switch strings.ToLower(cur.Data) {
			case "script", "style", "noscript":
				return
			}
		}
		for c := cur.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
	}
	walk(n)
	return strings.Join(strings.Fields(b.String()), " ")
}

func innerHTML(n *xhtml.Node) string {
	if n == nil {
		return ""
	}
	var b bytes.Buffer
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		_ = xhtml.Render(&b, c)
	}
	return b.String()
}

func isCommentLI(n *xhtml.Node) bool {
	if n == nil || n.Type != xhtml.ElementNode || !strings.EqualFold(n.Data, "li") {
		return false
	}
	for _, c := range nodeClassTokens(n) {
		switch {
		case c == "comment" || c == "comment-add" || c == "comment-ad":
			return true
		}
	}
	return false
}

func parseCommentLI(li *xhtml.Node, now time.Time, pat *codePattern) (Comment, bool, bool) {
	// Returns comment, isComment, isAd.
	if li == nil {
		return Comment{}, false, false
	}
	for _, c := range nodeClassTokens(li) {
		if c == "comment-ad" || c == "ad" {
			return Comment{}, false, true
		}
	}
	no := nodeAttr(li, "no", "data-no", "data-comment-no")
	if no == "" {
		if id := nodeAttr(li, "id"); strings.HasPrefix(id, "comment_") {
			rest := strings.TrimPrefix(id, "comment_")
			if isDigits(rest) {
				no = rest
			}
		}
	}
	if no == "" {
		// Mobile renders deleted comments as <li class="comment"> with no
		// comment number; they cannot be stored and are skipped.
		return Comment{}, false, false
	}
	rawMemo := ""
	if txt := findFirstByClass(li, "txt", "comment_content", "commentcontent", "memo"); txt != nil {
		rawMemo = innerHTML(txt)
	}
	text := htmlToText(rawMemo)
	deleted := findFirstByClass(li, "delted", "deleted") != nil ||
		strings.Contains(nodeText(li), "해당 댓글은 삭제되었습니다.")

	c := Comment{
		No:      no,
		Deleted: deleted,
	}
	if c.IsReply = nodeHasClass(li, "comment-add"); c.IsReply {
		c.Depth = 1
	}
	if d := nodeAttr(li, "depth", "data-depth"); d != "" {
		if n, err := strconv.Atoi(d); err == nil && n > 0 {
			c.Depth = n
			c.IsReply = true
		}
	}
	if p := nodeAttr(li, "parent", "data-parent", "data-pno", "p_no", "c_no"); p != "" {
		c.ParentNo = p
		c.IsReply = true
		if c.Depth == 0 {
			c.Depth = 1
		}
	}

	if nick := findFirstByClass(li, "nick", "nickname", "nick_name"); nick != nil {
		c.Nickname = strings.Join(strings.Fields(nodeText(nick)), " ")
	}
	if ip := findFirstByClass(li, "ip", "blockCommentIp", "commentIp"); ip != nil {
		v := strings.TrimSpace(nodeText(ip))
		v = strings.Trim(v, "()[] ")
		v = strings.TrimSpace(strings.TrimPrefix(v, "IP"))
		v = strings.Trim(v, "()[] ")
		c.IP = v
	}
	if uid := findFirstDescendant(li, func(n *xhtml.Node) bool {
		return n.Type == xhtml.ElementNode && nodeAttr(n, "data-info") != ""
	}); uid != nil {
		c.UserID = nodeAttr(uid, "data-info")
	}
	if dateNode := findFirstByClass(li, "date", "reg_date", "regdate"); dateNode != nil {
		c.DateRaw = strings.Join(strings.Fields(nodeTextExcluding(dateNode, "edited", "bar")), " ")
		c.Date = parseCommentDate(c.DateRaw, now)
	}
	if deleted {
		c.Text = "해당 댓글은 삭제되었습니다."
	} else {
		c.Text = text
		if pat != nil {
			c.Codes = pat.extractFromMemo(rawMemo)
		}
	}
	return c, true, false
}

func parseCommentDocument(doc *xhtml.Node, raw string, now time.Time, pat *codePattern) htmlCommentParse {
	var out htmlCommentParse
	seen := map[string]bool{}
	walkNodes(doc, func(n *xhtml.Node) {
		if n.Type != xhtml.ElementNode {
			return
		}
		if isCommentLI(n) {
			cm, ok, ad := parseCommentLI(n, now, pat)
			if ad {
				out.AdCount++
				return
			}
			if !ok {
				return
			}
			if !seen[cm.No] {
				seen[cm.No] = true
				out.Comments = append(out.Comments, cm)
			}
			return
		}
		if strings.EqualFold(n.Data, "input") {
			id := strings.ToLower(nodeAttr(n, "id", "name"))
			val := nodeAttr(n, "value")
			switch id {
			case "reple_totalcnt", "total_cnt", "totalcnt":
				if v, err := strconv.Atoi(strings.TrimSpace(val)); err == nil && v > 0 {
					out.TotalCnt = v
				}
			case "cpage", "comment_page":
				if v, err := strconv.Atoi(strings.TrimSpace(val)); err == nil && v > 0 {
					out.CurrentPage = v
				}
			}
		}
		if n.Type == xhtml.ElementNode && nodeHasClass(n, "ct") {
			if out.TotalCnt == 0 {
				digits := strings.Trim(nodeText(n), "[]() ")
				if v, err := strconv.Atoi(strings.TrimSpace(digits)); err == nil && v > 0 {
					out.TotalCnt = v
				}
			}
		}
	})
	// The mobile fragment includes extra comment_list(3) hints for reload
	// logic even on a 2-page thread, so prefer the visible page indicator
	// (".pgnum <strong>1</strong>/2") over raw comment_list() calls.
	pagingFound := false
	for _, m := range rePagingSummary.FindAllStringSubmatch(raw, -1) {
		if cur, _ := strconv.Atoi(m[1]); cur > 0 && out.CurrentPage < 2 {
			out.CurrentPage = cur
		}
		if max, _ := strconv.Atoi(m[2]); max > 0 {
			if max > out.MaxPage {
				out.MaxPage = max
			}
			pagingFound = true
		}
	}
	if !pagingFound {
		for _, m := range reCommentPageLink.FindAllStringSubmatch(raw, -1) {
			if v, _ := strconv.Atoi(m[1]); v > 0 && v > out.MaxPage {
				out.MaxPage = v
			}
		}
		for _, m := range rePagingChange.FindAllStringSubmatch(raw, -1) {
			if v, _ := strconv.Atoi(m[1]); v > 0 && v > out.MaxPage {
				out.MaxPage = v
			}
		}
	}
	if out.MaxPage < 1 {
		out.MaxPage = 1
	}
	if out.CurrentPage < 1 {
		out.CurrentPage = 1
	}
	return out
}

// parseMobileCommentsHTML parses the HTML fragment returned by
// m.dcinside.com/ajax/response-comment.
func parseMobileCommentsHTML(body []byte, now time.Time, pat *codePattern) (htmlCommentParse, error) {
	doc, err := xhtml.Parse(bytes.NewReader(body))
	if err != nil {
		return htmlCommentParse{}, fmt.Errorf("모바일 댓글 HTML을 해석하지 못했습니다: %w", err)
	}
	return parseCommentDocument(doc, string(body), now, pat), nil
}

func metaContent(doc *xhtml.Node, key, want string) string {
	var out string
	walkNodes(doc, func(n *xhtml.Node) {
		if out != "" || n.Type != xhtml.ElementNode || !strings.EqualFold(n.Data, "meta") {
			return
		}
		if strings.EqualFold(nodeAttr(n, key), want) {
			out = nodeAttr(n, "content")
		}
	})
	return out
}

func canonicalFromDoc(doc *xhtml.Node) string {
	var out string
	walkNodes(doc, func(n *xhtml.Node) {
		if out != "" || n.Type != xhtml.ElementNode || !strings.EqualFold(n.Data, "link") {
			return
		}
		rel := strings.ToLower(nodeAttr(n, "rel"))
		if strings.Contains(rel, "canonical") {
			out = nodeAttr(n, "href")
		}
	})
	return out
}

func refFromAnyURL(rawURL string) galleryRef {
	rawURL = strings.TrimSpace(rawURL)
	if rawURL == "" {
		return galleryRef{}
	}
	if u, err := url.Parse(rawURL); err == nil {
		if ref := parseGalleryRef(u); ref.ID != "" && ref.No != "" {
			return ref
		}
	}
	return galleryRef{}
}

func parsePageMetadata(doc *xhtml.Node, raw []byte, fallbackURL string) (*postPage, error) {
	body := string(raw)
	fullTitle := metaContent(doc, "property", "og:title")
	if fullTitle == "" {
		fullTitle = metaContent(doc, "name", "twitter:title")
	}
	title := ""
	if m := reTitleSubject.FindStringSubmatch(body); len(m) > 1 {
		title = cleanInlineHTML(m[1])
	}
	og := firstSubmatch(reOGTitle, body)
	if og == "" {
		og = firstSubmatch(reOGTitleRev, body)
	}
	if title == "" && og != "" {
		title = cleanInlineHTML(og)
	}
	if fullTitle == "" && og != "" {
		fullTitle = cleanInlineHTML(og)
	}
	if tt := firstSubmatch(reTitleTag, body); tt != "" {
		if fullTitle == "" {
			fullTitle = cleanInlineHTML(tt)
		}
	}
	if fullTitle == "" {
		if t := findFirstDescendant(doc, func(n *xhtml.Node) bool {
			return n.Type == xhtml.ElementNode && strings.EqualFold(n.Data, "title")
		}); t != nil {
			fullTitle = cleanInlineHTML(nodeText(t))
		}
	}
	galleryName := ""
	if idx := strings.LastIndex(fullTitle, " - "); idx > 0 {
		galleryName = strings.TrimSpace(fullTitle[idx+3:])
		if title == "" || title == fullTitle {
			title = strings.TrimSpace(fullTitle[:idx])
		}
	}
	if title == "" {
		title = fullTitle
	}

	// Resolve gallery id / post number, preferring the user-provided URL.
	ref := galleryRef{}
	baseURL := fallbackURL
	if baseURL != "" {
		ref = refFromAnyURL(baseURL)
	}
	if ref.ID == "" || ref.No == "" {
		candidates := []string{canonicalFromDoc(doc), metaContent(doc, "property", "og:url")}
		for _, c := range candidates {
			if r := refFromAnyURL(c); r.ID != "" && r.No != "" {
				ref = r
				baseURL = c
				break
			}
		}
	}
	if ref.ID == "" || ref.No == "" {
		// Look for a DCInside URL or a query string in the saved HTML.
		for _, rawu := range reURLInHTML.FindAllString(body, -1) {
			rawu = strings.TrimRight(rawu, `,.;)`)
			if r := refFromAnyURL(rawu); r.ID != "" && r.No != "" {
				ref = r
				baseURL = rawu
				break
			}
		}
	}
	if ref.ID == "" || ref.No == "" {
		if m := reRawGalleryQuery.FindStringSubmatch(body); len(m) > 2 {
			ref.ID, ref.No = m[1], m[2]
		} else if m := reRawBoardPath.FindStringSubmatch(body); len(m) > 2 {
			ref.ID, ref.No = m[1], m[2]
		} else if m := reInputID.FindStringSubmatch(body); len(m) > 1 {
			if m2 := reInputNo.FindStringSubmatch(body); len(m2) > 1 {
				ref.ID, ref.No = m[1], m2[1]
			}
		}
	}
	if ref.ID == "" || ref.No == "" {
		return nil, errors.New("저장한 HTML에서 게시글 주소를 찾지 못했습니다. 게시글 주소 칸에 URL을 함께 입력하거나 터미널에서 --url <게시글 URL>을 지정하세요")
	}
	if ref.Type == "" {
		if gt := firstSubmatch(reGallTypeInput, body); gt != "" {
			ref.Type = gt
		} else if gt := firstSubmatch(reGallTypeVar, body); gt != "" {
			ref.Type = gt
		}
	}
	if ref.Type == "" {
		ref.Type = "G"
	}
	finalURL := baseURL
	if u, err := url.Parse(baseURL); err == nil && ref.ID != "" && ref.No != "" {
		finalURL = canonicalPostURL(u, ref)
	} else {
		finalURL = canonicalPostURL(nil, ref)
	}
	return &postPage{
		InputURL:    fallbackURL,
		FinalURL:    finalURL,
		ID:          ref.ID,
		No:          ref.No,
		GalleryType: ref.Type,
		Title:       title,
		GalleryName: galleryName,
		FromMobile:  true,
	}, nil
}

// parseSavedPostHTML parses a browser-saved gallery page (or a saved mobile
// comment HTML/JSON response). fallbackURL is optional and is used when the
// saved file contains only a comment fragment.
func parseSavedPostHTML(data []byte, fallbackURL string, now time.Time, pat *codePattern) (*postPage, []Comment, int, int, int, string, error) {
	trimmed := bytes.TrimSpace(data)
	if len(trimmed) == 0 {
		return nil, nil, 0, 0, 0, "", errors.New("저장한 HTML 파일이 비어 있습니다")
	}
	if len(trimmed) > maxSavedHTMLBytes {
		return nil, nil, 0, 0, 0, "", fmt.Errorf("저장한 HTML 파일이 너무 큽니다 (최대 %dMB)", maxSavedHTMLBytes>>20)
	}
	fallbackURL = strings.TrimSpace(fallbackURL)
	if fallbackURL != "" && !strings.Contains(fallbackURL, "://") {
		fallbackURL = "https://" + fallbackURL
	}

	if trimmed[0] == '{' {
		if fallbackURL == "" {
			return nil, nil, 0, 0, 0, "", errors.New("댓글 JSON 파일에는 게시글 주소가 없으므로 --url <게시글 URL>을 함께 지정하세요")
		}
		ref := refFromAnyURL(fallbackURL)
		if ref.ID == "" || ref.No == "" {
			return nil, nil, 0, 0, 0, "", errors.New("--url에서 갤러리 id와 글 번호를 찾지 못했습니다")
		}
		var cr commentResponse
		if err := json.Unmarshal(trimmed, &cr); err != nil {
			return nil, nil, 0, 0, 0, "", fmt.Errorf("저장한 댓글 JSON을 해석하지 못했습니다: %w", err)
		}
		var comments []Comment
		seen := map[string]bool{}
		adCount := 0
		for _, ac := range cr.Comments {
			cm, ok := convertAPIComment(ac, now, pat)
			if !ok {
				adCount++
				continue
			}
			if seen[cm.No] {
				continue
			}
			seen[cm.No] = true
			comments = append(comments, cm)
		}
		p := &postPage{
			InputURL:    fallbackURL,
			FinalURL:    canonicalPostURL(nil, ref),
			ID:          ref.ID,
			No:          ref.No,
			GalleryType: ref.Type,
		}
		if p.GalleryType == "" {
			p.GalleryType = "G"
		}
		note := "저장한 댓글 JSON에서 수집"
		if diag := fetchDiagnostics(int(cr.TotalCnt), len(comments), adCount, 1, false); diag != "" {
			note += " · " + diag
		}
		return p, comments, int(cr.TotalCnt), adCount, 1, note, nil
	}

	doc, err := xhtml.Parse(bytes.NewReader(trimmed))
	if err != nil {
		return nil, nil, 0, 0, 0, "", fmt.Errorf("저장한 HTML을 해석하지 못했습니다: %w", err)
	}
	p, err := parsePageMetadata(doc, trimmed, fallbackURL)
	if err != nil {
		return nil, nil, 0, 0, 0, "", err
	}
	parsed := parseCommentDocument(doc, string(trimmed), now, pat)
	if len(parsed.Comments) == 0 {
		return nil, nil, 0, 0, 0, "", errors.New("저장한 HTML에서 댓글을 찾지 못했습니다. 브라우저에서 게시글을 연 뒤 모바일 페이지를 저장하거나, 개발자도구에서 댓글 응답(HTML/JSON)을 저장해 주세요")
	}
	note := fmt.Sprintf("저장한 HTML에서 댓글 %d건 수집", len(parsed.Comments))
	if parsed.MaxPage > 1 {
		note += fmt.Sprintf(" (저장된 파일은 전체 %d페이지 중 %d페이지분일 수 있음)", parsed.MaxPage, parsed.CurrentPage)
	}
	if diag := fetchDiagnostics(parsed.TotalCnt, len(parsed.Comments), parsed.AdCount, 1, false); diag != "" {
		note += " · " + diag
	}
	return p, parsed.Comments, parsed.TotalCnt, parsed.AdCount, 1, note, nil
}
