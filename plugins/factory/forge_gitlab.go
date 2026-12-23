package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"slices"
	"strconv"
)

const (
	draftPrefix = "Draft: "
	glNotes     = 20
)

type gitlab struct{}

var _ forge = gitlab{}

type glMember struct {
	Level int `json:"access_level"`
}

func (gitlab) Access(ctx context.Context, r repoRef) (forgeAccess, error) {
	who, err := glGet[glUser](ctx, r, "user")
	if err != nil {
		return forgeAccess{}, err
	}
	got, err := glGet[struct {
		Permissions struct {
			Project *glMember `json:"project_access"`
			Group   *glMember `json:"group_access"`
		} `json:"permissions"`
	}](ctx, r, r.escaped())
	if err != nil {
		fail := forgeFail(err)
		fail.Account = who.Username
		return forgeAccess{Account: who.Username}, fail
	}
	can := slices.ContainsFunc([]*glMember{got.Permissions.Project, got.Permissions.Group}, func(m *glMember) bool { return m != nil && m.Level >= gitlabDeveloper })
	return forgeAccess{Account: who.Username, CanPush: can}, nil
}

func (gitlab) Find(ctx context.Context, r repoRef, head, base string) (int, bool, error) {
	query := url.Values{"state": {"opened"}, "source_branch": {head}, "target_branch": {base}}
	rows, err := glGet[[]glMerge](ctx, r, r.escaped()+"/merge_requests?"+query.Encode())
	if err != nil {
		return 0, false, err
	}
	i := slices.IndexFunc(rows, func(m glMerge) bool { return m.Source == m.Target })
	if i < 0 {
		return 0, false, nil
	}
	return rows[i].Number, true, nil
}

func (gitlab) Create(ctx context.Context, r repoRef, n forgeNew) (int, error) {
	title := n.Title
	if n.Draft {
		title = draftPrefix + title
	}
	body, err := json.Marshal(map[string]string{"source_branch": n.Head, "target_branch": n.Base, "title": title, "description": n.Body})
	if err != nil {
		return 0, err
	}
	raw, err := forgeCall(ctx, forgeCreateLimit, r, toolGitLab, string(body), "api", "--hostname", r.Host, "--method", "POST", "--header", "Content-Type: application/json", "--input", "-", r.escaped()+"/merge_requests")
	if err != nil {
		return 0, err
	}
	made, err := decodeForge[glMerge](r.Host, toolGitLab, raw)
	if err != nil {
		return 0, err
	}
	if made.Number == 0 {
		return 0, forgeError{Kind: failOther, Host: r.Host, Tool: toolGitLab, Detail: "glab named no merge request"}
	}
	return made.Number, nil
}

func (gitlab) Read(ctx context.Context, r repoRef, number int) (forgePR, error) {
	path := r.escaped() + "/merge_requests/" + strconv.Itoa(number)
	got, err := glGet[glMerge](ctx, r, path)
	if err != nil {
		return forgePR{}, err
	}
	out := got.pr()
	if out.State != prOpen {
		return out, nil
	}
	if p := got.Pipeline; out.Checks == checksFailed && p != nil {
		project := r.escaped()
		if p.Project != 0 {
			project = "projects/" + strconv.Itoa(p.Project)
		}
		jobs, err := glGet[[]glJob](ctx, r, fmt.Sprintf("%s/pipelines/%d/jobs?scope[]=failed&per_page=50", project, p.ID))
		if err != nil {
			return forgePR{}, err
		}
		out.setJobs(jobs)
	}
	reviewers, err := glGet[[]glReviewer](ctx, r, path+"/reviewers")
	if err != nil && forgeFail(err).Kind != failNoAccess {
		return forgePR{}, err
	}
	var notes []glNote
	if got.Notes > 0 {
		if notes, err = glGet[[]glNote](ctx, r, fmt.Sprintf("%s/notes?sort=desc&order_by=created_at&per_page=%d", path, glNotes)); err != nil {
			return forgePR{}, err
		}
	}
	var authors []int
	for _, v := range reviewers {
		authors = append(authors, v.User.ID)
	}
	for _, n := range notes {
		if !n.System {
			authors = append(authors, n.Author.ID)
		}
	}
	writes, err := glWriters(ctx, r, authors)
	if err != nil {
		return forgePR{}, err
	}
	out.setReviewers(reviewers, writes)
	out.setNotes(notes, writes)
	return out, nil
}

func glWriters(ctx context.Context, r repoRef, authors []int) (map[int]bool, error) {
	out := map[int]bool{}
	for _, id := range authors {
		if _, ok := out[id]; ok {
			continue
		}
		m, err := glGet[glMember](ctx, r, r.escaped()+"/members/all/"+strconv.Itoa(id))
		if err != nil && forgeFail(err).Kind != failNoAccess {
			return nil, err
		}
		out[id] = err == nil && m.Level >= gitlabDeveloper
	}
	return out, nil
}

func glGet[T any](ctx context.Context, r repoRef, path string) (T, error) {
	raw, err := forgeCall(ctx, forgeCallLimit, r, toolGitLab, "", "api", "--hostname", r.Host, path)
	if err != nil {
		var none T
		return none, err
	}
	return decodeForge[T](r.Host, toolGitLab, raw)
}
