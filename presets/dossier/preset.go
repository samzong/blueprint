package dossier

import (
	"github.com/samzong/blueprint/internal/catalog"
	"github.com/samzong/blueprint/presets/prototype"
)

type Preset struct{ prototype.App }

func init() { catalog.Register(New()) }

func New() Preset { return Preset{App: prototype.App{ID: catalog.PresetDossier}} }
