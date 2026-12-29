package i18n

import "github.com/scriptk1d/nothing/ui"

// LangSignal holds the active UI language ("zh-CN" or "en-US") shared across all views.
var LangSignal = ui.NewSignal("zh-CN")

// Set updates the active UI language ("zh-CN" or "en-US").
func Set(lang string) {
	if lang != "en-US" {
		lang = "zh-CN"
	}
	LangSignal.Set(lang)
}

// IsZH subscribes the active reactive binding/memo/Dynamic block to LangSignal
// and reports whether Simplified Chinese is active.
func IsZH() bool {
	return LangSignal.Get() != "en-US"
}

// PeekZH reports whether Simplified Chinese is active without subscribing a reactive binding.
func PeekZH() bool {
	return LangSignal.Peek() != "en-US"
}

// T picks zh when Simplified Chinese is currently active, otherwise en (non-subscribing snapshot;
// use TFunc for reactive widget properties that should live-update in place).
func T(zh, en string) string {
	if LangSignal.Peek() != "en-US" {
		return zh
	}
	return en
}

// TFunc returns a reactive string closure suitable directly for ui.Text/ui.Button/Placeholder/Label.
func TFunc(zh, en string) func() string {
	return func() string {
		if LangSignal.Get() != "en-US" {
			return zh
		}
		return en
	}
}
