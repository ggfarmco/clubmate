// Package linux holds the systemd user unit of the workspace service.
package linux

import _ "embed"

//go:embed clubmate.service
var Unit string
