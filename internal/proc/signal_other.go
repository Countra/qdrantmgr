//go:build !windows

package proc

import (
	"os"
	"syscall"
)

// NewSysProcAttr 返回适用于当前平台的进程启动属性。
func NewSysProcAttr() *syscall.SysProcAttr {
	return nil
}

// Interrupt 向指定进程发送中断信号。
func Interrupt(pid int) error {
	process, err := os.FindProcess(pid)
	if err != nil {
		return err
	}
	return process.Signal(os.Interrupt)
}
