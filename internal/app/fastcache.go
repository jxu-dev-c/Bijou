package app

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"sync"
	"sync/atomic"
	"time"
)

const (
	fastCacheTTL        = 24 * time.Hour
	coverCacheMaxFiles  = 96
	coverCachePruneStep = 24
)

var coverCacheWrites atomic.Int64

const (
	coverWriteQueueSize = 8
	maxQueuedCoverBytes = 2 << 20
)

var coverWrites = sync.OnceValue(func() chan func() {
	q := make(chan func(), coverWriteQueueSize)
	go func() {
		for write := range q {
			write()
		}
	}()
	return q
})

func queueCoverWrite(dir, url string, maxEdge int, data []byte) {
	if dir == "" || maxEdge > coverEdge || len(data) == 0 || cap(data) > maxQueuedCoverBytes {
		return
	}
	// This cache is optional. Under load the next visit can refill skipped entries.
	select {
	case coverWrites() <- func() { writeCoverCache(dir, url, maxEdge, data) }:
	default:
	}
}

func coverCacheFile(dir, url string, maxEdge int) string {
	sum := sha256.Sum256([]byte(fmt.Sprintf("%d|%s", maxEdge, url)))
	return filepath.Join(dir, hex.EncodeToString(sum[:8])+".img")
}

func readCoverCache(dir, url string, maxEdge int) []byte {
	if dir == "" || url == "" {
		return nil
	}
	b, err := os.ReadFile(coverCacheFile(dir, url, maxEdge))
	if err != nil || len(b) == 0 {
		return nil
	}
	return b
}

func writeCoverCache(dir, url string, maxEdge int, data []byte) {
	if dir == "" || url == "" || len(data) == 0 {
		return
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return
	}
	dst := coverCacheFile(dir, url, maxEdge)
	tmp := fmt.Sprintf("%s.%d.tmp", dst, time.Now().UnixNano())
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return
	}
	if err := os.Rename(tmp, dst); err != nil {
		_ = os.Remove(tmp)
		return
	}
	if coverCacheWrites.Add(1)%coverCachePruneStep == 0 {
		pruneCoverCache(dir, coverCacheMaxFiles)
	}
}

func pruneCoverCache(dir string, keep int) {
	entries, err := os.ReadDir(dir)
	if err != nil || len(entries) <= keep {
		return
	}
	type item struct {
		name string
		mod  time.Time
	}
	files := make([]item, 0, len(entries))
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		info, err := e.Info()
		if err != nil {
			continue
		}
		files = append(files, item{name: e.Name(), mod: info.ModTime()})
	}
	if len(files) <= keep {
		return
	}
	sort.Slice(files, func(i, j int) bool {
		return files[i].mod.After(files[j].mod)
	})
	for _, f := range files[keep:] {
		_ = os.Remove(filepath.Join(dir, f.name))
	}
}
