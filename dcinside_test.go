// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0
// Required Notice: Copyright Techinshit (https://github.com/Techinshit)

package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func disableFetchDelays(t *testing.T) {
	t.Helper()
	oldURL, oldMobile, oldMobileBase, oldPage, oldRetry := commentAPIURL, mobileCommentAPIURL, mobileBaseURL, commentPageDelay, retryBaseDelay
	commentPageDelay = 0
	retryBaseDelay = 0
	t.Cleanup(func() {
		commentAPIURL, mobileCommentAPIURL, mobileBaseURL, commentPageDelay, retryBaseDelay = oldURL, oldMobile, oldMobileBase, oldPage, oldRetry
	})
}

func TestFetchAllCommentsPaginationAdsAndDiagnostics(t *testing.T) {
	disableFetchDelays(t)
	var calls int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&calls, 1)
		if r.Method != http.MethodPost {
			t.Errorf("comment API method = %s, want POST", r.Method)
		}
		_ = r.ParseForm()
		page := r.FormValue("comment_page")
		w.Header().Set("Content-Type", "application/json")
		switch page {
		case "1":
			fmt.Fprint(w, `{"total_cnt":5,"pagination":"<a onclick=\"viewComments(2)\">2</a>","comments":[
				{"no":"1","name":"ad","nicktype":"COMMENT_BOY","memo":"광고"},
				{"no":"2","name":"n1","user_id":"u1","nicktype":"N","reg_date":"2026-12-30 11:00:00","memo":"code=`+testCode(1)+`"},
				{"no":"3","name":"n2","ip":"123.45","nicktype":"N","reg_date":"2026-12-30 11:01:00","memo":"code=`+testCode(2)+`"}
			]}`)
		case "2":
			fmt.Fprint(w, `{"total_cnt":5,"pagination":"<a onclick=\"viewComments(2)\">2</a>","comments":[
				{"no":"2","name":"n1","user_id":"u1","nicktype":"N","reg_date":"2026-12-30 11:00:00","memo":"code=`+testCode(1)+`"},
				{"no":"4","name":"n3","user_id":"u3","nicktype":"N","reg_date":"2026-12-30 11:02:00","memo":"code=`+testCode(3)+`"}
			]}`)
		default:
			t.Errorf("unexpected page %q", page)
			fmt.Fprint(w, `{"total_cnt":5,"comments":[]}`)
		}
	}))
	defer srv.Close()
	commentAPIURL = srv.URL + "/comment"

	f := newHTTPFetcher()
	p := &postPage{InputURL: "https://gall.dcinside.com/mgallery/board/view/?id=eft&no=1", FinalURL: srv.URL, ID: "eft", No: "1", ESNO: "e", CVT: "c", GalleryType: "M"}
	pat, err := newCodePattern("")
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 12, 30, 12, 0, 0, 0, time.UTC)
	comments, totalCnt, adCount, pages, note, err := f.fetchAllComments(p, "D", now, pat)
	if err != nil {
		t.Fatalf("fetchAllComments error: %v", err)
	}
	if len(comments) != 3 || totalCnt != 5 || adCount != 1 || pages != 2 {
		t.Fatalf("got comments=%d total=%d ads=%d pages=%d; want 3/5/1/2", len(comments), totalCnt, adCount, pages)
	}
	seen := map[string]bool{}
	for _, c := range comments {
		seen[c.No] = true
	}
	for _, no := range []string{"2", "3", "4"} {
		if !seen[no] {
			t.Fatalf("comment #%s missing: %+v", no, comments)
		}
	}
	if !strings.Contains(note, "차이 +1건") {
		t.Fatalf("diagnostic note = %q, want difference +1", note)
	}
	if got := atomic.LoadInt32(&calls); got != 2 {
		t.Fatalf("API calls = %d, want 2", got)
	}
}

func TestFetchAllCommentsRetriesThenSucceeds(t *testing.T) {
	disableFetchDelays(t)
	var calls int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := atomic.AddInt32(&calls, 1)
		if n < 3 {
			http.Error(w, "temporary upstream error", http.StatusBadGateway)
			return
		}
		fmt.Fprint(w, `{"total_cnt":1,"comments":[{"no":"10","name":"nick","user_id":"uid","reg_date":"2026-12-30 11:00:00","memo":"code=`+testCode(7)+`"}]}`)
	}))
	defer srv.Close()
	commentAPIURL = srv.URL + "/comment"

	f := newHTTPFetcher()
	p := &postPage{FinalURL: srv.URL, ID: "eft", No: "1"}
	pat, _ := newCodePattern("")
	comments, totalCnt, _, pages, note, err := f.fetchAllComments(p, "D", time.Now(), pat)
	if err != nil {
		t.Fatalf("expected retry to succeed, got %v", err)
	}
	if len(comments) != 1 || totalCnt != 1 || pages != 1 || len(comments[0].Codes) != 1 || note != "" {
		t.Fatalf("unexpected result: comments=%+v total=%d pages=%d note=%q", comments, totalCnt, pages, note)
	}
	if got := atomic.LoadInt32(&calls); got != 3 {
		t.Fatalf("calls = %d, want 3", got)
	}
}

func TestFetchAllCommentsFriendlyErrors(t *testing.T) {
	disableFetchDelays(t)
	cases := []struct {
		name, body, want string
	}{
		{"cloudflare", "<html>Just a moment...</html>", "Cloudflare"},
		{"token", "정상적인 접근이 아닙니다", "접근을 거부"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/mobile" {
					http.Error(w, "mobile unavailable", http.StatusServiceUnavailable)
					return
				}
				fmt.Fprint(w, tc.body)
			}))
			defer srv.Close()
			commentAPIURL = srv.URL + "/comment"
			mobileCommentAPIURL = srv.URL + "/mobile"
			f := newHTTPFetcher()
			p := &postPage{FinalURL: srv.URL, ID: "eft", No: "1"}
			pat, _ := newCodePattern("")
			_, _, _, pages, _, err := f.fetchAllComments(p, "D", time.Now(), pat)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("error = %v, want containing %q", err, tc.want)
			}
			if pages != 0 {
				t.Fatalf("pages = %d, want 0 on failure", pages)
			}
			if tc.name == "cloudflare" && !errors.Is(err, errChallenge) {
				t.Fatalf("error should wrap errChallenge: %v", err)
			}
		})
	}
}

func TestFetchDiagnosticsAndMaxPage(t *testing.T) {
	if got := fetchDiagnostics(3, 3, 0, 1, false); got != "" {
		t.Fatalf("matching counts should produce no note, got %q", got)
	}
	note := fetchDiagnostics(10, 4, 2, 2, true)
	for _, want := range []string{"total_cnt", "차이 +4건", "2페이지", "조기 종료"} {
		if !strings.Contains(note, want) {
			t.Fatalf("note = %q, want %q", note, want)
		}
	}
	if n := maxPaginationPage(`<a onclick="viewComments(4)">4</a> viewComments(2)`); n != 4 {
		t.Fatalf("maxPaginationPage = %d, want 4", n)
	}
	if !looksLikeChallenge([]byte(`<script src="/cdn-cgi/challenge-platform/h/g/x.js"></script>`)) {
		t.Fatal("expected challenge page detection")
	}
}

func TestSplitCollectURLs(t *testing.T) {
	got := splitCollectURLs("https://a/1\nhttps://b/2, https://a/1; https://c/3\t", "https://d/4")
	want := []string{"https://a/1", "https://b/2", "https://c/3", "https://d/4"}
	if len(got) != len(want) {
		t.Fatalf("urls = %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("urls[%d] = %q, want %q", i, got[i], want[i])
		}
	}
	if empty := splitCollectURLs(" ,\n\t"); len(empty) != 0 {
		t.Fatalf("expected no urls, got %v", empty)
	}
}

func TestFlexStringAndCommentResponseJSON(t *testing.T) {
	raw := `{"total_cnt":"7","pagination":"viewComments(3)","comments":[{"no":123,"parent":0,"depth":"1","c_no":123,"memo":"hi"}]}`
	var cr commentResponse
	if err := json.Unmarshal([]byte(raw), &cr); err != nil {
		t.Fatal(err)
	}
	if int(cr.TotalCnt) != 7 || len(cr.Comments) != 1 || string(cr.Comments[0].No) != "123" || int(cr.Comments[0].CNo) != 123 {
		t.Fatalf("decoded response = %+v", cr)
	}
}
