package main

import (
	"bytes"
	"fmt"
	"io/fs"
	"iter"
	"maps"
	"os"
	"path/filepath"
	"slices"
)

func searchForUsedIcons(workDir string, icons []faIcon) ([]faIcon, error) {
	usedIconsMap := map[string]faIcon{}

	for file, err := range fileWalkerIter(workDir) {
		if err != nil {
			return nil, fmt.Errorf("fileWalkerIter: %w", err)
		}

		for _, icon := range icons {
			if bytes.Contains(file, []byte(icon.name)) {
				usedIconsMap[icon.name] = icon
			}
		}
	}

	var usedIcons []faIcon = slices.Collect(maps.Values(usedIconsMap))
	return usedIcons, nil
}

func fileWalkerIter(root string) iter.Seq2[[]byte, error] {
	return func(yield func([]byte, error) bool) {
		err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			} else if d.IsDir() {
				return nil
			}

			contents, err := os.ReadFile(path)
			if err != nil {
				return fmt.Errorf("os.OpenFile: %w", err)
			}

			if !yield(contents, nil) {
				return fs.SkipAll
			}
			return nil
		})

		if err != nil {
			yield(nil, fmt.Errorf("filepath.WalkDir: %w", err))
		}
	}
}
