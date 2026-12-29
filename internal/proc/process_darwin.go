package proc

import (
	"fmt"
	"os"
	"time"

	"golang.org/x/sys/unix"
)

func StartTime(pid int) (time.Time, error) {
	k, err := unix.SysctlKinfoProc("kern.proc.pid", pid)
	if err != nil {
		return time.Time{}, err
	}
	if int(k.Proc.P_pid) != pid {
		return time.Time{}, unix.ESRCH
	}
	return startOf(k), nil
}

func ParentPID(pid int) (int, error) {
	k, err := unix.SysctlKinfoProc("kern.proc.pid", pid)
	if err != nil {
		return 0, err
	}
	if int(k.Proc.P_pid) != pid {
		return 0, unix.ESRCH
	}
	return int(k.Eproc.Ppid), nil
}

// Lookup gives one process, also one of another user. A setuid program has the uid that it runs with.
func Lookup(pid int) (Ancestor, error) {
	k, err := unix.SysctlKinfoProc("kern.proc.pid", pid)
	if err != nil {
		return Ancestor{}, err
	}
	if int(k.Proc.P_pid) != pid {
		return Ancestor{}, unix.ESRCH
	}
	path, _ := Executable(pid)
	return Ancestor{PID: pid, PPID: int(k.Eproc.Ppid), UID: int(k.Eproc.Ucred.Uid), Program: path, Start: startOf(k)}, nil
}

func startOf(k *unix.KinfoProc) time.Time {
	return time.Unix(int64(k.Proc.P_starttime.Sec), int64(k.Proc.P_starttime.Usec)*1000)
}

func ReadEnv(pid int) ([]string, error) {
	raw, err := unix.SysctlRaw("kern.procargs2", pid)
	if err != nil {
		return nil, fmt.Errorf("read procargs of %d: %w", pid, err)
	}
	_, env, err := ParseProcArgs(raw)
	return env, err
}

func ReadArgs(pid int) []string {
	raw, err := unix.SysctlRaw("kern.procargs2", pid)
	if err != nil {
		return []string{}
	}
	argv, _, err := splitArgv(raw)
	if err != nil || argv == nil {
		return []string{}
	}
	return argv
}

func List() ([]Process, error) {
	kprocs, err := unix.SysctlKinfoProcSlice("kern.proc.all")
	if err != nil {
		return nil, fmt.Errorf("list processes: %w", err)
	}
	uid := uint32(os.Getuid())
	procs := make([]Process, 0, len(kprocs))
	for i := range kprocs {
		k := &kprocs[i]
		if k.Eproc.Ucred.Uid != uid {
			continue
		}
		procs = append(procs, Process{
			PID:       int(k.Proc.P_pid),
			PPID:      int(k.Eproc.Ppid),
			PGID:      int(k.Eproc.Pgid),
			Comm:      commString(k.Proc.P_comm[:]),
			StartTime: startOf(k),
		})
	}
	return procs, nil
}

func commString(b []byte) string {
	for i, c := range b {
		if c == 0 {
			return string(b[:i])
		}
	}
	return string(b)
}

// Darwin identifies agents by ancestry and process group.
func AgentScope(int) (string, time.Time, error) { return "", time.Time{}, unix.ENOTSUP }

func signalTarget(t Target, sig unix.Signal) error {
	if !matches(t) {
		return unix.ESRCH
	}
	return unix.Kill(t.PID, sig)
}
