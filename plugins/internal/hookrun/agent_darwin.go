package hookrun

import "os/exec"

func StartAgent(cmd *exec.Cmd) (func(), error) { return func() {}, cmd.Start() }
