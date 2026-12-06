//go:build windows

package main

import (
	"fmt"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"

	"owncore.ping/internal/protocol"
)

const (
	winStandardTaskName = "OwnCorePingAgent"
	winDetachedProcess  = 0x00000008
	winNewProcessGroup  = 0x00000200
)

func winStandardInstallPaths() (installDir string, exePath string) {
	programData := strings.TrimSpace(os.Getenv("ProgramData"))
	if programData == "" {
		programData = `C:\ProgramData`
	}
	installDir = filepath.Clean(filepath.Join(programData, "OwnCore.Ping"))
	exePath = filepath.Clean(filepath.Join(installDir, "owncore-agent.exe"))
	return installDir, exePath
}

func resolveCurrentExecutable() string {
	exe, err := os.Executable()
	if err != nil {
		return ""
	}
	if resolved, rErr := filepath.EvalSymlinks(exe); rErr == nil && resolved != "" {
		return filepath.Clean(resolved)
	}
	return filepath.Clean(exe)
}

func windowsScheduledTaskExists(taskName string) bool {
	cmd := exec.Command("schtasks", "/Query", "/TN", taskName)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	return cmd.Run() == nil
}

func preparePlatformUninstall(cmd protocol.UninstallCmd) (protocol.UninstallAck, func()) {
	installDir, standardExe := winStandardInstallPaths()
	exePath := resolveCurrentExecutable()
	matchesStandardExe := exePath != "" && strings.EqualFold(exePath, standardExe)
	hasTask := windowsScheduledTaskExists(winStandardTaskName)

	if !matchesStandardExe && !hasTask {
		return protocol.UninstallAck{
			CommandID:   cmd.CommandID,
			Accepted:    false,
			InstallType: "manual",
			Error:       "当前节点为手动运行方式或非标准安装路径，为避免误删文件已拒绝自动卸载，请复制下方一键卸载命令或手动清理",
		}, nil
	}

	if !matchesStandardExe {
		return protocol.UninstallAck{
			CommandID:   cmd.CommandID,
			Accepted:    false,
			InstallType: "manual",
			Error:       "当前运行程序不在标准安装目录，为避免误删请以管理员身份执行下方 PowerShell 一键卸载命令",
		}, nil
	}

	pid := os.Getpid()
	keepData := cmd.KeepData
	cleanup := func() {
		spawnWindowsCleanupHelper(pid, installDir, standardExe, keepData)
	}

	msg := "已接收远程卸载指令，正在注销 Windows 计划任务并清理程序与本地缓冲目录"
	if keepData {
		msg = "已接收远程卸载指令，正在注销 Windows 计划任务并清理可执行文件（已按设置保留本地缓冲目录）"
	}
	return protocol.UninstallAck{
		CommandID:   cmd.CommandID,
		Accepted:    true,
		InstallType: "windows_task",
		Message:     msg,
	}, cleanup
}

func psQuoteLiteral(s string) string {
	return "'" + strings.ReplaceAll(s, "'", "''") + "'"
}

func spawnWindowsCleanupHelper(pid int, installDir, exePath string, keepData bool) {
	psPath, err := exec.LookPath("powershell.exe")
	if err != nil {
		psPath = "powershell"
	}

	removeDirSnippet := fmt.Sprintf(`if (Test-Path %s) { Remove-Item -Recurse -Force %s -ErrorAction SilentlyContinue }`,
		psQuoteLiteral(installDir), psQuoteLiteral(installDir))
	if keepData {
		removeDirSnippet = ""
	}

	script := fmt.Sprintf(
		`$ErrorActionPreference = 'SilentlyContinue'; `+
			`Stop-ScheduledTask -TaskName %s -ErrorAction SilentlyContinue; `+
			`Unregister-ScheduledTask -TaskName %s -Confirm:$false -ErrorAction SilentlyContinue; `+
			`for ($i = 0; $i -lt 30; $i++) { if (-not (Get-Process -Id %d -ErrorAction SilentlyContinue)) { break }; Start-Sleep -Milliseconds 200 }; `+
			`Stop-Process -Id %d -Force -ErrorAction SilentlyContinue; `+
			`Start-Sleep -Milliseconds 300; `+
			`foreach ($f in @(%s, %s, %s)) { for ($j = 0; $j -lt 10; $j++) { if (-not (Test-Path $f)) { break }; Remove-Item -Force $f -ErrorAction SilentlyContinue; Start-Sleep -Milliseconds 250 } }; `+
			`%s`,
		psQuoteLiteral(winStandardTaskName),
		psQuoteLiteral(winStandardTaskName),
		pid,
		pid,
		psQuoteLiteral(exePath),
		psQuoteLiteral(exePath+".tmp"),
		psQuoteLiteral(exePath+".sha256.tmp"),
		removeDirSnippet,
	)

	helper := exec.Command(psPath, "-NoProfile", "-NonInteractive", "-WindowStyle", "Hidden", "-Command", script)
	helper.SysProcAttr = &syscall.SysProcAttr{
		HideWindow:    true,
		CreationFlags: winDetachedProcess | winNewProcessGroup,
	}
	if err := helper.Start(); err != nil {
		log.Printf("remote uninstall: failed to launch Windows cleanup helper: %v", err)
		return
	}
	log.Printf("remote uninstall: Windows cleanup helper spawned (pid=%d, keepData=%v)", helper.Process.Pid, keepData)
}
