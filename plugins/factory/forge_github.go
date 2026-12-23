package main

import (
	"context"
	"encoding/json"
	"slices"
	"strconv"
	"strings"
)

const (
	ghFields     = "number,url,state,title,headRefOid,baseRefName,baseRefOid,isDraft,isCrossRepository,mergeable,mergeStateStatus,statusCheckRollup,reviews,comments,mergeCommit"
	ghNoRequired = "no required checks"
)

type github struct{}

var _ forge = github{}

func (github) Access(ctx context.Context, r repoRef) (forgeAccess, error) {
	raw, err := forgeCall(ctx, forgeCallLimit, r, toolGitHub, "", "api", "--hostname", r.Host, "user")
	if err != nil {
		return forgeAccess{}, err
	}
	who, err := decodeForge[struct {
		Login string `json:"login"`
	}](r.Host, toolGitHub, raw)
	if err != nil {
		return forgeAccess{}, err
	}
	raw, err = forgeCall(ctx, forgeCallLimit, r, toolGitHub, "", "repo", "view", r.full(), "--json", "viewerPermission")
	if err != nil {
		fail := forgeFail(err)
		fail.Account = who.Login
		return forgeAccess{Account: who.Login}, fail
	}
	may, err := decodeForge[struct {
		Permission string `json:"viewerPermission"`
	}](r.Host, toolGitHub, raw)
	if err != nil {
		return forgeAccess{}, err
	}
	return forgeAccess{Account: who.Login, CanPush: slices.Contains([]string{"ADMIN", "MAINTAIN", "WRITE"}, may.Permission)}, nil
}

func (github) Find(ctx context.Context, r repoRef, head, base string) (int, bool, error) {
	raw, err := forgeCall(ctx, forgeCallLimit, r, toolGitHub, "", "pr", "list", "-R", r.full(), "--head", head, "--base", base, "--state", "open", "--json", "number,isCrossRepository")
	if err != nil {
		return 0, false, err
	}
	rows, err := decodeForge[[]ghPull](r.Host, toolGitHub, raw)
	if err != nil {
		return 0, false, err
	}
	i := slices.IndexFunc(rows, func(p ghPull) bool { return !p.Fork })
	if i < 0 {
		return 0, false, nil
	}
	return rows[i].Number, true, nil
}

func (github) Create(ctx context.Context, r repoRef, n forgeNew) (int, error) {
	args := []string{"pr", "create", "-R", r.full(), "--head", n.Head, "--base", n.Base, "--title", n.Title, "--body-file", "-"}
	if n.Draft {
		args = append(args, "--draft")
	}
	raw, err := forgeCall(ctx, forgeCreateLimit, r, toolGitHub, n.Body+"\n", args...)
	if err != nil {
		return 0, err
	}
	number := numberOf(string(raw))
	if number == 0 {
		return 0, forgeError{Kind: failOther, Host: r.Host, Tool: toolGitHub, Detail: "gh named no pull request"}
	}
	return number, nil
}

func (github) Read(ctx context.Context, r repoRef, number int) (forgePR, error) {
	id := strconv.Itoa(number)
	raw, err := forgeCall(ctx, forgeCallLimit, r, toolGitHub, "", "pr", "view", id, "-R", r.full(), "--json", ghFields)
	if err != nil {
		return forgePR{}, err
	}
	got, err := decodeForge[ghPull](r.Host, toolGitHub, raw)
	if err != nil {
		return forgePR{}, err
	}
	writes, err := ghWriters(ctx, r, got.insiders())
	if err != nil {
		return forgePR{}, err
	}
	out := got.pr(writes)
	if out.State != prOpen || out.Checks != checksFailed {
		return out, nil
	}
	required, err := requiredChecks(ctx, r, id)
	if err != nil {
		return forgePR{}, err
	}
	out.setChecks(ghRuns(got.Checks), requiredRuns(required))
	return out, nil
}

func ghWriters(ctx context.Context, r repoRef, logins []string) (map[string]bool, error) {
	out := map[string]bool{}
	for _, login := range logins {
		raw, err := forgeCall(ctx, forgeCallLimit, r, toolGitHub, "", "api", "--hostname", r.Host, "repos/"+r.Path+"/collaborators/"+login+"/permission")
		if err != nil {
			if forgeFail(err).Kind == failNoAccess {
				continue
			}
			return nil, err
		}
		got, err := decodeForge[struct {
			Permission string `json:"permission"`
		}](r.Host, toolGitHub, raw)
		if err != nil {
			return nil, err
		}
		out[login] = got.Permission == "admin" || got.Permission == "write"
	}
	return out, nil
}

func requiredChecks(ctx context.Context, r repoRef, id string) ([]ghRequired, error) {
	raw, err := forgeCall(ctx, forgeCallLimit, r, toolGitHub, "", "pr", "checks", id, "-R", r.full(), "--required", "--json", "bucket,link,name")
	var out []ghRequired
	if json.Unmarshal(raw, &out) == nil {
		return out, nil
	}
	if err != nil && strings.Contains(strings.ToLower(forgeFail(err).Detail), ghNoRequired) {
		return nil, nil
	}
	if err == nil {
		_, err = decodeForge[[]ghRequired](r.Host, toolGitHub, raw)
	}
	return nil, err
}
