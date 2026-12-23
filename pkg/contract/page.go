package contract

import "regexp"

var pagePattern = regexp.MustCompile(`^[A-Za-z0-9_.:/?&=-]{1,128}$`)

func ValidPage(id string) bool {
	return pagePattern.MatchString(id)
}
