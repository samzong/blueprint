package cli

import (
	"context"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/fsnotify/fsnotify"
)

func watchTheme(ctx context.Context, root string, rebuild func(context.Context) (string, error), reload func(), onError func(error)) (func(), error) {
	watcher, err := fsnotify.NewWatcher()
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithCancel(ctx)
	done := make(chan struct{})
	themeRoot := filepath.Join(root, ".blueprint")
	if err := watcher.Add(root); err != nil {
		cancel()
		watcher.Close()
		return nil, err
	}
	add := func() error {
		return filepath.WalkDir(themeRoot, func(path string, entry fs.DirEntry, err error) error {
			if os.IsNotExist(err) {
				return nil
			}
			if err != nil {
				return err
			}
			if entry.IsDir() {
				if path != themeRoot && path != filepath.Join(themeRoot, "theme") && !strings.HasPrefix(path, filepath.Join(themeRoot, "theme")+string(filepath.Separator)) {
					return filepath.SkipDir
				}
				return watcher.Add(path)
			}
			return nil
		})
	}
	if err := add(); err != nil {
		cancel()
		watcher.Close()
		return nil, err
	}
	go func() {
		defer close(done)
		defer watcher.Close()
		var timer *time.Timer
		var tick <-chan time.Time
		defer func() {
			if timer != nil {
				timer.Stop()
			}
		}()
		for {
			select {
			case <-ctx.Done():
				return
			case event, ok := <-watcher.Events:
				if !ok {
					return
				}
				if event.Name != themeRoot && event.Name != filepath.Join(root, ".blueprint.json") && !strings.HasPrefix(event.Name, themeRoot+string(filepath.Separator)) {
					continue
				}
				if event.Has(fsnotify.Create) {
					if err := add(); err != nil {
						onError(err)
					}
				}
				if event.Has(fsnotify.Create | fsnotify.Write | fsnotify.Remove | fsnotify.Rename) {
					if timer != nil {
						timer.Stop()
					}
					timer = time.NewTimer(75 * time.Millisecond)
					tick = timer.C
				}
			case err, ok := <-watcher.Errors:
				if !ok {
					return
				}
				onError(err)
			case <-tick:
				tick = nil
				if _, err := rebuild(ctx); err != nil {
					onError(err)
				} else {
					reload()
				}
			}
		}
	}()
	return func() { cancel(); <-done }, nil
}
