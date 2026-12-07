package workspace

import (
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"
)

const (
	projectIndexFilename = "projects-index.json"
	maxWatchedDirs       = 128
)

type projectIndex struct {
	Paths         []string                    `json:"paths"`
	ScannedRoots  []string                    `json:"scannedRoots,omitempty"`
	RootSnapshots map[string]map[string]int64 `json:"rootSnapshots,omitempty"`
}

var indexMutex sync.Mutex

func ProjectIndexPath() string {
	return filepath.Join(filepath.Dir(CredentialsPath()), projectIndexFilename)
}

func readProjectIndex() (projectIndex, error) {
	indexMutex.Lock()
	defer indexMutex.Unlock()
	root, err := credentialsRoot(false)
	if errors.Is(err, fs.ErrNotExist) {
		return projectIndex{}, nil
	}
	if err != nil {
		return projectIndex{}, err
	}
	defer root.Close()
	data, err := ReadRegularFile(root, projectIndexFilename, 4*1024*1024)
	if errors.Is(err, fs.ErrNotExist) {
		return projectIndex{}, nil
	}
	if err != nil {
		return projectIndex{}, err
	}
	var idx projectIndex
	if err := json.Unmarshal(data, &idx); err != nil {
		return projectIndex{}, nil
	}
	return idx, nil
}

func dedupCleanAbs(paths []string) []string {
	seen := make(map[string]struct{}, len(paths))
	dedup := make([]string, 0, len(paths))
	for _, p := range paths {
		clean := filepath.Clean(p)
		if clean == "" || !filepath.IsAbs(clean) {
			continue
		}
		if _, ok := seen[clean]; ok {
			continue
		}
		seen[clean] = struct{}{}
		dedup = append(dedup, clean)
	}
	sort.Strings(dedup)
	return dedup
}

func writeProjectIndex(idx projectIndex) {
	indexMutex.Lock()
	defer indexMutex.Unlock()
	root, err := credentialsRoot(true)
	if err != nil {
		return
	}
	defer root.Close()
	idx.Paths = dedupCleanAbs(idx.Paths)
	idx.ScannedRoots = dedupCleanAbs(idx.ScannedRoots)
	data, err := json.Marshal(idx)
	if err != nil {
		return
	}
	_ = AtomicWrite(root, projectIndexFilename, data, 0600)
}

func pathWithinRoot(root, candidate string) bool {
	if candidate == root {
		return true
	}
	prefix := root
	if !strings.HasSuffix(prefix, string(filepath.Separator)) {
		prefix += string(filepath.Separator)
	}
	return strings.HasPrefix(candidate, prefix)
}

func statDirModTime(path string) int64 {
	info, err := os.Stat(path)
	if err != nil || !info.IsDir() {
		return -1
	}
	return info.ModTime().UnixNano()
}

func captureRootSnapshot(scanRoot string, discovered []string) map[string]int64 {
	snap := map[string]int64{
		scanRoot: statDirModTime(scanRoot),
	}
	localDir := filepath.Join(scanRoot, ".local")
	snap[localDir] = statDirModTime(localDir)

	addChildren := func(dir string) {
		entries, err := os.ReadDir(dir)
		if err != nil {
			return
		}
		for _, entry := range entries {
			if len(snap) >= maxWatchedDirs {
				return
			}
			if entry.Type()&os.ModeSymlink != 0 || !entry.IsDir() {
				continue
			}
			name := entry.Name()
			if isPrunedDirName(name) {
				continue
			}
			child := filepath.Join(dir, name)
			if _, exists := snap[child]; !exists {
				snap[child] = statDirModTime(child)
			}
		}
	}

	addChildren(scanRoot)
	if snap[localDir] != -1 {
		addChildren(localDir)
	}

	for _, p := range discovered {
		for cur := filepath.Dir(p); pathWithinRoot(scanRoot, cur); cur = filepath.Dir(cur) {
			if len(snap) >= maxWatchedDirs {
				break
			}
			if _, exists := snap[cur]; !exists {
				snap[cur] = statDirModTime(cur)
			}
			if cur == scanRoot || filepath.Dir(cur) == cur {
				break
			}
		}
	}
	return snap
}

func snapshotFresh(snap map[string]int64, targetRoot string) bool {
	if len(snap) == 0 {
		return false
	}
	for dir, recorded := range snap {
		if statDirModTime(dir) != recorded {
			return false
		}
	}
	if _, tracked := snap[targetRoot]; !tracked {
		return false
	}
	return true
}

func replaceIndexedRoot(scanRoot string, discovered []string) {
	existing, _ := readProjectIndex()
	kept := make([]string, 0, len(existing.Paths)+len(discovered))
	for _, p := range existing.Paths {
		if !pathWithinRoot(scanRoot, p) {
			kept = append(kept, p)
		}
	}
	kept = append(kept, discovered...)
	roots := append(existing.ScannedRoots, scanRoot)
	snapshots := existing.RootSnapshots
	if snapshots == nil {
		snapshots = map[string]map[string]int64{}
	}
	snapshots[scanRoot] = captureRootSnapshot(scanRoot, discovered)
	writeProjectIndex(projectIndex{Paths: kept, ScannedRoots: roots, RootSnapshots: snapshots})
}

func IndexProjectPath(projectRoot string) {
	abs, err := filepath.Abs(projectRoot)
	if err != nil {
		return
	}
	existing, _ := readProjectIndex()
	found := false
	for _, p := range existing.Paths {
		if p == abs {
			found = true
			break
		}
	}
	if !found {
		existing.Paths = append(existing.Paths, abs)
	}
	if existing.RootSnapshots != nil {
		for scanRoot := range existing.RootSnapshots {
			if pathWithinRoot(scanRoot, abs) {
				var underRoot []string
				for _, p := range existing.Paths {
					if pathWithinRoot(scanRoot, p) {
						underRoot = append(underRoot, p)
					}
				}
				existing.RootSnapshots[scanRoot] = captureRootSnapshot(scanRoot, underRoot)
			}
		}
	}
	writeProjectIndex(existing)
}

func coveringRoot(scannedRoots []string, targetRoot string) string {
	best := ""
	for _, r := range scannedRoots {
		if pathWithinRoot(r, targetRoot) && len(r) > len(best) {
			best = r
		}
	}
	return best
}

func ListProjectsIndexed(ctx context.Context, root string, opts ListOptions) ([]ProjectSummary, bool, error) {
	abs, err := filepath.Abs(root)
	if err != nil {
		return nil, false, err
	}
	idx, err := readProjectIndex()
	if err != nil {
		return nil, false, nil
	}
	scanRoot := coveringRoot(idx.ScannedRoots, abs)
	if scanRoot == "" || !snapshotFresh(idx.RootSnapshots[scanRoot], abs) {
		return nil, false, nil
	}
	candidates := make([]string, 0, len(idx.Paths))
	for _, p := range idx.Paths {
		if pathWithinRoot(abs, p) {
			candidates = append(candidates, p)
		}
	}
	if len(candidates) == 0 {
		return []ProjectSummary{}, true, nil
	}

	workers := opts.Workers
	if workers <= 0 {
		workers = runtime.NumCPU()
	}
	workers = max(1, min(workers, len(candidates), 16))

	var mu sync.Mutex
	var wg sync.WaitGroup
	projects := make([]ProjectSummary, 0, len(candidates))
	ch := make(chan string, len(candidates))
	for _, c := range candidates {
		ch <- c
	}
	close(ch)

	for range workers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for p := range ch {
				if ctx.Err() != nil {
					return
				}
				dirRoot, openErr := OpenSafeRoot(p)
				if openErr != nil {
					continue
				}
				info, statErr := dirRoot.Lstat(ManifestFilename)
				if statErr != nil || !info.Mode().IsRegular() {
					dirRoot.Close()
					continue
				}
				summary := readProjectSummary(dirRoot, p)
				dirRoot.Close()
				if !opts.Deployed || summary.Deployed {
					mu.Lock()
					projects = append(projects, summary)
					mu.Unlock()
				}
			}
		}()
	}
	wg.Wait()
	if err := ctx.Err(); err != nil {
		return nil, false, err
	}
	sort.Slice(projects, func(i, j int) bool { return projects[i].Path < projects[j].Path })
	return projects, true, nil
}
