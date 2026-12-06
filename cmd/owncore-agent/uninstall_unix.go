//go:build !windows

package main

import (
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"

	"owncore.ping/internal/protocol"
)

const (
	linuxStandardBinPath     = "/usr/local/bin/owncore-agent"
	linuxStandardDataDir     = "/var/lib/owncore-agent"
	linuxStandardServicePath = "/etc/systemd/system/owncore-agent.service"
	linuxStandardServiceName = "owncore-agent.service"
)

func isRunningInContainer() bool {
	for _, marker := range []string{"/.dockerenv", "/run/.containerenv"} {
		if _, err := os.Stat(marker); err == nil {
			return true
		}
	}
	data, err := os.ReadFile("/proc/1/cgroup")
	if err == nil {
		lower := strings.ToLower(string(data))
		for _, hint := range []string{"docker", "containerd", "kubepods", "podman", "lxc"} {
			if strings.Contains(lower, hint) {
				return true
			}
		}
	}
	return false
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

func preparePlatformUninstall(cmd protocol.UninstallCmd) (protocol.UninstallAck, func()) {
	if isRunningInContainer() {
		return protocol.UninstallAck{
			CommandID:   cmd.CommandID,
			Accepted:    false,
			InstallType: "docker",
			Error:       "当前节点运行在容器环境中，无法通过远程指令移除宿主机容器，请复制下方 Docker 卸载命令执行",
		}, nil
	}

	if runtime.GOOS != "linux" {
		return protocol.UninstallAck{
			CommandID:   cmd.CommandID,
			Accepted:    false,
			InstallType: "manual",
			Error:       "当前操作系统暂不支持远程自动卸载，请手动停止进程并删除程序文件",
		}, nil
	}

	_, unitErr := os.Stat(linuxStandardServicePath)
	exePath := resolveCurrentExecutable()
	isStandardInstall := unitErr == nil && exePath == linuxStandardBinPath
	if !isStandardInstall {
		return protocol.UninstallAck{
			CommandID:   cmd.CommandID,
			Accepted:    false,
			InstallType: "manual",
			Error:       "当前节点为手动运行方式或非标准安装路径，为避免误删文件已拒绝自动卸载，请复制下方一键卸载命令或手动清理",
		}, nil
	}

	if os.Geteuid() != 0 {
		return protocol.UninstallAck{
			CommandID:   cmd.CommandID,
			Accepted:    false,
			InstallType: "systemd",
			Error:       "当前进程无 root 权限，无法自动移除 systemd 服务，请以 root 执行下方一键卸载命令",
		}, nil
	}

	keepData := cmd.KeepData
	cleanup := func() {
		executeLinuxSystemdCleanup(keepData)
	}

	msg := "已接收远程卸载指令，正在移除 systemd 服务、可执行文件与本地缓冲目录"
	if keepData {
		msg = "已接收远程卸载指令，正在移除 systemd 服务与可执行文件（已按设置保留本地缓冲目录）"
	}
	return protocol.UninstallAck{
		CommandID:   cmd.CommandID,
		Accepted:    true,
		InstallType: "systemd",
		Message:     msg,
	}, cleanup
}

func executeLinuxSystemdCleanup(keepData bool) {
	if systemctl, err := exec.LookPath("systemctl"); err == nil {
		if out, dErr := exec.Command(systemctl, "disable", linuxStandardServiceName).CombinedOutput(); dErr != nil {
			log.Printf("remote uninstall: systemctl disable warning: %v (%s)", dErr, strings.TrimSpace(string(out)))
		}
	}

	if err := os.Remove(linuxStandardServicePath); err != nil && !os.IsNotExist(err) {
		log.Printf("remote uninstall: remove unit file %s failed: %v", linuxStandardServicePath, err)
	}

	for _, f := range []string{
		linuxStandardBinPath,
		linuxStandardBinPath + ".tmp",
		linuxStandardBinPath + ".sha256.tmp",
	} {
		if err := os.Remove(f); err != nil && !os.IsNotExist(err) {
			log.Printf("remote uninstall: remove %s failed: %v", f, err)
		}
	}

	if !keepData {
		if err := os.RemoveAll(linuxStandardDataDir); err != nil {
			log.Printf("remote uninstall: remove data dir %s failed: %v", linuxStandardDataDir, err)
		}
	}

	if systemctl, err := exec.LookPath("systemctl"); err == nil {
		_ = exec.Command(systemctl, "daemon-reload").Run()
		_ = exec.Command(systemctl, "reset-failed", linuxStandardServiceName).Run()
		_ = exec.Command(systemctl, "stop", "--no-block", linuxStandardServiceName).Start()
	}

	log.Printf("remote uninstall: Linux systemd cleanup finished (keepData=%v)", keepData)
}
