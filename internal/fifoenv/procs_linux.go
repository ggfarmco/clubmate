package fifoenv

import (
	"errors"
	"os"
	"strconv"
	"strings"
	"syscall"

	processes "clubmate/internal/proc"
)

func readers(dev, ino uint64) ([]proc, error) {
	dirs, err := os.ReadDir("/proc")
	if err != nil {
		return nil, err
	}
	var out []proc
	for _, d := range dirs {
		pid, err := strconv.Atoi(d.Name())
		if err != nil || pid == os.Getpid() {
			continue
		}
		// A non-dumpable process can have root-owned proc entries.
		status, err := os.ReadFile("/proc/" + d.Name() + "/status")
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return nil, err
		}
		_, uids, ok := strings.Cut(string(status), "\nUid:")
		if !ok {
			return nil, errLookup
		}
		line, _, _ := strings.Cut(uids, "\n")
		fields := strings.Fields(line)
		if len(fields) != 4 {
			return nil, errLookup
		}
		uid := strconv.Itoa(os.Geteuid())
		if fields[1] != uid && fields[3] != uid {
			continue
		}
		found, err := hasFIFO("/proc/"+d.Name()+"/task", ID{dev, ino})
		if err != nil {
			return nil, err
		}
		if found {
			p, err := describe(pid)
			if err != nil {
				return nil, err
			}
			out = append(out, p)
		}
	}
	return out, nil
}

// A thread may have unshared its descriptor table.
func hasFIFO(tasks string, id ID) (bool, error) {
	threads, err := os.ReadDir(tasks)
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	for _, thread := range threads {
		dir := tasks + "/" + thread.Name() + "/fd"
		fds, err := os.ReadDir(dir)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return false, err
		}
		for _, fd := range fds {
			var st syscall.Stat_t
			err := syscall.Stat(dir+"/"+fd.Name(), &st)
			if errors.Is(err, os.ErrNotExist) {
				continue
			}
			if err != nil {
				return false, err
			}
			if IDOf(st) != id {
				continue
			}
			return true, nil
		}
	}
	return false, nil
}

func parentOf(pid int) (int, string, error) {
	parent, err := processes.ParentPID(pid)
	if err != nil {
		return 0, "", err
	}
	name, err := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/comm")
	if err != nil || len(name) == 0 {
		return 0, "", errLookup
	}
	return parent, string(name[:len(name)-1]), nil
}
