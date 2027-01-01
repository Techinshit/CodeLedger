// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0
// Required Notice: Copyright Techinshit (https://github.com/Techinshit)

package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"text/tabwriter"
	"time"
)

// Version metadata. Release builds override appVersion/appCommit/appBuildDate
// with -ldflags "-X main.appVersion=... -X main.appCommit=... -X main.appBuildDate=...".
var (
	appVersion   = "1.7.0"
	appCommit    = "dev"
	appBuildDate = "unknown"
)

func versionString() string {
	v := "codeledger " + appVersion
	if appCommit != "" && appCommit != "dev" {
		v += " (commit " + appCommit
		if appBuildDate != "" && appBuildDate != "unknown" {
			v += ", built " + appBuildDate
		}
		v += ")"
	}
	return v
}

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "\n오류:", err)
		os.Exit(1)
	}
}

func run(args []string) error {
	dirFlag, rest, err := extractDirFlag(args)
	if err != nil {
		return err
	}
	if len(rest) == 0 || rest[0] == "help" || rest[0] == "-h" || rest[0] == "--help" {
		printUsage()
		return nil
	}
	cmd, cargs := rest[0], rest[1:]
	base, err := resolveBaseDir(dirFlag)
	if err != nil {
		return fmt.Errorf("기준 폴더를 확인하지 못했습니다: %w", err)
	}
	switch cmd {
	case "version", "--version", "-v":
		fmt.Println(versionString())
		return nil
	case "gui", "web", "ui":
		return cmdGUI(base, cargs)
	case "collect", "fetch", "sync", "run":
		return cmdCollect(base, cargs)
	case "export":
		return cmdExport(base, cargs)
	case "history":
		return cmdHistory(base, cargs)
	case "check":
		return cmdCheck(base, cargs)
	case "import":
		return cmdImport(base, cargs)
	case "backup", "backups":
		return cmdBackup(base, cargs)
	case "exclude", "excludes":
		return cmdExclude(base, cargs)
	case "sanction", "sanctions":
		return cmdSanction(base, cargs)
	default:
		return fmt.Errorf("알 수 없는 명령입니다: %s (도움말: codeledger help)", cmd)
	}
}

// extractDirFlag removes --dir/-dir from args so it can be placed anywhere.
func extractDirFlag(args []string) (dir string, rest []string, err error) {
	for i := 0; i < len(args); i++ {
		a := args[i]
		switch {
		case a == "--dir" || a == "-dir":
			if i+1 >= len(args) {
				return "", nil, errors.New("--dir 뒤에 폴더 경로가 필요합니다")
			}
			dir = args[i+1]
			i++
		case strings.HasPrefix(a, "--dir="):
			dir = a[len("--dir="):]
		case strings.HasPrefix(a, "-dir="):
			dir = a[len("-dir="):]
		default:
			rest = append(rest, a)
		}
	}
	return dir, rest, nil
}

// flagValue reads the value of a flag written either as "--name value" or
// "--name=value". It advances *i when the separate form is used.
func flagValue(arg, name string, args []string, i *int) (string, bool) {
	if arg == name {
		if *i+1 >= len(args) {
			return "", false
		}
		*i++
		return args[*i], true
	}
	if strings.HasPrefix(arg, name+"=") {
		return arg[len(name)+1:], true
	}
	return "", false
}

func sanitizeFileName(s string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return "post"
	}
	var b strings.Builder
	for _, r := range s {
		switch r {
		case '/', '\\', ':', '*', '?', '"', '<', '>', '|', ' ', '\t', '\n':
			b.WriteRune('_')
		default:
			b.WriteRune(r)
		}
	}
	return b.String()
}

// ---------------------------------------------------------------------------
// help
// ---------------------------------------------------------------------------

func printUsage() {
	fmt.Printf(`CodeLedger v%s - 디시인사이드 댓글·대댓글 공유 코드 중복 확인 도구

사용법:
  codeledger [--dir <폴더>] <명령> [옵션]

명령:
  gui [옵션]                    브라우저 기반 GUI 실행 (수집·분석·검색·내보내기)
      --port <N>                사용할 포트 (기본 8765, 사용 중이면 다음 빈 포트 자동 선택)
      --no-open                 브라우저를 자동으로 열지 않음
  collect <게시글 URL> [URL ...] [옵션]
                                댓글·대댓글을 수집하고 중복을 분석한 뒤 엑셀로 내보내기
                                (여러 URL을 주면 순서대로 차례대로 수집)
      --no-export               엑셀 내보내기 생략 (data 저장만)
      --code-regex <정규식>     코드 추출 정규식 직접 지정 (캡처 그룹 1을 사용)
      --sort <D|N|R>            댓글 정렬 (D=등록순 기본, N=최신순, R=답글순)
  export [옵션]                 저장된 최신 스냅샷으로 엑셀 다시 내보내기
      --duplicates              중복이력만 담은 엑셀 생성
      --out <파일|폴더>         출력 경로 지정
      --input <파일>            스냅샷 파일 경로 (기본: data/snapshot.json)
  history [옵션]                누적 장부의 중복 코드 이력 보기
      --all                     모든 코드 보기 (기본: 2회 이상 등장한 코드만)
      --limit <N>               출력 개수 제한 (기본 30)
  check <코드|코드URL> [...]    특정 코드의 과거 이력 조회
  import <엑셀파일> [...] [옵션]
                                이전에 내보낸 '전체기록' 엑셀을 장부(history)에 반영
      --preview, --dry-run      장부에 쓰지 않고 추가/건너뜀 미리보기만 출력
      --undo                    가장 최근 가져오기(import)를 되돌리기
  backup <list|create|restore>  자동/수동 백업 관리 (data/backups)
      list                      백업 목록 보기
      create                    현재 data/ledger.json·snapshot.json 수동 백업
      restore <백업파일명>      백업 파일로 복원 (복원 전 현재 파일도 자동 백업)
  exclude <list|add|remove>     오탐 제외(화이트리스트) 관리
      list                      오탐 제외 목록 보기
      add [--history] [--post <갤러리>/<글번호> --comment <댓글번호>]
          [--code <코드> | --identifier <식별자> | --sanction <대상>] [--memo <메모>]
                                과거 이력/제재 이력 오탐 제외 추가
      remove --id <ID> | [--history] [--post ... --comment ...]
             | [--code ... | --identifier ... | --sanction ...]
                                오탐 제외 해제
  sanction <하위명령> [옵션]     제재 이력(제재한 코드·식별자) 관리
      list                      제재 대상과 현재 재등장 여부 보기
      entries                   제재 기록을 1건씩 보기 (기록ID 포함)
      rounds                    자동 감지된 댓글 전체 삭제(제재) 회차 보기
      add [--code <코드>]... [--identifier <식별자>]... [--note <메모>]
                                제재 이력에 직접 추가 (기본: 위치 인자는 코드)
      update --id <기록ID> [--note <메모>]
                                제재 기록 1건의 메모 수정 (빈 값이면 메모 삭제)
      remove (--code <코드>|--identifier <식별자>|--round <회차ID>|--id <기록ID>)...
                                제재 이력에서 삭제
  version                       버전 출력
  help                          이 도움말

전역 옵션:
  --dir <폴더>                  기준 폴더 지정 (기본: 실행 파일이 있는 폴더)
                                환경변수 CODELEDGER_DIR 로도 지정 가능

저장 위치:
  <기준폴더>/data/ledger.json     누적 코드 장부 + 제재 이력 + 오탐 제외 + 가져오기 이력
  <기준폴더>/data/snapshot.json   마지막 수집 결과
  <기준폴더>/data/backups/        자동/수동 백업 (최근 30개씩 자동 보관)
  <기준폴더>/exports/*.xlsx       내보낸 엑셀 파일

참고:
  collect 할 때 이전 수집에서는 코드 댓글이 있었는데 이번 수집에서 대부분/전부
  사라졌다면 '댓글 전체 삭제'로 보고, 사라진 코드와 식별자를 제재 이력에 자동으로
  기록합니다. 이후 같은 코드·식별자가 다시 등장하면 '제재 이력 재등장'으로 표시됩니다.

예시:
  ./codeledger gui
  ./codeledger collect "https://gall.dcinside.com/mgallery/board/view/?id=eft&no=2912795"
  ./codeledger collect "URL1" "URL2"
  ./codeledger collect <URL> --cookie "name=value; ..."   (또는 --cookie-file cookies.txt / CODELEDGER_COOKIE)
  ./codeledger collect --html 저장한_페이지.html --url <게시글 URL>
  ./codeledger backup list
  ./codeledger import --preview 예전_전체기록.xlsx
  ./codeledger import --undo
  ./codeledger export --duplicates
  ./codeledger history
  ./codeledger history --all --limit 50
  ./codeledger check EXAMPLECODE12345678aU
  ./codeledger import 예전_전체기록.xlsx
  ./codeledger sanction list
  ./codeledger sanction add --code EXAMPLECODE12345678aU --note "1차 제재"
`, appVersion)
}

// ---------------------------------------------------------------------------
// collect
// ---------------------------------------------------------------------------

type collectOpts struct {
	noExport     bool
	codeRegex    string
	sortOrder    string
	CookieHeader string
}

// collectHooks receives progress notifications. Both callbacks are optional;
// the CLI prints them and the GUI stores them in the running job.
type collectHooks struct {
	Step      func(stage, total int, title string)
	Detail    func(stage int, line string)
	ItemStart func(index, total int, url string)
	ItemDone  func(index int, url string, res *collectResult, err error)
}

func (h *collectHooks) step(stage, total int, title string) {
	if h != nil && h.Step != nil {
		h.Step(stage, total, title)
	}
}

func (h *collectHooks) detail(stage int, format string, args ...any) {
	if h != nil && h.Detail != nil {
		h.Detail(stage, fmt.Sprintf(format, args...))
	}
}

func (h *collectHooks) itemStart(index, total int, url string) {
	if h != nil && h.ItemStart != nil {
		h.ItemStart(index, total, url)
	}
}

func (h *collectHooks) itemDone(index int, url string, res *collectResult, err error) {
	if h != nil && h.ItemDone != nil {
		h.ItemDone(index, url, res, err)
	}
}

type collectResult struct {
	Analysis    *Analysis
	Added       int
	Refreshed   int
	FullPath    string
	DupPath     string
	LedgerCount int
	Wipe        *WipeResult
}

func validateSortOrder(s string) (string, error) {
	s = strings.ToUpper(strings.TrimSpace(s))
	if s == "" {
		s = "D"
	}
	if s != "D" && s != "N" && s != "R" {
		return "", fmt.Errorf("--sort 값은 D, N, R 중 하나여야 합니다: %s", s)
	}
	return s, nil
}

func validateCollectOpts(opts collectOpts) (*codePattern, error) {
	if _, err := validateSortOrder(opts.sortOrder); err != nil {
		return nil, err
	}
	return newCodePattern(opts.codeRegex)
}

// executeCollect performs the whole collect → ledger update → analysis →
// Excel export pipeline. It is shared by the CLI (collect) and the GUI.
func executeCollect(base, rawURL string, opts collectOpts, hooks *collectHooks) (*collectResult, error) {
	rawURL = strings.TrimSpace(rawURL)
	if rawURL == "" {
		return nil, errors.New("게시글 URL을 입력하세요. 예: codeledger collect \"https://gall.dcinside.com/mgallery/board/view/?id=eft&no=2912795\"")
	}
	pat, err := validateCollectOpts(opts)
	if err != nil {
		return nil, err
	}
	hooks.step(1, 4, "게시글 페이지를 확인하는 중...")
	f := newHTTPFetcherWithCookie(opts.CookieHeader)
	p, err := f.getPostPage(rawURL)
	if err != nil {
		return nil, err
	}
	hooks.detail(1, "%s (%s / %s)", p.Title, p.ID, p.No)

	hooks.step(2, 4, "댓글·대댓글을 수집하는 중...")
	now := time.Now()
	comments, totalCnt, adCount, fetchedPages, fetchNote, err := f.fetchAllComments(p, opts.sortOrder, now, pat)
	if err != nil {
		return nil, err
	}
	hooks.detail(2, "댓글 %d건 수집 (광고성 댓글 %d건 제외, API 집계 %d건, %d페이지)", len(comments), adCount, totalCnt, fetchedPages)
	if fetchNote != "" {
		hooks.detail(2, "수집 진단: %s", fetchNote)
	}
	return finalizeCollect(base, p, comments, totalCnt, adCount, fetchedPages, fetchNote, now, opts, hooks, true)
}

// executeCollectSavedHTML reads a browser-saved gallery page (or saved mobile
// comment HTML/JSON) and runs the same ledger/analysis/export pipeline.
func executeCollectSavedHTML(base, htmlPath, fallbackURL string, opts collectOpts, hooks *collectHooks) (*collectResult, error) {
	return executeCollectSavedHTMLLoader(base, func() ([]byte, error) {
		path := strings.TrimSpace(htmlPath)
		if path == "" {
			return nil, errors.New("저장한 HTML 파일 경로를 입력하세요")
		}
		if fi, err := os.Stat(path); err == nil && fi.Size() > maxSavedHTMLBytes {
			return nil, fmt.Errorf("저장한 HTML 파일이 너무 큽니다 (최대 %dMB)", maxSavedHTMLBytes>>20)
		}
		b, err := os.ReadFile(path)
		if err != nil {
			return nil, fmt.Errorf("저장한 HTML 파일을 읽지 못했습니다: %w", err)
		}
		return b, nil
	}, filepath.Base(strings.TrimSpace(htmlPath)), fallbackURL, opts, hooks)
}

// executeCollectSavedHTMLData is executeCollectSavedHTML for bytes already
// uploaded through the GUI.
func executeCollectSavedHTMLData(base string, data []byte, filename, fallbackURL string, opts collectOpts, hooks *collectHooks) (*collectResult, error) {
	return executeCollectSavedHTMLLoader(base, func() ([]byte, error) {
		if len(data) == 0 {
			return nil, errors.New("저장한 HTML 파일이 비어 있습니다")
		}
		return data, nil
	}, filename, fallbackURL, opts, hooks)
}

func executeCollectSavedHTMLLoader(base string, load func() ([]byte, error), filename, fallbackURL string, opts collectOpts, hooks *collectHooks) (*collectResult, error) {
	pat, err := validateCollectOpts(opts)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(filename) == "" {
		filename = "saved.html"
	}
	hooks.step(1, 4, "저장한 HTML 파일을 읽는 중...")
	data, err := load()
	if err != nil {
		return nil, err
	}
	hooks.detail(1, "%s (%d KB)", filename, (len(data)+1023)/1024)

	hooks.step(2, 4, "저장한 HTML에서 게시글·댓글을 파싱하는 중...")
	now := time.Now()
	p, comments, totalCnt, adCount, fetchedPages, fetchNote, err := parseSavedPostHTML(data, fallbackURL, now, pat)
	if err != nil {
		return nil, err
	}
	hooks.detail(2, "%s (%s / %s) — 댓글 %d건 파싱 (광고 제외 %d건, %d페이지)", p.Title, p.ID, p.No, len(comments), adCount, fetchedPages)
	if fetchNote != "" {
		hooks.detail(2, "파싱 메모: %s", fetchNote)
	}
	// A saved HTML file may contain only some comment pages, so comparing it
	// with the previous full snapshot could wrongly trigger wipe detection.
	return finalizeCollect(base, p, comments, totalCnt, adCount, fetchedPages, fetchNote, now, opts, hooks, false)
}

// finalizeCollect updates the ledger and snapshot, analyzes the new snapshot
// and writes the Excel workbooks. It owns stages 3 and 4.
func finalizeCollect(base string, p *postPage, comments []Comment, totalCnt, adCount, fetchedPages int, fetchNote string, now time.Time, opts collectOpts, hooks *collectHooks, checkWipe bool) (*collectResult, error) {
	dirs := newAppDirs(base)
	snap := &Snapshot{
		Post: PostInfo{
			GalleryID:    p.ID,
			GalleryType:  p.GalleryType,
			GalleryName:  p.GalleryName,
			PostNo:       p.No,
			Title:        p.Title,
			URL:          p.FinalURL,
			CollectedAt:  now,
			TotalCnt:     totalCnt,
			AdCount:      adCount,
			FetchedPages: fetchedPages,
			FetchNote:    fetchNote,
		},
		Comments: comments,
	}

	hooks.step(3, 4, "중복 분석 및 장부 갱신 중...")
	// Previous snapshot (if any) is needed to notice that the post's comments
	// were wiped since the last collection. A missing or unreadable previous
	// snapshot is not an error: it only disables wipe detection this run.
	var prevSnap *Snapshot
	if checkWipe {
		prevSnap, _ = loadSnapshot(dirs.snapshotPath())
	}
	ledger, err := loadLedger(dirs.ledgerPath())
	if err != nil {
		return nil, err
	}
	added, refreshed := updateLedgerFromSnapshot(ledger, snap, now)
	var wipeRes *WipeResult
	if checkWipe {
		if info := detectWipe(prevSnap, snap); info != nil {
			wipeRes = applyWipeSanctions(ledger, info, now)
		}
	}
	if err := saveLedger(dirs.ledgerPath(), ledger); err != nil {
		return nil, err
	}
	if err := saveSnapshot(dirs.snapshotPath(), snap); err != nil {
		return nil, err
	}
	an := analyze(snap, ledger, time.Now())
	hooks.detail(3, "장부: 신규 %d건 / 기존 갱신 %d건 → 누적 %d건", added, refreshed, len(ledger.Records))
	if wipeRes != nil {
		hooks.detail(3, "댓글 전체 삭제 감지: 이전 코드 댓글 %d건 중 %d건 소멸 → 제재 이력에 코드 %d개 · 식별자 %d명 기록",
			wipeRes.Round.PrevLiveComments, wipeRes.Round.VanishedComments, wipeRes.CodeCount, wipeRes.IdentifierCount)
	}

	var fullPath, dupPath string
	if !opts.noExport {
		hooks.step(4, 4, "엑셀 파일을 만드는 중...")
		if err := os.MkdirAll(dirs.Exports, 0o755); err != nil {
			return nil, fmt.Errorf("exports 폴더를 만들지 못했습니다: %w", err)
		}
		ts := now.Format("20060102_150405")
		fullPath = filepath.Join(dirs.Exports, fmt.Sprintf("전체기록_%s_%s_%s.xlsx", sanitizeFileName(p.ID), sanitizeFileName(p.No), ts))
		dupPath = filepath.Join(dirs.Exports, fmt.Sprintf("중복이력_%s_%s_%s.xlsx", sanitizeFileName(p.ID), sanitizeFileName(p.No), ts))
		if err := buildFullWorkbook(an, fullPath); err != nil {
			return nil, err
		}
		if err := buildDuplicatesWorkbook(an, dupPath); err != nil {
			return nil, err
		}
		hooks.detail(4, "전체기록: %s", fullPath)
		hooks.detail(4, "중복이력: %s", dupPath)
	} else {
		hooks.step(4, 4, "엑셀 내보내기 생략")
	}

	return &collectResult{
		Analysis:    an,
		Added:       added,
		Refreshed:   refreshed,
		FullPath:    fullPath,
		DupPath:     dupPath,
		LedgerCount: len(ledger.Records),
		Wipe:        wipeRes,
	}, nil
}

const maxCollectURLs = 50

// collectQueueDelay is the pause between separate posts in a multi-URL queue.
var collectQueueDelay = 350 * time.Millisecond

// splitCollectURLs splits newline/whitespace/comma separated URL input and
// removes duplicates while preserving order.
func splitCollectURLs(inputs ...string) []string {
	seen := map[string]bool{}
	var out []string
	for _, in := range inputs {
		for _, tok := range strings.FieldsFunc(in, func(r rune) bool {
			switch r {
			case '\n', '\r', '\t', ' ', ',', ';':
				return true
			}
			return false
		}) {
			u := strings.TrimSpace(tok)
			if u == "" {
				continue
			}
			key := strings.ToLower(u)
			if seen[key] {
				continue
			}
			seen[key] = true
			out = append(out, u)
		}
	}
	return out
}

type collectQueueItem struct {
	URL    string
	Result *collectResult
	Err    error
}

// executeCollectQueue runs executeCollect sequentially for each URL, mapping
// the per-post 4 stages onto one combined progress total.
func executeCollectQueue(base string, urls []string, opts collectOpts, hooks *collectHooks) []collectQueueItem {
	total := len(urls)
	items := make([]collectQueueItem, 0, total)
	for i, rawURL := range urls {
		if i > 0 {
			politeSleep(collectQueueDelay)
		}
		hooks.itemStart(i+1, total, rawURL)
		prefix := ""
		if total > 1 {
			prefix = fmt.Sprintf("[%d/%d] ", i+1, total)
		}
		baseStage := i * 4
		sub := &collectHooks{}
		if hooks != nil {
			sub.Step = func(stage, _ int, title string) {
				hooks.step(baseStage+stage, total*4, prefix+title)
			}
			sub.Detail = func(stage int, line string) {
				if hooks.Detail != nil {
					hooks.Detail(baseStage+stage, line)
				}
			}
		}
		res, err := executeCollect(base, rawURL, opts, sub)
		items = append(items, collectQueueItem{URL: rawURL, Result: res, Err: err})
		hooks.itemDone(i+1, rawURL, res, err)
	}
	return items
}

func cmdCollect(base string, args []string) error {
	opts := collectOpts{sortOrder: "D"}
	var rawInputs []string
	var htmlPath, fallbackURL, cookieValue, cookieFile string
	for i := 0; i < len(args); i++ {
		a := args[i]
		switch {
		case a == "-h" || a == "--help":
			fmt.Println("사용법: codeledger collect <게시글 URL> [URL ...] [--no-export] [--code-regex <정규식>] [--sort D|N|R] [--cookie <값> | --cookie-file <파일>]")
			fmt.Println("       codeledger collect --html <저장한 HTML/JSON> [--url <게시글 URL>] [옵션]")
			fmt.Println("  --html <파일>         브라우저에서 저장한 게시글 HTML/댓글 응답 HTML/JSON으로 수집")
			fmt.Println("  --url <URL>           저장한 파일에 게시글 주소가 없을 때(댓글 조각 등) 게시글 URL 지정")
			fmt.Println("  --cookie <값>         브라우저 세션 쿠키 (예: \"name=value; ...\") — DCInside 호스트에만 전송")
			fmt.Println("  --cookie-file <파일>  Cookie 헤더 또는 Netscape cookies.txt 파일에서 쿠키 읽기")
			return nil
		case a == "--no-export":
			opts.noExport = true
		case a == "--code-regex" || strings.HasPrefix(a, "--code-regex="):
			v, ok := flagValue(a, "--code-regex", args, &i)
			if !ok {
				return errors.New("--code-regex 값이 필요합니다")
			}
			opts.codeRegex = v
		case a == "--sort" || strings.HasPrefix(a, "--sort="):
			v, ok := flagValue(a, "--sort", args, &i)
			if !ok {
				return errors.New("--sort 값이 필요합니다 (D, N, R)")
			}
			opts.sortOrder = strings.ToUpper(strings.TrimSpace(v))
		case a == "--html" || strings.HasPrefix(a, "--html="):
			v, ok := flagValue(a, "--html", args, &i)
			if !ok {
				return errors.New("--html 값이 필요합니다")
			}
			htmlPath = v
		case a == "--url" || strings.HasPrefix(a, "--url="):
			v, ok := flagValue(a, "--url", args, &i)
			if !ok {
				return errors.New("--url 값이 필요합니다")
			}
			fallbackURL = v
		case a == "--cookie" || strings.HasPrefix(a, "--cookie="):
			v, ok := flagValue(a, "--cookie", args, &i)
			if !ok {
				return errors.New("--cookie 값이 필요합니다")
			}
			cookieValue = v
		case a == "--cookie-file" || strings.HasPrefix(a, "--cookie-file="):
			v, ok := flagValue(a, "--cookie-file", args, &i)
			if !ok {
				return errors.New("--cookie-file 값이 필요합니다")
			}
			cookieFile = v
		case strings.HasPrefix(a, "-") && a != "-":
			return fmt.Errorf("알 수 없는 옵션입니다: %s (도움말: codeledger help)", a)
		default:
			rawInputs = append(rawInputs, a)
		}
	}
	cookieHeader, err := resolveCollectCookie(cookieValue, cookieFile)
	if err != nil {
		return err
	}
	opts.CookieHeader = cookieHeader
	if _, err := validateCollectOpts(opts); err != nil {
		return err
	}
	hooks := &collectHooks{
		Step:   func(stage, total int, title string) { fmt.Printf("[%d/%d] %s\n", stage, total, title) },
		Detail: func(stage int, line string) { fmt.Printf("      %s\n", line) },
	}
	dirs := newAppDirs(base)

	if htmlPath != "" {
		if len(rawInputs) > 0 {
			return errors.New("--html 사용 시 게시글 URL 인자 대신 --url 옵션을 사용하세요")
		}
		res, err := executeCollectSavedHTML(base, htmlPath, fallbackURL, opts, hooks)
		if err != nil {
			return err
		}
		printCollectReport(res, dirs)
		return nil
	}
	if fallbackURL != "" {
		return errors.New("--url 옵션은 --html과 함께 사용해야 합니다")
	}
	urls := splitCollectURLs(rawInputs...)
	if len(urls) == 0 {
		return errors.New("게시글 URL을 입력하세요. 예: codeledger collect \"https://gall.dcinside.com/mgallery/board/view/?id=eft&no=2912795\"")
	}
	if len(urls) > maxCollectURLs {
		return fmt.Errorf("한 번에 최대 %d개 URL까지만 수집할 수 있습니다 (입력 %d개)", maxCollectURLs, len(urls))
	}
	items := executeCollectQueue(base, urls, opts, hooks)
	failures := 0
	for i, it := range items {
		if len(items) > 1 {
			fmt.Printf("\n==================== [%d/%d] %s ====================\n", i+1, len(items), it.URL)
		}
		if it.Err != nil {
			failures++
			fmt.Printf("수집 실패: %v\n", it.Err)
			continue
		}
		printCollectReport(it.Result, dirs)
	}
	if failures > 0 {
		return fmt.Errorf("%d/%d개 게시글 수집에 실패했습니다", failures, len(items))
	}
	return nil
}

func printCollectReport(res *collectResult, dirs *appDirs) {
	an := res.Analysis
	s := an.Summary
	p := an.Post
	fmt.Println()
	fmt.Println("== 수집 결과 ==")
	fmt.Printf("게시글 : %s\n", p.Title)
	fmt.Printf("         %s\n", p.URL)
	fmt.Printf("댓글   : %d건 (일반 %d / 대댓글 %d / 삭제 %d / 코드없음 %d / 광고 제외 %d, %d페이지)\n",
		s.TotalComments, s.TopLevel, s.Replies, s.Deleted, s.NoCode, s.Ads, p.FetchedPages)
	if p.FetchNote != "" {
		fmt.Printf("진단   : %s\n", p.FetchNote)
	}
	fmt.Printf("코드   : %d개 추출 (고유 %d개)\n", s.CodeOccurrences, s.UniqueCodes)
	fmt.Printf("판정   : 정상 %d / 현재 중복 %d / 과거 이력 중복 %d / 현재+과거 %d / 복수 코드 %d\n",
		s.Normal, s.DupCurrent, s.DupHistory, s.DupBoth, s.JudgeMulti)
	fmt.Printf("식별자 : %d개 중 고유 코드 2개 이상 제출 %d개 (1인 1코드 위반 의심)\n",
		s.Identifiers, s.MultiSubmitIdentifiers)
	fmt.Printf("장부   : 신규 %d건 / 기존 갱신 %d건 → 누적 %d건 (고유 코드 %d개, 중복 코드 %d개)\n",
		res.Added, res.Refreshed, s.LedgerRecords, s.LedgerUniqueCodes, s.LedgerDuplicateCodes)
	if wipe := res.Wipe; wipe != nil {
		fmt.Printf("삭제 감지: 이전 코드 댓글 %d건 중 %d건 소멸 → 제재 이력에 코드 %d개 · 식별자 %d명 기록\n",
			wipe.Round.PrevLiveComments, wipe.Round.VanishedComments, wipe.CodeCount, wipe.IdentifierCount)
	}
	if s.SanctionTargets > 0 {
		fmt.Printf("제재   : 제재 이력 대상 %d개 (코드 %d · 식별자 %d) / 현재 재등장 댓글 %d건\n",
			s.SanctionTargets, s.SanctionCodeTargets, s.SanctionIDTargets, s.SanctionHitComments)
		if s.SanctionExcludedTargets > 0 {
			fmt.Printf("         오탐 제외 대상 %d개\n", s.SanctionExcludedTargets)
		}
	}
	if s.HistoryExcluded > 0 {
		fmt.Printf("제외   : 과거 이력 오탐 제외 댓글 %d건\n", s.HistoryExcluded)
	}

	if len(an.DuplicateCodes) > 0 {
		fmt.Printf("\n중복 코드 %d개:\n", len(an.DuplicateCodes))
		limit := len(an.DuplicateCodes)
		if limit > 15 {
			limit = 15
		}
		for _, d := range an.DuplicateCodes[:limit] {
			var parts []string
			if len(d.CurrentNos) > 0 {
				parts = append(parts, "현재 댓글 "+strings.Join(d.CurrentNos, ", "))
			}
			if d.PastCount > 0 {
				parts = append(parts, fmt.Sprintf("과거 이력 %d건", d.PastCount))
			}
			fmt.Printf("  - %s : %s\n", d.Code, strings.Join(parts, " / "))
		}
		if len(an.DuplicateCodes) > limit {
			fmt.Printf("  ... 외 %d개 (엑셀 '중복이력' 시트 참고)\n", len(an.DuplicateCodes)-limit)
		}
	} else {
		fmt.Println("\n중복 코드가 없습니다.")
	}

	var hits []SanctionSummary
	for _, st := range an.SanctionTargets {
		if st.Reappeared {
			hits = append(hits, st)
		}
	}
	if len(hits) > 0 {
		fmt.Printf("\n제재 이력 재등장 대상 %d개:\n", len(hits))
		for i, h := range hits {
			if i >= 10 {
				fmt.Printf("  ... 외 %d개 (엑셀 '제재이력' 시트 참고)\n", len(hits)-10)
				break
			}
			kind := "코드"
			if h.TargetKind == SanctionTargetIdentifier {
				kind = "식별자"
			}
			recent := "-"
			if !h.LastAt.IsZero() {
				recent = h.LastAt.Format("2006-01-02 15:04")
			}
			fmt.Printf("  - [%s] %s : 제재 %d회 · 최근 %s · 현재 댓글 %s\n",
				kind, h.Target, h.Count, recent, strings.Join(h.CurrentRefs, ", "))
		}
	}

	fmt.Println()
	if res.FullPath != "" {
		fmt.Println("내보내기:")
		fmt.Printf("  전체기록 : %s\n", res.FullPath)
		fmt.Printf("  중복이력 : %s\n", res.DupPath)
	}
	fmt.Printf("데이터   : %s\n", dirs.Data)
	fmt.Println("(data 폴더와 exports 폴더를 삭제하면 수집·분석·제재 이력이 모두 제거됩니다)")
}

// ---------------------------------------------------------------------------
// export
// ---------------------------------------------------------------------------

func cmdExport(base string, args []string) error {
	var dupOnly bool
	var outPath, inputPath string
	for i := 0; i < len(args); i++ {
		a := args[i]
		switch {
		case a == "-h" || a == "--help":
			fmt.Println("사용법: codeledger export [--duplicates] [--out <파일|폴더>] [--input <스냅샷 파일>]")
			return nil
		case a == "--duplicates" || a == "--dup" || a == "-d":
			dupOnly = true
		case a == "--out" || strings.HasPrefix(a, "--out="):
			v, ok := flagValue(a, "--out", args, &i)
			if !ok {
				return errors.New("--out 값이 필요합니다")
			}
			outPath = v
		case a == "--input" || strings.HasPrefix(a, "--input="):
			v, ok := flagValue(a, "--input", args, &i)
			if !ok {
				return errors.New("--input 값이 필요합니다")
			}
			inputPath = v
		case strings.HasPrefix(a, "-"):
			return fmt.Errorf("알 수 없는 옵션입니다: %s", a)
		default:
			return fmt.Errorf("불필요한 인자입니다: %s", a)
		}
	}

	res, err := executeExport(base, dupOnly, outPath, inputPath, time.Now())
	if err != nil {
		return err
	}
	an := res.Analysis
	if dupOnly {
		fmt.Printf("중복이력 엑셀 저장 완료: %s\n", res.Path)
		fmt.Printf("  중복 행 %d건 (현재 중복 %d / 과거 이력 중복 %d / 현재+과거 %d)\n",
			an.DuplicateRowCount(), an.Summary.DupCurrent, an.Summary.DupHistory, an.Summary.DupBoth)
	} else {
		fmt.Printf("전체기록 엑셀 저장 완료: %s\n", res.Path)
		fmt.Printf("  전체 댓글 %d건 / 중복 행 %d건 / 코드별 이력 %d건\n", len(an.Items), an.DuplicateRowCount(), len(an.CodeHistory))
	}
	return nil
}

type exportResult struct {
	Path     string
	Analysis *Analysis
	DupOnly  bool
}

// executeExport writes a full or duplicates-only workbook from a snapshot.
// It is shared by the CLI (export) and the GUI.
func executeExport(base string, dupOnly bool, outPath, inputPath string, now time.Time) (*exportResult, error) {
	dirs := newAppDirs(base)
	if inputPath == "" {
		inputPath = dirs.snapshotPath()
	}
	snap, err := loadSnapshot(inputPath)
	if err != nil {
		return nil, err
	}
	ledger, err := loadLedger(dirs.ledgerPath())
	if err != nil {
		return nil, err
	}
	an := analyze(snap, ledger, now)

	prefix := "전체기록"
	if dupOnly {
		prefix = "중복이력"
	}
	defaultName := fmt.Sprintf("%s_%s_%s_%s.xlsx", prefix, sanitizeFileName(snap.Post.GalleryID), sanitizeFileName(snap.Post.PostNo), now.Format("20060102_150405"))
	if outPath == "" {
		outPath = filepath.Join(dirs.Exports, defaultName)
	} else if fi, serr := os.Stat(outPath); serr == nil && fi.IsDir() {
		outPath = filepath.Join(outPath, defaultName)
	} else if strings.HasSuffix(outPath, "/") || strings.HasSuffix(outPath, string(os.PathSeparator)) {
		outPath = filepath.Join(outPath, defaultName)
	}
	if err := os.MkdirAll(filepath.Dir(outPath), 0o755); err != nil {
		return nil, fmt.Errorf("출력 폴더를 만들지 못했습니다: %w", err)
	}
	if dupOnly {
		if err := buildDuplicatesWorkbook(an, outPath); err != nil {
			return nil, err
		}
	} else {
		if err := buildFullWorkbook(an, outPath); err != nil {
			return nil, err
		}
	}
	return &exportResult{Path: outPath, Analysis: an, DupOnly: dupOnly}, nil
}

// ---------------------------------------------------------------------------
// history
// ---------------------------------------------------------------------------

func cmdHistory(base string, args []string) error {
	showAll := false
	limit := 30
	for i := 0; i < len(args); i++ {
		a := args[i]
		switch {
		case a == "-h" || a == "--help":
			fmt.Println("사용법: codeledger history [--all] [--limit <N>]")
			return nil
		case a == "--all":
			showAll = true
		case a == "--limit" || strings.HasPrefix(a, "--limit="):
			v, ok := flagValue(a, "--limit", args, &i)
			if !ok {
				return errors.New("--limit 값이 필요합니다")
			}
			n, err := strconv.Atoi(strings.TrimSpace(v))
			if err != nil || n <= 0 {
				return fmt.Errorf("--limit 값은 1 이상의 정수여야 합니다: %s", v)
			}
			limit = n
		default:
			return fmt.Errorf("알 수 없는 옵션 또는 인자입니다: %s", a)
		}
	}

	dirs := newAppDirs(base)
	ledger, err := loadLedger(dirs.ledgerPath())
	if err != nil {
		return err
	}
	fmt.Printf("장부 위치: %s\n", dirs.ledgerPath())
	if len(ledger.Records) == 0 {
		fmt.Println("누적된 기록이 없습니다. 먼저 `codeledger collect <게시글 URL>`을 실행하세요.")
		return nil
	}
	rows := buildCodeHistoryRows(ledger)
	identifiers := map[string]bool{}
	posts := map[string]bool{}
	dupCodes := 0
	for _, r := range ledger.Records {
		identifiers[r.AuthorKey] = true
		posts[r.GalleryID+"/"+r.PostNo] = true
	}
	for _, row := range rows {
		if row.Count > 1 {
			dupCodes++
		}
	}
	fmt.Printf("누적 기록 %d건 / 고유 코드 %d개 / 중복 코드(2회 이상) %d개 / 식별자 %d개 / 게시글 %d개\n\n",
		len(ledger.Records), len(rows), dupCodes, len(identifiers), len(posts))

	var filtered []CodeHistoryRow
	for _, row := range rows {
		if showAll || row.Count > 1 {
			filtered = append(filtered, row)
		}
	}
	if len(filtered) == 0 {
		fmt.Println("중복 이력이 있는 코드가 없습니다. (모든 코드를 보려면 --all)")
		return nil
	}

	w := tabwriter.NewWriter(os.Stdout, 0, 4, 2, ' ', 0)
	fmt.Fprintln(w, "코드\t횟수\t식별자\t최초수집\t마지막수집\t출처")
	for i, row := range filtered {
		if i >= limit {
			fmt.Fprintf(w, "...\t\t\t\t\t외 %d개 (--limit 로 조정)\n", len(filtered)-limit)
			break
		}
		fmt.Fprintf(w, "%s\t%d\t%d\t%s\t%s\t%s\n", row.Code, row.Count, row.UniqueAuthors,
			row.FirstSeen.Format("2006-01-02 15:04"), row.LastSeen.Format("2006-01-02 15:04"),
			summarizeEntries(row.Entries, 3))
	}
	w.Flush()
	return nil
}

func summarizeEntries(records []Record, max int) string {
	var parts []string
	for i, r := range records {
		if i >= max {
			parts = append(parts, fmt.Sprintf("외 %d건", len(records)-max))
			break
		}
		parts = append(parts, fmt.Sprintf("%s/%s#%s", dash(r.GalleryID), dash(r.PostNo), r.CommentNo))
	}
	return strings.Join(parts, ", ")
}

// ---------------------------------------------------------------------------
// check
// ---------------------------------------------------------------------------

func cmdCheck(base string, args []string) error {
	var inputs []string
	for _, a := range args {
		if a == "-h" || a == "--help" {
			fmt.Println("사용법: codeledger check <코드|코드URL> [코드 ...]")
			return nil
		}
		if strings.HasPrefix(a, "-") {
			return fmt.Errorf("알 수 없는 옵션입니다: %s", a)
		}
		inputs = append(inputs, a)
	}
	if len(inputs) == 0 {
		return errors.New("확인할 코드 또는 코드 URL을 입력하세요. 예: codeledger check EXAMPLECODE12345678aU")
	}
	dirs := newAppDirs(base)
	ledger, err := loadLedger(dirs.ledgerPath())
	if err != nil {
		return err
	}
	byKey := map[string]CodeHistoryRow{}
	for _, row := range buildCodeHistoryRows(ledger) {
		byKey[row.CodeKey] = row
	}
	for _, in := range inputs {
		code := extractCodeFromInput(in)
		if code == "" {
			continue
		}
		row, ok := byKey[codeKey(code)]
		if !ok {
			fmt.Printf("[%s] 장부에 이력이 없습니다.\n\n", code)
			continue
		}
		if row.Count > 1 {
			fmt.Printf("[%s] 중복 이력 있음 — 총 %d회 / 서로 다른 식별자 %d명\n", row.Code, row.Count, row.UniqueAuthors)
		} else {
			fmt.Printf("[%s] 이력 있음 — 1회 (중복 없음)\n", row.Code)
		}
		for _, r := range row.Entries {
			fmt.Printf("  - 작성 %s · %s/%s 댓글 %s · %s · 최초수집 %s · %d회 관측\n",
				dateOrDash(r.Date), dash(r.GalleryID), dash(r.PostNo), r.CommentNo,
				authorLabel(r.AuthorKind, r.AuthorDisplay, r.Nickname),
				r.FirstSeenAt.Format("2006-01-02 15:04"), r.SeenRuns)
			if r.PostURL != "" {
				fmt.Printf("    %s\n", r.PostURL)
			}
		}
		fmt.Println()
	}
	return nil
}

// ---------------------------------------------------------------------------
// import
// ---------------------------------------------------------------------------

func cmdImport(base string, args []string) error {
	var files []string
	preview, undo := false, false
	for _, a := range args {
		switch {
		case a == "-h" || a == "--help":
			fmt.Println("사용법: codeledger import <전체기록 엑셀 파일> [파일 ...] [--preview] [--undo]")
			fmt.Println("  --preview, --dry-run  장부에 저장하지 않고 추가/건너뜀 미리보기만 출력")
			fmt.Println("  --undo                가장 최근에 가져온 기록(import)을 되돌리기")
			return nil
		case a == "--preview" || a == "--dry-run":
			preview = true
		case a == "--undo":
			undo = true
		case strings.HasPrefix(a, "-"):
			return fmt.Errorf("알 수 없는 옵션입니다: %s", a)
		default:
			files = append(files, a)
		}
	}
	if undo && preview {
		return errors.New("--undo와 --preview는 함께 사용할 수 없습니다")
	}
	dirs := newAppDirs(base)
	ledger, err := loadLedger(dirs.ledgerPath())
	if err != nil {
		return err
	}
	now := time.Now()
	if undo {
		rec, uerr := undoLastImport(dirs, ledger, now)
		if uerr != nil {
			return uerr
		}
		fmt.Printf("가져오기 되돌리기 완료: %s에서 추가된 기록 %d건을 제거했습니다 (장부 총 %d건)\n",
			strings.Join(rec.Files, ", "), rec.Added, len(ledger.Records))
		return nil
	}
	if len(files) == 0 {
		return errors.New("가져올 엑셀 파일(.xlsx) 경로를 입력하세요")
	}
	if preview {
		clone := &Ledger{Records: append([]Record(nil), ledger.Records...)}
		totalAdded, totalSkipped, totalRows := 0, 0, 0
		for _, file := range files {
			before := len(clone.Records)
			added, skipped, rowsRead, ierr := importWorkbook(file, clone, now)
			if ierr != nil {
				return ierr
			}
			fmt.Printf("%s: %d행 읽음 (신규 %d건, 이미 있는 기록 %d건 건너뜀)\n", file, rowsRead, added, skipped)
			shown := 0
			for i := before; i < len(clone.Records) && shown < 5; i++ {
				r := clone.Records[i]
				fmt.Printf("  + %s · %s/%s 댓글 #%s · %s\n", r.Code, dash(r.GalleryID), dash(r.PostNo), r.CommentNo, authorLabel(r.AuthorKind, r.AuthorDisplay, r.Nickname))
				shown++
			}
			if added > shown {
				fmt.Printf("  ... 외 %d건\n", added-shown)
			}
			totalAdded += added
			totalSkipped += skipped
			totalRows += rowsRead
		}
		fmt.Printf("미리보기 완료: %d행 → 추가 예정 %d건, 건너뜀 %d건 (장부 변화 없음, 현재 %d건)\n",
			totalRows, totalAdded, totalSkipped, len(ledger.Records))
		return nil
	}
	rec, err := applyImportFiles(dirs, ledger, files, files, now)
	if err != nil {
		return err
	}
	if rec.Added == 0 {
		fmt.Printf("완료: %d행 읽음 → 신규 기록 없음, 기존/중복 기록 %d건 건너뜀 (장부 총 %d건)\n",
			rec.RowsRead, rec.Skipped, len(ledger.Records))
		return nil
	}
	fmt.Printf("완료: %d행 읽음 → 신규 기록 %d건 추가, 기존 기록 %d건 건너뜀 (장부 총 %d건)\n",
		rec.RowsRead, rec.Added, rec.Skipped, len(ledger.Records))
	if rec.BackupName != "" {
		fmt.Printf("가져오기 전 백업: data/backups/%s (되돌리기: codeledger import --undo)\n", rec.BackupName)
	}
	return nil
}

// ---------------------------------------------------------------------------
// sanction (제재 이력)
// ---------------------------------------------------------------------------

func printSanctionUsage() {
	fmt.Println(`사용법: codeledger sanction <하위명령> [옵션]
  list                         제재 대상과 현재 재등장 여부 보기
  entries                      제재 기록을 1건씩 보기 (기록ID 포함)
  rounds                       자동 감지된 삭제(제재) 회차 보기
  add [--code <코드>]... [--identifier <식별자>]... [--note <메모>]
                               제재 이력에 직접 추가 (위치 인자는 코드로 처리)
  update --id <기록ID> [--note <메모>]
                               제재 기록 1건의 메모 수정 (빈 값이면 메모 삭제)
  remove (--code <코드>|--identifier <식별자>|--round <회차ID>|--id <기록ID>)...
                               제재 이력에서 삭제

예시:
  codeledger sanction list
  codeledger sanction add --code EXAMPLECODE12345678aU --note "1차 제재"
  codeledger sanction add --identifier 6b7c5f0a1b2c --note "동일인 재등장"
  codeledger sanction entries
  codeledger sanction update --id s1a2b3c4d5-1 --note "2차 제재"
  codeledger sanction remove --round r1a2b3c4d5`)
}

func cmdSanction(base string, args []string) error {
	if len(args) == 0 || args[0] == "-h" || args[0] == "--help" || args[0] == "help" {
		printSanctionUsage()
		return nil
	}
	sub, rest := args[0], args[1:]
	switch sub {
	case "list", "ls":
		return cmdSanctionList(base, rest)
	case "entries":
		return cmdSanctionEntries(base, rest)
	case "rounds":
		return cmdSanctionRounds(base, rest)
	case "add":
		return cmdSanctionAdd(base, rest)
	case "update", "edit":
		return cmdSanctionUpdate(base, rest)
	case "remove", "rm", "delete":
		return cmdSanctionRemove(base, rest)
	default:
		return fmt.Errorf("알 수 없는 sanction 하위 명령입니다: %s (도움말: codeledger sanction --help)", sub)
	}
}

func fmtSeenTime(t time.Time) string {
	if t.IsZero() {
		return "-"
	}
	return t.Format("2006-01-02 15:04")
}

func cmdSanctionList(base string, args []string) error {
	for _, a := range args {
		if a == "-h" || a == "--help" {
			printSanctionUsage()
			return nil
		}
		return fmt.Errorf("알 수 없는 옵션 또는 인자입니다: %s", a)
	}
	dirs := newAppDirs(base)
	ledger, err := loadLedger(dirs.ledgerPath())
	if err != nil {
		return err
	}
	snap, _ := loadSnapshot(dirs.snapshotPath()) // nil when missing
	targets, _ := buildSanctionSummaries(ledger, snap)
	if len(targets) == 0 {
		fmt.Println("기록된 제재 이력이 없습니다. `codeledger sanction add ...` 또는 댓글 전체 삭제 감지로 기록됩니다.")
		return nil
	}
	reapp, codes, ids := 0, 0, 0
	for _, t := range targets {
		if t.Reappeared {
			reapp++
		}
		if t.TargetKind == SanctionTargetCode {
			codes++
		} else {
			ids++
		}
	}
	fmt.Printf("제재 이력 대상 %d개 (코드 %d · 식별자 %d) / 현재 스냅샷 재등장 %d개\n\n", len(targets), codes, ids, reapp)
	w := tabwriter.NewWriter(os.Stdout, 0, 4, 2, ' ', 0)
	fmt.Fprintln(w, "구분\t대상\t횟수\t최초 제재\t최근 제재\t재등장\t메모")
	for _, t := range targets {
		kind := "코드"
		if t.TargetKind == SanctionTargetIdentifier {
			kind = "식별자"
		}
		re := "-"
		if t.Reappeared {
			re = "O " + strings.Join(t.CurrentRefs, ", ")
		}
		fmt.Fprintf(w, "%s\t%s\t%d\t%s\t%s\t%s\t%s\n", kind, t.Target, t.Count, fmtSeenTime(t.FirstAt), fmtSeenTime(t.LastAt), re, dash(t.LastNote))
	}
	w.Flush()
	return nil
}

func cmdSanctionEntries(base string, args []string) error {
	for _, a := range args {
		if a == "-h" || a == "--help" {
			printSanctionUsage()
			return nil
		}
		return fmt.Errorf("알 수 없는 옵션 또는 인자입니다: %s", a)
	}
	dirs := newAppDirs(base)
	ledger, err := loadLedger(dirs.ledgerPath())
	if err != nil {
		return err
	}
	if len(ledger.Sanctions) == 0 {
		fmt.Println("기록된 제재 이력이 없습니다.")
		return nil
	}
	entries := append([]Sanction(nil), ledger.Sanctions...)
	sort.SliceStable(entries, func(i, j int) bool {
		return entries[i].CreatedAt.Before(entries[j].CreatedAt)
	})
	w := tabwriter.NewWriter(os.Stdout, 0, 4, 2, ' ', 0)
	fmt.Fprintln(w, "기록ID\t구분\t대상\t시각\t회차\t메모")
	for _, s := range entries {
		kind := "코드"
		if s.TargetKind == SanctionTargetIdentifier {
			kind = "식별자"
		}
		round := "-"
		if s.RoundID != "" {
			round = s.RoundID
		}
		fmt.Fprintf(w, "%s\t%s\t%s\t%s\t%s\t%s\n", s.ID, kind, s.Target, fmtSeenTime(s.CreatedAt), round, dash(s.Note))
	}
	w.Flush()
	return nil
}

func cmdSanctionUpdate(base string, args []string) error {
	var id, note string
	hasNote := false
	for i := 0; i < len(args); i++ {
		a := args[i]
		switch {
		case a == "-h" || a == "--help":
			printSanctionUsage()
			return nil
		case a == "--id" || strings.HasPrefix(a, "--id="):
			v, ok := flagValue(a, "--id", args, &i)
			if !ok || strings.TrimSpace(v) == "" {
				return errors.New("--id 값이 필요합니다")
			}
			id = v
		case a == "--note" || strings.HasPrefix(a, "--note="):
			v, ok := flagValue(a, "--note", args, &i)
			if !ok {
				return errors.New("--note 값이 필요합니다")
			}
			note = v
			hasNote = true
		default:
			return fmt.Errorf("알 수 없는 옵션 또는 인자입니다: %s", a)
		}
	}
	if strings.TrimSpace(id) == "" {
		return errors.New("수정할 제재 기록 ID(--id)를 입력하세요")
	}
	if !hasNote {
		return errors.New("새 메모(--note)를 입력하세요 (메모를 비우려면 --note \"\")")
	}
	dirs := newAppDirs(base)
	ledger, err := loadLedger(dirs.ledgerPath())
	if err != nil {
		return err
	}
	entry, ok := updateSanctionNote(ledger, id, note, time.Now())
	if !ok {
		fmt.Println("일치하는 제재 기록이 없습니다.")
		return nil
	}
	if err := saveLedger(dirs.ledgerPath(), ledger); err != nil {
		return err
	}
	if entry.Note == "" {
		fmt.Printf("제재 기록 %s의 메모를 비웠습니다 (장부 총 제재 기록 %d건)\n", entry.ID, len(ledger.Sanctions))
	} else {
		fmt.Printf("제재 기록 %s의 메모를 수정했습니다 (장부 총 제재 기록 %d건)\n", entry.ID, len(ledger.Sanctions))
	}
	return nil
}

func cmdSanctionRounds(base string, args []string) error {
	for _, a := range args {
		if a == "-h" || a == "--help" {
			printSanctionUsage()
			return nil
		}
		return fmt.Errorf("알 수 없는 옵션 또는 인자입니다: %s", a)
	}
	dirs := newAppDirs(base)
	ledger, err := loadLedger(dirs.ledgerPath())
	if err != nil {
		return err
	}
	if len(ledger.Rounds) == 0 {
		fmt.Println("자동 감지된 댓글 전체 삭제(제재) 회차가 없습니다.")
		return nil
	}
	counts := map[string]int{}
	for _, s := range ledger.Sanctions {
		counts[s.RoundID]++
	}
	w := tabwriter.NewWriter(os.Stdout, 0, 4, 2, ' ', 0)
	fmt.Fprintln(w, "회차ID\t감지 시각\t게시글\t코드 댓글(이전→이후)\t사라진 코드\t사라진 식별자\t제재 기록")
	for _, r := range ledger.Rounds {
		post := r.GalleryID + "/" + r.PostNo
		fmt.Fprintf(w, "%s\t%s\t%s\t%d→%d\t%d\t%d\t%d건\n", r.ID, fmtSeenTime(r.DetectedAt), post,
			r.PrevLiveComments, r.NewLiveComments, r.VanishedCodes, r.VanishedIDs, counts[r.ID])
	}
	w.Flush()
	return nil
}

func cmdSanctionAdd(base string, args []string) error {
	var codeText, idText, note string
	var pos []string
	for i := 0; i < len(args); i++ {
		a := args[i]
		switch {
		case a == "-h" || a == "--help":
			printSanctionUsage()
			return nil
		case a == "--code" || strings.HasPrefix(a, "--code="):
			v, ok := flagValue(a, "--code", args, &i)
			if !ok {
				return errors.New("--code 값이 필요합니다")
			}
			codeText += "\n" + v
		case a == "--identifier" || strings.HasPrefix(a, "--identifier="):
			v, ok := flagValue(a, "--identifier", args, &i)
			if !ok {
				return errors.New("--identifier 값이 필요합니다")
			}
			idText += "\n" + v
		case a == "--id" || strings.HasPrefix(a, "--id="):
			v, ok := flagValue(a, "--id", args, &i)
			if !ok {
				return errors.New("--id 값이 필요합니다")
			}
			idText += "\n" + v
		case a == "--note" || strings.HasPrefix(a, "--note="):
			v, ok := flagValue(a, "--note", args, &i)
			if !ok {
				return errors.New("--note 값이 필요합니다")
			}
			note = v
		case strings.HasPrefix(a, "-") && a != "-":
			return fmt.Errorf("알 수 없는 옵션입니다: %s", a)
		default:
			pos = append(pos, a)
		}
	}
	codeText += "\n" + strings.Join(pos, "\n")
	if strings.TrimSpace(codeText) == "" && strings.TrimSpace(idText) == "" {
		return errors.New("제재 이력에 추가할 코드(--code) 또는 식별자(--identifier)를 입력하세요")
	}
	dirs := newAppDirs(base)
	ledger, err := loadLedger(dirs.ledgerPath())
	if err != nil {
		return err
	}
	snap, _ := loadSnapshot(dirs.snapshotPath()) // nil when missing
	var targets []sanctionTarget
	targets = append(targets, codeTargetsFromText(codeText)...)
	idTargets, invalid := identifierTargetsFromText(ledger, snap, idText)
	targets = append(targets, idTargets...)
	if len(targets) == 0 {
		if invalid > 0 {
			return fmt.Errorf("추가할 대상을 찾지 못했습니다 (해석하지 못한 식별자 %d개)", invalid)
		}
		return errors.New("추가할 코드를 찾지 못했습니다")
	}
	added, skipped := addSanctionEntries(ledger, targets, "", sanitizeNote(note), "", time.Now())
	if added == 0 {
		fmt.Println("추가된 제재 기록이 없습니다. (중복 대상이거나 유효하지 않은 값)")
		return nil
	}
	if err := saveLedger(dirs.ledgerPath(), ledger); err != nil {
		return err
	}
	fmt.Printf("제재 이력에 %d건 추가했습니다 (건너뜀 %d건, 장부 총 제재 기록 %d건)\n", added, skipped, len(ledger.Sanctions))
	return nil
}

func cmdSanctionRemove(base string, args []string) error {
	dirs := newAppDirs(base)
	ledger, err := loadLedger(dirs.ledgerPath())
	if err != nil {
		return err
	}
	snap, _ := loadSnapshot(dirs.snapshotPath()) // nil when missing
	now := time.Now()
	removed := 0
	didRemove := func(v string) bool { return strings.TrimSpace(v) != "" }
	for i := 0; i < len(args); i++ {
		a := args[i]
		switch {
		case a == "-h" || a == "--help":
			printSanctionUsage()
			return nil
		case a == "--code" || strings.HasPrefix(a, "--code="):
			v, ok := flagValue(a, "--code", args, &i)
			if !ok {
				return errors.New("--code 값이 필요합니다")
			}
			for _, t := range codeTargetsFromText(v) {
				removed += deleteSanctions(ledger, "", "", t.Kind, t.Key, now)
			}
		case a == "--identifier" || strings.HasPrefix(a, "--identifier="):
			v, ok := flagValue(a, "--identifier", args, &i)
			if !ok {
				return errors.New("--identifier 값이 필요합니다")
			}
			targets, _ := identifierTargetsFromText(ledger, snap, v)
			for _, t := range targets {
				removed += deleteSanctions(ledger, "", "", t.Kind, t.Key, now)
			}
		case a == "--round" || strings.HasPrefix(a, "--round="):
			v, ok := flagValue(a, "--round", args, &i)
			if !ok || !didRemove(v) {
				return errors.New("--round 값이 필요합니다")
			}
			removed += deleteSanctions(ledger, "", v, "", "", now)
		case a == "--id" || strings.HasPrefix(a, "--id="):
			v, ok := flagValue(a, "--id", args, &i)
			if !ok || !didRemove(v) {
				return errors.New("--id 값이 필요합니다")
			}
			removed += deleteSanctions(ledger, v, "", "", "", now)
		default:
			return fmt.Errorf("알 수 없는 옵션 또는 인자입니다: %s", a)
		}
	}
	if removed == 0 {
		fmt.Println("일치하는 제재 이력이 없습니다.")
		return nil
	}
	if err := saveLedger(dirs.ledgerPath(), ledger); err != nil {
		return err
	}
	fmt.Printf("제재 이력 %d건을 삭제했습니다 (장부 총 제재 기록 %d건)\n", removed, len(ledger.Sanctions))
	return nil
}
