// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0
// Required Notice: Copyright Techinshit (https://github.com/Techinshit)

package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

const testPostURL = "https://gall.dcinside.com/mgallery/board/view/?id=eft&no=2912795"

const mobileCommentsPage1 = `<div class="all-comment-tit"><span class="ct">[5]</span></div>
<input id="cpage" name="cpage" type="hidden" value="1">
<input id="reple_totalCnt" name="reple_totalCnt" type="hidden" value="6">
<ul class="all-comment-lst">
<li class="comment " id="comment_cnt_64" no="1001" m_no="1">
  <div class="ginfo-area"><button type="button" class="nick">ㅇㅇ</button>
  <a href="/gallog/alice"><span class="blockCommentId" style="display: none;" data-info=alice ></span></a></div>
  <p class="txt">code=TESTCODE01AAAAAAaU</p>
  <span class="date">2026.12.31 16:25</span>
</li>
<li class="comment-add " id="comment_cnt_65" no="1002" m_no="1">
  <div class="ginfo-area"><button type="button" class="nick">답글러</button>
  <span class="ip blockCommentIp">(121.170)</span></div>
  <p class="txt"><a href="https://example.test/?code=TESTCODE02AAAAAAaU">link</a> 답글</p>
  <span class="date">12.31 13:28</span>
</li>
<li class="comment " id="comment_cnt_66" no="1003" m_no="0">
  <div class="ginfo-area"><button type="button" class="nick">탈붕이<span class="nicknum">85</span></button>
  <span class="ip blockCommentIp">(58.78)</span></div>
  <p class="txt">code=TESTCODE03AAAAAAaU</p>
  <span class="date">01.01 09:07<span class="bar"></span><em class="edited">수정됨</em></span>
</li>
<li class="comment"><div class="delted">해당 댓글은 삭제되었습니다.</div></li>
<li class="comment-ad"><div class="txt">광고</div></li>
</ul>
<div class="update-re"><a href="javascript:comment_list(3);" class="lt">댓글</a></div>
<div class="paging"><span class="pgnum"><strong>1</strong>/2</span></div>`

const mobileCommentsPage2 = `<input id="cpage" name="cpage" type="hidden" value="2">
<input id="reple_totalCnt" name="reple_totalCnt" type="hidden" value="6">
<ul class="all-comment-lst">
<li class="comment " id="comment_cnt_67" no="1004" m_no="1">
  <div class="ginfo-area"><button type="button" class="nick">마지막</button>
  <a href="/gallog/bob"><span class="blockCommentId" style="display: none;" data-info=bob ></span></a></div>
  <p class="txt">code=TESTCODE04AAAAAAaU</p>
  <span class="date">01.01 10:00</span>
</li>
</ul>
<div class="update-re"><a href="javascript:comment_list(3);" class="lt">댓글</a></div>
<div class="paging"><span class="pgnum"><strong>2</strong>/2</span></div>`

func TestNormalizeCookieHeader(t *testing.T) {
	cases := []struct {
		name, raw, want string
	}{
		{"raw header", "Cookie: foo=bar; path=/; baz=qux", "foo=bar; baz=qux"},
		{"lowercase prefix", "cookie: foo=bar", "foo=bar"},
		{"dedupe", "foo=bar; foo=bar; bar=baz", "foo=bar; bar=baz"},
		{"ignores attributes", "a=1; Path=/; Domain=.dcinside.com; Secure; HttpOnly; b=2", "a=1; b=2"},
		{"empty", "   ", ""},
		{"comments only", "# comment\n# another", ""},
		{"netscape", "# Netscape HTTP Cookie File\n.dcinside.com\tTRUE\t/\tTRUE\t0\tdcs_user\tsecret\n#HttpOnly_.dcinside.com\tTRUE\t/\tFALSE\t0\tci_csrf_token\ttok\n", "dcs_user=secret; ci_csrf_token=tok"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := normalizeCookieHeader(tc.raw); got != tc.want {
				t.Fatalf("normalizeCookieHeader(%q) = %q, want %q", tc.raw, got, tc.want)
			}
		})
	}
}

func TestCookieFileAndEnvResolution(t *testing.T) {
	dir := t.TempDir()
	netscape := filepath.Join(dir, "cookies.txt")
	if err := os.WriteFile(netscape, []byte("# Netscape HTTP Cookie File\n.dcinside.com\tTRUE\t/\tTRUE\t0\ta\t1\n.dcinside.com\tTRUE\t/\tTRUE\t0\tb\t2\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	got, err := loadCookieFile(netscape)
	if err != nil || got != "a=1; b=2" {
		t.Fatalf("loadCookieFile = %q, %v", got, err)
	}
	if _, err := loadCookieFile(filepath.Join(dir, "missing.txt")); err == nil {
		t.Fatal("missing cookie file should fail")
	}
	empty := filepath.Join(dir, "empty.txt")
	if err := os.WriteFile(empty, []byte("# no cookies\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := loadCookieFile(empty); err == nil {
		t.Fatal("empty cookie file should fail")
	}

	if _, err := resolveCollectCookie("a=1", netscape); err == nil || !strings.Contains(err.Error(), "함께") {
		t.Fatalf("cookie + cookie-file err = %v", err)
	}
	t.Setenv("CODELEDGER_COOKIE", "env=1; env2=2")
	if got, err := resolveCollectCookie("", ""); err != nil || got != "env=1; env2=2" {
		t.Fatalf("env cookie = %q, %v", got, err)
	}
	if got, err := resolveCollectCookie("flag=1", ""); err != nil || got != "flag=1" {
		t.Fatalf("flag cookie = %q, %v", got, err)
	}
	huge := strings.Repeat("x", maxCookieInputSize+1)
	if _, err := resolveCollectCookie(huge, ""); err == nil {
		t.Fatal("oversized cookie should fail")
	}
}

func TestApplyCookieOnlyDCInsideHosts(t *testing.T) {
	f := newHTTPFetcherWithCookie("dcs_user=secret; ci_csrf_token=tok")
	for _, raw := range []string{"https://gall.dcinside.com/mgallery/board/view/?id=eft&no=1", "https://m.dcinside.com/board/eft/1", "https://dcinside.com/"} {
		req, _ := http.NewRequest(http.MethodGet, raw, nil)
		f.applyCookie(req)
		if got := req.Header.Get("Cookie"); !strings.Contains(got, "dcs_user=secret") {
			t.Fatalf("cookie missing for %s: %q", raw, got)
		}
	}
	for _, raw := range []string{"https://evil.example/", "https://dcinside.com.evil.example/", "https://notdcinside.com/"} {
		req, _ := http.NewRequest(http.MethodGet, raw, nil)
		f.applyCookie(req)
		if got := req.Header.Get("Cookie"); got != "" {
			t.Fatalf("cookie leaked to %s: %q", raw, got)
		}
	}
	// An ordinary fetcher without user cookies never adds one.
	plain := newHTTPFetcher()
	req, _ := http.NewRequest(http.MethodGet, "https://gall.dcinside.com/", nil)
	plain.applyCookie(req)
	if got := req.Header.Get("Cookie"); got != "" {
		t.Fatalf("unexpected default cookie: %q", got)
	}
}

func TestParseCommentDateMobileFormats(t *testing.T) {
	ref := time.Date(2027, 1, 1, 18, 0, 0, 0, time.Local)
	cases := map[string]string{
		"2026.12.31 16:25":    "2026-12-31 16:25:00",
		"2026.12.31 16:25:33": "2026-12-31 16:25:33",
		"12.31 13:28":         "2026-12-31 13:28:00",
		"01.01 09:07":         "2027-01-01 09:07:00",
		"01.01 09:07:08":      "2027-01-01 09:07:08",
		"2026-12-30 11:00":    "2026-12-30 11:00:00",
		"2026-12-30 11:00:00": "2026-12-30 11:00:00",
	}
	for raw, want := range cases {
		if got := parseCommentDate(raw, ref); got != want {
			t.Errorf("parseCommentDate(%q) = %q, want %q", raw, got, want)
		}
	}
}

func TestParseMobileCommentsHTML(t *testing.T) {
	pat, err := newCodePattern("")
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2027, 1, 1, 18, 0, 0, 0, time.Local)
	parsed, err := parseMobileCommentsHTML([]byte(mobileCommentsPage1), now, pat)
	if err != nil {
		t.Fatal(err)
	}
	if parsed.TotalCnt != 6 || parsed.CurrentPage != 1 || parsed.MaxPage != 2 || parsed.AdCount != 1 {
		t.Fatalf("parsed meta = %+v", parsed)
	}
	if len(parsed.Comments) != 3 {
		t.Fatalf("comments = %d, want 3: %+v", len(parsed.Comments), parsed.Comments)
	}
	first := parsed.Comments[0]
	if first.No != "1001" || first.Nickname != "ㅇㅇ" || first.UserID != "alice" || first.IP != "" || first.IsReply || first.Depth != 0 {
		t.Fatalf("first comment = %+v", first)
	}
	if len(first.Codes) != 1 || first.Codes[0] != testCode(1) || first.Date != "2026-12-31 16:25:00" {
		t.Fatalf("first codes/date = %+v", first)
	}
	reply := parsed.Comments[1]
	if reply.No != "1002" || !reply.IsReply || reply.Depth != 1 || reply.ParentNo != "" || reply.IP != "121.170" {
		t.Fatalf("reply = %+v", reply)
	}
	if len(reply.Codes) != 1 || reply.Codes[0] != testCode(2) || reply.Date != "2026-12-31 13:28:00" {
		t.Fatalf("reply codes/date = %+v", reply)
	}
	third := parsed.Comments[2]
	if third.No != "1003" || third.Nickname != "탈붕이85" || third.IP != "58.78" || third.UserID != "" {
		t.Fatalf("third comment = %+v", third)
	}
	if third.Date != "2027-01-01 09:07:00" || len(third.Codes) != 1 || third.Codes[0] != testCode(3) {
		t.Fatalf("third codes/date = %+v", third)
	}

	page2, err := parseMobileCommentsHTML([]byte(mobileCommentsPage2), now, pat)
	if err != nil {
		t.Fatal(err)
	}
	if page2.MaxPage != 2 || page2.CurrentPage != 2 || len(page2.Comments) != 1 || page2.Comments[0].No != "1004" {
		t.Fatalf("page2 = %+v", page2)
	}
}

func TestFetchAllCommentsFallsBackToMobile(t *testing.T) {
	for _, tc := range []struct {
		name       string
		desktop    string
		statusCode int
	}{
		{"cloudflare", "<html>Just a moment...</html>", http.StatusForbidden},
		{"token", "정상적인 접근이 아닙니다", http.StatusOK},
	} {
		t.Run(tc.name, func(t *testing.T) {
			disableFetchDelays(t)
			var mu sync.Mutex
			desktopCalls := 0
			mobilePages := []string{}
			var sawCookie string
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/comment" {
					mu.Lock()
					desktopCalls++
					mu.Unlock()
					w.WriteHeader(tc.statusCode)
					fmt.Fprint(w, tc.desktop)
					return
				}
				if r.URL.Path != "/mobile" {
					http.NotFound(w, r)
					return
				}
				if r.Method != http.MethodPost {
					t.Errorf("mobile method = %s, want POST", r.Method)
				}
				_ = r.ParseForm()
				if r.FormValue("id") != "eft" || r.FormValue("no") != "2912795" {
					t.Errorf("mobile form id/no = %q/%q", r.FormValue("id"), r.FormValue("no"))
				}
				if r.FormValue("csort") != "new" {
					t.Errorf("mobile csort = %q, want new", r.FormValue("csort"))
				}
				if got := r.Header.Get("User-Agent"); got != mobileUA {
					t.Errorf("mobile UA = %q", got)
				}
				if got := r.Header.Get("Referer"); got != "https://m.dcinside.com/board/eft/2912795" {
					t.Errorf("mobile referer = %q", got)
				}
				mu.Lock()
				sawCookie = r.Header.Get("Cookie")
				mobilePages = append(mobilePages, r.FormValue("cpage"))
				mu.Unlock()
				switch r.FormValue("cpage") {
				case "1":
					fmt.Fprint(w, mobileCommentsPage1)
				case "2":
					fmt.Fprint(w, mobileCommentsPage2)
				default:
					t.Errorf("unexpected mobile page %q", r.FormValue("cpage"))
					fmt.Fprint(w, `<li class="comment"><div class="delted">해당 댓글은 삭제되었습니다.</div></li>`)
				}
			}))
			defer srv.Close()
			commentAPIURL = srv.URL + "/comment"
			mobileCommentAPIURL = srv.URL + "/mobile"

			f := newHTTPFetcherWithCookie("dcs_user=secret")
			p := &postPage{FinalURL: srv.URL, ID: "eft", No: "2912795", ESNO: "e", CVT: "c", GalleryType: "M"}
			pat, _ := newCodePattern("")
			now := time.Date(2027, 1, 1, 18, 0, 0, 0, time.Local)
			comments, totalCnt, adCount, pages, note, err := f.fetchAllComments(p, "N", now, pat)
			if err != nil {
				t.Fatalf("fetchAllComments error: %v", err)
			}
			if len(comments) != 4 || totalCnt != 6 || adCount != 1 || pages != 2 {
				t.Fatalf("got comments=%d total=%d ads=%d pages=%d", len(comments), totalCnt, adCount, pages)
			}
			if !strings.Contains(note, "모바일 댓글 엔드포인트에서 대체 수집") {
				t.Fatalf("note = %q, want mobile fallback note", note)
			}
			if !strings.Contains(note, "차이") {
				t.Fatalf("note = %q, want diagnostics for skipped/deleted entries", note)
			}
			mu.Lock()
			defer mu.Unlock()
			wantDesktop := 1
			if tc.name == "token" {
				// Token errors trigger one token refresh retry before fallback.
				wantDesktop = 2
			}
			if desktopCalls != wantDesktop {
				t.Fatalf("desktop calls = %d, want %d", desktopCalls, wantDesktop)
			}
			if strings.Join(mobilePages, ",") != "1,2" {
				t.Fatalf("mobile pages = %v, want [1 2]", mobilePages)
			}
			if sawCookie != "" {
				t.Fatalf("cookies must not be sent to non-DCInside hosts, got %q", sawCookie)
			}
		})
	}
}

func TestFetchAllCommentsMobileFallbackFailure(t *testing.T) {
	disableFetchDelays(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/comment" {
			http.Error(w, "Just a moment...", http.StatusForbidden)
			return
		}
		http.Error(w, "mobile blocked", http.StatusServiceUnavailable)
	}))
	defer srv.Close()
	commentAPIURL = srv.URL + "/comment"
	mobileCommentAPIURL = srv.URL + "/mobile"
	f := newHTTPFetcher()
	p := &postPage{FinalURL: srv.URL, ID: "eft", No: "1", ESNO: "e", CVT: "c", GalleryType: "M"}
	pat, _ := newCodePattern("")
	_, _, _, _, _, err := f.fetchAllComments(p, "D", time.Now(), pat)
	if err == nil {
		t.Fatal("expected error when both desktop and mobile fail")
	}
	if !errors.Is(err, errChallenge) {
		t.Fatalf("error should wrap errChallenge: %v", err)
	}
	for _, want := range []string{"Cloudflare", "모바일 댓글 엔드포인트 대체 수집도 실패"} {
		if !strings.Contains(err.Error(), want) {
			t.Fatalf("error = %v, want %q", err, want)
		}
	}
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func roundTripResponse(req *http.Request, status int, body string) *http.Response {
	return &http.Response{
		StatusCode: status,
		Body:       io.NopCloser(strings.NewReader(body)),
		Header:     make(http.Header),
		Request:    req,
	}
}

func TestGetPostPageFallsBackToMobileWithCookie(t *testing.T) {
	disableFetchDelays(t)
	mobileBaseURL = "https://m.dcinside.com"
	f := newHTTPFetcherWithCookie("dcs_user=secret; ci_csrf_token=tok")
	var hosts []string
	var cookies []string
	f.client.Transport = roundTripFunc(func(req *http.Request) (*http.Response, error) {
		hosts = append(hosts, req.URL.Host)
		cookies = append(cookies, req.Header.Get("Cookie"))
		switch req.URL.Host {
		case "gall.dcinside.com":
			return roundTripResponse(req, http.StatusForbidden, "<html>Just a moment...</html>"), nil
		case "m.dcinside.com":
			if req.URL.Path != "/board/eft/2912795" {
				t.Errorf("mobile path = %s", req.URL.Path)
			}
			return roundTripResponse(req, http.StatusOK, `<!doctype html><html><head>
<title>친구코드 테스트 - 타르코프 마이너 갤러리</title>
<meta property="og:title" content="친구코드 테스트 - 타르코프 마이너 갤러리">
</head><body><script>var _GALLERY_TYPE_ = "M";</script></body></html>`), nil
		default:
			return nil, fmt.Errorf("unexpected host %s", req.URL.Host)
		}
	})
	p, err := f.getPostPage(testPostURL)
	if err != nil {
		t.Fatalf("getPostPage error: %v", err)
	}
	if !p.FromMobile {
		t.Fatalf("expected mobile fallback post, got %+v", p)
	}
	if p.ID != "eft" || p.No != "2912795" || p.GalleryType != "M" {
		t.Fatalf("post identity = %+v", p)
	}
	if p.Title != "친구코드 테스트" || p.GalleryName != "타르코프 마이너 갤러리" {
		t.Fatalf("post title/gallery = %q / %q", p.Title, p.GalleryName)
	}
	if p.FinalURL != testPostURL {
		t.Fatalf("final URL = %q, want %q", p.FinalURL, testPostURL)
	}
	if strings.Join(hosts, ",") != "gall.dcinside.com,m.dcinside.com" {
		t.Fatalf("request hosts = %v", hosts)
	}
	for i, c := range cookies {
		if !strings.Contains(c, "dcs_user=secret") || !strings.Contains(c, "ci_csrf_token=tok") {
			t.Fatalf("request %d cookie = %q", i, c)
		}
	}
}

func TestGetPostPageMobileFallbackFailure(t *testing.T) {
	disableFetchDelays(t)
	mobileBaseURL = "https://m.dcinside.com"
	f := newHTTPFetcher()
	f.client.Transport = roundTripFunc(func(req *http.Request) (*http.Response, error) {
		return roundTripResponse(req, http.StatusForbidden, "<html>Just a moment...</html>"), nil
	})
	_, err := f.getPostPage(testPostURL)
	if err == nil {
		t.Fatal("expected error when desktop and mobile pages are blocked")
	}
	if !errors.Is(err, errChallenge) || !strings.Contains(err.Error(), "모바일 페이지 대체 시도도 차단됨") {
		t.Fatalf("error = %v", err)
	}
}

func TestParseSavedPostHTMLFormats(t *testing.T) {
	pat, _ := newCodePattern("")
	now := time.Date(2027, 1, 1, 18, 0, 0, 0, time.Local)

	t.Run("mobile fragment with url override", func(t *testing.T) {
		p, comments, total, ads, pages, note, err := parseSavedPostHTML([]byte(mobileCommentsPage1), testPostURL, now, pat)
		if err != nil {
			t.Fatal(err)
		}
		if p.ID != "eft" || p.No != "2912795" || p.GalleryType != "M" || p.FinalURL != testPostURL {
			t.Fatalf("post = %+v", p)
		}
		if len(comments) != 3 || total != 6 || ads != 1 || pages != 1 {
			t.Fatalf("comments=%d total=%d ads=%d pages=%d", len(comments), total, ads, pages)
		}
		if !strings.Contains(note, "저장한 HTML에서 댓글 3건 수집") {
			t.Fatalf("note = %q", note)
		}
		if _, _, _, _, _, _, err := parseSavedPostHTML([]byte(mobileCommentsPage1), "", now, pat); err == nil || !strings.Contains(err.Error(), "게시글 주소") {
			t.Fatalf("missing URL err = %v", err)
		}
	})

	t.Run("full desktop page", func(t *testing.T) {
		saved := `<!doctype html><html><head>
<title>저장된 테스트 글 - 타르코프 마이너 갤러리</title>
<meta property="og:url" content="https://gall.dcinside.com/mgallery/board/view/?id=eft&no=2912795">
</head><body>
<input id="cpage" value="1"><input id="reple_totalCnt" value="2">
<ul class="all-comment-lst">
<li class="comment" id="comment_cnt_1" no="2001">
  <div class="ginfo-area"><span class="nick">작성자</span><a href="/gallog/carol"><span class="blockCommentId" data-info="carol"></span></a></div>
  <p class="txt">code=TESTCODE05AAAAAAaU</p><span class="date">2026.12.30 12:00</span>
</li>
<li class="comment" id="comment_cnt_2" no="2002">
  <div class="ginfo-area"><span class="nick">익명</span><span class="ip">(10.20)</span></div>
  <p class="txt">code=TESTCODE06AAAAAAaU</p><span class="date">2026.12.30 12:01</span>
</li>
</ul></body></html>`
		p, comments, total, ads, pages, _, err := parseSavedPostHTML([]byte(saved), "", now, pat)
		if err != nil {
			t.Fatal(err)
		}
		if p.ID != "eft" || p.No != "2912795" || p.Title != "저장된 테스트 글" || p.GalleryName != "타르코프 마이너 갤러리" {
			t.Fatalf("post = %+v", p)
		}
		if p.GalleryType != "M" {
			t.Fatalf("gallery type = %q, want M", p.GalleryType)
		}
		if len(comments) != 2 || total != 2 || ads != 0 || pages != 1 {
			t.Fatalf("comments=%d total=%d ads=%d pages=%d", len(comments), total, ads, pages)
		}
		if len(comments[0].Codes) != 1 || comments[0].Codes[0] != testCode(5) || comments[0].UserID != "carol" {
			t.Fatalf("comment0 = %+v", comments[0])
		}
		if comments[1].IP != "10.20" || len(comments[1].Codes) != 1 || comments[1].Codes[0] != testCode(6) {
			t.Fatalf("comment1 = %+v", comments[1])
		}
	})

	t.Run("saved comment json requires url", func(t *testing.T) {
		data := []byte(`{"total_cnt":1,"comments":[{"no":"3001","name":"jsonnick","user_id":"dave","reg_date":"2026-12-30 13:00:00","memo":"code=TESTCODE07AAAAAAaU"}]}`)
		if _, _, _, _, _, _, err := parseSavedPostHTML(data, "", now, pat); err == nil || !strings.Contains(err.Error(), "--url") {
			t.Fatalf("missing --url err = %v", err)
		}
		p, comments, total, _, pages, _, err := parseSavedPostHTML(data, testPostURL, now, pat)
		if err != nil {
			t.Fatal(err)
		}
		if p.ID != "eft" || p.No != "2912795" || len(comments) != 1 || total != 1 || pages != 1 || len(comments[0].Codes) != 1 {
			t.Fatalf("post=%+v comments=%+v total=%d pages=%d", p, comments, total, pages)
		}
	})

	t.Run("empty and unsupported files", func(t *testing.T) {
		if _, _, _, _, _, _, err := parseSavedPostHTML([]byte("  "), testPostURL, now, pat); err == nil {
			t.Fatal("empty file should fail")
		}
		if _, _, _, _, _, _, err := parseSavedPostHTML([]byte("<html><body>no comments</body></html>"), testPostURL, now, pat); err == nil || !strings.Contains(err.Error(), "댓글을 찾지 못했습니다") {
			t.Fatalf("no-comments err = %v", err)
		}
	})
}

func TestExecuteCollectSavedHTMLPipeline(t *testing.T) {
	base := t.TempDir()
	path := filepath.Join(base, "saved.html")
	if err := os.WriteFile(path, []byte(mobileCommentsPage1), 0o600); err != nil {
		t.Fatal(err)
	}
	var logs []string
	hooks := &collectHooks{
		Step:   func(int, int, string) {},
		Detail: func(_ int, line string) { logs = append(logs, line) },
	}
	opts := collectOpts{sortOrder: "D", noExport: true}
	res, err := executeCollectSavedHTML(base, path, testPostURL, opts, hooks)
	if err != nil {
		t.Fatalf("executeCollectSavedHTML error: %v", err)
	}
	if res.Analysis == nil || res.Analysis.Summary.TotalComments != 3 || res.Analysis.Summary.UniqueCodes != 3 {
		t.Fatalf("analysis = %+v", res.Analysis)
	}
	if res.FullPath != "" || res.DupPath != "" {
		t.Fatalf("no-export should not write workbooks: %q / %q", res.FullPath, res.DupPath)
	}
	snap, err := loadSnapshot(filepath.Join(base, "data", "snapshot.json"))
	if err != nil {
		t.Fatal(err)
	}
	if snap.Post.GalleryID != "eft" || snap.Post.PostNo != "2912795" || len(snap.Comments) != 3 {
		t.Fatalf("snapshot = %+v", snap.Post)
	}
	ledger, err := loadLedger(filepath.Join(base, "data", "ledger.json"))
	if err != nil {
		t.Fatal(err)
	}
	if len(ledger.Records) != 3 {
		t.Fatalf("ledger records = %d, want 3", len(ledger.Records))
	}

	// The CLI wrapper accepts --html with --url and produces the same result.
	base2 := t.TempDir()
	if err := os.MkdirAll(filepath.Join(base2, "data"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := cmdCollect(base2, []string{"--html", path, "--url", testPostURL, "--no-export"}); err != nil {
		t.Fatalf("cmdCollect --html error: %v", err)
	}
	snap2, err := loadSnapshot(filepath.Join(base2, "data", "snapshot.json"))
	if err != nil || len(snap2.Comments) != 3 {
		t.Fatalf("CLI snapshot = %+v, err=%v", snap2, err)
	}
	if err := cmdCollect(base2, []string{"--cookie", "a=1", "--cookie-file", "/tmp/nope"}); err == nil || !strings.Contains(err.Error(), "함께") {
		t.Fatalf("cookie flag conflict err = %v", err)
	}
	if err := cmdCollect(base2, []string{"--html", path, testPostURL}); err == nil {
		t.Fatal("--html with positional URL should fail")
	}
}

func TestSavedHTMLImportSkipsWipeDetection(t *testing.T) {
	base := t.TempDir()
	dirs := newAppDirs(base)
	if err := os.MkdirAll(dirs.Data, 0o755); err != nil {
		t.Fatal(err)
	}
	prev := &Snapshot{Post: testPost("eft", "2912795")}
	for i := 1; i <= 20; i++ {
		prev.Comments = append(prev.Comments, codeComment(fmt.Sprintf("%d", i), testCode(i), fmt.Sprintf("user%d", i), "nick"))
	}
	if err := saveSnapshot(dirs.snapshotPath(), prev); err != nil {
		t.Fatal(err)
	}
	if err := saveLedger(dirs.ledgerPath(), &Ledger{}); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(base, "partial.html")
	if err := os.WriteFile(path, []byte(mobileCommentsPage1), 0o600); err != nil {
		t.Fatal(err)
	}
	hooks := &collectHooks{Step: func(int, int, string) {}, Detail: func(int, string) {}}
	if _, err := executeCollectSavedHTML(base, path, testPostURL, collectOpts{sortOrder: "D", noExport: true}, hooks); err != nil {
		t.Fatal(err)
	}
	ledger, err := loadLedger(dirs.ledgerPath())
	if err != nil {
		t.Fatal(err)
	}
	if len(ledger.Sanctions) != 0 || len(ledger.Rounds) != 0 {
		t.Fatalf("partial saved HTML must not trigger wipe sanctions: sanctions=%d rounds=%d", len(ledger.Sanctions), len(ledger.Rounds))
	}
}

func newMultipartFieldsRequest(t *testing.T, target string, fields map[string]string, filename string, content []byte, apiHeader bool) *http.Request {
	t.Helper()
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	for k, v := range fields {
		if err := mw.WriteField(k, v); err != nil {
			t.Fatal(err)
		}
	}
	if content != nil {
		fw, err := mw.CreateFormFile("file", filename)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := fw.Write(content); err != nil {
			t.Fatal(err)
		}
	}
	if err := mw.Close(); err != nil {
		t.Fatal(err)
	}
	req, err := http.NewRequest(http.MethodPost, target, &buf)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", mw.FormDataContentType())
	if apiHeader {
		req.Header.Set("X-CodeLedger", "1")
	}
	return req
}

func TestGUIHandleCollectHTML(t *testing.T) {
	srv, ts, _, _ := setupTestGUIServer(t, false)
	fields := map[string]string{"url": testPostURL, "sort": "D", "no_export": "1"}

	// CSRF-style header is required.
	req := newMultipartFieldsRequest(t, ts.URL+"/api/collect/html", fields, "saved.html", []byte(mobileCommentsPage1), false)
	if status, _ := doReq(t, req); status != http.StatusForbidden {
		t.Fatalf("missing header status = %d, want 403", status)
	}
	// Missing file, invalid regex, oversized cookie are rejected synchronously.
	req = newMultipartFieldsRequest(t, ts.URL+"/api/collect/html", fields, "", nil, true)
	if status, _ := doReq(t, req); status != http.StatusBadRequest {
		t.Fatalf("missing file status = %d, want 400", status)
	}
	badFields := map[string]string{"url": testPostURL, "code_regex": "("}
	req = newMultipartFieldsRequest(t, ts.URL+"/api/collect/html", badFields, "saved.html", []byte(mobileCommentsPage1), true)
	if status, _ := doReq(t, req); status != http.StatusBadRequest {
		t.Fatalf("bad regex status = %d, want 400", status)
	}
	hugeFields := map[string]string{"url": testPostURL, "cookie": strings.Repeat("x", maxCookieInputSize+1)}
	req = newMultipartFieldsRequest(t, ts.URL+"/api/collect/html", hugeFields, "saved.html", []byte(mobileCommentsPage1), true)
	if status, _ := doReq(t, req); status != http.StatusBadRequest {
		t.Fatalf("oversized cookie status = %d, want 400", status)
	}

	// Valid upload starts a background job and persists the parsed snapshot.
	fields["cookie"] = "dcs_user=secret"
	req = newMultipartFieldsRequest(t, ts.URL+"/api/collect/html", fields, "saved.html", []byte(mobileCommentsPage1), true)
	status, body := doReq(t, req)
	if status != http.StatusAccepted {
		t.Fatalf("collect html status = %d: %s", status, body)
	}
	var startResp struct {
		Job struct {
			ID string `json:"id"`
		} `json:"job"`
	}
	if err := json.Unmarshal(body, &startResp); err != nil || startResp.Job.ID == "" {
		t.Fatalf("start response = %s (%v)", body, err)
	}
	deadline := time.Now().Add(5 * time.Second)
	var jobDone bool
	var jobErr, jobMessage string
	for time.Now().Before(deadline) {
		srv.mu.Lock()
		if srv.job != nil && srv.job.id == startResp.Job.ID {
			jobDone = !srv.job.running && srv.job.done
			jobErr = srv.job.errMsg
			jobMessage = srv.job.message
		}
		srv.mu.Unlock()
		if jobDone {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if !jobDone {
		t.Fatal("saved HTML collect job did not finish")
	}
	if jobErr != "" {
		t.Fatalf("saved HTML collect job error: %s", jobErr)
	}
	if !strings.Contains(jobMessage, "댓글 3건") {
		t.Fatalf("job message = %q", jobMessage)
	}
	snap, err := loadSnapshot(srv.dirs.snapshotPath())
	if err != nil {
		t.Fatal(err)
	}
	if snap.Post.PostNo != "2912795" || len(snap.Comments) != 3 {
		t.Fatalf("snapshot after GUI saved HTML import = %+v, comments=%d", snap.Post, len(snap.Comments))
	}
	// The cookie must never appear in the serialized job view or state.
	_, stateBody := doReq(t, newJSONRequest(t, http.MethodGet, ts.URL+"/api/state", nil, false))
	_, jobBody := doReq(t, newJSONRequest(t, http.MethodGet, ts.URL+"/api/job?id="+startResp.Job.ID, nil, false))
	if strings.Contains(string(stateBody), "dcs_user") || strings.Contains(string(jobBody), "dcs_user") {
		t.Fatal("cookie leaked into GUI response")
	}
}
