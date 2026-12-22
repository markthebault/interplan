//go:build windows

package platform

import (
	"os/exec"
	"syscall"
)

const detachedProcessFlag = 0x00000008 // DETACHED_PROCESS

func configureDetachedProcess(cmd *exec.Cmd) error {
	cmd.SysProcAttr = &syscall.SysProcAttr{
		CreationFlags: syscall.CREATE_NEW_PROCESS_GROUP | detachedProcessFlag,
	}
	return nil
}
