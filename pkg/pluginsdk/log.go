package pluginsdk

import (
	"fmt"
	"os"
)

func LogError(plugin, what string, err error) {
	if err != nil {
		fmt.Fprintf(os.Stderr, "%s: %s: %v\n", plugin, what, err)
	}
}
