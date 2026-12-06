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
	"sync"
)

type ListOptions struct {
	Deployed bool
	Workers  int
}

type ProjectSummary struct {
	Path        string  `json:"path"`
	Name        string  `json:"name,omitempty"`
	Preset      string  `json:"preset,omitempty"`
	ProjectID   string  `json:"projectId,omitempty"`
	Entry       string  `json:"entry,omitempty"`
	CreatedWith string  `json:"createdWith,omitempty"`
	Deployed    bool    `json:"deployed"`
	URL         *string `json:"url"`
	Protected   *bool   `json:"protected,omitempty"`
	Theme       *string `json:"theme"`
	UpdatedAt   *string `json:"updatedAt"`
	Error       string  `json:"error,omitempty"`
}

type directoryScan struct {
	children []string
	project  *ProjectSummary
	err      error
}

func (project ProjectSummary) MarshalJSON() ([]byte, error) {
	if project.Error != "" {
		return json.Marshal(struct {
			Path     string  `json:"path"`
			Deployed bool    `json:"deployed"`
			URL      *string `json:"url"`
			Error    string  `json:"error"`
		}{Path: project.Path, Error: project.Error})
	}
	type summary ProjectSummary
	return json.Marshal(summary(project))
}

func scanDirectory(boundary *os.Root, relative string) directoryScan {
	root, err := OpenDirectory(boundary, relative)
	if err != nil {
		return directoryScan{err: err}
	}
	defer root.Close()
	file, err := root.Open(".")
	if err != nil {
		return directoryScan{err: err}
	}
	entries, err := file.ReadDir(-1)
	file.Close()
	if err != nil {
		return directoryScan{err: err}
	}
	result := directoryScan{}
	for _, entry := range entries {
		if entry.Type()&os.ModeSymlink != 0 {
			continue
		}
		if entry.IsDir() {
			switch entry.Name() {
			case ".git", ".cache", ".Trash", "Library", "node_modules", ".blueprint":
				continue
			}
			result.children = append(result.children, filepath.Join(relative, entry.Name()))
		}
		if entry.Name() != ManifestFilename || !entry.Type().IsRegular() {
			continue
		}
		summary := &ProjectSummary{Path: filepath.Join(boundary.Name(), relative)}
		manifest, readErr := readManifest(root)
		if readErr != nil {
			summary.Error = readErr.Error()
			result.project = summary
			continue
		}
		summary.Name, summary.Preset, summary.ProjectID = manifest.Name, string(manifest.Preset), manifest.ProjectID
		summary.Entry, summary.CreatedWith = manifest.Entry, manifest.CreatedWith
		protected := false
		if deployment := manifest.Deployment; deployment != nil {
			summary.Deployed = true
			summary.URL = &deployment.URL
			protected = deployment.Protected != nil && *deployment.Protected
		}
		summary.Protected = &protected
		if manifest.Theme != nil {
			summary.Theme = &manifest.Theme.ID
		}
		for _, candidate := range []string{filepath.FromSlash(manifest.Entry), ManifestFilename} {
			info, statErr := root.Stat(candidate)
			if statErr == nil {
				updated := info.ModTime().UTC().Format("2006-01-02T15:04:05.000Z")
				summary.UpdatedAt = &updated
				break
			}
		}
		result.project = summary
	}
	return result
}

func ListProjects(ctx context.Context, root string, opts ListOptions) ([]ProjectSummary, error) {
	abs, err := filepath.Abs(root)
	if err != nil {
		return nil, err
	}
	boundary, err := OpenSafeRoot(abs)
	if err != nil {
		return nil, err
	}
	defer boundary.Close()
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	workers := opts.Workers
	if workers <= 0 {
		workers = runtime.NumCPU() * 2
	}
	workers = min(workers, 16)
	jobs := make(chan string)
	results := make(chan directoryScan, workers)
	var group sync.WaitGroup
	defer group.Wait()
	defer cancel()
	for range workers {
		group.Go(func() {
			for {
				select {
				case <-ctx.Done():
					return
				case directory, open := <-jobs:
					if !open {
						return
					}
					result := scanDirectory(boundary, directory)
					select {
					case results <- result:
					case <-ctx.Done():
						return
					}
				}
			}
		})
	}
	defer close(jobs)
	queue, active := []string{"."}, 0
	projects := []ProjectSummary{}
	for len(queue) > 0 || active > 0 {
		var input chan string
		var next string
		if len(queue) > 0 {
			input, next = jobs, queue[0]
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case input <- next:
			queue = queue[1:]
			active++
		case result := <-results:
			active--
			if result.err != nil && !errors.Is(result.err, fs.ErrNotExist) && !errors.Is(result.err, fs.ErrPermission) {
				return nil, result.err
			}
			queue = append(queue, result.children...)
			if result.project != nil && (!opts.Deployed || result.project.Deployed) {
				projects = append(projects, *result.project)
			}
		}
	}
	sort.Slice(projects, func(i, j int) bool { return projects[i].Path < projects[j].Path })
	return projects, nil
}
