package main

import (
	"cmp"
	"context"

	"clubmate/pkg/pluginsdk"
	"clubmate/plugins/internal/backlogapi"
)

// personOf is the owner that a task keeps for the person who asks. An agent and a plugin give the task to the owner of the computer.
func personOf(ctx context.Context) string {
	return cmp.Or(pluginsdk.AuthorOf(ctx), userOwner)
}

// heldByPerson reports whether a person holds the task, and not an agent or a board.
func heldByPerson(owner string) bool { return backlogapi.HeldByPerson(owner) }

// holderWords names who holds a task in the text of a refusal.
func holderWords(owner string) string {
	if pluginsdk.IsAuthor(owner) {
		return "another person"
	}
	return owner
}

// nameOwner gives the words for an owner that is not a session: a person as the one who asks sees them.
func (b *backlog) nameOwner(ctx context.Context, workspaceID, id string) string {
	switch {
	case !heldByPerson(id):
		return ownerLabel(id, "", false)
	case id == userOwner:
		return b.people.Author(ctx, workspaceID, "")
	}
	return b.people.Author(ctx, workspaceID, id)
}
