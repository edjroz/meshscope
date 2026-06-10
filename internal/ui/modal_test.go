package ui

import (
	"testing"

	tea "github.com/charmbracelet/bubbletea"
)

func TestModalEscDismisses(t *testing.T) {
	m := NewModal("Connect", []Field{{Key: "addr", Label: "Multiaddr"}}, nil)
	if m.Done() {
		t.Fatal("freshly created modal: Done() = true, want false")
	}
	next, _ := m.Update(tea.KeyMsg{Type: tea.KeyEsc})
	if !next.Done() {
		t.Errorf("after esc: Done() = false, want true")
	}
	if next.Submitted() {
		t.Errorf("after esc: Submitted() = true, want false (cancelled)")
	}
}

func TestModalTabCyclesFocus(t *testing.T) {
	m := NewModal("Add Replicator", []Field{
		{Key: "addr", Label: "Multiaddr"},
		{Key: "collections", Label: "Collections (csv)"},
	}, nil)
	if got := m.Focused(); got != 0 {
		t.Fatalf("initial Focused() = %d, want 0", got)
	}
	next, _ := m.Update(tea.KeyMsg{Type: tea.KeyTab})
	if got := next.Focused(); got != 1 {
		t.Errorf("after tab Focused() = %d, want 1", got)
	}
	next, _ = next.Update(tea.KeyMsg{Type: tea.KeyTab})
	if got := next.Focused(); got != 0 {
		t.Errorf("after second tab Focused() = %d, want 0 (wrap)", got)
	}
}

func TestModalEnterCallsSubmitWithValues(t *testing.T) {
	var got map[string]string
	submit := func(values map[string]string) tea.Cmd {
		got = values
		return nil
	}
	m := NewModal("Connect", []Field{{Key: "addr", Label: "Multiaddr"}}, submit)
	// Type "abc" into the first field.
	for _, r := range "abc" {
		m, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{r}})
	}
	next, _ := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if !next.Done() {
		t.Errorf("after enter Done() = false, want true")
	}
	if !next.Submitted() {
		t.Errorf("after enter Submitted() = false, want true")
	}
	if got == nil {
		t.Fatal("Submit was not called")
	}
	if got["addr"] != "abc" {
		t.Errorf("submit values[addr] = %q, want abc", got["addr"])
	}
}
