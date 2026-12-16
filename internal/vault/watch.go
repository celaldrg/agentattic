package vault

import (
	"context"
	"time"
)

// Watch runs Sync immediately and then every interval until ctx is done.
// Polling is deliberate: it is cheap (a stat per file, content is read only
// when size or mtime changed), works on every OS and on network or WSL
// mounts where inotify/FSEvents are unreliable, and needs no per-directory
// watch handles for thousands of session folders. onSync may be nil.
func (v *Vault) Watch(ctx context.Context, interval time.Duration, onSync func(Report, error)) {
	if interval <= 0 {
		interval = 10 * time.Second
	}
	t := time.NewTicker(interval)
	defer t.Stop()
	for {
		rep, err := v.Sync()
		if onSync != nil {
			onSync(rep, err)
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}
