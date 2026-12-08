package catalog

import (
	"context"
	"fmt"
	"sort"
	"sync"
)

type Kind string

const (
	KindPage   Kind = "page"
	KindSlides Kind = "slides"
	KindDocs   Kind = "docs"
)

type BuildContext struct {
	Context     context.Context
	ProjectRoot string
	WorkingDir  string
	OutputPath  string
	ThemeID     string
	NoTheme     bool
	Version     string
}

type CheckContext struct {
	Context     context.Context
	ProjectRoot string
	EntryPath   string
	HTML        []byte
}

type InitResult struct {
	EntryPath string
	Adopted   bool
	Scaffold  bool
}

type SiteOutput struct {
	RootDir    string
	EntryFile  string
	SingleFile bool
}

type KindSpec struct {
	ID         Kind
	Compilable bool
	Summary    string
}

type Handler interface {
	Spec() KindSpec
	Init(ctx BuildContext) (InitResult, error)
	Build(ctx BuildContext) (string, error)
	Check(ctx CheckContext) error
	SourceHash(projectRoot string) (string, error)
}

var (
	mu       sync.RWMutex
	registry = map[Kind]Handler{}
)

var canonicalOrder = []Kind{
	KindPage,
	KindSlides,
	KindDocs,
}

func Register(h Handler) {
	id := h.Spec().ID
	mu.Lock()
	defer mu.Unlock()
	if _, exists := registry[id]; exists {
		panic(fmt.Sprintf("catalog: duplicate kind registration %q", id))
	}
	registry[id] = h
}

func Lookup(id Kind) (Handler, bool) {
	mu.RLock()
	defer mu.RUnlock()
	h, ok := registry[id]
	return h, ok
}

func IsValidKind(id string) bool {
	for _, candidate := range canonicalOrder {
		if string(candidate) == id {
			return true
		}
	}
	return false
}

func NormalizeLegacyPreset(preset string) (Kind, bool) {
	switch preset {
	case "slides":
		return KindSlides, true
	case "archive":
		return KindDocs, true
	case "html", "pitch", "briefing", "architecture", "dossier", "prototype-lite", "prototype-full", "progress":
		return KindPage, true
	default:
		return "", false
	}
}

func MatchesStampKind(stampKind string, kind Kind) bool {
	if stampKind == string(kind) {
		return true
	}
	return kind == KindDocs && stampKind == "archive"
}

func AllIDs() []Kind {
	out := make([]Kind, len(canonicalOrder))
	copy(out, canonicalOrder)
	return out
}

func All() []Handler {
	mu.RLock()
	defer mu.RUnlock()
	out := make([]Handler, 0, len(registry))
	for _, h := range registry {
		out = append(out, h)
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].Spec().ID < out[j].Spec().ID
	})
	return out
}
