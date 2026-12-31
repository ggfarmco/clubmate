// Package macos holds the LaunchAgent that starts the core with no app open.
package macos

import _ "embed"

//go:embed com.clubmate.core.plist
var LaunchAgent string
