// Command imageflow-marks pre-renders the squares the window draws.
package main

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"

	"github.com/lllll081926i/imageflow-go/internal/iconkit"
	"github.com/lllll081926i/imageflow-go/internal/output"
)

func main() {
	out := flag.String("out", filepath.Join("internal", "brand", "marks"),
		"directory to write the mark squares into")
	flag.Parse()

	src, err := iconkit.Source()
	if err != nil {
		fmt.Fprintln(os.Stderr, "decode artwork:", err)
		os.Exit(1)
	}
	if err := os.MkdirAll(*out, 0o755); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}

	for _, size := range iconkit.MarkSizes {
		img := iconkit.RenderCorrected(src, size)
		if img == nil {
			fmt.Fprintf(os.Stderr, "%d: 渲染失败\n", size)
			os.Exit(1)
		}
		name := filepath.Join(*out, fmt.Sprintf("mark-%dx%d.png", size, size))
		if err := output.Atomic(name, func(f *os.File) error {
			_, err := f.Write(iconkit.EncodePNG(img))
			return err
		}); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		fmt.Printf("wrote %s\n", name)
	}
}
