package main

import (
	"context"
	"fmt"
	"io"
)

func runSubmit(ctx context.Context, p *planner, w io.Writer) error {
	if err := p.findVersion(ctx, false); err != nil {
		return err
	}
	open, _, err := p.c.all(ctx, "/v1/reviewSubmissions?filter[app]="+p.app.ID+"&filter[platform]=IOS&filter[state]=READY_FOR_REVIEW,UNRESOLVED_ISSUES")
	if err != nil {
		return err
	}
	var sub *resource
	if len(open) > 0 {
		sub = &open[0]
	} else {
		sub, err = p.c.send(ctx, "POST", "/v1/reviewSubmissions", map[string]any{"data": map[string]any{
			"type":          "reviewSubmissions",
			"attributes":    map[string]any{"platform": "IOS"},
			"relationships": map[string]any{"app": ref("apps", p.app.ID)},
		}})
		if err != nil {
			return err
		}
		if sub == nil {
			return fmt.Errorf("App Store Connect returned no review submission")
		}
	}
	items, _, err := p.c.all(ctx, "/v1/reviewSubmissions/"+sub.ID+"/items?include=appStoreVersion")
	if err != nil {
		return err
	}
	added := false
	for i := range items {
		added = added || items[i].rel("appStoreVersion") == p.version.ID
	}
	if !added {
		_, err := p.c.send(ctx, "POST", "/v1/reviewSubmissionItems", map[string]any{"data": map[string]any{
			"type": "reviewSubmissionItems",
			"relationships": map[string]any{
				"reviewSubmission": ref("reviewSubmissions", sub.ID),
				"appStoreVersion":  ref("appStoreVersions", p.version.ID),
			},
		}})
		if err != nil {
			return fmt.Errorf("add version %s to review submission %s: %w", p.s.Version, sub.ID, err)
		}
	}
	_, err = p.c.send(ctx, "PATCH", "/v1/reviewSubmissions/"+sub.ID, map[string]any{"data": map[string]any{
		"type":       "reviewSubmissions",
		"id":         sub.ID,
		"attributes": map[string]any{"submitted": true},
	}})
	if err != nil {
		return err
	}
	fmt.Fprintf(w, "version %s submitted for review (review submission %s)\n", p.s.Version, sub.ID)
	return nil
}

func runStatus(ctx context.Context, p *planner, w io.Writer) error {
	if err := p.findApp(ctx); err != nil {
		return err
	}
	versions, _, err := p.c.all(ctx, "/v1/apps/"+p.app.ID+"/appStoreVersions?filter[platform]=IOS")
	if err != nil {
		return err
	}
	for i := range versions {
		v := &versions[i]
		b, _, err := p.c.one(ctx, "/v1/appStoreVersions/"+v.ID+"/build")
		if err != nil {
			return err
		}
		build := "no build"
		if b != nil {
			build = "build " + b.str("version")
		}
		fmt.Fprintf(w, "version %s %s, %s\n", v.str("versionString"), v.str("appVersionState"), build)
	}
	subs, _, err := p.c.all(ctx, "/v1/reviewSubmissions?filter[app]="+p.app.ID+"&filter[platform]=IOS")
	if err != nil {
		return err
	}
	for i := range subs {
		fmt.Fprintf(w, "review submission %s %s %s\n", subs[i].ID, subs[i].str("state"), show(subs[i].str("submittedDate")))
	}
	return nil
}
