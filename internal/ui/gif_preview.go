package ui

import (
	"context"
	"fmt"
	"image"
	"os"
	"sync"
	"time"

	s "github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"github.com/lllll081926i/imageflow-go/internal/icons"

	"github.com/lllll081926i/imageflow-go/internal/engine"
)

// gifTimelineState isolates GIF/APNG/WebP/MP4 frame scrubbing and playback preview from GIFTool form parameters.
type gifTimelineState struct {
	animJob     studioJob[*engine.Animation]
	mp4Job      studioJob[image.Image]
	bmp         bitmapSlot
	handle      myui.Element
	barHandle   myui.Element
	frameIdx    int
	videoSec    float64
	playing     bool
	dragging    bool
	lastPath    string
	rev         *myui.Signal[uint64]
	playMu      sync.Mutex
	loop        *myui.FrameLoop
	playDelays  []int
	playElapsed time.Duration
}

func (g *gifTimelineState) stopAll() {
	g.stopPlayback()
	g.animJob.stop()
	g.mp4Job.stop()
	g.bmp.clear()
}

func (g *gifTimelineState) stopPlayback() {
	g.playMu.Lock()
	g.playing = false
	g.playElapsed = 0
	loop := g.loop
	g.playMu.Unlock()
	if loop != nil {
		loop.Stop()
	}
}

// togglePlayback drives GIF/APNG/WebP playback from the engine's frame loop
// instead of a timer goroutine: frames are sampled at display cadence from the
// elapsed time, so 240 Hz displays get responsive controls and playback stays
// on the animation's real delays whatever the refresh rate.
func (g *gifTimelineState) togglePlayback(a *App, anim *engine.Animation, bump func()) {
	g.playMu.Lock()
	if g.playing {
		g.playing = false
		g.playElapsed = 0
		loop := g.loop
		g.playMu.Unlock()
		if loop != nil {
			loop.Stop()
		}
		bump()
		return
	}
	if anim == nil || len(anim.Frames) < 2 {
		g.playMu.Unlock()
		return
	}
	delays := make([]int, len(anim.Frames))
	for i, frame := range anim.Frames {
		delays[i] = frame.Delay
	}
	g.playDelays = delays
	g.playElapsed = 0
	g.playing = true
	loop := g.loop
	g.playMu.Unlock()
	if loop != nil {
		loop.Start()
	}
	bump()
}

// playbackFrame advances playback by the frame delta and reports whether the
// loop should keep running. It is called by the window's frame loop.
func (g *gifTimelineState) playbackFrame(delta time.Duration, bump func()) bool {
	g.playMu.Lock()
	if !g.playing || len(g.playDelays) == 0 {
		g.playing = false
		g.playMu.Unlock()
		return false
	}
	if delta <= 0 {
		delta = 16 * time.Millisecond
	}
	g.playElapsed += delta
	changed := false
	for steps := 0; steps < 512; steps++ {
		idx := g.frameIdx
		if idx < 0 || idx >= len(g.playDelays) {
			idx = 0
		}
		delay := time.Duration(max(20, g.playDelays[idx])) * time.Millisecond
		if g.playElapsed < delay {
			break
		}
		g.playElapsed -= delay
		g.frameIdx = (idx + 1) % len(g.playDelays)
		changed = true
	}
	g.playMu.Unlock()
	if changed {
		bump()
	}
	return true
}

// PreviewPanel renders an interactive frame/time scrubber for animated GIF/APNG/WebP and MP4 inputs.
func (t *GIFTool) PreviewPanel(a *App) {
	t.ensure()
	st := styles()
	g := &t.timeline
	if g.rev == nil {
		g.rev = myui.NewSignal(uint64(0))
	}
	bump := func() {
		g.rev.Set(g.rev.Peek() + 1)
		g.handle.Repaint()
		g.barHandle.Repaint()
	}
	myui.OnCleanup(func() {
		g.stopPlayback()
	})
	loop := myui.OnFrame(func(f myui.Frame) bool {
		return g.playbackFrame(f.Delta, bump)
	})
	loop.Stop()
	g.playMu.Lock()
	g.loop = loop
	g.playMu.Unlock()

	box := myui.Column().Style(
		s.Width(s.Fill),
		s.Height(s.Fill),
		s.Grow(1),
		s.Padding(8, 10, 8, 10),
		s.Gap(6),
		s.MinHeight(0),
		s.Overflow(s.Clip),
		s.Radius(st.RadiusPanel),
		s.Background(st.Section),
		s.BorderWidth(1),
		s.BorderColor(st.DividerTop),
	).Label("图片预览")

	resolvePath := func() string {
		p := a.selectedPreviewPath()
		if p != "" {
			return p
		}
		if rows := a.Session.Snapshot(); len(rows) > 0 {
			return rows[0].Path
		}
		return ""
	}

	box.Children(func() {
		myui.Dynamic(func() {
			_ = g.rev.Get()
			_ = a.previewPathSig.Get()
			_ = a.itemsRevSig.Get()
			_ = a.panelRev()
			_ = g.animJob.changed()
			_ = g.mp4Job.changed()

			path := resolvePath()
			if path != g.lastPath {
				g.stopPlayback()
				g.lastPath = path
				g.frameIdx = 0
				g.videoSec = 0
			}
			isMP4 := path != "" && isVideoPath(path)

			var anim *engine.Animation
			var mp4Frame image.Image
			var mp4Info engine.MP4Info
			var busy bool
			if isMP4 {
				mp4Info = t.videoInfoFor(path, a)
				if mp4Info.Duration > 0 && g.videoSec > mp4Info.Duration {
					g.videoSec = mp4Info.Duration
				}
				secQ := float64(int(g.videoSec*10+0.5)) / 10.0
				key := fmt.Sprintf("mp4-frame|%s|%.1f", path, secQ)
				mp4Frame, busy, _ = g.mp4Job.request(a, key, func(ctx context.Context) (image.Image, error) {
					return engine.ExtractMP4Frame(ctx, path, secQ, 720)
				})
			} else if path != "" {
				stamp := path
				if fi, err := os.Stat(path); err == nil {
					stamp = fmt.Sprintf("%s|%d|%d", path, fi.Size(), fi.ModTime().UnixNano())
				}
				anim, busy, _ = g.animJob.request(a, stamp, func(ctx context.Context) (*engine.Animation, error) {
					return engine.LoadAnimationPreview(ctx, path, 720)
				})
			}

			// Header row
			myui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(6)).Children(func() {
				icons.View(icons.Film()).Style(s.Width(13), s.Height(13), s.NoShrink(true), s.TextColor(st.TextDim))
				if isMP4 {
					myui.Textf("%.1fs / %.1fs", g.videoSec, mp4Info.Duration).Style(s.FontSize(11), s.FontWeight(500), s.TextColor(st.TextSub), s.NoWrap(true))
				} else if anim != nil && len(anim.Frames) > 0 {
					idx := min(g.frameIdx, len(anim.Frames)-1)
					myui.Textf("第 %d / %d 帧 · %dms", idx+1, len(anim.Frames), anim.Frames[idx].Delay).Style(s.FontSize(11), s.FontWeight(500), s.TextColor(st.TextSub), s.NoWrap(true))
				} else {
					myui.Text("时间轴预览").Style(s.FontSize(11), s.FontWeight(500), s.TextColor(st.TextSub), s.NoWrap(true))
				}
				if busy {
					loadingIcon(12, st.Brand)
				}
				myui.Spacer().Style(s.Grow(1))
				if isMP4 && mp4Info.Duration > 0 {
					previewToolChip(st, "设起点", nil, false, "设为截取起始时间", func() {
						t.startSec = float64(int(g.videoSec*10+0.5)) / 10.0
						if t.endSec > 0 && t.endSec <= t.startSec {
							t.endSec = 0
						}
						a.syncPanelControls()
						a.bumpPanel()
					})
					previewToolChip(st, "设终点", nil, false, "设为截取结束时间", func() {
						t.endSec = float64(int(g.videoSec*10+0.5)) / 10.0
						if t.endSec <= t.startSec {
							t.startSec = 0
						}
						a.syncPanelControls()
						a.bumpPanel()
					})
				} else if anim != nil && len(anim.Frames) >= 2 {
					playIcon := icons.Play()
					playLabel := "播放"
					if g.playing {
						playIcon = icons.Square()
						playLabel = "暂停"
					}
					previewToolChip(st, playLabel, playIcon, g.playing, "", func() {
						g.togglePlayback(a, anim, bump)
					})
					previewToolChip(st, "设起点", nil, false, "设为起始帧", func() {
						t.frameStart = float64(g.frameIdx)
						a.syncPanelControls()
						a.bumpPanel()
					})
					previewToolChip(st, "设终点", nil, false, "设为结束帧", func() {
						t.frameEnd = float64(g.frameIdx + 1)
						a.syncPanelControls()
						a.bumpPanel()
					})
				}
			})

			// Preview canvas
			var curImg image.Image
			if isMP4 {
				curImg = mp4Frame
			} else if anim != nil && len(anim.Frames) > 0 {
				idx := max(0, min(len(anim.Frames)-1, g.frameIdx))
				curImg = anim.Frames[idx].Image
			} else {
				curImg = a.SourcePreview()
			}

			stage := myui.Box().Style(
				s.Width(s.Fill),
				s.Grow(1),
				s.MinHeight(0),
				s.Overflow(s.Clip),
				s.Radius(st.RadiusControl),
				s.Background(st.Shell),
				s.BorderWidth(1),
				s.BorderColor(st.Divider),
			).Label("预览图像").Ref(&g.handle)
			stage.Draw(func(p *myui.Painter, bounds myui.Rect) {
				drawCheckerboard(p, bounds, st.Dark)
				if curImg == nil {
					return
				}
				cb := curImg.Bounds()
				rect := previewFitRect(bounds, cb.Dx(), cb.Dy())
				if rect.W <= 0 || rect.H <= 0 {
					return
				}
				if bmp := g.bmp.get(curImg); bmp != nil {
					bw, bh := bmp.Size()
					p.ImageRegion(bmp, myui.Rect{W: float32(bw), H: float32(bh)}, rect, myui.ImageOptions{})
				}
			})

			// Interactive timeline scrubber bar
			canScrub := (isMP4 && mp4Info.Duration > 0) || (anim != nil && len(anim.Frames) >= 2)
			if canScrub {
				bar := myui.Box().Style(
					s.Width(s.Fill),
					s.Height(24),
					s.Radius(st.RadiusPill),
					s.Background(st.Card),
					s.BorderWidth(1),
					s.BorderColor(st.Divider),
					s.Cursor(s.CursorPointer),
				).Label("时间轴滑轨").Ref(&g.barHandle)
				scrubAt := func(x float32) {
					bb := g.barHandle.Bounds()
					if bb.W <= 0 {
						return
					}
					frac := max(0.0, min(1.0, float64(x)/float64(bb.W)))
					if isMP4 && mp4Info.Duration > 0 {
						g.videoSec = frac * mp4Info.Duration
					} else if anim != nil && len(anim.Frames) > 0 {
						g.stopPlayback()
						g.frameIdx = min(len(anim.Frames)-1, int(frac*float64(len(anim.Frames)-1)+0.5))
					}
					bump()
				}
				bar.OnPointer(func(ev myui.PointerEvent) {
					switch ev.Kind {
					case myui.PointerPress:
						if ev.Button == 0 {
							g.dragging = true
							scrubAt(ev.X)
						}
					case myui.PointerMove:
						if g.dragging {
							scrubAt(ev.X)
						}
					case myui.PointerRelease, myui.PointerCancel:
						g.dragging = false
					}
				})
				bar.Draw(func(p *myui.Painter, bounds myui.Rect) {
					trackY := bounds.H/2 - 3
					p.Fill(myui.Rect{X: 8, Y: trackY, W: max(0, bounds.W-16), H: 6}, st.Recessed, 3)
					trackW := max(1, bounds.W-16)
					var startFrac, endFrac, curFrac float32
					endFrac = 1
					if isMP4 && mp4Info.Duration > 0 {
						startFrac = float32(max(0, min(1, t.startSec/mp4Info.Duration)))
						if t.endSec > 0 && t.endSec <= mp4Info.Duration {
							endFrac = float32(t.endSec / mp4Info.Duration)
						}
						curFrac = float32(max(0, min(1, g.videoSec/mp4Info.Duration)))
					} else if anim != nil && len(anim.Frames) > 1 {
						n := float64(len(anim.Frames) - 1)
						startFrac = float32(max(0, min(1, t.frameStart/n)))
						if t.frameEnd > 0 && t.frameEnd <= float64(len(anim.Frames)) {
							endFrac = float32(max(0, min(1, (t.frameEnd-1)/n)))
						}
						curFrac = float32(max(0, min(1, float64(g.frameIdx)/n)))
					}
					if endFrac > startFrac {
						p.Fill(myui.Rect{X: 8 + trackW*startFrac, Y: trackY, W: trackW * (endFrac - startFrac), H: 6}, st.BrandSoft, 3)
					}
					cx := 8 + trackW*curFrac
					p.Fill(myui.Rect{X: cx - 5, Y: bounds.H/2 - 7, W: 10, H: 14}, st.Brand, 5)
				})
			}
		})
	})
}
