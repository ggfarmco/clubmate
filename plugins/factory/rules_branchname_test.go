package main

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestBranchNames(t *testing.T) {
	for title, want := range map[string]string{
		"Тёмная тема":                      "factory/7-temnaya-tema",
		"Dark mode: the whole app":         "factory/7-dark-mode",
		"Поиск: ищет по всем страницам":    "factory/7-poisk-ischet-po-vsem-stranitsam",
		"#12 Export: files with dates":     "factory/7-12-export-files-with-dates",
		"Support v1.2 of the protocol":     "factory/7-support-v1-2-of-the-protocol",
		"Настройки экрана — свои у каждой": "factory/7-nastroyki-ekrana",
		"Страница открывается очень быстро и не ждёт ответа":    "factory/7-stranitsa-otkryvaetsya-ochen-bystro",
		"Donaudampfschifffahrtselektrizitätenhauptbetriebswerk": "factory/7-donaudampfschifffahrtselektrizitatenhaup",
		"Café crème, don't panic": "factory/7-cafe-creme-dont-panic",
		"Об'єднати ґрунт і їжу":   "factory/7-obyednati-grunt-i-yizhu",
		"и\u0306од":               "factory/7-yod",
		"你好 🚀":                    "factory/7-card",
	} {
		assert.Equal(t, want, branchName(Board{}, Card{Number: 7, Title: title}, nil), title)
	}
	flat := Board{BranchName: "{number}-{slug}"}
	assert.Equal(t, "7-temnaya-tema-3", branchName(flat, Card{Number: 7, Title: "Тёмная тема"}, []string{"7-Temnaya-tema", "7-temnaya-tema-2/x"}))
	assert.Equal(t, "7-revert-abc123def", revertBranch(flat, Card{Number: 7}, "abc123def456"))
	assert.Equal(t, "team/7-revert-abc123def", revertBranch(Board{BranchName: "team/{number}"}, Card{Number: 7}, "abc123def456"))

	assert.NoError(t, checkTemplate("feature/{number}_{slug}"))
	for _, bad := range []string{"", "{slug}", "{number}-{title}", "{number}-{slug", "{number}{number}", "-{number}", "a b/{number}", "x..{number}", "{number}.{slug}", "{number}.lock"} {
		assert.Error(t, checkTemplate(bad), bad)
	}
}
