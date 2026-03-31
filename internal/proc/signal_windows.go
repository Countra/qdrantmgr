//go:build windows

package proc

import (
	"fmt"
	"syscall"

	"golang.org/x/sys/windows"
)

// NewSysProcAttr 返回适用于当前平台的进程启动属性。
func NewSysProcAttr() *syscall.SysProcAttr {
	return &syscall.SysProcAttr{
		CreationFlags: syscall.CREATE_NEW_PROCESS_GROUP,
	}
}

// Interrupt 向指定进程发送中断信号。
func Interrupt(pid int) error {
	if err := windows.GenerateConsoleCtrlEvent(windows.CTRL_BREAK_EVENT, uint32(pid)); err != nil {
		return fmt.Errorf("发送 CTRL_BREAK_EVENT 失败: %w", err)
	}
	return nil
}
