// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0
// Required Notice: Copyright Techinshit (https://github.com/Techinshit)

package main

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
)

const maxCookieInputSize = 256 << 10

// normalizeCookieHeader accepts either a raw Cookie header value
// ("a=1; b=2"), a line prefixed with "Cookie:", or a Netscape cookies.txt
// file. It returns a single-line Cookie header value. Cookies are never
// logged or written to disk by CodeLedger.
func normalizeCookieHeader(raw string) string {
	raw = strings.TrimSpace(strings.TrimPrefix(raw, "\ufeff"))
	if raw == "" {
		return ""
	}
	var parts []string
	seen := map[string]bool{}
	add := func(pair string) {
		pair = strings.TrimSpace(pair)
		if len(pair) >= 7 && strings.EqualFold(pair[:7], "cookie:") {
			pair = strings.TrimSpace(pair[7:])
		}
		if pair == "" {
			return
		}
		// Ignore attributes people sometimes paste from DevTools output.
		lower := strings.ToLower(pair)
		for _, attr := range []string{"path", "domain", "expires", "max-age", "samesite", "secure", "httponly"} {
			if lower == attr || strings.HasPrefix(lower, attr+"=") {
				return
			}
		}
		if !strings.Contains(pair, "=") {
			return
		}
		if seen[pair] {
			return
		}
		seen[pair] = true
		parts = append(parts, pair)
	}

	scanner := bufio.NewScanner(strings.NewReader(raw))
	scanner.Buffer(make([]byte, 0, 64*1024), maxCookieInputSize)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}
		if strings.HasPrefix(line, "#HttpOnly_") {
			line = strings.TrimPrefix(line, "#HttpOnly_")
		} else if strings.HasPrefix(line, "#") {
			continue
		}
		// Netscape cookies.txt rows are tab separated:
		// domain, include-subdomains, path, secure, expiry, name, value.
		if strings.Count(line, "\t") >= 6 {
			fields := strings.Split(line, "\t")
			if len(fields) >= 7 {
				name := strings.TrimSpace(fields[5])
				value := strings.TrimSpace(fields[6])
				if name != "" {
					add(name + "=" + value)
				}
			}
			continue
		}
		// A raw Cookie header may contain several ;-separated pairs.
		for _, pair := range strings.Split(line, ";") {
			add(pair)
		}
	}
	return strings.Join(parts, "; ")
}

// loadCookieFile reads a raw Cookie header or Netscape cookies.txt export.
func loadCookieFile(path string) (string, error) {
	path = strings.TrimSpace(path)
	if path == "" {
		return "", errors.New("쿠키 파일 경로가 비어 있습니다")
	}
	f, err := os.Open(path)
	if err != nil {
		return "", fmt.Errorf("쿠키 파일을 열지 못했습니다: %w", err)
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, maxCookieInputSize+1))
	if err != nil {
		return "", fmt.Errorf("쿠키 파일을 읽지 못했습니다: %w", err)
	}
	if len(b) > maxCookieInputSize {
		return "", fmt.Errorf("쿠키 파일이 너무 큽니다 (최대 %dKB)", maxCookieInputSize/1024)
	}
	cookie := normalizeCookieHeader(string(b))
	if cookie == "" {
		return "", errors.New("쿠키 파일에서 사용할 쿠키를 찾지 못했습니다")
	}
	return cookie, nil
}

func resolveCollectCookie(cookieValue, cookieFile string) (string, error) {
	cookieValue = strings.TrimSpace(cookieValue)
	cookieFile = strings.TrimSpace(cookieFile)
	if cookieValue != "" && cookieFile != "" {
		return "", errors.New("--cookie와 --cookie-file은 함께 사용할 수 없습니다")
	}
	if cookieFile != "" {
		return loadCookieFile(cookieFile)
	}
	if cookieValue == "" {
		cookieValue = strings.TrimSpace(os.Getenv("CODELEDGER_COOKIE"))
	}
	if len(cookieValue) > maxCookieInputSize {
		return "", fmt.Errorf("쿠키 값이 너무 큽니다 (최대 %dKB)", maxCookieInputSize/1024)
	}
	return normalizeCookieHeader(cookieValue), nil
}

// cookieHostAllowed limits user-provided cookies to DCInside hosts so a
// mistyped/malicious URL cannot receive the session cookie.
func cookieHostAllowed(host string) bool {
	host = strings.ToLower(strings.TrimSpace(host))
	host = strings.TrimSuffix(host, ".")
	return host == "dcinside.com" || strings.HasSuffix(host, ".dcinside.com")
}

func (f *httpFetcher) applyCookie(req *http.Request) {
	if f == nil || req == nil || req.URL == nil || f.cookieHeader == "" {
		return
	}
	if cookieHostAllowed(req.URL.Hostname()) {
		req.Header.Set("Cookie", f.cookieHeader)
	}
}
