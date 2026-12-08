package diagram

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/samzong/blueprint/internal/svgkit"
	"github.com/samzong/blueprint/internal/workspace"
)

type protectedInput struct {
	path  string
	label string
}

func Export(ctx context.Context, targetPath string, format string, outputPath string) (string, error) {
	if err := checkContext(ctx); err != nil {
		return "", err
	}

	fmtLower := strings.ToLower(strings.TrimSpace(format))
	if fmtLower != "svg" && fmtLower != "png" {
		return "", fmt.Errorf("unsupported export format %q: expected svg or png", format)
	}

	absTarget, err := filepath.Abs(targetPath)
	if err != nil {
		return "", err
	}
	info, err := os.Lstat(absTarget)
	if err != nil {
		return "", err
	}
	if info.Mode()&os.ModeSymlink != 0 {
		return "", fmt.Errorf("%s: target must not be a symbolic link", targetPath)
	}

	var src Source
	var protected []protectedInput
	defaultDir := filepath.Dir(absTarget)
	defaultStem := "diagram"

	if info.IsDir() {
		defaultDir = absTarget
		diagramFile := filepath.Join(absTarget, "src", "diagram.svg")
		if _, lerr := os.Lstat(diagramFile); lerr == nil {
			root, err := workspace.OpenSafeRoot(absTarget)
			if err != nil {
				return "", err
			}
			raw, rerr := workspace.ReadRegularFile(root, "src/diagram.svg", 0)
			root.Close()
			if rerr != nil {
				return "", rerr
			}
			src, err = ParseSource(raw, diagramFile)
			if err != nil {
				return "", err
			}
			protected = append(protected, protectedInput{path: diagramFile, label: "diagram source"})
		} else {
			entryFile := filepath.Join(absTarget, "index.html")
			htmlBytes, rerr := readRegularHostFile(entryFile)
			if rerr != nil {
				return "", rerr
			}
			svgBytes, eerr := extractDiagramSVG(htmlBytes, entryFile)
			if eerr != nil {
				return "", eerr
			}
			src, err = ParseSource(svgBytes, entryFile)
			if err != nil {
				return "", err
			}
			protected = append(protected, protectedInput{path: entryFile, label: "HTML entry"})
		}
	} else {
		raw, rerr := readRegularHostFile(absTarget)
		if rerr != nil {
			return "", rerr
		}
		if strings.EqualFold(filepath.Ext(absTarget), ".svg") {
			src, err = ParseSource(raw, absTarget)
			if err != nil {
				return "", err
			}
			stem := strings.TrimSuffix(filepath.Base(absTarget), filepath.Ext(absTarget))
			if stem != "" {
				defaultStem = stem
			}
			protected = append(protected, protectedInput{path: absTarget, label: "diagram source"})
		} else {
			svgBytes, eerr := extractDiagramSVG(raw, absTarget)
			if eerr != nil {
				return "", eerr
			}
			src, err = ParseSource(svgBytes, absTarget)
			if err != nil {
				return "", err
			}
			protected = append(protected, protectedInput{path: absTarget, label: "HTML entry"})
			if project, ferr := workspace.FindProject(absTarget); ferr == nil {
				canonicalFile := filepath.Join(project.Root, "src", "diagram.svg")
				if _, lerr := os.Lstat(canonicalFile); lerr == nil {
					protected = append(protected, protectedInput{path: canonicalFile, label: "diagram source"})
				}
			}
		}
	}

	outFile := filepath.Join(defaultDir, defaultStem+"."+fmtLower)
	if fmtLower == "svg" && !info.IsDir() && strings.EqualFold(filepath.Ext(absTarget), ".svg") && strings.TrimSpace(outputPath) == "" {
		outFile = filepath.Join(defaultDir, defaultStem+".export.svg")
	}
	if strings.TrimSpace(outputPath) != "" {
		outFile, err = filepath.Abs(outputPath)
		if err != nil {
			return "", err
		}
	}

	var payload []byte
	if fmtLower == "svg" {
		payload = []byte("<?xml version=\"1.0\" encoding=\"UTF-8\"?>\n" + src.SVG + "\n")
	} else {
		payload, err = svgkit.RenderPNG(ctx, []byte(src.SVG), svgkit.RenderOptions{})
		if err != nil {
			return "", err
		}
	}

	if err := writeProtectedOutput(protected, outFile, payload); err != nil {
		return "", err
	}
	return outFile, nil
}

func writeProtectedOutput(protected []protectedInput, outputFile string, content []byte) error {
	outDir := filepath.Dir(outputFile)
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		return err
	}

	if info, lerr := os.Lstat(outputFile); lerr == nil {
		if info.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("output must not be a symbolic link: %s", outputFile)
		}
		outReal, rerr := filepath.EvalSymlinks(outputFile)
		if rerr != nil {
			return rerr
		}
		for _, p := range protected {
			pReal, perr := filepath.EvalSymlinks(p.path)
			if perr != nil {
				continue
			}
			pInfo, serr := os.Stat(pReal)
			if serr != nil {
				continue
			}
			if outReal == pReal || os.SameFile(info, pInfo) {
				return fmt.Errorf("output must not overwrite the %s", p.label)
			}
		}
	} else if !errors.Is(lerr, fs.ErrNotExist) {
		return lerr
	}

	root, err := workspace.OpenSafeRoot(outDir)
	if err != nil {
		return err
	}
	defer root.Close()
	return workspace.AtomicWrite(root, filepath.Base(outputFile), content, 0o644)
}
