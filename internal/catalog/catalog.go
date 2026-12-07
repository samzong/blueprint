package catalog

import (
	"context"
	"fmt"
	"sort"
	"sync"
)

type PresetID string

const (
	PresetHTML          PresetID = "html"
	PresetArchitecture  PresetID = "architecture"
	PresetPitch         PresetID = "pitch"
	PresetBriefing      PresetID = "briefing"
	PresetSlides        PresetID = "slides"
	PresetProgress      PresetID = "progress"
	PresetArchive       PresetID = "archive"
	PresetPrototypeLite PresetID = "prototype-lite"
	PresetPrototypeFull PresetID = "prototype-full"
	PresetDossier       PresetID = "dossier"
)

type DeliveryKind string

const (
	KindStaticSingle DeliveryKind = "static-single"
	KindStaticDir    DeliveryKind = "static-dir"
	KindBundledApp   DeliveryKind = "bundled-app"
)

type BuildContext struct {
	Context     context.Context
	ProjectRoot string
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

type SiteOutput struct {
	RootDir    string
	EntryFile  string
	SingleFile bool
}

type PresetSpec struct {
	ID                 PresetID
	Delivery           DeliveryKind
	SupportsUserTheme  bool
	SupportsOutputFlag bool
	CompiledSources    []string
	Summary            string
}

type Preset interface {
	Spec() PresetSpec
	Create(ctx BuildContext) (string, error)
	Check(ctx CheckContext) error
	StageSite(ctx BuildContext, dst string) (SiteOutput, error)
}

var (
	mu       sync.RWMutex
	registry = map[PresetID]Preset{}
)

var canonicalOrder = []PresetID{
	PresetHTML,
	PresetArchitecture,
	PresetPitch,
	PresetBriefing,
	PresetSlides,
	PresetProgress,
	PresetArchive,
	PresetPrototypeLite,
	PresetPrototypeFull,
	PresetDossier,
}

func Register(p Preset) {
	id := p.Spec().ID
	mu.Lock()
	defer mu.Unlock()
	if _, exists := registry[id]; exists {
		panic(fmt.Sprintf("catalog: duplicate preset registration %q", id))
	}
	registry[id] = p
}

func ResolveAlias(id string) PresetID {
	switch id {
	case "app":
		return PresetPrototypeFull
	case "deck":
		return PresetSlides
	default:
		return PresetID(id)
	}
}

func Lookup(id PresetID) (Preset, bool) {
	resolved := ResolveAlias(string(id))
	mu.RLock()
	defer mu.RUnlock()
	p, ok := registry[resolved]
	return p, ok
}

func IsValidPreset(id string) bool {
	for _, candidate := range canonicalOrder {
		if string(candidate) == id {
			return true
		}
	}
	return false
}

func AllIDs() []PresetID {
	out := make([]PresetID, len(canonicalOrder))
	copy(out, canonicalOrder)
	return out
}

func All() []Preset {
	mu.RLock()
	defer mu.RUnlock()
	out := make([]Preset, 0, len(registry))
	for _, p := range registry {
		out = append(out, p)
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].Spec().ID < out[j].Spec().ID
	})
	return out
}
