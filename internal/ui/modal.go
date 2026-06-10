package ui

import (
	"strings"

	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
)

// Field describes one input row inside a Modal.
type Field struct {
	Key         string
	Label       string
	Placeholder string
	Required    bool
}

// Modal is a small textinput-driven prompt. It is rendered by the app
// when `app.modal != nil`; while alive, every key event flows through
// Modal.Update first and the rest of the app's keymap is short-circuited.
type Modal struct {
	Title  string
	Fields []Field
	Submit func(values map[string]string) tea.Cmd

	inputs    []textinput.Model
	focused   int
	done      bool
	submitted bool
}

// NewModal builds a Modal with one textinput per field. The first field
// is focused; tab cycles focus; esc cancels; enter calls submit.
func NewModal(title string, fields []Field, submit func(map[string]string) tea.Cmd) Modal {
	inputs := make([]textinput.Model, len(fields))
	for i, f := range fields {
		ti := textinput.New()
		ti.Placeholder = f.Placeholder
		ti.Prompt = "› "
		if i == 0 {
			ti.Focus()
		}
		inputs[i] = ti
	}
	return Modal{
		Title:   title,
		Fields:  fields,
		Submit:  submit,
		inputs:  inputs,
		focused: 0,
	}
}

// Done reports that the modal is finished (either cancelled or submitted).
// The app uses this to clear `app.modal`.
func (m Modal) Done() bool { return m.done }

// Submitted reports whether the modal exited via Enter (true) or Esc (false).
func (m Modal) Submitted() bool { return m.submitted }

// Focused returns the index of the currently focused field.
func (m Modal) Focused() int { return m.focused }

// Values snapshots the current input strings, keyed by Field.Key.
func (m Modal) Values() map[string]string {
	out := make(map[string]string, len(m.Fields))
	for i, f := range m.Fields {
		out[f.Key] = strings.TrimSpace(m.inputs[i].Value())
	}
	return out
}

// Update advances the modal in response to a Bubble Tea message. Esc
// cancels; Enter calls Submit; Tab cycles focus; everything else flows
// into the focused textinput so the user can type.
func (m Modal) Update(msg tea.Msg) (Modal, tea.Cmd) {
	if km, ok := msg.(tea.KeyMsg); ok {
		switch km.Type {
		case tea.KeyEsc:
			m.done = true
			m.submitted = false
			return m, nil
		case tea.KeyTab, tea.KeyShiftTab:
			if len(m.inputs) > 0 {
				m.inputs[m.focused].Blur()
				if km.Type == tea.KeyShiftTab {
					m.focused = (m.focused - 1 + len(m.inputs)) % len(m.inputs)
				} else {
					m.focused = (m.focused + 1) % len(m.inputs)
				}
				m.inputs[m.focused].Focus()
			}
			return m, nil
		case tea.KeyEnter:
			m.done = true
			m.submitted = true
			var cmd tea.Cmd
			if m.Submit != nil {
				cmd = m.Submit(m.Values())
			}
			return m, cmd
		}
	}
	if len(m.inputs) > 0 {
		var cmd tea.Cmd
		m.inputs[m.focused], cmd = m.inputs[m.focused].Update(msg)
		return m, cmd
	}
	return m, nil
}

// View renders the modal as a bordered box; the app embeds the result
// in its body region.
func (m Modal) View() string {
	var b strings.Builder
	b.WriteString(headerStyle.Render(m.Title))
	b.WriteString("\n\n")
	for i, f := range m.Fields {
		b.WriteString(f.Label)
		b.WriteString("\n")
		b.WriteString(m.inputs[i].View())
		b.WriteString("\n\n")
	}
	b.WriteString(dimStyle.Render("enter submit · tab next · esc cancel"))
	box := lipgloss.NewStyle().
		Border(lipgloss.RoundedBorder()).
		Padding(0, 1)
	return box.Render(b.String())
}
