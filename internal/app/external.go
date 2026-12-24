package app

import (
	"bytes"
	"cmp"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"leaflet/internal/mcp"
	"leaflet/internal/theme"
	"leaflet/locales"
)

// externalClients are the agents Settings › External shows how to set up by hand, by their names, the last any other,
// which goes by the app's language's word.
var externalClients = []struct{ id, label string }{
	{"codex", "Codex"}, {"claude", "Claude Code"}, {"opencode", "OpenCode"}, {"cursor", "Cursor"}, {"vscode", "VS Code"}, {"other", ""},
}

// externalState is Settings › External: the agents found, and where the app runs from and whether macOS moved it there
// to run it (App Translocation), all read again as they are checked.
type externalState struct {
	agents        []agentStatus
	exe           string
	moved         bool
	checked       time.Time
	checking      bool
	busy, waiting string
	waitUntil     atomic.Int64
	disconnecting bool
	byHand        bool
	client        int
	command       commandUI
}

func (a *App) externalSettings() {
	a.mountUI()
	heading(locales.SettingsSectionExternal(), locales.ExternalDesc())
	if !a.external.checking && time.Since(a.external.checked) > 3*time.Second {
		a.checkAgents()
	}
	ui.Show(func() bool {
		a.track()
		return a.external.moved
	}, func() {
		notice("warn", "triangle-alert", locales.ExternalMoveFirst(), nil)
	})
	ui.Dynamic(func() {
		a.track()
		var found []agentStatus
		for _, s := range a.external.agents {
			if s.installed {
				found = append(found, s)
			}
		}
		switch {
		case a.external.checked.IsZero():
			ui.Text(locales.ExternalLooking()).Style(style.FontSize(13), style.TextColor(theme.C.TextMuted))
		case len(found) == 0:
			ui.Text(locales.ExternalNoneFound()).Style(style.FontSize(13), style.TextColor(theme.C.TextMuted))
		default:
			exe, dir, moved := a.external.exe, a.st.Dir, a.external.moved
			card("agents", func() {
				for i, s := range found {
					a.agentRow(s, exe, dir, moved, i == 0)
				}
			})
		}
	})
	card("live-edits", func() {
		settingRow("live", locales.ExternalLiveEdits(), locales.ExternalLiveEditsDesc(), true, func() {
			toggleSwitch("live", locales.ExternalLiveEdits(), &a.settings.LiveAgentEdits, func(on bool) {
				a.saveSettings()
				if !on {
					a.hideWatch()
				}
			})
		})
	})
	byHandSig := bindPtr(a, &a.external.byHand)
	ui.Collapsible(locales.ExternalByHand(), byHandSig, func() {
		a.setupByHand()
	}).Key("by-hand")

	a.commandSettings(a.external.exe, a.external.moved)
}

func (a *App) agentRow(s agentStatus, exe, dir string, moved, first bool) {
	a.mountUI()
	id := s.app.id
	statusInfo := func() (icon, text string, color style.Color) {
		a.track()
		pal := theme.Of()
		icon, text, color = "", locales.ExternalNotConnected(), pal.TextMuted
		switch {
		case s.entry == nil && a.external.waiting == id:
			icon, text = "clock", locales.ExternalFinishIn(s.app.label)
		case s.entry == nil:
		case !s.current(exe, dir):
			icon, text, color = "circle-alert", locales.ExternalNotSetUp(), pal.WarnText
		case !s.seen.IsZero():
			icon, text, color = "check", locales.ExternalLastUsed(humanTime(s.seen)), pal.OkText
		case !s.connected.IsZero():
			icon, text, color = "check", locales.ExternalConnected(), pal.OkText
		case id == "chatgpt":
			icon, text, color = "rotate-cw", locales.ExternalAddedChatGPT(), pal.WarnText
		default:
			icon, text, color = "rotate-cw", locales.ExternalAdded(s.app.label), pal.WarnText
		}
		return icon, text, color
	}
	row := ui.Row().Key(id).Style(style.Padding(12, 16), style.Gap(16), style.Align(style.Center), style.Width(style.Fill))
	if !first {
		row.Style(style.BorderWidth(1, 0, 0, 0), style.BorderColor(theme.C.Divider))
	}
	row.Children(func() {
		ui.Column().Style(style.Grow(1), style.Gap(3)).Children(func() {
			ui.Text(s.app.label).Style(style.FontSize(14), style.FontWeight(500), style.TextColor(theme.C.Text))
			ui.Row().Style(style.Gap(5), style.Align(style.Center)).Children(func() {
				ui.DynamicOn(func() string {
					ic, _, _ := statusInfo()
					return ic
				}, func(ic string) {
					if ic != "" {
						ui.Icon(theme.Icon(ic)).Style(style.FontSize(13), style.TextColor(func() style.Color {
							_, _, c := statusInfo()
							return c
						}))
					}
				})
				ui.Text(func() string {
					_, txt, _ := statusInfo()
					return txt
				}).Style(style.FontSize(12), style.TextColor(func() style.Color {
					_, _, c := statusInfo()
					return c
				}))
			})
		})
		type actionKey struct {
			thisBusy, disconnecting, anyBusy bool
		}
		ui.DynamicOn(func() actionKey {
			a.track()
			return actionKey{
				thisBusy:      a.external.busy == id,
				disconnecting: a.external.disconnecting,
				anyBusy:       a.external.busy != "",
			}
		}, func(k actionKey) {
			switch {
			case k.thisBusy:
				lbl := locales.ExternalConnecting()
				if k.disconnecting {
					lbl = locales.ExternalDisconnecting()
				}
				ui.Button("").Key("busy").Label(lbl).Disabled(true).Children(func() {
					ui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
						ui.Spinner().Style(style.Width(13), style.Height(13))
						ui.Text(lbl).Style(style.SingleLine(true))
					})
				})
			case s.entry != nil && s.current(exe, dir):
				button("disconnect", "", locales.ExternalDisconnect()).Disabled(k.anyBusy).OnClick(func() {
					a.disconnectAgent(s)
				})
			default:
				lbl := locales.ExternalConnect()
				if s.entry != nil {
					lbl = locales.ExternalUpdate()
				}
				primary("connect", "", lbl).Disabled(moved || k.anyBusy).OnClick(func() {
					a.connectAgent(s, exe, dir)
				})
			}
		})
	})
}

func (a *App) setupByHand() {
	c := ui.Current()
	clientSig := bindPtr(a, &a.external.client)
	snippetInfo := func() (where, snippet string) {
		a.track()
		idx := clientSig.Get()
		if idx < 0 || idx >= len(externalClients) {
			idx = 0
		}
		return agentSetup(externalClients[idx].id, a.external.exe, a.st.Dir)
	}
	card("connect", func() {
		ui.Row().Style(style.Padding(12, 16), style.Width(style.Fill)).Children(func() {
			labels := make([]string, len(externalClients))
			for i, cl := range externalClients {
				labels[i] = cmp.Or(cl.label, locales.ExternalClientOther())
			}
			ui.Segmented(clientSig, labels...).Key("client").Label(locales.ExternalByHand())
		})
		ui.Column().Style(style.Padding(0, 16, 14), style.Gap(8), style.Width(style.Fill)).Children(func() {
			ui.Text(func() string {
				where, _ := snippetInfo()
				return where
			}).Style(style.FontSize(12), style.TextColor(theme.C.TextMuted))
			ui.Row().Style(
				style.Width(style.Fill), style.Padding(8, 8, 8, 12), style.Gap(8), style.Radius(8),
				style.BorderWidth(1), style.BorderColor(theme.C.Divider), style.Background(theme.C.Ground), style.Align(style.Start),
			).Children(func() {
				ui.Text(func() string {
					_, snippet := snippetInfo()
					return snippet
				}).Style(style.Font("monospace"), style.FontSize(12), style.TextColor(theme.C.Text), style.Grow(1), style.MinWidth(0)).Selectable()
				tools(func() {
					iconButton("copy", "copy", locales.CommonCopy()).OnClick(func() {
						snippet := ui.Untrack(func() string {
							_, s := snippetInfo()
							return s
						})
						c.WriteClipboard(snippet)
						c.Toast(locales.CommonCopied())
					})
				})
			})
		})
	})
}

func (a *App) checkAgents() {
	a.external.checking = true
	a.external.exe = executable()
	a.external.moved = translocated(a.external.exe)
	go func() {
		found := a.findAgents()
		a.update(func() { a.foundAgents(found) })
	}()
}

func (a *App) findAgents() []agentStatus {
	return detectAgents(currentAgentEnv(), a.st.ValuesWithPrefix(mcp.SeenPrefix), a.st.ValuesWithPrefix(mcp.ConnectedPrefix))
}

func (a *App) foundAgents(found []agentStatus) {
	a.external.agents, a.external.checked, a.external.checking = found, time.Now(), false
	for _, s := range found {
		if s.app.id == a.external.waiting && s.entry != nil {
			a.external.waiting = ""
		}
	}
}

func (a *App) connectAgent(s agentStatus, exe, dir string) {
	if link := installLink(s.app.id, exe, dir); link != "" {
		again := a.external.waiting == s.app.id
		a.external.waiting = s.app.id
		a.external.waitUntil.Store(time.Now().Add(agentWait).UnixNano())
		if err := openInstallLink(link); err != nil {
			a.external.waiting = ""
			a.toast(locales.ExternalConnectFailed(s.app.label, err.Error()))
			return
		}
		if a.revSig != nil {
			a.touch()
		}
		if !again {
			go a.awaitAgent(s.app.id)
		}
		return
	}
	a.external.disconnecting = false
	a.changeAgent(s, func() error { return connectAgent(s.app.settingsID(), s.cli, currentAgentEnv(), exe, dir) }, locales.ExternalConnectFailed)
}

func (a *App) disconnectAgent(s agentStatus) {
	a.external.disconnecting = true
	a.changeAgent(s, func() error { return disconnectAgent(s.app.settingsID(), s.cli, currentAgentEnv()) }, locales.ExternalDisconnectFailed)
}

func (a *App) changeAgent(s agentStatus, fn func() error, failed func(app, err string) string) {
	a.external.busy = s.app.id
	if a.revSig != nil {
		a.touch()
	}
	go func() {
		err := fn()
		found := a.findAgents()
		a.update(func() {
			a.external.busy = ""
			a.foundAgents(found)
			if err != nil {
				a.toast(failed(s.app.label, err.Error()))
			}
		})
	}()
}

var openInstallLink = func(link string) error { return mygo.Shell.OpenExternal(link) }

const agentWait = 3 * time.Minute

func (a *App) awaitAgent(id string) {
	env := currentAgentEnv()
	for time.Now().UnixNano() < a.external.waitUntil.Load() {
		time.Sleep(2 * time.Second)
		if e, _ := readEntry(id, env); e != nil {
			a.update(a.checkAgents)
			return
		}
	}
	a.update(func() {
		switch {
		case a.external.waiting != id:
		case time.Now().UnixNano() < a.external.waitUntil.Load():
			go a.awaitAgent(id)
		default:
			a.external.waiting = ""
		}
	})
}

func executable() string {
	p, err := os.Executable()
	if err != nil {
		return "leaflet"
	}
	if real, err := filepath.EvalSymlinks(p); err == nil {
		p = real
	}
	return p
}

func agentSetup(client, exe, dir string) (where, snippet string) {
	server := `"command": ` + jsonString(exe) + `,
      "args": ["mcp"],
      "env": { "LEAFLET_DATA_DIR": ` + jsonString(dir) + ` }`
	switch client {
	case "claude":
		return locales.ExternalRunInTerminal(), "claude mcp add -s user leaflet -e LEAFLET_DATA_DIR=" + shellWord(dir) + " -- " + shellWord(exe) + " mcp"
	case "opencode":
		return locales.ExternalRunInTerminal(), "opencode mcp add --global leaflet --env LEAFLET_DATA_DIR=" + shellWord(dir) + " -- " + shellWord(exe) + " mcp"
	case "codex":
		return locales.ExternalAddTo("~/.codex/config.toml"), `[mcp_servers.leaflet]
command = ` + jsonString(exe) + `
args = ["mcp"]
env = { LEAFLET_DATA_DIR = ` + jsonString(dir) + ` }`
	case "cursor":
		return locales.ExternalAddTo("~/.cursor/mcp.json"), `{
  "mcpServers": {
    "leaflet": {
      ` + server + `
    }
  }
}`
	case "vscode":
		return locales.ExternalAddToVSCode(), `{
  "servers": {
    "leaflet": {
      "type": "stdio",
      ` + server + `
    }
  }
}`
	}
	return locales.ExternalAddToOther(), `{
  "mcpServers": {
    "leaflet": {
      ` + server + `
    }
  }
}`
}

func jsonString(s string) string {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(s)
	return strings.TrimSuffix(b.String(), "\n")
}

func shellWord(s string) string {
	if runtime.GOOS == "windows" {
		return windowsQuote(s)
	}
	return shellQuote(s)
}

func windowsQuote(s string) string {
	if s != "" && !strings.ContainsAny(s, " '\"$`&|<>()[]{}^;,=!%@#~+\t") {
		return s
	}
	var b strings.Builder
	b.WriteByte('"')
	slashes := 0
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case '\\':
			slashes++
		case '"':
			for range slashes*2 + 1 {
				b.WriteByte('\\')
			}
			b.WriteByte('"')
			slashes = 0
		default:
			for range slashes {
				b.WriteByte('\\')
			}
			b.WriteByte(s[i])
			slashes = 0
		}
	}
	for range slashes * 2 {
		b.WriteByte('\\')
	}
	b.WriteByte('"')
	return b.String()
}

func shellQuote(s string) string {
	if s != "" && !strings.ContainsAny(s, " '\"\\$`!*?;&|<>()[]{}#~\t\n") {
		return s
	}
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}
