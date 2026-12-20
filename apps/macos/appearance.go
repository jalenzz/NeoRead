package main

import "github.com/egoist/mygo"

type appearancePalettes struct {
	PDFDarkContrast    string `json:"pdfDarkContrast,omitempty"`
	SystemLightMode    string `json:"systemLightMode,omitempty"`
	SystemDarkContrast string `json:"systemDarkContrast,omitempty"`
}

type startupAppearance struct {
	Appearance         string `json:"appearance,omitempty"`
	Mode               string `json:"mode,omitempty"`
	PDFDarkContrast    string `json:"pdfDarkContrast,omitempty"`
	SystemLightMode    string `json:"systemLightMode,omitempty"`
	SystemDarkContrast string `json:"systemDarkContrast,omitempty"`
}

func appearanceOnly(settings map[string]any) startupAppearance {
	pick := func(key string, allowed ...string) string {
		value, _ := settings[key].(string)
		for _, item := range allowed {
			if value == item {
				return value
			}
		}
		return ""
	}
	return startupAppearance{
		Appearance:         pick("appearance", "system", "light", "sepia", "dark"),
		Mode:               pick("mode", "light", "sepia", "dark"),
		PDFDarkContrast:    pick("pdfDarkContrast", "high", "soft"),
		SystemLightMode:    pick("systemLightMode", "light", "sepia"),
		SystemDarkContrast: pick("systemDarkContrast", "high", "soft"),
	}
}

func themeSource(appearance string) mygo.ThemeSource {
	switch appearance {
	case "light", "sepia":
		return mygo.ThemeLight
	case "dark":
		return mygo.ThemeDark
	default:
		return mygo.ThemeSystem
	}
}

func windowBackground(appearance string, palettes appearancePalettes, systemDark bool) string {
	system := appearance != "light" && appearance != "sepia"
	dark := appearance == "dark" || (system && systemDark)
	if !dark {
		if appearance == "sepia" || (system && palettes.SystemLightMode == "sepia") {
			return "#eeede7"
		}
		return "#ffffff"
	}
	contrast := palettes.PDFDarkContrast
	if appearance != "dark" {
		contrast = palettes.SystemDarkContrast
	}
	if contrast == "high" {
		return "#171717"
	}
	return "#211e21"
}

func validAppearance(appearance string) bool {
	switch appearance {
	case "light", "sepia", "dark", "system":
		return true
	default:
		return false
	}
}
