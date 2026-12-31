package main

// editor is who changes a task. held says why the board of the task keeps an agent from its status.
type editor struct {
	self  string
	agent bool
	held  error
}

// updated gives the task as the edit leaves it, and apart from it the status that it moves to: the move also ends a claim.
func updated(t Task, a commandArgs, who editor) (Task, string, error) {
	if err := applyText(&t, a); err != nil {
		return t, "", err
	}
	if err := applyLists(&t, a); err != nil {
		return t, "", err
	}
	if a.Note != nil {
		t.Note = *a.Note
	}
	status, err := nextStatus(t, a, who)
	return t, status, err
}

func applyText(t *Task, a commandArgs) error {
	if a.Title != nil {
		title, err := cleanTitle(*a.Title)
		if err != nil {
			return err
		}
		t.Title = title
	}
	if a.Description != nil {
		if err := checkDescription(*a.Description); err != nil {
			return err
		}
		t.Description = *a.Description
	}
	if a.Priority != nil {
		if !validPriority(*a.Priority) {
			return errBadPriority
		}
		t.Priority = *a.Priority
	}
	return nil
}

// nextStatus is the status after the edit. A text agreed in a discussion never moves the task.
func nextStatus(t Task, a commandArgs, who editor) (string, error) {
	if a.Agreed != nil || a.Status == nil || *a.Status == t.Status || a.keepClaim && t.Status == statusInProgress {
		return t.Status, nil
	}
	switch status := *a.Status; {
	case !validStatus(status):
		return "", errBadStatus
	case status == statusInProgress:
		return "", errStartViaClaim
	case status == statusWontDo:
		return "", errCloseViaClose
	case who.agent && t.Board != nil:
		return "", who.held
	case who.agent && t.Status == statusInProgress && t.ClaimedBy != who.self:
		return "", errForeignStatus
	default:
		return status, nil
	}
}
