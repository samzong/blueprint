package main

import (
	"context"
	"fmt"
	"os"

	"charm.land/fang/v2"
	"github.com/samzong/blueprint/internal/version"
	"github.com/spf13/cobra"
)

func main() {
	if len(os.Args) == 2 && (os.Args[1] == "--version" || os.Args[1] == "-v") {
		fmt.Printf("blueprint %s\n", version.Version)
		return
	}

	root := &cobra.Command{
		Use:     "blueprint",
		Aliases: []string{"bp"},
		Short:   "Zero-Node single-binary Artifact engine for coding agents",
		Version: version.Version,
	}

	if err := fang.Execute(context.Background(), root, fang.WithVersion(version.Version)); err != nil {
		os.Exit(1)
	}
}
