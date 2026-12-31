package main

import (
	"cmp"
	"context"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"clubmate/pkg/contract"
	"clubmate/pkg/pluginsdk"
	"clubmate/plugins/internal/gitrepo"
)

const (
	oldPrefix      = "old-editors/"
	oldNoticeTitle = "An editor from before the update is open"
	oldNotice      = "Save your changes in %s and quit %s. New files open in your own nvim."
	oldNoticeWait  = 10 * time.Second
)

// ownSessions leaves out the editors from before the update that ended: they are removed, and nobody hears of them.
func ownSessions(ctx context.Context, h *pluginsdk.Host, workspaceID string) ([]pluginsdk.Session, error) {
	sessions, err := h.ListSessions(ctx, workspaceID, true)
	return slices.DeleteFunc(sessions, endedOld), err
}

// takeOver names the editors from before the update that still run and tells the user about them once.
func (a *app) takeOver(ctx context.Context, h *pluginsdk.Host, w pluginsdk.Workspace) error {
	sessions, err := ownSessions(ctx, h, w.ID)
	if err != nil {
		return err
	}
	sessions = slices.DeleteFunc(sessions, func(s pluginsdk.Session) bool { return !old(s) })
	if len(sessions) == 0 {
		return nil
	}
	var titles []string
	for _, s := range sessions {
		title := oldTitle(gitrepo.BranchAt(ctx, s.Cwd), filepath.Base(s.Cwd), titles)
		if title, err = a.nameOld(ctx, h, w, s, title); err != nil {
			return err
		}
		titles = append(titles, title)
	}
	var told bool
	if _, err := h.StorageGet(ctx, oldPrefix+w.ID, &told); err != nil || told {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, oldNoticeWait)
	defer cancel()
	note := contract.Notification{WorkspaceID: w.ID, Session: sessions[0].ID, Title: oldNoticeTitle, Message: oldMessage(titles)}
	if err := h.Call(ctx, "notify.post", note, nil); err != nil {
		return err
	}
	return h.StorageSet(ctx, oldPrefix+w.ID, true)
}

func (a *app) nameOld(ctx context.Context, h *pluginsdk.Host, w pluginsdk.Workspace, s pluginsdk.Session, title string) (string, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	r, err := a.record(ctx, h, w.ID, s)
	if err != nil || r.Title != "" {
		return r.Title, err
	}
	r.Title = title
	return title, a.saveRecord(ctx, h, s.ID, r)
}

func old(s pluginsdk.Session) bool {
	return s.FormerOwner != ""
}

func endedOld(s pluginsdk.Session) bool {
	return old(s) && s.State != contract.SessionStateRunning
}

func oldTitle(branch, folder string, taken []string) string {
	if gitrepo.Detached(branch) {
		branch = ""
	}
	title := "nvim, old · " + cmp.Or(branch, folder)
	if slices.Contains(taken, title) {
		title += " · " + folder
	}
	return title
}

func oldMessage(titles []string) string {
	names := make([]string, 0, len(titles))
	for _, t := range titles {
		names = append(names, "“"+t+"”")
	}
	last := len(names) - 1
	if last == 0 {
		return fmt.Sprintf(oldNotice, names[0], "it")
	}
	return fmt.Sprintf(oldNotice, strings.Join(names[:last], ", ")+" and "+names[last], "them")
}
