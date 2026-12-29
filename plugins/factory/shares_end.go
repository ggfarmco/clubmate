package main

import (
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"regexp"
	"runtime"
	"strings"
	"syscall"
	"time"

	"clubmate/pkg/pluginsdk"
)

const machineTimeout = 3 * time.Second

var (
	errNoMachine = errors.New("this computer has no id")

	machineID = regexp.MustCompile(`"IOPlatformUUID" = "([0-9A-Fa-f-]{8,})"`)
)

// endShares makes each board of a team server a board of this Mac. The record of the share goes last, so a stop in the middle repeats the whole step.
func (s *store) endShares(ctx context.Context, ws string, st *workspaceState) error {
	prefix := "share/" + ws + "/"
	keys, err := s.h.StorageList(ctx, prefix)
	if err != nil || len(keys) == 0 {
		return err
	}
	machine, err := s.machine(ctx)
	if err != nil && !errors.Is(err, errNoMachine) {
		return fmt.Errorf("read the id of this computer: %w", err)
	}
	for _, key := range keys {
		var sh oldShare
		if ok, err := s.h.StorageGet(ctx, key, &sh); err != nil || !ok {
			return errors.Join(fmt.Errorf("read %s", key), err)
		}
		board := strings.TrimPrefix(key, prefix)
		if b, ok := st.boards[board]; ok && !sh.ranHere(machine, pluginsdk.StateDir(), board) {
			if err := s.restBoard(ctx, ws, st, b); err != nil {
				return err
			}
		}
		if err := s.h.StorageDelete(ctx, key); err != nil {
			return err
		}
	}
	return nil
}

func (s *store) restBoard(ctx context.Context, ws string, st *workspaceState, b Board) error {
	b.switchOff()
	if err := s.h.StorageSet(ctx, boardKey(ws, b.ID), b); err != nil {
		return err
	}
	st.boards[b.ID] = b
	on := func(card string) bool { return liveBoard(st.cards[card].Board) == b.ID }
	var requests []Request
	for _, r := range st.requests {
		requests = append(requests, r)
	}
	for id, c := range st.cards {
		if !on(id) {
			continue
		}
		own, _ := st.board(c.Board)
		for _, r := range c.rest(own, requests) {
			if err := s.h.StorageSet(ctx, reqKey(ws, r.ID), r); err != nil {
				return err
			}
			st.keepRequest(r)
		}
		if err := s.h.StorageSet(ctx, cardKey(ws, id), storedCard{Card: c, Log: st.logs[id], Council: c.council, Ballot: c.ballot, Acts: c.acts}); err != nil {
			return err
		}
		st.cards[id] = c
	}
	for card := range st.claims {
		if on(card) {
			if err := s.h.StorageDelete(ctx, claimKey(ws, card)); err != nil {
				return err
			}
			delete(st.claims, card)
		}
	}
	for id, w := range st.wakes {
		if on(w.Card) {
			if err := s.h.StorageDelete(ctx, wakeKey(ws, w.Card, id)); err != nil {
				return err
			}
			delete(st.wakes, id)
		}
	}
	for run, r := range st.retros {
		if on(r.Card) && !r.Started && !r.Done {
			r.Done = true
			if err := s.h.StorageSet(ctx, retroKey(ws, run), r); err != nil {
				return err
			}
			st.retros[run] = r
		}
	}
	return nil
}

func readMachine(ctx context.Context) (string, error) {
	if runtime.GOOS == "linux" {
		raw, err := os.ReadFile("/etc/machine-id")
		id := strings.TrimSpace(string(raw))
		if _, bad := hex.DecodeString(id); err != nil || bad != nil || len(id) != 32 {
			return "", errNoMachine
		}
		return id, nil
	}
	ctx, cancel := context.WithTimeout(ctx, machineTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, "/usr/sbin/ioreg", "-rd1", "-c", "IOPlatformExpertDevice")
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.WaitDelay = time.Second
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
	out, err := cmd.Output()
	if err != nil {
		return "", err
	}
	m := machineID.FindStringSubmatch(string(out))
	if m == nil {
		return "", errNoMachine
	}
	return m[1], nil
}
