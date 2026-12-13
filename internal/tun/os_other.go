//go:build !darwin && !linux && !windows

package tun

import (
	"errors"

	"github.com/GrowlyX/tailmux/internal/mux"
)

var errUnsupported = errors.New("TUN 模式仅支持 macOS 和 Linux")

const defaultTUNName = "tun"

func newOSConfig(mux.TUNConfig) (osConfig, error) { return nil, errUnsupported }
