package main

import (
	"bytes"
	"context"
	"embed"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	_ "embed"

	"github.com/aymerick/douceur/css"
	"github.com/aymerick/douceur/parser"
	"github.com/tdewolff/font"
	"github.com/tdewolff/minify"
	cssminify "github.com/tdewolff/minify/css"
	"github.com/urfave/cli/v3"
)

type faIcon struct {
	name string
	code rune
}

//go:embed fontawesome
var fontawesomeFS embed.FS

func main() {
	cmd := &cli.Command{
		Name:      "FontAwesome",
		Usage:     "Minify your CSS and font files to include only the FontAwesome icons you use.",
		Version:   "v1.0.0",
		ArgsUsage: "[workDir] [outDir]",
		Action: func(ctx context.Context, command *cli.Command) error {
			workDir := command.Args().Get(0)
			if workDir == "" {
				return fmt.Errorf("missing work directory, please specify one, for example: [fontawesome_auto_subsetter ./src ./dist/fontawesome]")
			}

			outDir := command.Args().Get(1)
			if outDir == "" {
				return fmt.Errorf("missing output directory, please specify one, for example: [fontawesome_auto_subsetter ./src ./dist/fontawesome]")
			}
			return run(workDir, outDir)
		},
	}

	if err := cmd.Run(context.Background(), os.Args); err != nil {
		log.Fatal(err)
	}
}

func run(workDir string, outDir string) error {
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

	availableIcons, err := findFaIcons()
	if err != nil {
		return fmt.Errorf("findFaIcons: %w", err)
	}

	usedIcons, err := searchForUsedIcons(workDir, availableIcons)
	if err != nil {
		return fmt.Errorf("searchForUsedIcons: %w", err)
	}

	purgedCSS, err := minifyCSS(usedIcons)
	if err != nil {
		return fmt.Errorf("minifyCSS: %w", err)
	}

	foundUnicodes := []rune{}
	for _, icon := range usedIcons {
		foundUnicodes = append(foundUnicodes, icon.code)
	}

	subsettedFonts, err := subsetFonts(fonts, foundUnicodes)
	if err != nil {
		return fmt.Errorf("subsetFonts: %w", err)
	}

	if err := saveFiles(outDir, purgedCSS, subsettedFonts, fontPaths); err != nil {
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

// Finds all fontawewsome icons (such as fa-user, fa-business-time, etc) by finding rules in
// fontawesome/css/all.css that contain a "--fa: " declaration
func findFaIcons() ([]faIcon, error) {
	allCSS, err := fontawesomeFS.ReadFile("fontawesome/css/all.css")
	if err != nil {
		return nil, fmt.Errorf("fontawesomeFS.ReadFile: %w", err)
	}

	stylesheet, err := parser.Parse(string(allCSS))
	if err != nil {
		return nil, fmt.Errorf("parser.Parse: %w", err)
	}

	icons := []faIcon{}

	for _, rule := range stylesheet.Rules {
		if rule.Kind != css.QualifiedRule {
			continue
		} else if len(rule.Selectors) != 1 || !strings.HasPrefix(rule.Selectors[0], ".fa-") { // we're looking for selectors like [.fa-buy-n-large]
			continue
		} else if len(rule.Declarations) != 1 { // we're looking for declarations with a single [--fa: "value"] declaration{
			continue
		} else if rule.Declarations[0].Property != "--fa" {
			continue
		}

		faCode := rule.Declarations[0].Value // sample: "\e06c" or "\30 " or "\!"
		faCode = strings.Trim(faCode, `"\`)
		faCode = strings.TrimSpace(faCode)

		var codePoint uint64

		if len(faCode) > 1 {
			codePoint, err = strconv.ParseUint(faCode, 16, 16)
			if err != nil {
				return nil, fmt.Errorf("strconv.ParseUint(%s): %w", faCode, err)
			}
		} else {
			codePoint = uint64(faCode[0])
		}

		icons = append(icons, faIcon{
			name: rule.Selectors[0][1:],
			code: rune(codePoint),
		})
	}

	return icons, nil
}

func minifyCSS(icons []faIcon) (string, error) {
	allCSS, err := fontawesomeFS.ReadFile("fontawesome/css/all.css")
	if err != nil {
		return "", fmt.Errorf("fontawesomeFS.ReadFile: %w", err)
	}

	stylesheet, err := parser.Parse(string(allCSS))
	if err != nil {
		return "", fmt.Errorf("parser.Parse: %w", err)
	}

	keepRules := []*css.Rule{}

	iconNames := []string{}
	for _, icon := range icons {
		iconNames = append(iconNames, icon.name)
	}

	for _, rule := range stylesheet.Rules {
		if !isFaRule(rule) {
			keepRules = append(keepRules, rule)
			continue
		}

		ruleIconName := rule.Selectors[0][1:] // example: fa-user
		if slices.Contains(iconNames, ruleIconName) {
			keepRules = append(keepRules, rule)
		}
	}

	stylesheet.Rules = keepRules
	in := strings.NewReader(stylesheet.String())
	out := bytes.NewBuffer(nil)

	if err := cssminify.Minify(minify.New(), out, in, nil); err != nil {
		return "", fmt.Errorf("cssminify.Minify: %w", err)
	}

	return out.String(), nil
}

// Returns true if the rule is a Font Awesome icon rule such as:
//
//	.fa-user {
//	  --fa: "\f007";
//	}
func isFaRule(rule *css.Rule) bool {
	if rule.Kind != css.QualifiedRule {
		return false
	}
	if len(rule.Selectors) != 1 {
		return false
	}
	if !strings.HasPrefix(rule.Selectors[0], ".fa-") { // we're looking for selectors like [.fa-buy-n-large]
		return false
	}
	if len(rule.Declarations) != 1 { // we're looking for declarations with a single [--fa: "value"] declaration{
		return false
	}
	if rule.Declarations[0].Property != "--fa" {
		return false
	}
	return true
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

func saveFiles(outDir string, allMinCss string, subsettedFonts []*font.SFNT, originalFontPaths []string) error {
	cssDir := filepath.Join(outDir, "css")
	fontsDir := filepath.Join(outDir, "webfonts")

	if err := os.MkdirAll(cssDir, 0755); err != nil {
		return fmt.Errorf("os.MkdirAll CSS: %w", err)
	}

	if err := os.MkdirAll(fontsDir, 0755); err != nil {
		return fmt.Errorf("os.MkdirAll WEBFONTS: %w", err)
	}

	if err := os.WriteFile(filepath.Join(cssDir, "all.min.css"), []byte(allMinCss), 0644); err != nil {
		return fmt.Errorf("os.WriteFile: %w", err)
	}

	for i, fontPath := range originalFontPaths {
		subsettedFont := subsettedFonts[i]
		filename := strings.TrimSuffix(filepath.Base(fontPath), filepath.Ext(fontPath))
		savePath := filepath.Join(fontsDir, filename+".woff2")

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
