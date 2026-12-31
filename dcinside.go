// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0
// Required Notice: Copyright Techinshit (https://github.com/Techinshit)

package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io"
	"math"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
)

const (
	defaultUA      = "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36"
	desktopBaseURL = "https://gall.dcinside.com"
	maxCommentPage = 1000
)

// commentAPIURL is a variable so tests can point it at a local test server.
var commentAPIURL = desktopBaseURL + "/board/comment/"

// Politeness/backoff knobs. They are variables so tests can disable waiting.
var (
	commentPageDelay = 350 * time.Millisecond
	retryBaseDelay   = 1500 * time.Millisecond
)

var (
	errChallenge = errors.New("Cloudflare 보호 페이지가 반환되었습니다")
	errToken     = errors.New("댓글 API가 접근을 거부했습니다")
)

var (
	reESNO          = regexp.MustCompile(`(?i)id=["']?e_s_n_o["']?[^>]*?value=["']([^"']*)["']`)
	reCVT           = regexp.MustCompile(`(?i)id=["']?cvt["']?[^>]*?value=["']([^"']*)["']`)
	reGallTypeInput = regexp.MustCompile(`(?i)id=["']?_GALLTYPE_["']?[^>]*?value=["']([^"']*)["']`)
	reGallTypeVar   = regexp.MustCompile(`(?i)var\s+_GALLERY_TYPE_\s*=\s*["']([^"']+)["']`)
	reTitleSubject  = regexp.MustCompile(`(?is)<span[^>]*class=["'][^"']*\btitle_subject\b[^"']*["'][^>]*>(.*?)</span>`)
	reOGTitle       = regexp.MustCompile(`(?is)<meta[^>]*property=["']og:title["'][^>]*content=["']([^"']*)["']`)
	reOGTitleRev    = regexp.MustCompile(`(?is)<meta[^>]*content=["']([^"']*)["'][^>]*property=["']og:title["']`)
	reTitleTag      = regexp.MustCompile(`(?is)<title[^>]*>(.*?)</title>`)
	reGallogMasked  = regexp.MustCompile(`title=['"]([^'"]+?)\s*:\s*갤로그로 이동합니다`)
	rePageLink      = regexp.MustCompile(`viewComments\(\s*(\d+)`)
	reBR            = regexp.MustCompile(`(?i)<br\s*/?>`)
	reBlockClose    = regexp.MustCompile(`(?i)</(p|div|li)>`)
	reAnyTag        = regexp.MustCompile(`(?s)<[^>]*>`)
)

// ---------------------------------------------------------------------------
// Code extraction
// ---------------------------------------------------------------------------

// codePattern extracts sharing codes from comment HTML/text.
// The default pattern understands EXFIL Brothers links ("...code=XXXX") and
// bare 16-24 character tokens ending in "aU".
type codePattern struct {
	re     *regexp.Regexp
	custom bool
}

var defaultCodeRE = regexp.MustCompile(`(?i)(?:code=([A-Za-z0-9_-]+))|(?:\b([A-Za-z0-9]{16,24}aU)\b)`)

func newCodePattern(custom string) (*codePattern, error) {
	custom = strings.TrimSpace(custom)
	if custom == "" {
		return &codePattern{re: defaultCodeRE}, nil
	}
	re, err := regexp.Compile(custom)
	if err != nil {
		return nil, fmt.Errorf("--code-regex 정규식이 올바르지 않습니다: %w", err)
	}
	return &codePattern{re: re, custom: true}, nil
}

// codeKey is the comparison key used for duplicate detection. Codes are
// compared case-insensitively so that case tricks do not hide duplicates.
func codeKey(code string) string {
	return strings.ToUpper(strings.TrimSpace(code))
}

func (p *codePattern) extractFrom(s string) []string {
	var out []string
	for _, m := range p.re.FindAllStringSubmatch(s, -1) {
		v := ""
		if p.custom {
			if p.re.NumSubexp() > 0 && len(m) > 1 {
				v = m[1]
			} else {
				v = m[0]
			}
		} else {
			for i := 1; i < len(m); i++ {
				if m[i] != "" {
					v = m[i]
					break
				}
			}
		}
		v = strings.TrimSpace(v)
		if v != "" {
			out = append(out, v)
		}
	}
	return out
}

// extractFromMemo runs the pattern over both the raw (unescaped) HTML and the
// visible text, returning distinct codes in first-seen order.
func (p *codePattern) extractFromMemo(memoHTML string) []string {
	var out []string
	seen := map[string]bool{}
	add := func(codes []string) {
		for _, c := range codes {
			k := codeKey(c)
			if k == "" || seen[k] {
				continue
			}
			seen[k] = true
			out = append(out, c)
		}
	}
	raw := html.UnescapeString(memoHTML)
	add(p.extractFrom(raw))
	add(p.extractFrom(htmlToText(memoHTML)))
	return out
}

// extractCodeFromInput accepts either a bare code or a URL containing
// "code=..." and returns the code.
func extractCodeFromInput(s string) string {
	s = strings.TrimSpace(s)
	if i := strings.Index(strings.ToLower(s), "code="); i >= 0 {
		v := s[i+5:]
		if j := strings.IndexAny(v, "&#? \t\r\n\"'<>"); j >= 0 {
			v = v[:j]
		}
		v = strings.TrimSpace(v)
		if v != "" {
			return v
		}
	}
	return s
}

// ---------------------------------------------------------------------------
// HTML helpers
// ---------------------------------------------------------------------------

func looksLikeChallenge(body []byte) bool {
	return bytes.Contains(body, []byte("Just a moment...")) ||
		bytes.Contains(body, []byte("_cf_chl_opt")) ||
		bytes.Contains(body, []byte("challenge-platform/h/g"))
}

func htmlToText(s string) string {
	s = reBR.ReplaceAllString(s, "\n")
	s = reBlockClose.ReplaceAllString(s, "\n")
	s = reAnyTag.ReplaceAllString(s, "")
	s = html.UnescapeString(s)
	s = strings.ReplaceAll(s, "\u00a0", " ")
	rawLines := strings.Split(s, "\n")
	lines := make([]string, 0, len(rawLines))
	for _, ln := range rawLines {
		ln = strings.Join(strings.Fields(ln), " ")
		lines = append(lines, ln)
	}
	// Trim leading/trailing blank lines and collapse runs of blank lines.
	for len(lines) > 0 && lines[0] == "" {
		lines = lines[1:]
	}
	for len(lines) > 0 && lines[len(lines)-1] == "" {
		lines = lines[:len(lines)-1]
	}
	out := make([]string, 0, len(lines))
	blank := false
	for _, ln := range lines {
		if ln == "" {
			if blank {
				continue
			}
			blank = true
		} else {
			blank = false
		}
		out = append(out, ln)
	}
	return strings.Join(out, "\n")
}

func cleanInlineHTML(s string) string {
	s = reAnyTag.ReplaceAllString(s, "")
	s = html.UnescapeString(s)
	return strings.Join(strings.Fields(s), " ")
}

func parseMaskedID(gallogIcon string) string {
	m := reGallogMasked.FindStringSubmatch(gallogIcon)
	if len(m) > 1 {
		return strings.TrimSpace(m[1])
	}
	return ""
}

func parseCommentDate(raw string, ref time.Time) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	for _, layout := range []string{"2006-01-02 15:04:05", "2006.01.02 15:04:05"} {
		if t, err := time.ParseInLocation(layout, raw, time.Local); err == nil {
			return t.Format("2006-01-02 15:04:05")
		}
	}
	if t, err := time.ParseInLocation("01.02 15:04:05", raw, time.Local); err == nil {
		t = time.Date(ref.Year(), t.Month(), t.Day(), t.Hour(), t.Minute(), t.Second(), 0, time.Local)
		// A comment written in a future month must belong to the previous year.
		if t.After(ref.AddDate(0, 1, 0)) {
			t = t.AddDate(-1, 0, 0)
		}
		return t.Format("2006-01-02 15:04:05")
	}
	return raw
}

// ---------------------------------------------------------------------------
// URL parsing
// ---------------------------------------------------------------------------

type galleryRef struct {
	ID   string
	No   string
	Type string
}

func isDigits(s string) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

// parseGalleryRef extracts gallery id and post number from a DCInside URL.
// It supports desktop URLs (?id=...&no=...), mobile URLs
// (m.dcinside.com/board/<id>/<no>) and mgallery paths.
func parseGalleryRef(u *url.URL) galleryRef {
	if u == nil {
		return galleryRef{}
	}
	q := u.Query()
	ref := galleryRef{ID: strings.TrimSpace(q.Get("id")), No: strings.TrimSpace(q.Get("no"))}
	parts := strings.Split(strings.Trim(u.Path, "/"), "/")
	reserved := map[string]bool{"board": true, "mgallery": true, "mini": true, "view": true, "lists": true, "m": true, "n": true, "p": true}
	if ref.ID == "" || ref.No == "" {
		for i := 0; i+1 < len(parts); i++ {
			if !reserved[parts[i]] && isDigits(parts[i+1]) {
				ref.ID = parts[i]
				ref.No = parts[i+1]
				break
			}
		}
	}
	switch {
	case strings.Contains(u.Path, "/mgallery/"):
		ref.Type = "M"
	case strings.Contains(u.Path, "/mini/"):
		ref.Type = "mini"
	case strings.Contains(u.Path, "/board/"):
		ref.Type = "G"
	}
	return ref
}

func canonicalPostURL(original *url.URL, ref galleryRef) string {
	if original != nil && original.Query().Get("id") != "" && original.Query().Get("no") != "" {
		cp := *original
		cp.Fragment = ""
		return cp.String()
	}
	path := "/board/view/"
	switch ref.Type {
	case "M":
		path = "/mgallery/board/view/"
	case "mini":
		path = "/mini/board/view/"
	}
	return desktopBaseURL + path + "?id=" + url.QueryEscape(ref.ID) + "&no=" + url.QueryEscape(ref.No)
}

// ---------------------------------------------------------------------------
// HTTP fetching
// ---------------------------------------------------------------------------

type httpFetcher struct {
	client *http.Client
}

func newHTTPFetcher() *httpFetcher {
	jar, _ := cookiejar.New(nil)
	return &httpFetcher{client: &http.Client{Jar: jar, Timeout: 45 * time.Second}}
}

type postPage struct {
	InputURL    string
	FinalURL    string
	ID          string
	No          string
	GalleryType string
	Title       string
	GalleryName string
	ESNO        string
	CVT         string
}

// flexString unmarshals a JSON string or number into a string.
type flexString string

func (s *flexString) UnmarshalJSON(b []byte) error {
	b = bytes.TrimSpace(b)
	if len(b) == 0 || bytes.Equal(b, []byte("null")) {
		*s = ""
		return nil
	}
	if b[0] == '"' {
		var v string
		if err := json.Unmarshal(b, &v); err != nil {
			return err
		}
		*s = flexString(v)
		return nil
	}
	*s = flexString(string(b))
	return nil
}

// flexInt unmarshals a JSON number or numeric string into an int.
type flexInt int

func (i *flexInt) UnmarshalJSON(b []byte) error {
	b = bytes.TrimSpace(b)
	if len(b) == 0 || bytes.Equal(b, []byte("null")) {
		*i = 0
		return nil
	}
	if b[0] == '"' {
		var v string
		if err := json.Unmarshal(b, &v); err != nil {
			return err
		}
		v = strings.TrimSpace(v)
		if v == "" {
			*i = 0
			return nil
		}
		n, err := strconv.Atoi(v)
		if err != nil {
			f, ferr := strconv.ParseFloat(v, 64)
			if ferr != nil {
				return err
			}
			n = int(math.Round(f))
		}
		*i = flexInt(n)
		return nil
	}
	f, err := strconv.ParseFloat(string(b), 64)
	if err != nil {
		return err
	}
	*i = flexInt(math.Round(f))
	return nil
}

type apiComment struct {
	No         flexString `json:"no"`
	Parent     flexString `json:"parent"`
	UserID     flexString `json:"user_id"`
	Name       flexString `json:"name"`
	IP         flexString `json:"ip"`
	RegDate    flexString `json:"reg_date"`
	Nicktype   flexString `json:"nicktype"`
	CNo        flexInt    `json:"c_no"`
	Depth      flexInt    `json:"depth"`
	DelYn      flexString `json:"del_yn"`
	IsDelete   flexString `json:"is_delete"`
	Memo       flexString `json:"memo"`
	Rcnt       flexString `json:"rcnt"`
	GallogIcon flexString `json:"gallog_icon"`
}

type commentResponse struct {
	TotalCnt    flexInt      `json:"total_cnt"`
	Comments    []apiComment `json:"comments"`
	Pagination  string       `json:"pagination"`
	CommentView flexInt      `json:"comment_view_cnt"`
}

// doWithRetry executes a request up to three times. validate decides whether
// the response is usable.
func (f *httpFetcher) doWithRetry(build func() (*http.Request, error), validate func(int, []byte) error) ([]byte, *http.Response, error) {
	var lastErr error
	for attempt := 1; attempt <= 3; attempt++ {
		req, err := build()
		if err != nil {
			return nil, nil, err
		}
		resp, err := f.client.Do(req)
		if err != nil {
			lastErr = err
		} else {
			body, rerr := io.ReadAll(io.LimitReader(resp.Body, 32<<20))
			resp.Body.Close()
			if rerr != nil {
				lastErr = rerr
			} else if verr := validate(resp.StatusCode, body); verr == nil {
				return body, resp, nil
			} else {
				lastErr = verr
				if errors.Is(verr, errToken) {
					break
				}
			}
		}
		if attempt < 4-1 && retryBaseDelay > 0 {
			// Exponential backoff with a small attempt multiplier: 1.5s, 3s.
			time.Sleep(retryBaseDelay * time.Duration(attempt))
		}
	}
	return nil, nil, lastErr
}

// getPostPage downloads the post page and extracts the tokens required by the
// comment AJAX endpoint.
func (f *httpFetcher) getPostPage(inputURL string) (*postPage, error) {
	inputURL = strings.TrimSpace(inputURL)
	if inputURL == "" {
		return nil, errors.New("게시글 URL이 비어 있습니다")
	}
	if !strings.Contains(inputURL, "://") {
		inputURL = "https://" + inputURL
	}
	u, err := url.Parse(inputURL)
	if err != nil || u.Host == "" {
		return nil, fmt.Errorf("올바른 URL이 아닙니다: %s", inputURL)
	}

	body, resp, err := f.doWithRetry(func() (*http.Request, error) {
		req, err := http.NewRequest(http.MethodGet, inputURL, nil)
		if err != nil {
			return nil, err
		}
		req.Header.Set("User-Agent", defaultUA)
		req.Header.Set("Accept", "text/html,application/xhtml+xml,application/xml;q=0.9,image/avif,image/webp,*/*;q=0.8")
		req.Header.Set("Accept-Language", "ko-KR,ko;q=0.9,en-US;q=0.8,en;q=0.7")
		req.Header.Set("Upgrade-Insecure-Requests", "1")
		return req, nil
	}, func(status int, body []byte) error {
		if looksLikeChallenge(body) {
			return errChallenge
		}
		if status != http.StatusOK {
			return fmt.Errorf("게시글 페이지 요청 실패 (HTTP %d)", status)
		}
		if !bytes.Contains(body, []byte("e_s_n_o")) {
			return errors.New("게시글 페이지에서 댓글 토큰(e_s_n_o)을 찾지 못했습니다. 삭제되었거나 열람할 수 없는 글일 수 있습니다")
		}
		return nil
	})
	if err != nil {
		if errors.Is(err, errChallenge) {
			return nil, errors.New("DCInside가 Cloudflare 보호 페이지를 반환했습니다. 잠시 후 다시 시도하거나 브라우저에서 게시글을 한 번 연 뒤 다시 시도해 주세요")
		}
		return nil, fmt.Errorf("게시글 페이지를 가져오지 못했습니다: %w", err)
	}

	finalURL := resp.Request.URL
	ref := parseGalleryRef(finalURL)
	if ref.ID == "" || ref.No == "" {
		ref = parseGalleryRef(u)
	}
	if ref.ID == "" || ref.No == "" {
		return nil, fmt.Errorf("URL에서 갤러리 id와 글 번호(no)를 찾지 못했습니다: %s", inputURL)
	}

	htmlBody := string(body)
	p := &postPage{
		InputURL:    inputURL,
		FinalURL:    canonicalPostURL(finalURL, ref),
		ID:          ref.ID,
		No:          ref.No,
		GalleryType: ref.Type,
		ESNO:        firstSubmatch(reESNO, htmlBody),
		CVT:         firstSubmatch(reCVT, htmlBody),
	}

	if gt := firstSubmatch(reGallTypeInput, htmlBody); gt != "" {
		p.GalleryType = gt
	} else if gt := firstSubmatch(reGallTypeVar, htmlBody); gt != "" {
		p.GalleryType = gt
	}
	if p.GalleryType == "" {
		p.GalleryType = "G"
	}

	fullTitle := ""
	if m := reTitleSubject.FindStringSubmatch(htmlBody); len(m) > 1 {
		p.Title = cleanInlineHTML(m[1])
	}
	if p.Title == "" {
		og := firstSubmatch(reOGTitle, htmlBody)
		if og == "" {
			og = firstSubmatch(reOGTitleRev, htmlBody)
		}
		if og != "" {
			fullTitle = cleanInlineHTML(og)
			p.Title = fullTitle
		}
	}
	if tt := firstSubmatch(reTitleTag, htmlBody); tt != "" {
		fullTitle = cleanInlineHTML(tt)
	}
	if fullTitle != "" {
		if idx := strings.LastIndex(fullTitle, " - "); idx > 0 {
			p.GalleryName = strings.TrimSpace(fullTitle[idx+3:])
			if p.Title == "" || p.Title == fullTitle {
				p.Title = strings.TrimSpace(fullTitle[:idx])
			}
		}
	}
	if p.Title == "" {
		p.Title = fullTitle
	}
	return p, nil
}

func firstSubmatch(re *regexp.Regexp, s string) string {
	if m := re.FindStringSubmatch(s); len(m) > 1 {
		return strings.TrimSpace(m[1])
	}
	return ""
}

// fetchCommentPage calls /board/comment/ for a single page.
func (f *httpFetcher) fetchCommentPage(p *postPage, page int, sortOrder string) (*commentResponse, error) {
	form := url.Values{}
	form.Set("id", p.ID)
	form.Set("no", p.No)
	form.Set("cmt_id", p.ID)
	form.Set("cmt_no", p.No)
	form.Set("focus_cno", "")
	form.Set("focus_pno", "")
	form.Set("e_s_n_o", p.ESNO)
	form.Set("cvt", p.CVT)
	form.Set("comment_page", strconv.Itoa(page))
	form.Set("sort", sortOrder)
	form.Set("prevCnt", "")
	form.Set("_GALLTYPE_", p.GalleryType)
	form.Set("secret_article_key", "")
	form.Set("clean", "")
	form.Set("nptest", "")
	encoded := form.Encode()

	body, _, err := f.doWithRetry(func() (*http.Request, error) {
		req, err := http.NewRequest(http.MethodPost, commentAPIURL, strings.NewReader(encoded))
		if err != nil {
			return nil, err
		}
		req.Header.Set("User-Agent", defaultUA)
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded; charset=UTF-8")
		req.Header.Set("X-Requested-With", "XMLHttpRequest")
		req.Header.Set("Origin", desktopBaseURL)
		req.Header.Set("Referer", p.FinalURL)
		req.Header.Set("Accept", "application/json, text/javascript, */*; q=0.01")
		req.Header.Set("Accept-Language", "ko-KR,ko;q=0.9,en-US;q=0.8,en;q=0.7")
		return req, nil
	}, func(status int, body []byte) error {
		trimmed := bytes.TrimSpace(body)
		if len(trimmed) > 0 && trimmed[0] == '{' {
			return nil
		}
		if bytes.Contains(body, []byte("정상적인 접근")) {
			return fmt.Errorf("%w: %s", errToken, "정상적인 접근이 아닙니다")
		}
		if looksLikeChallenge(body) {
			return errChallenge
		}
		snippet := string(bytes.TrimSpace(body))
		if len(snippet) > 120 {
			snippet = snippet[:120]
		}
		return fmt.Errorf("댓글 API 응답이 올바르지 않습니다 (HTTP %d): %s", status, snippet)
	})
	if err != nil {
		return nil, err
	}
	var cr commentResponse
	if err := json.Unmarshal(body, &cr); err != nil {
		return nil, fmt.Errorf("댓글 응답(JSON)을 해석하지 못했습니다: %w", err)
	}
	return &cr, nil
}

func maxPaginationPage(pagination string) int {
	maxPage := 1
	for _, m := range rePageLink.FindAllStringSubmatch(pagination, -1) {
		if n, err := strconv.Atoi(m[1]); err == nil && n > maxPage {
			maxPage = n
		}
	}
	return maxPage
}

// convertAPIComment converts one API comment into our Comment model.
// The second return value is false for advertisement entries.
func convertAPIComment(ac apiComment, now time.Time, pat *codePattern) (Comment, bool) {
	no := strings.TrimSpace(string(ac.No))
	nicktype := strings.TrimSpace(string(ac.Nicktype))
	if nicktype == "COMMENT_BOY" || no == "" || no == "0" {
		return Comment{}, false
	}
	rawMemo := string(ac.Memo)
	deleted := strings.EqualFold(strings.TrimSpace(string(ac.DelYn)), "Y") ||
		strings.TrimSpace(rawMemo) == "해당 댓글은 삭제되었습니다."

	c := Comment{
		No:       no,
		Depth:    int(ac.Depth),
		Deleted:  deleted,
		Nickname: strings.TrimSpace(string(ac.Name)),
		Nicktype: nicktype,
		UserID:   strings.TrimSpace(string(ac.UserID)),
		IP:       strings.TrimSpace(string(ac.IP)),
		DateRaw:  strings.TrimSpace(string(ac.RegDate)),
		Date:     parseCommentDate(string(ac.RegDate), now),
		MaskedID: parseMaskedID(string(ac.GallogIcon)),
	}
	if int(ac.CNo) > 0 {
		c.ParentNo = strconv.Itoa(int(ac.CNo))
	}
	c.IsReply = c.Depth > 0 || c.ParentNo != ""
	if deleted {
		c.Text = "해당 댓글은 삭제되었습니다."
	} else {
		c.Text = htmlToText(rawMemo)
		c.Codes = pat.extractFromMemo(rawMemo)
	}
	return c, true
}

// fetchDiagnostics describes why the number of comments collected may differ
// from the API's total_cnt value.
func fetchDiagnostics(totalCnt, collected, adCount, pages int, stoppedEarly bool) string {
	var parts []string
	raw := collected + adCount
	if totalCnt != raw {
		parts = append(parts, fmt.Sprintf("API 집계(total_cnt) %d건 · 실제 수집 %d건 + 광고 제외 %d건 = %d건 (차이 %+d건)",
			totalCnt, collected, adCount, raw, totalCnt-raw))
	}
	if stoppedEarly {
		parts = append(parts, fmt.Sprintf("%d페이지까지 확인 후 빈 페이지/중복 응답으로 조기 종료", pages))
	}
	return strings.Join(parts, " · ")
}

func friendlyCommentFetchError(page int, err error) error {
	switch {
	case errors.Is(err, errChallenge):
		return fmt.Errorf("댓글 %d페이지 수집 실패: DCInside가 Cloudflare 보호 페이지를 반환했습니다. 잠시 후 다시 시도하거나 브라우저에서 게시글을 연 뒤 다시 시도해 주세요: %w", page, err)
	case errors.Is(err, errToken):
		return fmt.Errorf("댓글 %d페이지 수집 실패: 댓글 API가 접근을 거부했습니다(토큰 만료 또는 요청 제한). 잠시 후 다시 시도해 주세요: %w", page, err)
	default:
		return fmt.Errorf("댓글 %d페이지를 가져오지 못했습니다: %w", page, err)
	}
}

// fetchAllComments iterates through all comment pages and returns the
// converted comments. Advertisement entries are counted but not returned.
// pages is the number of successfully fetched comment pages and fetchNote
// holds a human-readable diagnostic when total_cnt and the collected count
// differ.
func (f *httpFetcher) fetchAllComments(p *postPage, sortOrder string, now time.Time, pat *codePattern) (comments []Comment, totalCnt int, adCount int, pages int, fetchNote string, err error) {
	seen := map[string]bool{}
	maxPage := 1
	stoppedEarly := false
	for page := 1; page <= maxCommentPage; page++ {
		var cr *commentResponse
		var cerr error
		for try := 0; try < 2; try++ {
			cr, cerr = f.fetchCommentPage(p, page, sortOrder)
			if cerr == nil || !errors.Is(cerr, errToken) {
				break
			}
			// Tokens may have expired: reload the post page and try again.
			if np, gerr := f.getPostPage(p.InputURL); gerr == nil {
				p.ESNO, p.CVT, p.GalleryType = np.ESNO, np.CVT, np.GalleryType
			}
		}
		if cerr != nil {
			return nil, 0, 0, pages, "", friendlyCommentFetchError(page, cerr)
		}
		pages++
		if n := int(cr.TotalCnt); n > 0 {
			totalCnt = n
		}
		added := 0
		for _, ac := range cr.Comments {
			if strings.TrimSpace(string(ac.Nicktype)) == "COMMENT_BOY" {
				adCount++
				continue
			}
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
			added++
		}
		if pageMax := maxPaginationPage(cr.Pagination); pageMax > maxPage {
			maxPage = pageMax
		}
		if page >= maxPage {
			break
		}
		if added == 0 {
			stoppedEarly = true
			break
		}
		// Be polite between comment pages instead of hammering the endpoint.
		if commentPageDelay > 0 {
			time.Sleep(commentPageDelay)
		}
	}
	fetchNote = fetchDiagnostics(totalCnt, len(comments), adCount, pages, stoppedEarly)
	return comments, totalCnt, adCount, pages, fetchNote, nil
}
