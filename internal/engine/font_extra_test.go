package engine

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestExtraFontFilesAreSelectable(t *testing.T) {
	// Find one real system font to register as a user-imported font.
	fontIndexOnce.Do(buildFontIndex)
	var sample string
	for _, dir := range fontDirs {
		_ = filepath.WalkDir(dir, func(p string, d os.DirEntry, err error) error {
			if err != nil || d.IsDir() || sample != "" {
				return nil
			}
			ext := strings.ToLower(filepath.Ext(p))
			if ext == ".ttf" || ext == ".otf" {
				sample = p
			}
			return nil
		})
		if sample != "" {
			break
		}
	}
	if sample == "" {
		t.Skip("本机没有可用的 TTF/OTF 字体")
	}
	label := strings.TrimSuffix(filepath.Base(sample), filepath.Ext(sample))
	defer SetExtraFontFiles(nil)
	SetExtraFontFiles([]string{sample, filepath.Join(t.TempDir(), "missing.ttf"), sample + ".txt"})
	fonts := AvailableFonts()
	found := false
	for _, family := range fonts {
		if family == label {
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("AvailableFonts 未包含自定义字体 %q：%v", label, fonts)
	}
	path, err := resolveFontPath(label, false)
	if err != nil || path != sample {
		t.Fatalf("resolveFontPath(%q) = %q / %v, want %q", label, path, err, sample)
	}
	face, err := FontFace(label, 14, 72, false)
	if err != nil || face == nil {
		t.Fatalf("FontFace(%q) = %v / %v", label, face, err)
	}
}
