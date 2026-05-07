package main

import (
	"bytes"
	"context"
	"embed"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	_ "embed"

	"github.com/WaylonWalker/markata-go/pkg/csspurge"
	"github.com/tdewolff/font"
	"github.com/tdewolff/minify"
	cssminify "github.com/tdewolff/minify/css"
	"github.com/urfave/cli/v3"
)

//go:embed fontawesome
var fontawesomeFS embed.FS

func main() {
	cmd := &cli.Command{
		Name:    "FontAwesome",
		Usage:   "Minify your CSS and font files to include only the FontAwesome icons you use.",
		Version: "v1.0.0",
		Action: func(ctx context.Context, command *cli.Command) error {
			return run()
		},
	}

	if err := cmd.Run(context.Background(), os.Args); err != nil {
		log.Fatal(err)
	}
}

func run() error {
	htmlPath := ""
	fontPaths := []string{
		"fontawesome/webfonts/fa-regular-400.ttf",
		"fontawesome/webfonts/fa-solid-900.ttf",
		"fontawesome/webfonts/fa-brands-400.ttf",
		"fontawesome/webfonts/fa-v4compatibility.ttf",
	}

	fonts, err := parseFonts(fontPaths)
	if err != nil {
		return fmt.Errorf("parseFontawesomeFonts: %w", err)
	}

	return fmt.Errorf("Completed parsing fonts successfully")

	purgedCSS, err := minifyCSS(htmlPath)
	if err != nil {
		return fmt.Errorf("writeMinifiedCSS: %w", err)
	}

	foundUnicodes, err := extractUsedIconCode(purgedCSS)
	if err != nil {
		return fmt.Errorf("extractUsedIconCode: %w", err)
	}

	subsettedFonts, err := subsetFonts(fonts, foundUnicodes)
	if err != nil {
		return fmt.Errorf("subsetFonts: %w", err)
	}

	if err := saveFiles(purgedCSS, subsettedFonts, fontPaths); err != nil {
		return fmt.Errorf("saveFiles: %w", err)
	}

	return nil
}

func parseFonts(fontPaths []string) ([]*font.SFNT, error) {
	fonts := []*font.SFNT{}
	for _, fontPath := range fontPaths {
		font, err := parseFont(fontPath)
		if err != nil {
			return nil, fmt.Errorf("parseFont(%s): %w", fontPath, err)
		}
		fonts = append(fonts, font)
	}

	return fonts, nil
}

func parseFont(fontpath string) (*font.SFNT, error) {
	fontBytes, err := fontawesomeFS.ReadFile(fontpath)
	if err != nil {
		return nil, fmt.Errorf("fontawesomeFS.ReadFile: %w", err)
	}

	sfnt, err := font.ParseSFNT(fontBytes, 0) // 0 is the first index for TTC fonts
	if err != nil {
		return nil, fmt.Errorf("font.ParseSFNT: %w", err)
	}

	return sfnt, nil
}

func minifyCSS(htmlPath string) (string, error) {
	used := csspurge.NewUsedSelectors()
	if err := csspurge.ScanHTML(htmlPath, used); err != nil {
		return "", fmt.Errorf("csspurge.ScanHTML: %w", err)
	}

	fontawesomeCSS, err := os.ReadFile("fontawesome/css/all.css")
	if err != nil {
		return "", fmt.Errorf("os.ReadFile fontawesome/css/all.css: %w", err)
	}

	purged, _ := csspurge.PurgeCSS(string(fontawesomeCSS), used, csspurge.PurgeOptions{})

	buf := bytes.NewBuffer(nil)
	if err := cssminify.Minify(minify.New(), buf, strings.NewReader(purged), map[string]string{}); err != nil {
		return "", fmt.Errorf("cssminify.Minify: %w", err)
	}

	return buf.String(), nil
}

func extractUsedIconCode(css string) ([]rune, error) {
	matcher := regexp.MustCompile(`--fa:\s*"\\([a-zA-Z0-9]+)"`)
	foundUnicodes := []rune{}
	for _, match := range matcher.FindAllStringSubmatch(css, -1) {
		hex, err := unicodeHexToUint16(match[1])
		if err != nil {
			return nil, fmt.Errorf("unicodeHexToUint16(%s): %w", string(rune(hex)), err)
		}
		foundUnicodes = append(foundUnicodes, rune(hex))
	}
	return foundUnicodes, nil
}

func unicodeHexToUint16(s string) (uint16, error) {
	v, err := strconv.ParseUint(s, 16, 16)
	if err != nil {
		return 0, err
	}
	return uint16(v), nil
}

func subsetFonts(fonts []*font.SFNT, foundUnicodes []rune) ([]*font.SFNT, error) {
	subsettedFonts := []*font.SFNT{}

	for _, sfFont := range fonts {
		glpyhIds := []uint16{}
		for _, unicode := range foundUnicodes {
			if id := sfFont.GlyphIndex(unicode); id != 0 {
				glpyhIds = append(glpyhIds, id)
			}
		}

		fontName := sfFont.CFF.TopDICT().FullName
		fmt.Printf("%s:	Using %d out of %d glyphs\n", fontName, len(glpyhIds), sfFont.NumGlyphs())

		newFont, err := sfFont.Subset(glpyhIds, font.SubsetOptions{Tables: font.KeepMinTables})
		if err != nil {
			return nil, fmt.Errorf("subsetting '%s' failed: %w", fontName, err)
		}
		subsettedFonts = append(subsettedFonts, newFont)
	}

	return subsettedFonts, nil
}

func saveFiles(allMinCss string, subsettedFonts []*font.SFNT, originalFontPaths []string) error {
	if err := os.MkdirAll("tmp/project/fontawesome/css", 0755); err != nil {
		return fmt.Errorf("os.MkdirAll: %w", err)
	}

	if err := os.MkdirAll("tmp/project/fontawesome/webfonts", 0755); err != nil {
		return fmt.Errorf("os.MkdirAll: %w", err)
	}

	if err := os.WriteFile("tmp/project/fontawesome/css/all.min.css", []byte(allMinCss), 0644); err != nil {
		return fmt.Errorf("os.WriteFile: %w", err)
	}

	for i, fontPath := range originalFontPaths {
		subsettedFont := subsettedFonts[i]
		filename := strings.TrimSuffix(filepath.Base(fontPath), filepath.Ext(fontPath))
		savePath := filepath.Join("tmp/project/fontawesome/webfonts", filename+".woff2")

		woff2Bytes, err := subsettedFont.WriteWOFF2()
		if err != nil {
			return fmt.Errorf("subsettedFont.WriteWOFF2(%s): %w", fontPath, err)
		}

		if err := os.WriteFile(savePath, woff2Bytes, 0644); err != nil {
			return fmt.Errorf("os.WriteFile(%s): %w", savePath, err)
		}
	}

	return nil
}
