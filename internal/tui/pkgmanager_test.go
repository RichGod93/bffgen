package tui

import (
	"testing"

	"github.com/RichGod93/bffgen/v3/internal/scaffolding"
	tea "github.com/charmbracelet/bubbletea"
)

// press sends one key to the model and returns the updated model
func press(t *testing.T, m Model, key string) Model {
	t.Helper()
	var msg tea.KeyMsg
	switch key {
	case "enter":
		msg = tea.KeyMsg{Type: tea.KeyEnter}
	case "esc":
		msg = tea.KeyMsg{Type: tea.KeyEsc}
	case "down":
		msg = tea.KeyMsg{Type: tea.KeyDown}
	default:
		msg = tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(key)}
	}
	next, _ := m.Update(msg)
	return next.(Model)
}

// selectLanguage moves the cursor to lang on the language screen and presses enter
func selectLanguage(t *testing.T, m Model, lang scaffolding.LanguageType) Model {
	t.Helper()
	for i, l := range scaffolding.GetSupportedLanguages() {
		if l.Type == lang {
			m.cursor = i
			return press(t, m, "enter")
		}
	}
	t.Fatalf("language %s not offered", lang)
	return m
}

func TestPackageManagerScreenForNode(t *testing.T) {
	for _, lang := range []scaffolding.LanguageType{scaffolding.LanguageNodeExpress, scaffolding.LanguageNodeFastify} {
		m := selectLanguage(t, NewModel("app").WithPackageManager("", "npm"), lang)
		if m.currentScreen != ScreenPackageManager {
			t.Fatalf("%s: screen after language = %d, want package manager", lang, m.currentScreen)
		}
		m = press(t, press(t, m, "down"), "enter") // npm -> pnpm
		if m.currentScreen != ScreenCORS || m.PackageManager() != "pnpm" {
			t.Fatalf("%s: screen %d, package manager %q; want CORS, pnpm", lang, m.currentScreen, m.PackageManager())
		}
		if m = press(t, m, "esc"); m.currentScreen != ScreenPackageManager {
			t.Fatalf("%s: esc from CORS went to screen %d, want package manager", lang, m.currentScreen)
		}
	}
}

func TestPackageManagerDefaultIsLauncher(t *testing.T) {
	m := selectLanguage(t, NewModel("app").WithPackageManager("", "yarn"), scaffolding.LanguageNodeExpress)
	if m = press(t, m, "enter"); m.PackageManager() != "yarn" {
		t.Fatalf("enter on the default = %q, want yarn", m.PackageManager())
	}
}

func TestPackageManagerPresetSkipsScreen(t *testing.T) {
	m := selectLanguage(t, NewModel("app").WithPackageManager("pnpm", "npm"), scaffolding.LanguageNodeFastify)
	if m.currentScreen != ScreenCORS {
		t.Fatalf("with --pkg-manager the screen after language = %d, want CORS", m.currentScreen)
	}
	if m.PackageManager() != "" {
		t.Fatalf("PackageManager() = %q, want \"\" (the flag decides)", m.PackageManager())
	}
	if m = press(t, m, "esc"); m.currentScreen != ScreenLanguage {
		t.Fatalf("esc from CORS went to screen %d, want language", m.currentScreen)
	}
}

func TestNoPackageManagerScreenForGo(t *testing.T) {
	m := selectLanguage(t, NewModel("app").WithPackageManager("", "npm"), scaffolding.LanguageGo)
	if m.currentScreen != ScreenFramework {
		t.Fatalf("Go: screen after language = %d, want framework", m.currentScreen)
	}
	m = press(t, m, "enter")
	if m = press(t, m, "esc"); m.currentScreen != ScreenFramework {
		t.Fatalf("Go: esc from CORS went to screen %d, want framework", m.currentScreen)
	}
	if m.PackageManager() != "" {
		t.Fatalf("Go: PackageManager() = %q, want \"\"", m.PackageManager())
	}
}

func TestQIsTextOnCORSScreen(t *testing.T) {
	m := selectLanguage(t, NewModel("app").WithPackageManager("npm", "npm"), scaffolding.LanguageNodeExpress)
	if m.currentScreen != ScreenCORS {
		t.Fatalf("screen = %d, want CORS", m.currentScreen)
	}
	for _, k := range []string{"a", "q", "b"} {
		m = press(t, m, k)
	}
	if m.cancelled || m.textInput.Value() != "aqb" {
		t.Fatalf("typing on CORS: cancelled=%v value=%q; want false, aqb", m.cancelled, m.textInput.Value())
	}
	if m = press(t, NewModel("app"), "q"); !m.cancelled {
		t.Fatal("q on the language screen should still quit")
	}
}
