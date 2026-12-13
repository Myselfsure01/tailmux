//go:build !linux && !windows

package main

import (
	"fmt"
	"os"
)

func systemConfigPath() string {
	if defaultConfig != "" {
		return defaultConfig
	}
	return "/usr/local/etc/tailmux/config.json"
}

func privileged() bool { return os.Geteuid() == 0 }

// On macOS, Homebrew runs the service.
func serviceInstall() error {
	return fmt.Errorf("在 macOS 上请使用 Homebrew：sudo brew services start tailmux")
}

func serviceUninstall() error {
	return fmt.Errorf("在 macOS 上请使用 Homebrew：sudo brew services stop tailmux")
}

func serviceStatus() error {
	fmt.Println("在 macOS 上服务由 Homebrew 管理：brew services list")
	return nil
}
