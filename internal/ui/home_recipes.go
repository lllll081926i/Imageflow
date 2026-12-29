package ui

import (
	s "github.com/egoist/mygo/style"
	ui "github.com/egoist/mygo/ui"
	"github.com/lllll081926i/imageflow-go/internal/engine"
	"github.com/lllll081926i/imageflow-go/internal/icons"
)

func (a *App) homeRecipes(st style) {
	size := ui.Current().Size()
	idx := a.toolIndex(ToolPipeline)
	if idx < 0 {
		return
	}
	pipeline := a.Tools[idx].(*PipelineTool)
	ui.Column().Style(s.Width(s.Fill), s.Gap(10), homeEnter()).Children(func() {
		homeHeading(st, "快捷配方", func() {
			homeLink(st, "批量工作流", icons.ChevronRight(), func() { a.openTool(idx) })
		})
		ui.Box().Style(s.Width(s.Fill), s.Columns(s.Repeat(4, s.Fr(1))), s.Gap(12)).Children(func() {
			for _, recipe := range engine.BuiltinPipelineRecipes {
				bg, caption := recipeCover(recipe.Key)
				if st.Dark {
					bg = mixColor(bg, st.Card, .83)
				}
				tile := ui.ButtonBase().Group().Label(recipe.Label).Key("home-recipe-"+recipe.Key).Style(homeTile(st),
					s.Height(func() float32 { return min(144, size.Get().Height*.13) }), s.Background(bg), s.BorderColor(bg), s.Overflow(s.Clip),
					s.Justify(s.Start), s.Padding(0, 15)).OnClick(func() {
					pipeline.ensure()
					pipeline.applyConfig(recipe.Config)
					a.openTool(idx)
					a.toolState.scheduleSave(a, pipeline)
					a.SetStatus("已载入配方：" + recipe.Label)
				})
				tile.Children(func() {
					ui.Box().Style(s.Position(s.Absolute), s.Right(0), s.Top(0), s.Width(s.Percent(52)), s.Height(s.Fill),
						motionAttr(springSoftAttr), motionAttr(s.GroupHover(s.Scale(1.07), s.Rotate(2)))).IgnoreInput(true).Draw(func(p *ui.Painter, r ui.Rect) {
						k := min(r.W/112, r.H/96)
						p.Transform(ui.Scaling(k, k).Then(ui.Translation(r.X+r.W/2-56*k, r.Y+r.H/2-48*k)), func() { drawRecipe(p, recipe.Key) })
					})
					ui.Column().Style(s.Gap(6)).Children(func() {
						ui.Text(recipe.Label).Style(s.TextColor(st.Text), s.FontSize(func() float32 {
							if size.Get().Width < 1200 {
								return 13
							}
							return 15
						}), s.FontWeight(600), s.SingleLine(true))
						ui.Text(caption).Style(s.FontSize(11.5), s.TextColor(st.TextSub), s.SingleLine(true))
					})
				})
			}
		})
	})
}

func recipeCover(key string) (s.Color, string) {
	switch key {
	case "ecommerce":
		return s.Hex("#fce9d8"), "裁方 · WebP"
	case "blog":
		return s.Hex("#daedff"), "水印 · 300 KB"
	case "social_shot":
		return s.Hex("#ece5ff"), "圆角 · 阴影"
	default:
		return s.Hex("#d9f4e9"), "移除定位"
	}
}

var (
	recipePeak   = ui.MustParsePath("M0 76 L26 42 36 49 62 15 87 50 104 39 125 65 V94 H0Z")
	recipeSnow   = ui.MustParsePath("M42 41 L62 15 79 38 65 31 58 35 55 31Z")
	recipeLake   = ui.MustParsePath("M-3 61 L25 69 50 56 84 66 128 46 V98 H-3Z")
	recipeShield = ui.MustParsePath("M60 8 Q74 22 95 23 Q94 70 60 88 Q26 70 25 23 Q46 22 60 8Z")
	recipeTick   = ui.MustParsePath("M44 48 L55 59 77 35")
)

// 用矢量画出四种成品，随卡片一起缩放。
func drawRecipe(p *ui.Painter, key string) {
	white := s.Hex("#fffdfa")
	switch key {
	case "ecommerce":
		p.Transform(ui.Rotation(-11).Around(56, 48), func() {
			p.Fill(ui.Rect{X: 25, Y: 16, W: 22, H: 11}, s.Hex("#b66943"), 4)
			r := ui.Rect{X: 10, Y: 22, W: 91, H: 59}
			p.Shadow(r, 11, 0, 4, 6, 0, s.RGBA(144, 78, 30, .28))
			p.Fill(r, white, 11)
			p.Fill(ui.Rect{X: 10, Y: 36, W: 91, H: 32}, s.Hex("#f48443"), 0)
			dot(p, 57, 53, 24, white)
			dot(p, 57, 53, 20, s.Hex("#333954"))
			dot(p, 57, 53, 14, s.Hex("#596088"))
			dot(p, 52, 48, 4, white)
			p.Fill(ui.Rect{X: 79, Y: 27, W: 14, H: 5}, s.Hex("#664836"), 2)
		})
	case "blog":
		dot(p, 81, 26, 15, s.Hex("#fff4ba"))
		p.FillPath(recipePeak, s.Hex("#739ed7"))
		p.FillPath(recipeSnow, white)
		p.FillPath(recipeLake, s.Hex("#325c96"))
		p.Fill(ui.Rect{X: -3, Y: 75, W: 132, H: 24}, s.Hex("#54bfc7"), 0)
		p.Transform(ui.Scaling(.32, .41).Then(ui.Translation(69, 86)), func() { p.FillPath(paperHull, white); p.FillPath(paperSail, white) })
	case "social_shot":
		r := ui.Rect{X: 10, Y: 13, W: 101, H: 71}
		p.Shadow(r, 8, 0, 4, 9, 0, s.RGBA(80, 56, 128, .24))
		p.Fill(r, white, 8)
		for j, c := range []string{"#ff8585", "#ffcc62", "#5ad5bc"} {
			dot(p, 19+float32(j*7), 20, 2, s.Hex(c))
		}
		p.Fill(ui.Rect{X: 16, Y: 27, W: 89, H: 51}, s.Hex("#f0ebff"), 5)
		dot(p, 80, 49, 16, s.Hex("#9775ec"))
		dot(p, 67, 58, 14, s.RGBA(238, 130, 219, .86))
		for j := range 3 {
			p.Fill(ui.Rect{X: 23, Y: 42 + float32(6*j), W: 29 - float32(5*j), H: 2.6}, s.Hex("#9a83d1"), 2)
		}
	case "privacy_share":
		p.FillPath(recipeLake, s.Hex("#5bc7a3"))
		p.Transform(ui.Rotation(9).Around(60, 48), func() {
			p.FillPath(recipeShield, s.Hex("#f6fffb"))
			p.StrokePath(recipeShield, 3.5, white)
			p.StrokePath(recipeTick, 7, s.Hex("#12ae87"))
		})
	}
}
