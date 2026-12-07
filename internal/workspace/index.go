package workspace

import (
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"
)

const projectIndexFilename = "projects-index.json"

type projectIndex struct {
	Paths []string `json:"paths"`
}

var indexMutex sync.Mutex

func ProjectIndexPath() string {
	return filepath.Join(filepath.Dir(CredentialsPath()), projectIndexFilename)
}

func readProjectIndex() ([]string, error) {
	indexMutex.Lock()
	defer indexMutex.Unlock()
	root, err := credentialsRoot(false)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	defer root.Close()
	data, err := ReadRegularFile(root, projectIndexFilename, 4*1024*1024)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var idx projectIndex
	if err := json.Unmarshal(data, &idx); err != nil {
		return nil, nil
	}
	return idx.Paths, nil
}

func writeProjectIndex(paths []string) {
	indexMutex.Lock()
	defer indexMutex.Unlock()
	root, err := credentialsRoot(true)
	if err != nil {
		return
	}
	defer root.Close()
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
	data, err := json.Marshal(projectIndex{Paths: dedup})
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

func replaceIndexedRoot(scanRoot string, discovered []string) {
	existing, _ := readProjectIndex()
	kept := make([]string, 0, len(existing)+len(discovered))
	for _, p := range existing {
		if !pathWithinRoot(scanRoot, p) {
			kept = append(kept, p)
		}
	}
	kept = append(kept, discovered...)
	writeProjectIndex(kept)
}

func IndexProjectPath(projectRoot string) {
	abs, err := filepath.Abs(projectRoot)
	if err != nil {
		return
	}
	existing, _ := readProjectIndex()
	for _, p := range existing {
		if p == abs {
			return
		}
	}
	writeProjectIndex(append(existing, abs))
}

func ListProjectsIndexed(ctx context.Context, root string, opts ListOptions) ([]ProjectSummary, bool, error) {
	abs, err := filepath.Abs(root)
	if err != nil {
		return nil, false, err
	}
	indexed, err := readProjectIndex()
	if err != nil || len(indexed) == 0 {
		return nil, false, nil
	}
	candidates := make([]string, 0, len(indexed))
	for _, p := range indexed {
		if pathWithinRoot(abs, p) {
			candidates = append(candidates, p)
		}
	}
	if len(candidates) == 0 {
		return nil, false, nil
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
