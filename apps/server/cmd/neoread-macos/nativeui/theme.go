// Package nativeui implements NeoRead's pure-MyGo macOS native interface
// (excluding the PDF rendering core, EPUB views, and Agent chat/workbench).
package nativeui

import (
	s "github.com/egoist/mygo/style"
)

// Design tokens matching NeoRead's restrained Claude/Apple palette.
var (
	colorBg            = s.LightDark(s.Hex("#ffffff"), s.Hex("#211e21"))
	colorSidebarBg     = s.LightDark(s.Hex("#f7f6f2"), s.Hex("#1b191c"))
	colorSurface       = s.LightDark(s.Hex("#faf9f6"), s.Hex("#282428"))
	colorSurfaceHover  = s.LightDark(s.Hex("#f0eee8"), s.Hex("#322d33"))
	colorSurfaceActive = s.LightDark(s.Hex("#eae6dd"), s.Hex("#3a343b"))
	colorBorder        = s.LightDark(s.Hex("#e5e2da"), s.Hex("#363137"))
	colorBorderSubtle  = s.LightDark(s.Hex("#eeece6"), s.Hex("#2c282d"))
	colorInk           = s.LightDark(s.Hex("#1f1e1d"), s.Hex("#f5f3ee"))
	colorInkSecondary  = s.LightDark(s.Hex("#5c5853"), s.Hex("#b8b3ad"))
	colorInkMuted      = s.LightDark(s.Hex("#8a8580"), s.Hex("#8a8480"))
	colorBrand         = s.LightDark(s.Hex("#c96442"), s.Hex("#d97757"))
	colorBrandSoft     = s.LightDark(s.Hex("#f7ebe6"), s.Hex("#3a2824"))
	colorDanger        = s.LightDark(s.Hex("#c83b32"), s.Hex("#e25c53"))
	colorSuccess       = s.LightDark(s.Hex("#2e7d4f"), s.Hex("#4fa874"))
	colorWarn          = s.LightDark(s.Hex("#a86a14"), s.Hex("#d89a3c"))

	styleRoot = s.Of(
		s.Width(s.Fill),
		s.Height(s.Fill),
		s.Background(colorBg),
		s.TextColor(colorInk),
	)
	styleSidebarSurface = s.Of(
		s.Height(s.Fill),
		s.Background(colorSidebarBg),
		s.BorderWidth(0, 1, 0, 0),
		s.BorderColor(colorBorderSubtle),
	)
	styleInspectorSurface = s.Of(
		s.Height(s.Fill),
		s.Background(colorSurface),
		s.BorderWidth(0, 0, 0, 1),
		s.BorderColor(colorBorderSubtle),
	)
	styleToolbar = s.Of(
		s.Width(s.Fill),
		s.Height(42),
		s.Padding(0, 12, 0, 12),
		s.Gap(8),
		s.Align(s.Center),
		s.BorderWidth(0, 0, 1, 0),
		s.BorderColor(colorBorderSubtle),
		s.Background(colorBg),
	)
	styleCard = s.Of(
		s.Padding(12),
		s.Gap(8),
		s.Radius(10),
		s.BorderWidth(1),
		s.BorderColor(colorBorder),
		s.Background(colorSurface),
	)
	stylePill = s.Of(
		s.Padding(2, 8, 2, 8),
		s.Radius(999),
		s.FontSize(11),
		s.Background(colorSurfaceActive),
		s.TextColor(colorInkSecondary),
	)
	styleBrandPill = s.Of(
		s.Padding(2, 8, 2, 8),
		s.Radius(999),
		s.FontSize(11),
		s.Background(colorBrandSoft),
		s.TextColor(colorBrand),
	)
	styleSectionHeader = s.Of(
		s.FontSize(11),
		s.FontWeight(s.Semibold),
		s.TextColor(colorInkMuted),
	)
	styleTitle    = s.Of(s.FontSize(15), s.FontWeight(s.Semibold), s.TextColor(colorInk))
	styleSubtitle = s.Of(s.FontSize(13), s.FontWeight(s.Medium), s.TextColor(colorInk))
	styleBody     = s.Of(s.FontSize(13), s.TextColor(colorInk))
	styleMuted    = s.Of(s.FontSize(12), s.TextColor(colorInkMuted))
	styleSmall    = s.Of(s.FontSize(11), s.TextColor(colorInkSecondary))
)
