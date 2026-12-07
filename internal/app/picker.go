package app

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/robertocjunior/sentinel/internal/i18n"
	"github.com/robertocjunior/sentinel/internal/store"
	"github.com/robertocjunior/sentinel/internal/ui"
	"github.com/robertocjunior/sentinel/internal/winrm"
)

type pickerState struct {
	server      store.Server
	all         []winrm.Service
	filtered    []winrm.Service
	selected    map[string]string // lowercase serviceName -> DisplayName (or original Name)
	origNames   map[string]string // lowercase serviceName -> exact Windows serviceName
	cursor      int
	offset      int
	loading     bool
	errMsg      string
	filtering   bool
	filterInput textinput.Model
}

func (m Model) openPicker(srv store.Server) (Model, tea.Cmd) {
	fi := textinput.New()
	fi.Placeholder = i18n.T("picker.filter_ph")
	fi.CharLimit = 80
	fi.Width = 36
	fi.Prompt = "/ "
	fi.TextStyle = m.theme.R.NewStyle().Foreground(lipgloss.Color(ui.ColorWhite)).Bold(true)
	fi.PlaceholderStyle = m.theme.R.NewStyle().Foreground(lipgloss.Color("#555555"))

	selected := map[string]string{}
	origNames := map[string]string{}
	if mons, err := m.store.ListMonitored(srv.ID); err == nil {
		for _, ms := range mons {
			k := strings.ToLower(ms.ServiceName)
			selected[k] = ms.DisplayName
			origNames[k] = ms.ServiceName
		}
	}

	m.opID++
	opID := m.opID
	m.mode = viewPicker
	m.picker = pickerState{
		server:      srv,
		selected:    selected,
		origNames:   origNames,
		loading:     true,
		filterInput: fi,
	}

	client := m.winrm
	cmd := func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
		defer cancel()
		svcs, err := client.ListServices(ctx, srv)
		return pickerLoadedMsg{
			opID:     opID,
			serverID: srv.ID,
			services: svcs,
			err:      err,
		}
	}
	return m, cmd
}

func (m Model) pickerVisibleRows() int {
	avail := m.height - 7
	if avail < 3 {
		avail = 3
	}
	return avail
}

func (p *pickerState) applyFilter(vis int) {
	q := strings.ToLower(strings.TrimSpace(p.filterInput.Value()))
	if q == "" {
		p.filtered = append([]winrm.Service(nil), p.all...)
	} else {
		out := make([]winrm.Service, 0, len(p.all))
		for _, s := range p.all {
			if strings.Contains(strings.ToLower(s.Name), q) ||
				strings.Contains(strings.ToLower(s.DisplayName), q) ||
				strings.Contains(strings.ToLower(s.Status), q) {
				out = append(out, s)
			}
		}
		p.filtered = out
	}
	p.clamp(vis)
}

func (p *pickerState) clamp(vis int) {
	if len(p.filtered) == 0 {
		p.cursor = 0
		p.offset = 0
		return
	}
	if p.cursor >= len(p.filtered) {
		p.cursor = len(p.filtered) - 1
	}
	if p.cursor < 0 {
		p.cursor = 0
	}
	if p.cursor < p.offset {
		p.offset = p.cursor
	}
	if p.cursor >= p.offset+vis {
		p.offset = p.cursor - vis + 1
	}
	if p.offset < 0 {
		p.offset = 0
	}
}

func (p *pickerState) toggle(svc winrm.Service) {
	// Copy maps to preserve Bubble Tea value semantics.
	nextSel := make(map[string]string, len(p.selected)+1)
	for k, v := range p.selected {
		nextSel[k] = v
	}
	nextOrig := make(map[string]string, len(p.origNames)+1)
	for k, v := range p.origNames {
		nextOrig[k] = v
	}
	key := strings.ToLower(svc.Name)
	if _, exists := nextSel[key]; exists {
		delete(nextSel, key)
		delete(nextOrig, key)
	} else {
		nextSel[key] = svc.DisplayName
		nextOrig[key] = svc.Name
	}
	p.selected = nextSel
	p.origNames = nextOrig
}

func (m Model) savePickerSelection() (Model, tea.Cmd) {
	keys := make([]string, 0, len(m.picker.selected))
	for k := range m.picker.selected {
		keys = append(keys, k)
	}
	sort.Strings(keys)

	list := make([]store.MonitoredService, 0, len(keys))
	for _, k := range keys {
		name := m.picker.origNames[k]
		if name == "" {
			name = k
		}
		list = append(list, store.MonitoredService{
			ServerID:    m.picker.server.ID,
			ServiceName: name,
			DisplayName: m.picker.selected[k],
		})
	}

	if err := m.store.SetMonitored(m.picker.server.ID, list); err != nil {
		m.picker.errMsg = ui.Sanitize(err.Error())
		return m, nil
	}

	m.mode = viewMain
	m.cursor = 0
	m.offset = 0
	return m.triggerDashboardRefresh()
}

func (m Model) updatePickerKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	vis := m.pickerVisibleRows()
	if m.picker.filtering {
		switch msg.String() {
		case "esc":
			m.picker.filtering = false
			m.picker.filterInput.SetValue("")
			m.picker.filterInput.Blur()
			m.picker.applyFilter(vis)
			return m, nil
		case "enter":
			m.picker.filtering = false
			m.picker.filterInput.Blur()
			return m, nil
		}
		var cmd tea.Cmd
		m.picker.filterInput, cmd = m.picker.filterInput.Update(msg)
		m.picker.applyFilter(vis)
		return m, cmd
	}

	switch msg.String() {
	case "esc":
		m.mode = viewMain
		return m.triggerDashboardRefresh()
	case "ctrl+s":
		return m.savePickerSelection()
	case "/":
		m.picker.filtering = true
		m.picker.filterInput.Focus()
		return m, nil
	case "up", "k":
		if m.picker.cursor > 0 {
			m.picker.cursor--
			m.picker.clamp(vis)
		}
	case "down", "j":
		if m.picker.cursor < len(m.picker.filtered)-1 {
			m.picker.cursor++
			m.picker.clamp(vis)
		}
	case "pgup":
		m.picker.cursor -= vis
		m.picker.clamp(vis)
	case "pgdown":
		m.picker.cursor += vis
		m.picker.clamp(vis)
	case " ", "enter":
		if m.picker.cursor >= 0 && m.picker.cursor < len(m.picker.filtered) {
			m.picker.toggle(m.picker.filtered[m.picker.cursor])
		}
	}
	return m, nil
}

func (m Model) updatePickerMouse(msg tea.MouseMsg) (tea.Model, tea.Cmd) {
	vis := m.pickerVisibleRows()
	if msg.Button == tea.MouseButtonWheelUp {
		if m.picker.cursor > 0 {
			m.picker.cursor--
			m.picker.clamp(vis)
		}
		return m, nil
	}
	if msg.Button == tea.MouseButtonWheelDown {
		if m.picker.cursor < len(m.picker.filtered)-1 {
			m.picker.cursor++
			m.picker.clamp(vis)
		}
		return m, nil
	}
	if msg.Action != tea.MouseActionPress || msg.Button != tea.MouseButtonLeft {
		return m, nil
	}

	switch {
	case m.zones.Get("pick-save").InBounds(msg):
		return m.savePickerSelection()
	case m.zones.Get("pick-filter").InBounds(msg):
		m.picker.filtering = true
		m.picker.filterInput.Focus()
		return m, nil
	case m.zones.Get("pick-clear").InBounds(msg):
		m.picker.selected = map[string]string{}
		m.picker.origNames = map[string]string{}
		return m, nil
	case m.zones.Get("pick-cancel").InBounds(msg):
		m.mode = viewMain
		return m.triggerDashboardRefresh()
	}

	for i := 0; i < vis; i++ {
		idx := m.picker.offset + i
		if idx >= len(m.picker.filtered) {
			break
		}
		if m.zones.Get(fmt.Sprintf("pick-row-%d", idx)).InBounds(msg) {
			m.picker.cursor = idx
			m.picker.toggle(m.picker.filtered[idx])
			return m, nil
		}
	}
	return m, nil
}

func (m Model) viewPicker() string {
	r := m.theme.R
	p := m.picker

	spin := ""
	if p.loading {
		frames := []string{"⠋", "⠙", "⠹", "⠸", "⠼", "⠴", "⠦", "⠧", "⠇", "⠏", "⠋", "⠙"}
		spin = " " + m.theme.GoodStyle.Render(frames[m.animFrame%len(frames)])
	}

	headerTitle := i18n.T("picker.title", "server", ui.Sanitize(p.server.DisplayLabel()), "host", ui.Sanitize(p.server.Host))
	header := m.theme.Title.Render(" "+i18n.T("app.title")+" ") + spin + " " +
		r.NewStyle().Bold(true).Foreground(lipgloss.Color(ui.ColorWhite)).Render(ui.Truncate(headerTitle, max(m.width-16, 10)))

	saveLabel := fmt.Sprintf(" ✓ %s (%d) ", i18n.T("picker.btn.save"), len(p.selected))
	toolbar := " " +
		m.zones.Mark("pick-save", m.theme.Button.Render(saveLabel)) + " " +
		m.zones.Mark("pick-filter", m.theme.ButtonPri.Render(" / "+i18n.T("btn.filter")+" ")) + " " +
		m.zones.Mark("pick-clear", m.theme.ButtonOff.Render(" "+i18n.T("picker.btn.clear")+" ")) + " " +
		m.zones.Mark("pick-cancel", m.theme.ButtonOff.Render(" "+i18n.T("setup.btn.cancel")+" "))

	// Table columns
	w := max(m.width, 40)
	colCheck := 4
	colStatus := 12
	rem := w - colCheck - colStatus - 5
	if rem < 16 {
		rem = 16
	}
	colName := rem * 38 / 100
	if colName < 12 {
		colName = 12
	}
	colDisp := rem - colName
	if colDisp < 8 {
		colDisp = 8
	}

	hdrStyle := r.NewStyle().Bold(true).Foreground(lipgloss.Color(ui.DefaultAccent))
	hdr := fmt.Sprintf(" %s %s %s %s",
		ui.PadRight("[x]", colCheck),
		ui.PadRight(i18n.T("col.name"), colName),
		ui.PadRight(i18n.T("col.display"), colDisp),
		ui.PadRight(i18n.T("col.status"), colStatus),
	)

	vis := m.pickerVisibleRows()
	lines := make([]string, 0, vis+2)
	lines = append(lines, hdrStyle.Render(ui.Truncate(hdr, w)))
	lines = append(lines, m.theme.Border.Render(strings.Repeat("─", w)))

	if p.loading {
		lines = append(lines, " "+m.theme.Muted.Render(i18n.T("status.loading", "host", ui.Sanitize(p.server.Host))))
	} else if p.errMsg != "" {
		lines = append(lines, " "+m.theme.ErrStyle.Render(i18n.T("status.error", "err", p.errMsg)))
	} else if len(p.filtered) == 0 {
		lines = append(lines, " "+m.theme.Muted.Render(i18n.T("status.empty")))
	} else {
		for i := 0; i < vis; i++ {
			idx := p.offset + i
			if idx >= len(p.filtered) {
				break
			}
			svc := p.filtered[idx]
			_, checked := p.selected[strings.ToLower(svc.Name)]
			box := "[ ]"
			if checked {
				box = "[x]"
			}
			name := ui.PadRight(ui.Sanitize(svc.Name), colName)
			disp := ui.PadRight(ui.Sanitize(svc.DisplayName), colDisp)
			stRaw := ui.Sanitize(svc.Status)
			stPad := ui.PadRight(stRaw, colStatus)

			var row string
			if idx == p.cursor {
				line := fmt.Sprintf(" %s %s %s %s", ui.PadRight(box, colCheck), name, disp, stPad)
				row = m.theme.Selected.Render(ui.PadRight(line, w))
			} else {
				boxSt := m.theme.Muted.Render(ui.PadRight(box, colCheck))
				if checked {
					boxSt = m.theme.GoodStyle.Render(ui.PadRight(box, colCheck))
				}
				var stSt string
				switch strings.ToLower(stRaw) {
				case "running":
					stSt = m.theme.GoodStyle.Render(stPad)
				case "stopped":
					stSt = m.theme.ErrStyle.Render(stPad)
				default:
					stSt = m.theme.WarnStyle.Render(stPad)
				}
				row = fmt.Sprintf(" %s %s %s %s",
					boxSt,
					r.NewStyle().Foreground(lipgloss.Color("#EEEEEE")).Render(name),
					r.NewStyle().Foreground(lipgloss.Color("#BBBBBB")).Render(disp),
					stSt,
				)
			}
			lines = append(lines, m.zones.Mark(fmt.Sprintf("pick-row-%d", idx), row))
		}
	}

	for len(lines) < vis+2 {
		lines = append(lines, strings.Repeat(" ", w))
	}

	var footer string
	if p.filtering {
		footer = " " + p.filterInput.View()
	} else if p.filterInput.Value() != "" {
		footer = " " + m.theme.WarnStyle.Render(i18n.T("status.filter_active", "query", ui.Sanitize(p.filterInput.Value()), "count", len(p.filtered)))
	} else {
		footer = " " + m.theme.GoodStyle.Render(i18n.T("picker.summary", "selected", len(p.selected), "total", len(p.all)))
	}

	helpBar := " " + m.theme.Help.Render(ui.Truncate(i18n.T("picker.help"), max(m.width-2, 10)))

	return strings.Join([]string{header, toolbar, strings.Join(lines, "\n"), footer, helpBar}, "\n")
}
