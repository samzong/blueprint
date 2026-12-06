package shell

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/samzong/blueprint/internal/catalog"
	"github.com/samzong/blueprint/internal/workspace"
)

type Logo struct {
	Src string `json:"src"`
	Alt string `json:"alt"`
}
type Brand struct {
	Label string `json:"label"`
	Logos []Logo `json:"logos"`
}
type Locale struct {
	Lang    string `json:"lang"`
	Label   string `json:"label"`
	Source  string `json:"source"`
	Title   string `json:"title"`
	Content string `json:"-"`
}
type Config struct {
	Title        string          `json:"title"`
	Lang         string          `json:"lang"`
	Theme        string          `json:"theme"`
	Brand        json.RawMessage `json:"brand"`
	BrandLogo    string          `json:"brandLogo"`
	BrandTagline string          `json:"brandTagline"`
	BrandURL     string          `json:"brandUrl"`
	Date         string          `json:"date"`
	Footer       string          `json:"footer"`
	Locales      []Locale        `json:"locales"`
	SlideNumbers *bool           `json:"slideNumbers"`
}

type Document struct {
	ID            string
	Config        Config
	Brand         Brand
	Hash          string
	Dependencies  string
	Labels        string
	CSS           []string
	Scripts       []string
	Content       string
	Locales       []Locale
	ThemeID       string
	ThemeMetadata string
}

func Read(root *os.Root, name string) ([]byte, error) {
	return workspace.ReadRegularFile(root, filepath.FromSlash(name), 0)
}

func Load(root *os.Root, id string) (Config, error) {
	var cfg Config
	raw, err := Read(root, "src/"+id+".json")
	if err != nil {
		return cfg, err
	}
	if err := json.Unmarshal(raw, &cfg); err != nil {
		return cfg, fmt.Errorf("src/%s.json: %w", id, err)
	}
	if strings.TrimSpace(cfg.Title) == "" {
		return cfg, fmt.Errorf("src/%s.json: title is required", id)
	}
	if cfg.Lang == "" {
		cfg.Lang = "en"
	}
	return cfg, nil
}

func (c Config) ReadBrand() (Brand, error) {
	var b Brand
	if len(c.Brand) == 0 || bytes.Equal(c.Brand, []byte("null")) {
		return b, nil
	}
	if c.Brand[0] == '"' {
		return b, json.Unmarshal(c.Brand, &b.Label)
	}
	return b, json.Unmarshal(c.Brand, &b)
}

func SourceFiles(root *os.Root, extra []string) ([]string, error) {
	files := append([]string(nil), extra...)
	for _, dir := range []string{"src", ".blueprint/theme"} {
		if _, err := root.Lstat(dir); err != nil {
			if dir != "src" && os.IsNotExist(err) {
				continue
			}
			return nil, err
		}
		err := fs.WalkDir(root.FS(), dir, func(name string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if d.Type()&os.ModeSymlink != 0 {
				return fmt.Errorf("%s: source symlinks are not supported", name)
			}
			if !d.IsDir() {
				files = append(files, name)
			}
			return nil
		})
		if err != nil {
			return nil, err
		}
	}
	return files, nil
}

func Spec(id catalog.PresetID, source string) catalog.PresetSpec {
	return catalog.PresetSpec{ID: id, Delivery: catalog.KindStaticSingle, SupportsUserTheme: true, SupportsOutputFlag: true, CompiledSources: []string{"src/" + string(id) + ".json", "src/" + source, "src/style.css"}, Summary: "Portable presentation with project-owned styles"}
}
