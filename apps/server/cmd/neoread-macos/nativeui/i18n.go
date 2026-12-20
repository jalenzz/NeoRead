package nativeui

// tr returns a localized string for the current language ("zh" or "en").
func tr(lang, zh, en string) string {
	if lang == "en" {
		return en
	}
	return zh
}
