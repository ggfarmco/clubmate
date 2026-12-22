package fifoenv

/*
#include <errno.h>
#include <libproc.h>
#include <stdint.h>
#include <stdlib.h>
#include <sys/proc_info.h>

enum { FIFO_NO = 0, FIFO_OPEN = 1, FIFO_FAILED = -1 };

static int no_files(void) { return errno == 0 || errno == ESRCH; }

static int fifo_open_in(int pid, uint32_t dev, uint64_t ino) {
	for (int spare = 64; spare <= 1 << 20; spare *= 8) {
		errno = 0;
		int need = proc_pidinfo(pid, PROC_PIDLISTFDS, 0, NULL, 0);
		if (need <= 0) return no_files() ? FIFO_NO : FIFO_FAILED;
		int size = need + spare * PROC_PIDLISTFD_SIZE;
		struct proc_fdinfo *fds = malloc(size);
		if (fds == NULL) return FIFO_FAILED;
		errno = 0;
		int got = proc_pidinfo(pid, PROC_PIDLISTFDS, 0, fds, size);
		if (got <= 0) {
			int none = no_files();
			free(fds);
			return none ? FIFO_NO : FIFO_FAILED;
		}
		if (got >= size) {
			free(fds);
			continue;
		}
		int state = FIFO_NO;
		for (int i = 0; i < got / PROC_PIDLISTFD_SIZE && state == FIFO_NO; i++) {
			if (fds[i].proc_fdtype != PROX_FDTYPE_VNODE) continue;
			struct vnode_fdinfo info;
			errno = 0;
			if (proc_pidfdinfo(pid, fds[i].proc_fd, PROC_PIDFDVNODEINFO, &info, sizeof(info)) < (int)sizeof(info)) {
				if (errno != EBADF && errno != ENOENT && errno != ESRCH && errno != EPERM) state = FIFO_FAILED;
				continue;
			}
			if (info.pvi.vi_stat.vst_dev == dev && info.pvi.vi_stat.vst_ino == ino) state = FIFO_OPEN;
		}
		free(fds);
		return state;
	}
	return FIFO_FAILED;
}

static int short_info(int pid, int *parent, char *name) {
	struct proc_bsdshortinfo info;
	if (proc_pidinfo(pid, PROC_PIDT_SHORTBSDINFO, 0, &info, sizeof(info)) < (int)sizeof(info)) return -1;
	*parent = info.pbsi_ppid;
	for (int i = 0; i < MAXCOMLEN; i++) name[i] = info.pbsi_comm[i];
	return 0;
}
*/
import "C"

import (
	"errors"
	"os"
	"slices"
	"unsafe"
)

const (
	maxDepth   = 256
	minPIDs    = 1024
	maxPIDs    = 1 << 20
	nameLength = 16
)

var errLookup = errors.New("the processes that read the file were not found out")

type proc struct {
	pid     int
	name    string
	parents []int
}

func readers(dev, ino uint64) ([]proc, error) {
	self := os.Getpid()
	pids, err := listPIDs(C.PROC_UID_ONLY, C.uint32_t(os.Geteuid()))
	if err != nil {
		return nil, err
	}
	var out []proc
	for _, pid := range pids {
		if pid <= 0 || pid == self {
			continue
		}
		switch C.fifo_open_in(C.int(pid), C.uint32_t(dev), C.uint64_t(ino)) {
		case C.FIFO_FAILED:
			return nil, errLookup
		case C.FIFO_OPEN:
			p, err := describe(pid)
			if err != nil {
				return nil, err
			}
			out = append(out, p)
		}
	}
	return out, nil
}

func listPIDs(kind, arg C.uint32_t) ([]int, error) {
	const width = int(unsafe.Sizeof(C.int(0)))
	for room := minPIDs; room <= maxPIDs; room *= 4 {
		buf := make([]C.int, room)
		got := int(C.proc_listpids(kind, arg, unsafe.Pointer(&buf[0]), C.int(room*width)))
		if got <= 0 {
			return nil, errLookup
		}
		if got >= room*width {
			continue
		}
		pids := make([]int, 0, got/width)
		for _, pid := range buf[:got/width] {
			pids = append(pids, int(pid))
		}
		return pids, nil
	}
	return nil, errLookup
}

func describe(pid int) (proc, error) {
	p := proc{pid: pid}
	for at := pid; at > 1; {
		parent, name, err := parentOf(at)
		if err != nil || len(p.parents) == maxDepth || slices.Contains(p.parents, parent) {
			return p, errLookup
		}
		if at == pid {
			p.name = name
		}
		p.parents = append(p.parents, parent)
		at = parent
	}
	return p, nil
}

func parentOf(pid int) (int, string, error) {
	var parent C.int
	var name [nameLength + 1]C.char
	if C.short_info(C.int(pid), &parent, &name[0]) != 0 {
		return 0, "", errLookup
	}
	return int(parent), C.GoString(&name[0]), nil
}
