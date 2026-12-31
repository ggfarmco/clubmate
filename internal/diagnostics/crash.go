package diagnostics

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"syscall"
	"time"

	"clubmate/internal/paths"
)

const (
	CrashPrefix        = "crashes/"
	AppPreviousLogName = "logs/app-previous.log"
	CrashWindow        = 24 * time.Hour
	CrashMax           = 5
	CrashFileMax       = 2 << 20
)

var (
	crashExts  = []string{".ips", ".crash", ".hang", ".spin", ".diag"}
	crashOwner = regexp.MustCompile(`(?im)"app_name"\s*:\s*"clubmate|"(bundleID|procPath)"\s*:\s*"[^"]*clubmate|^\s*(process|command|path):\s+\S*clubmate`)
)

func CrashDirs(home string) []string {
	if runtime.GOOS != "darwin" {
		return nil
	}
	var dirs []string
	for _, root := range []string{filepath.Join(home, "Library/Logs/DiagnosticReports"), "/Library/Logs/DiagnosticReports"} {
		dirs = append(dirs, root, filepath.Join(root, "Retired"))
	}
	return dirs
}

type crashFile struct {
	name string
	mod  time.Time
	data []byte
}

func CrashReports(dirs []string, now time.Time) []Entry {
	var found []crashFile
	for _, dir := range dirs {
		list, err := os.ReadDir(dir)
		if err != nil {
			continue
		}
		for _, e := range list {
			if !e.Type().IsRegular() || !crashCandidate(e.Name()) {
				continue
			}
			info, err := e.Info()
			if err != nil || now.Sub(info.ModTime()) > CrashWindow || info.Size() > CrashFileMax {
				continue
			}
			data, err := readNoFollow(filepath.Join(dir, e.Name()))
			if err != nil || !clubmateReport(e.Name(), data) {
				continue
			}
			found = append(found, crashFile{name: e.Name(), mod: info.ModTime(), data: data})
		}
	}
	slices.SortFunc(found, func(a, b crashFile) int { return b.mod.Compare(a.mod) })
	var entries []Entry
	seen := map[string]bool{}
	for _, f := range found {
		if len(entries) == CrashMax {
			break
		}
		if seen[f.name] {
			continue
		}
		seen[f.name] = true
		entries = append(entries, Entry{Name: CrashPrefix + f.name, Data: f.data})
	}
	return entries
}

func clubmateReport(name string, data []byte) bool {
	if !strings.HasPrefix(name, "JetsamEvent") {
		return crashOwner.Match(data)
	}
	_, body, _ := bytes.Cut(data, []byte("\n"))
	var event struct {
		Processes []jetsamProcess `json:"processes"`
	}
	if json.Unmarshal(body, &event) != nil {
		return false
	}
	return slices.ContainsFunc(event.Processes, func(p jetsamProcess) bool {
		return p.Reason != "" && strings.HasPrefix(strings.ToLower(p.Name), "clubmate")
	})
}

type jetsamProcess struct {
	Name   string `json:"name"`
	Reason string `json:"reason"`
}

func crashCandidate(name string) bool {
	if !slices.Contains(crashExts, filepath.Ext(name)) {
		return false
	}
	process := strings.TrimPrefix(name, "ExcUserFault_")
	if i := strings.IndexAny(process, "-_"); i > 0 {
		process = process[:i]
	}
	return !strings.HasSuffix(process, ".test") && process != "xctest"
}

func readNoFollow(path string) ([]byte, error) {
	f, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, errors.New("not a regular file")
	}
	return io.ReadAll(io.LimitReader(f, CrashFileMax))
}

func AppLogs(dirs paths.Dirs, current bool) ([]Entry, error) {
	sources := [][2]string{{AppPreviousLogName, dirs.AppPreviousLog()}}
	if current {
		sources = append(sources, [2]string{AppLogName, dirs.AppLog()})
	}
	var entries []Entry
	for _, src := range sources {
		data, err := LogTail(src[1], LogTailMax)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return nil, err
		}
		entries = append(entries, Entry{Name: src[0], Data: data})
	}
	return entries, nil
}
