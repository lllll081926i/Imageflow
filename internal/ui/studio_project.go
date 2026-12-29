package ui

import (
	"archive/zip"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/egoist/mygo"
	myui "github.com/egoist/mygo/ui"
	"github.com/lllll081926i/imageflow-go/internal/codec"
	"github.com/lllll081926i/imageflow-go/internal/engine"
	"github.com/lllll081926i/imageflow-go/internal/icons"
)

const projectBudget = 512 << 20
const projectIndex = "canvas-v1.json"

// 工程内仅保存资源编号。同一张图被多层引用时只写入一次。
func saveStudioProject(ctx context.Context, path string, snap studioSnapshot) error {
	snap.Layers = append([]engine.CanvasLayer(nil), snap.Layers...)
	return codec.WriteAtomic(path, func(f *os.File) error {
		z := zip.NewWriter(f)
		assets := map[string]string{}
		remaining := int64(projectBudget)
		for i := range snap.Layers {
			if err := ctx.Err(); err != nil {
				return err
			}
			layer := &snap.Layers[i]
			if layer.Kind != engine.LayerImage && layer.Kind != "" {
				layer.Path = ""
				continue
			}
			src := layer.Path
			if !isQueueableImagePath(src) {
				return fmt.Errorf("第 %d 层缺少图片", i+1)
			}
			if assets[src] == "" {
				name := fmt.Sprintf("images/%04d%s", len(assets), strings.ToLower(filepath.Ext(src)))
				dst, err := z.CreateHeader(&zip.FileHeader{Name: name, Method: zip.Store})
				if err != nil {
					return err
				}
				in, err := os.Open(src)
				if err != nil {
					return err
				}
				n, err := io.Copy(dst, io.LimitReader(in, remaining+1))
				in.Close()
				if err != nil {
					return err
				}
				remaining -= n
				if remaining < 0 {
					return fmt.Errorf("工程素材合计超过 512 MB")
				}
				assets[src] = name
			}
			layer.Path = assets[src]
		}
		index, err := z.Create(projectIndex)
		if err != nil {
			return err
		}
		data, err := json.Marshal(snap)
		if err != nil {
			return err
		}
		if len(data) > 4<<20 || len(snap.Layers) > 1024 {
			return fmt.Errorf("工程图层或文字过多")
		}
		if _, err = index.Write(data); err != nil {
			return err
		}
		return z.Close()
	})
}

func loadStudioProject(ctx context.Context, path, cache string) (studioSnapshot, error) {
	var snap studioSnapshot
	z, err := zip.OpenReader(path)
	if err != nil {
		return snap, err
	}
	defer z.Close()
	index, err := z.Open(projectIndex)
	if err != nil {
		return snap, fmt.Errorf("找不到画布信息")
	}
	data, err := io.ReadAll(io.LimitReader(index, (4<<20)+1))
	index.Close()
	if err != nil || len(data) > 4<<20 || json.Unmarshal(data, &snap) != nil || snap.Width < 64 || snap.Width > 6000 || snap.Height < 64 || snap.Height > 6000 || len(snap.Layers) > 1024 {
		return snap, fmt.Errorf("画布信息无效")
	}
	if err := os.MkdirAll(cache, 0700); err != nil {
		return snap, err
	}
	assets := map[string]string{}
	remaining := int64(projectBudget)
	for i := range snap.Layers {
		if err := ctx.Err(); err != nil {
			return snap, err
		}
		layer := &snap.Layers[i]
		if layer.W <= 0 || layer.H <= 0 || layer.W > 6000 || layer.H > 6000 {
			return snap, fmt.Errorf("第 %d 层尺寸无效", i+1)
		}
		if layer.Kind == engine.LayerShape || layer.Kind == engine.LayerText {
			layer.Path = ""
			continue
		}
		name := layer.Path
		if (layer.Kind != "" && layer.Kind != engine.LayerImage) || !strings.HasPrefix(name, "images/") || !isQueueableImagePath(name) {
			return snap, fmt.Errorf("第 %d 层素材无效", i+1)
		}
		if assets[name] == "" {
			in, err := z.Open(name)
			if err != nil {
				return snap, err
			}
			// 以内容摘要复用素材。缓存路径只使用本机生成的名称和图片扩展名。
			digest := sha256.New()
			n, err := io.Copy(digest, io.LimitReader(in, remaining+1))
			in.Close()
			if err != nil {
				return snap, err
			}
			remaining -= n
			if remaining < 0 {
				return snap, fmt.Errorf("工程素材合计超过 512 MB")
			}
			target := filepath.Join(cache, fmt.Sprintf("%x%s", digest.Sum(nil), strings.ToLower(filepath.Ext(name))))
			if info, err := os.Stat(target); err != nil || info.Size() != n {
				err = codec.WriteAtomic(target, func(dst *os.File) error {
					src, err := z.Open(name)
					if err != nil {
						return err
					}
					defer src.Close()
					_, err = io.Copy(dst, io.LimitReader(src, n+1))
					return err
				})
				if err != nil {
					return snap, err
				}
			}
			if _, _, _, err := probeInput(target); err != nil {
				return snap, fmt.Errorf("第 %d 层图片不可读", i+1)
			}
			assets[name] = target
		}
		layer.Path = assets[name]
	}
	return snap, nil
}

func (t *CollageStudioTool) projectAction(a *App, save bool, refresh func()) {
	if a.Window == nil {
		return
	}
	if _, busy, _ := t.projectJob.snapshot(); busy {
		return
	}
	window := a.Window
	fromHome := !save && a.ShowHome
	original := t.snapshotStudio()
	filters := []mygo.FileFilter{{Name: "ImageFlow 画布工程", Extensions: []string{"iflow"}}}
	t.projectJob.requestWithApply(a, fmt.Sprint(time.Now().UnixNano()), func(ctx context.Context) (studioSnapshot, error) {
		if save {
			path, err := mygo.Dialog.Save(mygo.SaveDialogOptions{Parent: window, Title: "保存画布工程", DefaultPath: "画布.iflow", Filters: filters})
			if err != nil || path == "" {
				return studioSnapshot{}, err
			}
			if !strings.EqualFold(filepath.Ext(path), ".iflow") {
				return studioSnapshot{}, fmt.Errorf("请使用 .iflow 扩展名")
			}
			return original, saveStudioProject(ctx, path, original)
		}
		files, err := mygo.Dialog.Open(mygo.OpenDialogOptions{Parent: window, Title: "打开画布工程", Filters: filters})
		if err != nil || len(files) == 0 {
			return studioSnapshot{}, err
		}
		dir, err := os.UserCacheDir()
		if err != nil {
			return studioSnapshot{}, err
		}
		return loadStudioProject(ctx, files[0], filepath.Join(dir, "ImageFlow", "studio"))
	}, func(snap studioSnapshot, err error) {
		if err != nil {
			a.SetStatus("工程操作失败：" + err.Error())
			return
		}
		if snap.Width == 0 {
			return
		}
		if save {
			a.SetStatus("已保存工程和图片素材")
			return
		}
		if a.ShowHome != fromHome || (!fromHome && a.ActiveTool() != t) || a.ShowSettings || !studioSnapshotsEqual(original, t.snapshotStudio()) {
			a.SetStatus("画布已变化，请重新打开工程")
			return
		}
		t.recordHistory()
		t.applyStudioSnapshot(snap)
		t.preset = ""
		t.recordHistory()
		if fromHome {
			a.openTool(a.toolIndex(ToolStudio))
		} else {
			refresh()
			a.syncPanelControls()
		}
		a.SetStatus("已打开工程，可撤销返回原画布")
	})
}

func (t *CollageStudioTool) alignMenu(a *App, st style, refresh func()) {
	compactGhostButton(st, "对齐画布", icons.ChevronDown(), nil).Menu(func(m *myui.Menu) {
		for i, s := range []string{"左对齐", "水平居中", "右对齐", "顶部对齐", "垂直居中", "底部对齐"} {
			m.Item(s).OnClick(func() {
				if t.selected < 0 || t.selected >= len(t.layers) {
					return
				}
				l := &t.layers[t.selected]
				if l.Locked {
					a.SetStatus("请先解锁图层")
					return
				}
				t.recordHistory()
				if i < 3 {
					l.X = (t.width - l.W) * float64(i) / 2
				} else {
					l.Y = (t.height - l.H) * float64(i-3) / 2
				}
				t.recordHistory()
				refresh()
				a.syncPanelControls()
			})
		}
	})
}
