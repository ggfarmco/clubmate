package main

import (
	"context"

	"clubmate/pkg/contract"
)

func (b *backlog) namesCmd(ctx context.Context, workspaceID string) (contract.Names, error) {
	tasks, err := b.store.list(ctx, workspaceID)
	if err != nil {
		return contract.Names{}, err
	}
	out := contract.Names{Items: make([]contract.Name, 0, len(tasks))}
	for _, t := range tasks {
		n := contract.Name{
			Activity: taskActivityID(t.ID),
			Number:   t.ID,
			Title:    t.Title,
			At:       t.UpdatedAt.Unix(),
			Parked:   t.Status == statusNotNow || t.Status == statusWontDo,
		}
		n.Ended = n.Parked || t.Status == statusDone
		if t.Status != statusTodo {
			n.State = statusLabels[t.Status]
		}
		out.Items = append(out.Items, n)
	}
	return out, nil
}
