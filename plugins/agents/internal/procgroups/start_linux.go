package procgroups

import "clubmate/plugins/internal/hookrun"

func Check() error {
	_, err := hookrun.AgentRoot()
	return err
}
