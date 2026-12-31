// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0
// Required Notice: Copyright Techinshit (https://github.com/Techinshit)

package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"text/tabwriter"
	"time"
)

const backupKeepPerKind = 30

// backupFileInfo is one automatic or manual backup under data/backups/.
type backupFileInfo struct {
	Name    string
	Kind    string // "ledger" | "snapshot"
	Size    int64
	ModTime time.Time
}

func backupDirFor(targetPath string) string {
	return filepath.Join(filepath.Dir(targetPath), "backups")
}

func backupPrefixFor(targetPath string) string {
	base := filepath.Base(targetPath)
	return strings.TrimSuffix(base, filepath.Ext(base))
}

func createBackupFile(targetPath string, data []byte) (string, error) {
	dir := backupDirFor(targetPath)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	prefix := backupPrefixFor(targetPath)
	base := prefix + "-" + time.Now().Format("20060102-150405.000")
	var name, full string
	for n := 1; ; n++ {
		name = base + ".json"
		if n > 1 {
			name = fmt.Sprintf("%s-%d.json", base, n)
		}
		full = filepath.Join(dir, name)
		f, err := os.OpenFile(full, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
		if errors.Is(err, os.ErrExist) {
			continue
		}
		if err != nil {
			return "", err
		}
		if _, err := f.Write(data); err != nil {
			f.Close()
			os.Remove(full)
			return "", err
		}
		if err := f.Close(); err != nil {
			os.Remove(full)
			return "", err
		}
		break
	}
	pruneBackups(dir, prefix, backupKeepPerKind)
	return name, nil
}

// backupExistingFile copies an existing data file into data/backups/. A
// missing file is not an error and returns an empty backup name.
func backupExistingFile(path string) (string, error) {
	b, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	return createBackupFile(path, b)
}

// backupValue serializes v (formatted like the live data files) into
// data/backups/ without requiring the target file to exist yet.
func backupValue(targetPath string, v any) (string, error) {
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return "", err
	}
	b = append(b, '\n')
	return createBackupFile(targetPath, b)
}

func pruneBackups(dir, prefix string, keep int) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	var names []string
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		name := e.Name()
		if strings.HasPrefix(name, prefix+"-") && strings.HasSuffix(name, ".json") {
			names = append(names, name)
		}
	}
	if len(names) <= keep {
		return
	}
	sort.Strings(names)
	for _, name := range names[:len(names)-keep] {
		_ = os.Remove(filepath.Join(dir, name))
	}
}

func backupKind(name string) string {
	switch {
	case strings.HasPrefix(name, "ledger-") && strings.HasSuffix(name, ".json"):
		return "ledger"
	case strings.HasPrefix(name, "snapshot-") && strings.HasSuffix(name, ".json"):
		return "snapshot"
	}
	return ""
}

func validBackupName(name string) bool {
	return name != "" && name == filepath.Base(name) && !strings.ContainsAny(name, `/\`) && backupKind(name) != ""
}

func listBackupFiles(dataDir string) []backupFileInfo {
	dir := filepath.Join(dataDir, "backups")
	entries, err := os.ReadDir(dir)
	if err != nil {
		return []backupFileInfo{}
	}
	out := make([]backupFileInfo, 0, len(entries))
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		name := e.Name()
		kind := backupKind(name)
		if kind == "" {
			continue
		}
		info, ierr := e.Info()
		if ierr != nil {
			continue
		}
		out = append(out, backupFileInfo{Name: name, Kind: kind, Size: info.Size(), ModTime: info.ModTime()})
	}
	sort.SliceStable(out, func(i, j int) bool {
		if !out[i].ModTime.Equal(out[j].ModTime) {
			return out[i].ModTime.After(out[j].ModTime)
		}
		return out[i].Name > out[j].Name
	})
	return out
}

// backupCurrentData creates manual backups of the live ledger and snapshot.
// It returns the created backup names (empty for files that do not exist).
func backupCurrentData(dirs *appDirs) ([]string, error) {
	var created []string
	if name, err := backupExistingFile(dirs.ledgerPath()); err != nil {
		return created, fmt.Errorf("장부 백업 실패: %w", err)
	} else if name != "" {
		created = append(created, name)
	}
	if name, err := backupExistingFile(dirs.snapshotPath()); err != nil {
		return created, fmt.Errorf("스냅샷 백업 실패: %w", err)
	} else if name != "" {
		created = append(created, name)
	}
	if len(created) == 0 {
		return nil, errors.New("백업할 데이터 파일(data/ledger.json, data/snapshot.json)이 없습니다")
	}
	return created, nil
}

// restoreBackup restores one backup file. The current file is backed up first
// so that a restore can itself be reversed. It returns the restored kind.
func restoreBackup(dirs *appDirs, name string) (string, error) {
	if !validBackupName(name) {
		return "", errors.New("올바른 백업 파일 이름이 아닙니다")
	}
	path := filepath.Join(dirs.backupsDir(), name)
	if _, err := os.Stat(path); err != nil {
		return "", fmt.Errorf("백업 파일을 찾을 수 없습니다: %s", name)
	}
	switch backupKind(name) {
	case "ledger":
		restored, err := loadLedger(path)
		if err != nil {
			return "", fmt.Errorf("백업 장부를 읽지 못했습니다: %w", err)
		}
		if _, err := backupExistingFile(dirs.ledgerPath()); err != nil {
			return "", fmt.Errorf("현재 장부 백업 실패: %w", err)
		}
		restored.Version = 2
		if err := writeLedgerRaw(dirs.ledgerPath(), restored); err != nil {
			return "", err
		}
		return "ledger", nil
	case "snapshot":
		restored, err := loadSnapshot(path)
		if err != nil {
			return "", fmt.Errorf("백업 스냅샷을 읽지 못했습니다: %w", err)
		}
		if _, err := backupExistingFile(dirs.snapshotPath()); err != nil {
			return "", fmt.Errorf("현재 스냅샷 백업 실패: %w", err)
		}
		if err := writeJSONAtomic(dirs.snapshotPath(), restored); err != nil {
			return "", fmt.Errorf("스냅샷 복원 실패: %w", err)
		}
		return "snapshot", nil
	}
	return "", errors.New("알 수 없는 백업 종류입니다")
}

// ---------------------------------------------------------------------------
// CLI: codeledger backup <list|create|restore>
// ---------------------------------------------------------------------------

func printBackupUsage() {
	fmt.Println(`사용법: codeledger backup <하위명령>
  list                    data/backups 저장된 백업 목록 보기
  create                  현재 data/ledger.json·snapshot.json 수동 백업
  restore <백업파일명>    백업 파일로 복원 (복원 전 현재 파일도 자동 백업)

참고: 데이터를 저장하기 전마다 data/backups 폴더에 자동 백업이 만들어지며,
      같은 종류별로 최근 30개까지 보관합니다. 백업에는 개인정보(작성자 식별자,
      댓글 내용 등)가 들어 있으므로 외부에 공유하지 마세요.`)
}

func cmdBackup(base string, args []string) error {
	if len(args) == 0 || args[0] == "-h" || args[0] == "--help" || args[0] == "help" {
		printBackupUsage()
		return nil
	}
	dirs := newAppDirs(base)
	switch args[0] {
	case "list", "ls":
		if len(args) > 1 {
			return fmt.Errorf("알 수 없는 인자입니다: %s", args[1])
		}
		items := listBackupFiles(dirs.Data)
		if len(items) == 0 {
			fmt.Printf("저장된 백업이 없습니다: %s\n", dirs.backupsDir())
			return nil
		}
		w := tabwriter.NewWriter(os.Stdout, 0, 4, 2, ' ', 0)
		fmt.Fprintln(w, "파일명\t종류\t크기\t시각")
		for _, it := range items {
			kind := "장부"
			if it.Kind == "snapshot" {
				kind = "스냅샷"
			}
			fmt.Fprintf(w, "%s\t%s\t%d B\t%s\n", it.Name, kind, it.Size, it.ModTime.Format("2006-01-02 15:04:05"))
		}
		w.Flush()
		fmt.Printf("\n백업 폴더: %s\n", dirs.backupsDir())
		return nil
	case "create", "new":
		if len(args) > 1 {
			return fmt.Errorf("알 수 없는 인자입니다: %s", args[1])
		}
		created, err := backupCurrentData(dirs)
		if err != nil {
			return err
		}
		fmt.Printf("백업을 만들었습니다: %s\n", strings.Join(created, ", "))
		fmt.Printf("백업 폴더: %s\n", dirs.backupsDir())
		return nil
	case "restore", "load":
		if len(args) != 2 {
			return errors.New("복원할 백업 파일명을 하나 지정하세요 (예: codeledger backup restore ledger-20261231-120000.000.json)")
		}
		name := strings.TrimSpace(args[1])
		kind, err := restoreBackup(dirs, name)
		if err != nil {
			return err
		}
		label := "장부"
		if kind == "snapshot" {
			label = "스냅샷"
		}
		fmt.Printf("%s 백업을 복원했습니다: %s\n", label, name)
		fmt.Println("복원 직전의 현재 파일도 data/backups에 자동 백업되었습니다.")
		return nil
	default:
		return fmt.Errorf("알 수 없는 backup 하위 명령입니다: %s (도움말: codeledger backup --help)", args[0])
	}
}
