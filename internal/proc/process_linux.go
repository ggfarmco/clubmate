package proc

import (
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"golang.org/x/sys/unix"
)

// Linux exposes stat fields in USER_HZ (100 on amd64 and arm64).
const tick = time.Second / 100

var errStat = errors.New("invalid Linux process statistics")

func file(pid int, name string) string { return "/proc/" + strconv.Itoa(pid) + "/" + name }

var bootTime = sync.OnceValues(func() (time.Time, error) {
	b, err := os.ReadFile("/proc/stat")
	if err != nil {
		return time.Time{}, err
	}
	for line := range strings.SplitSeq(string(b), "\n") {
		if v, ok := strings.CutPrefix(line, "btime "); ok {
			sec, err := strconv.ParseInt(v, 10, 64)
			return time.Unix(sec, 0), err
		}
	}
	return time.Time{}, errStat
})

func inspect(pid int) (Process, []string, error) {
	b, err := os.ReadFile(file(pid, "stat"))
	if err != nil {
		return Process{}, nil, err
	}
	// comm may itself contain spaces, newlines and parentheses.
	line := string(b)
	prefix := strconv.Itoa(pid) + " ("
	end := strings.LastIndexByte(line, ')')
	if !strings.HasPrefix(line, prefix) || end < len(prefix) {
		return Process{}, nil, errStat
	}
	f := strings.Fields(line[end+1:])
	if len(f) < 22 || f[0] == "Z" || f[0] == "X" {
		return Process{}, nil, syscall.ESRCH
	}
	parent, e1 := strconv.Atoi(f[1])
	group, e2 := strconv.Atoi(f[2])
	start, e3 := strconv.ParseInt(f[19], 10, 64)
	if e1 != nil || e2 != nil || e3 != nil || start < 0 {
		return Process{}, nil, errStat
	}
	boot, err := bootTime()
	if err != nil {
		return Process{}, nil, err
	}
	return Process{PID: pid, PPID: parent, PGID: group, Comm: line[len(prefix):end], StartTime: boot.Add(time.Duration(start) * tick)}, f, nil
}

// Lookup gives one process, also one of another user. The path of a root process is hidden, so Program is then its name alone.
func Lookup(pid int) (Ancestor, error) {
	p, _, err := inspect(pid)
	if err != nil {
		return Ancestor{}, err
	}
	info, err := os.Stat(file(pid, ""))
	if err != nil {
		return Ancestor{}, err
	}
	path, ok := Executable(pid)
	if !ok {
		path = p.Comm
	}
	return Ancestor{PID: pid, PPID: p.PPID, UID: int(info.Sys().(*syscall.Stat_t).Uid), Program: path, Start: p.StartTime}, nil
}

func StartTime(pid int) (time.Time, error) { p, _, err := inspect(pid); return p.StartTime, err }
func ParentPID(pid int) (int, error)       { p, _, err := inspect(pid); return p.PPID, err }
func List() ([]Process, error) {
	dirs, err := os.ReadDir("/proc")
	if err != nil {
		return nil, err
	}
	var out []Process
	for _, d := range dirs {
		pid, err := strconv.Atoi(d.Name())
		if err != nil || !d.IsDir() {
			continue
		}
		info, err := d.Info()
		if err != nil || int(info.Sys().(*syscall.Stat_t).Uid) != os.Getuid() {
			continue
		}
		if p, _, err := inspect(pid); err == nil {
			out = append(out, p)
		}
	}
	return out, nil
}

func vector(pid int, name string) ([]string, error) {
	b, err := os.ReadFile(file(pid, name))
	if err != nil {
		return nil, err
	}
	if len(b) == 0 {
		return []string{}, nil
	}
	return strings.Split(strings.TrimSuffix(string(b), "\x00"), "\x00"), nil
}

func ReadEnv(pid int) ([]string, error) { return vector(pid, "environ") }
func ReadArgs(pid int) []string         { v, _ := vector(pid, "cmdline"); return v }
func taskUsage(pid int) (uint64, uint64, bool) {
	_, f, err := inspect(pid)
	if err != nil {
		return 0, 0, false
	}
	user, a := strconv.ParseUint(f[11], 10, 64)
	system, b := strconv.ParseUint(f[12], 10, 64)
	rss, c := strconv.ParseUint(f[21], 10, 64)
	return rss * uint64(os.Getpagesize()), (user + system) * uint64(tick), a == nil && b == nil && c == nil
}

func Cwd(pid int) (string, bool)          { s, e := os.Readlink(file(pid, "cwd")); return s, e == nil }
func Executable(pid int) (string, bool)   { s, e := os.Readlink(file(pid, "exe")); return s, e == nil }
func BundleOf(string) string              { return "" }
func BundleProgram(string) (string, bool) { return "", false }

type HostTicks struct{ Busy, Total uint64 }

func HostCPUTicks() (HostTicks, error) {
	b, err := os.ReadFile("/proc/stat")
	if err != nil {
		return HostTicks{}, err
	}
	var user, nice, system, idle, wait, irq, soft, steal uint64
	if _, err = fmt.Sscanf(string(b), "cpu %d %d %d %d %d %d %d %d", &user, &nice, &system, &idle, &wait, &irq, &soft, &steal); err != nil {
		return HostTicks{}, err
	}
	busy := user + nice + system + irq + soft + steal
	return HostTicks{busy, busy + idle + wait}, nil
}

func HostMemFree() (uint64, error) {
	b, err := os.ReadFile("/proc/meminfo")
	if err != nil {
		return 0, err
	}
	for line := range strings.SplitSeq(string(b), "\n") {
		var kb uint64
		if _, err := fmt.Sscanf(line, "MemAvailable: %d kB", &kb); err == nil {
			return kb * 1024, nil
		}
	}
	return 0, errStat
}

// Pin the task before checking start time. A recycled PID cannot redirect the signal.
func signalTarget(t Target, sig unix.Signal) error {
	fd, err := unix.PidfdOpen(t.PID, 0)
	if err != nil {
		return err
	}
	defer unix.Close(fd)
	if !matches(t) {
		return unix.ESRCH
	}
	return unix.PidfdSendSignal(fd, sig, nil, 0)
}
