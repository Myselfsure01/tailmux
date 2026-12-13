package mux

import (
	"log"
	"strings"
	"sync/atomic"

	"tailscale.com/envknob"
)

// Tailscale's no-logs mode is process-wide, and so is shared by every
// tailnet in tailmux. A control server can turn it on at runtime:
// Headscale with logtail.enabled: false sends Debug.DisableLogTail, and
// the client then calls logtail.Disable and envknob.SetNoLogsNoSupport.
// Neither can be undone in-process. A tailnet whose netmap carries the
// DataPlaneAuditLogs cap (network flow logs) then refuses to run and sets
// WantRunning to false, so one Headscale tailnet stops another tailnet.
// tailmux can't keep the two apart, but it can say what happened.

// noLogsAtStart is whether no-logs mode came from the environment rather
// than from a control server.
var noLogsAtStart = envknob.NoLogsNoSupport()

var noLogsNoted atomic.Bool

// noLogsFromControl reports whether a control server turned on no-logs
// mode for this process.
func noLogsFromControl() bool {
	return !noLogsAtStart && envknob.NoLogsNoSupport()
}

// noteNoLogsFromControl logs, once, that a control server turned off log
// uploads for every tailnet.
func noteNoLogsFromControl() {
	if noLogsFromControl() && noLogsNoted.CompareAndSwap(false, true) {
		log.Printf("a control server turned off log uploads for all of tailmux (Headscale does this when logtail.enabled is false); tailnets that require logging will stop until tailmux restarts")
	}
}

// explainErrMessage turns an IPN ErrMessage into something that says
// what to do about it in tailmux, where there's no tailscaled command line.
func explainErrMessage(msg string) string {
	if !strings.Contains(msg, "requires logging") {
		return msg
	}
	if noLogsFromControl() {
		return "此 tailnet 要求开启日志，但另一个 tailnet 的控制服务器已为整个 tailmux 关闭日志上传。" +
			"Headscale 在 logtail.enabled 为 false 时会这样做：将其设为 true，重启 Headscale，然后重启 tailmux。"
	}
	if envknob.NoLogsNoSupport() {
		return "此 tailnet 要求开启日志，但 tailmux 已设置 TS_NO_LOGS_NO_SUPPORT。请取消该设置并重启 tailmux。"
	}
	return msg
}
