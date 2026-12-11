package main

import (
	"os/exec"
	"syscall"
)

func hideToolWindow(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
}
