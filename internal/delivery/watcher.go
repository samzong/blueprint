package delivery

import (
	"context"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/fsnotify/fsnotify"
)

const watchDebounceInterval = 50 * time.Millisecond

func (s *PreviewServer) startWatcher(ctx context.Context, paths []string) error {
	watcher, err := fsnotify.NewWatcher()
	if err != nil {
		return err
	}

	watched := make(map[string]struct{})
	for _, p := range paths {
		if p == "" {
			continue
		}
		if err := addWatchRecursive(watcher, p, watched); err != nil {
			_ = watcher.Close()
			return err
		}
	}

	go func() {
		defer close(s.watcherDone)
		defer watcher.Close()

		var timer *time.Timer
		var timerC <-chan time.Time

		resetTimer := func() {
			if timer == nil {
				timer = time.NewTimer(watchDebounceInterval)
				timerC = timer.C
				return
			}
			if !timer.Stop() {
				select {
				case <-timer.C:
				default:
				}
			}
			timer.Reset(watchDebounceInterval)
		}

		for {
			select {
			case <-ctx.Done():
				if timer != nil {
					timer.Stop()
				}
				return
			case event, ok := <-watcher.Events:
				if !ok {
					return
				}
				if shouldIgnoreWatchPath(event.Name) {
					continue
				}
				if event.Has(fsnotify.Create) {
					if info, statErr := os.Stat(event.Name); statErr == nil && info.IsDir() {
						_ = addWatchRecursive(watcher, event.Name, watched)
					}
				}
				if event.Has(fsnotify.Write) || event.Has(fsnotify.Create) || event.Has(fsnotify.Remove) || event.Has(fsnotify.Rename) {
					resetTimer()
				}
			case watchErr, ok := <-watcher.Errors:
				if !ok {
					return
				}
				if s.opts.OnError != nil {
					s.opts.OnError(watchErr)
				}
			case <-timerC:
				timerC = nil
				timer = nil
				s.handleRebuildAndReload(ctx)
			}
		}
	}()

	return nil
}

func (s *PreviewServer) handleRebuildAndReload(ctx context.Context) {
	if s.opts.Rebuild != nil {
		newRoot, err := s.opts.Rebuild(ctx)
		if err != nil {
			if s.opts.OnError != nil {
				s.opts.OnError(err)
			}
			return
		}
		if newRoot != "" {
			if err := s.SwapRoot(newRoot); err != nil {
				if s.opts.OnError != nil {
					s.opts.OnError(err)
				}
				return
			}
		}
	}
	s.TriggerReload()
}

func addWatchRecursive(watcher *fsnotify.Watcher, root string, watched map[string]struct{}) error {
	abs, err := filepath.Abs(root)
	if err != nil {
		return err
	}
	info, err := os.Stat(abs)
	if err != nil {
		return err
	}
	if !info.IsDir() {
		parent := filepath.Dir(abs)
		if _, exists := watched[parent]; !exists {
			if err := watcher.Add(parent); err != nil {
				return err
			}
			watched[parent] = struct{}{}
		}
		return nil
	}

	return filepath.WalkDir(abs, func(p string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if !d.IsDir() {
			return nil
		}
		if p != abs && shouldSkipWatchDir(d.Name()) {
			return filepath.SkipDir
		}
		if _, exists := watched[p]; !exists {
			if err := watcher.Add(p); err != nil {
				return err
			}
			watched[p] = struct{}{}
		}
		return nil
	})
}

func shouldSkipWatchDir(name string) bool {
	if name == ".git" || name == "node_modules" || name == ".blueprint" {
		return true
	}
	return strings.HasPrefix(name, ".")
}

func shouldIgnoreWatchPath(p string) bool {
	base := filepath.Base(p)
	if base == ".DS_Store" || base == ".git" || base == "node_modules" || base == ".blueprint" {
		return true
	}
	if strings.HasSuffix(base, ".tmp") || strings.HasSuffix(base, ".swp") || strings.HasSuffix(base, ".swo") || strings.HasSuffix(base, "~") {
		return true
	}
	if strings.HasPrefix(base, ".#") || (strings.HasPrefix(base, "#") && strings.HasSuffix(base, "#")) {
		return true
	}
	for _, part := range strings.Split(filepath.ToSlash(p), "/") {
		if part == ".git" || part == "node_modules" || part == ".blueprint" {
			return true
		}
	}
	return false
}
