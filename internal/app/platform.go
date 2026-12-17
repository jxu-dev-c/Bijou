package app

import (
	"strings"

	"github.com/jxu-dev-c/Bijou/internal/netproxy"
)

// applyProxySetting sets the proxy for YouTube;
// "" auto-detects the system proxy (internal/netproxy).
func (a *app) applyProxySetting(raw string) error {
	trimmed := strings.TrimSpace(raw)
	if _, err := netproxy.Parse(trimmed); err != nil {
		return err
	}
	if a.yt != nil && a.yt.svc != nil {
		if err := a.yt.svc.SetProxy(trimmed); err != nil {
			return err
		}
	}
	a.proxyURL = trimmed
	a.proxyDraft = trimmed
	return nil
}
