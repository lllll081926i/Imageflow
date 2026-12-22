package ui

import (
	"context"
	"image"

	"github.com/egoist/mygo"
	"github.com/lllll081926i/imageflow-go/internal/codec"
	"github.com/lllll081926i/imageflow-go/internal/paths"
)

func openSRGB(path string) (image.Image, error) {
	opened, err := codec.OpenSRGB(path)
	if err != nil {
		return nil, err
	}
	return opened.Image, nil
}

func openSRGBContext(ctx context.Context, path string) (image.Image, error) {
	opened, err := codec.OpenSRGBContext(ctx, path)
	if err != nil {
		return nil, err
	}
	return opened.Image, nil
}

func saveImage(img image.Image, path string, quality int) error {
	return codec.Save(img, path, codec.SaveOptions{Quality: quality, SRGB: true})
}

func saveImageContext(ctx context.Context, img image.Image, path string, quality int) error {
	return codec.SaveContext(ctx, img, path, codec.SaveOptions{Quality: quality, SRGB: true})
}

func loadPreviewImage(path string) (image.Image, error) {
	img, err := openSRGB(path)
	if err != nil {
		return nil, err
	}
	return fitForPreview(img), nil
}

func (a *App) pickImageInto(dst *string, done func()) {
	a.pickInto(dst, done, mygo.OpenDialogOptions{
		Parent: a.Window,
		Title:  "选择图片",
		Filters: []mygo.FileFilter{{
			Name:       "图片",
			Extensions: paths.ImageExtensions,
			MIMETypes:  []string{"image/*"},
		}},
	})
}

func (a *App) pickPDFInto(dst *string, done func()) {
	a.pickInto(dst, done, mygo.OpenDialogOptions{
		Parent: a.Window,
		Title:  "选择 PDF 文档",
		Filters: []mygo.FileFilter{{
			Name:       "PDF 文档",
			Extensions: []string{"pdf"},
			MIMETypes:  []string{"application/pdf"},
		}},
	})
}

func (a *App) pickLUT(dst *string, done func()) {
	a.pickInto(dst, done, mygo.OpenDialogOptions{
		Parent: a.Window,
		Title:  "选择 .cube 颜色表",
		Filters: []mygo.FileFilter{{
			Name:       "3D LUT",
			Extensions: []string{"cube"},
		}},
	})
}

func (a *App) pickCollageCell(t *CollageTool, cell int) {
	if a.Window == nil || t == nil || cell < 0 {
		return
	}
	go func() {
		chosen, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
			Parent:   a.Window,
			Title:    "替换这一格的图片",
			Multiple: false,
			Filters: []mygo.FileFilter{{
				Name:       "图片",
				Extensions: paths.ImageExtensions,
				MIMETypes:  []string{"image/*"},
			}},
		})
		if err != nil || len(chosen) == 0 {
			return
		}
		a.pickerMu.Lock()
		if t.pendingCells == nil {
			t.pendingCells = make(map[int]string)
		}
		t.pendingCells[cell] = chosen[0]
		a.pickerMu.Unlock()
		a.Invalidate()
	}()
}

func (a *App) pickInto(dst *string, done func(), opts mygo.OpenDialogOptions) {
	if a.Window == nil || dst == nil {
		return
	}
	opts.Parent = a.Window
	go func() {
		chosen, err := mygo.Dialog.Open(opts)
		if err != nil || len(chosen) == 0 {
			return
		}
		a.pickerMu.Lock()
		if a.pendingPicker == nil {
			a.pendingPicker = map[*string]string{}
		}
		a.pendingPicker[dst] = chosen[0]
		if done != nil {
			a.pendingDone = append(a.pendingDone, done)
		}
		a.pickerMu.Unlock()
		a.Invalidate()
	}()
}
