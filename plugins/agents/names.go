package main

import (
	"cmp"
	"context"

	"clubmate/pkg/contract"
	"clubmate/pkg/pluginsdk"
)

func (a *app) namesCommand(_ context.Context, cmd pluginsdk.CommandRun) (contract.Names, error) {
	list := a.list(cmd.WorkspaceID)
	out := contract.Names{Items: make([]contract.Name, 0, len(list))}
	for _, rec := range list {
		out.Items = append(out.Items, contract.Name{
			Activity: contract.ActivityID(sectionID, sessionLocal+rec.ID),
			Title:    cmp.Or(rec.Title, newSessionLabel),
			At:       rec.UpdatedAt.Unix(),
			Ended:    rec.closed(),
			Service:  serviceSession(rec),
		})
	}
	return out, nil
}
