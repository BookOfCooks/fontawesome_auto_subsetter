package main

import (
	"fmt"
	"io/fs"
	"iter"
	"maps"
	"os"
	"path/filepath"
	"slices"
)

type fileWalker struct {
	errs []error
}

func searchForUsedIcons(workDir string, icons []faIcon) ([]faIcon, error) {
	usedIconsMap := map[string]faIcon{}
	walker := &fileWalker{}

	skipDirs := []string{".git", "node_modules"}
	skipExts := []string{".mp3", ".mp4", ".m4a", ".ttf", ".woff", ".woff2", ".eot", ".jpg", ".png", ".svg", ".gif", ".jpeg", ".ico"}

	for file, err := range walker.createIter(workDir, skipDirs, skipExts) {
		if err != nil {
			return nil, fmt.Errorf("walker.createIter: %w", err)
		}

		words := scanWords(file)
		for _, icon := range icons {
			if slices.Contains(words, icon.name) {
				usedIconsMap[icon.name] = icon
			}
		}
	}

	if len(walker.errs) > 0 {
		const colorRed = "\033[31m"
		const colorReset = "\033[0m"
		fmt.Println(colorRed+"Failed to read", len(walker.errs), "files", colorReset)
	}

	var usedIcons []faIcon = slices.Collect(maps.Values(usedIconsMap))
	return usedIcons, nil
}

// Scans a file for "fa-" words such as "fa-home", "fa-user", etc
func scanWords(file []byte) []string {
	words := []string{}

	for i := 0; i < len(file)-2; i++ {
		// Fast inline check for "fa-"
		if file[i] != 'f' || file[i+1] != 'a' || file[i+2] != '-' {
			continue
		}

		start := i
		i += 3

		for i < len(file) {
			c := file[i]

			if (c >= 'a' && c <= 'z') ||
				(c >= 'A' && c <= 'Z') ||
				(c >= '0' && c <= '9') ||
				c == '-' {
				i++
				continue
			}

			break
		}

		words = append(words, string(file[start:i]))
	}

	return words
}

func (walker *fileWalker) createIter(root string, skipDirs []string, skipExts []string) iter.Seq2[[]byte, error] {
	return func(yield func([]byte, error) bool) {
		err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			} else if d.IsDir() {
				if slices.Contains(skipDirs, d.Name()) {
					return filepath.SkipDir
				}
				return nil
			} else if ext := filepath.Ext(path); ext == "" || slices.Contains(skipExts, ext) {
				return nil
			}

			contents, err := os.ReadFile(path)
			if err != nil {
				walker.errs = append(walker.errs, fmt.Errorf("os.ReadFile: %w", err))
				return nil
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
