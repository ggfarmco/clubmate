package sdui_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestAnyRowDetailKeepsASelectedPage(t *testing.T) {
	r := newLegacyRigOf(t, "", true, nil)
	r.adapter.Sync(ws)
	r.renderList(t, "a", "a", "b")
	r.renderJob(t, "a")

	r.choose(t, "card:fc_1")
	r.renderList(t, "a", "a", "b")

	assert.Equal(t, []string{"cron.job?id=card%3Afc_1", "cron.list?"}, r.open())
}

func TestDetailWithoutAnyRowFallsBackToTheDefault(t *testing.T) {
	r := newLegacyRig(t, "", nil)
	r.adapter.Sync(ws)
	r.renderList(t, "a", "a", "b")
	r.renderJob(t, "a")

	r.choose(t, "card:fc_1")
	r.renderList(t, "a", "a", "b")

	assert.Equal(t, []string{"cron.job?id=a", "cron.list?"}, r.open())
}

func TestPageRendersBeforeTheSidebarSelects(t *testing.T) {
	r := newLegacyRigOf(t, "", true, nil)
	r.adapter.Sync(ws)
	r.renderList(t, "a", "a", "b")
	r.renderJob(t, "a")

	r.choose(t, "card:fc_1")
	assert.Contains(t, r.slot(t, listSlot), `"selected":"a"`)

	r.renderJob(t, "card:fc_1")
	assert.Contains(t, r.slot(t, listSlot), `"selected":"card:fc_1"`)
}
