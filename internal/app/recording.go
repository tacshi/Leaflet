package app

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/audio"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"leaflet/internal/agents/endpoint"
	"leaflet/internal/doc"
	"leaflet/internal/export"
	"leaflet/internal/guard"
	"leaflet/internal/macspeech"
	"leaflet/internal/recording"
	"leaflet/internal/store"
	"leaflet/internal/theme"
	"leaflet/locales"
)

func (a *App) exportRecordingAudio(rec store.Recording, title string) {
	a.saveExport(export.SafeName(title)+".wav", func(path string) error {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Minute)
		defer cancel()
		audio, err := a.rec.OpenAudio(ctx, rec)
		if err != nil {
			return err
		}
		defer func() { _ = audio.Close() }()
		return export.Save(path, audio)
	})
}

func (a *App) exportTranscript(rec store.Recording, title, format string) {
	text := recording.TranscriptFile(rec.Transcript, format)
	a.saveExport(export.SafeName(title)+"."+format, func(path string) error {
		return export.Save(path, strings.NewReader(text))
	})
}

func (a *App) saveExport(name string, save func(path string) error) {
	guard.Go(func() {
		path, _ := mygo.Dialog.Save(mygo.SaveDialogOptions{Title: locales.HostExportTitle(), DefaultPath: name})
		if path == "" {
			return
		}
		err := save(path)
		a.update(func() {
			if err != nil {
				a.toast(locales.HostErrorExport(err.Error()))
			} else {
				a.toast(locales.HostExported(filepath.Base(path)))
			}
		})
	})
}

func (a *App) startRecording(pageID, provider string) {
	ed := a.openEditor(pageID)
	err := a.rec.Start(pageID, a.sttFor(pageID, provider), a.online && !a.settings.WorkOffline, func(n *doc.Node) {
		if ed != nil {
			ed.InsertBlocks(n)
			a.savePage()
			if a.revSig != nil {
				a.touch()
			}
			return
		}
		err := a.pageCore().EditPage(pageID, func(c *doc.Content) bool {
			return c.Insert(doc.Position{At: "end"}, n.Clone()) == nil
		})
		if err != nil {
			a.toast(locales.RecCouldNotSave(err.Error()))
		}
	})
	if err != nil {
		a.toast(err.Error())
	}
	if a.revSig != nil {
		a.touch()
	}
}

func (a *App) recordingPill() {
	a.ensureMounted()
	c := ui.Current()
	st := &a.rec.State

	tick := ui.NewSignal(0)
	ui.Show(func() bool {
		a.track()
		return !st.Paused && !st.Starting
	}, func() {
		every(c, 500*time.Millisecond, func() {
			tick.Set(tick.Peek() + 1)
		})
	})

	ui.Row().Key("rec-pill").Style(
		style.Height(28), style.Padding(0, 4, 0, 10), style.Gap(8), style.Radius(999),
		style.Background(theme.C.DangerBg), style.BorderWidth(1), style.BorderColor(theme.C.DangerBorder),
		style.Align(style.Center),
	).Children(func() {
		ui.Show(func() bool {
			a.track()
			return !st.Paused
		}, func() {
			pulse := ui.Loop(1200*time.Millisecond, ui.Bounce(ui.EaseInOut))
			ui.Box().Style(
				style.Width(8), style.Height(8), style.Radius(4),
				style.Background(theme.C.Danger),
				style.Opacity(func() float32 { return 0.4 + 0.6*pulse.Get() }),
			)
		}, func() {
			ui.Box().Style(style.Width(8), style.Height(8), style.Radius(4), style.Background(theme.C.Danger))
		})

		ui.Text(func() string {
			a.track()
			tick.Get()
			if st.Starting {
				return locales.RecStarting()
			}
			return recording.FormatDuration(a.rec.Elapsed())
		}).Style(style.FontSize(12.5), style.FontWeight(600), style.TextColor(theme.C.DangerText), style.FontFeatures("tnum"))

		pause := ui.ButtonBase().Key("pause").Style(
			style.Width(22), style.Height(22), style.Align(style.Center), style.Justify(style.Center),
			style.Radius(999), style.TextColor(theme.C.DangerText),
		).Label(func() string {
			a.track()
			if st.Paused {
				return locales.RecPlay()
			}
			return locales.CommonPause()
		}).Disabled(func() bool {
			a.track()
			return st.Starting
		})
		pause.Children(func() {
			ui.Icon(func() *ui.SVG {
				a.track()
				if st.Paused {
					return theme.Icon("play")
				}
				return theme.Icon("pause")
			}).Style(style.FontSize(12))
		})
		pause.OnClick(func() {
			a.rec.TogglePause()
			a.touch()
		})

		stop := ui.ButtonBase().Key("stop").Style(
			style.Width(22), style.Height(22), style.Align(style.Center), style.Justify(style.Center),
			style.Radius(999), style.Background(theme.C.Danger),
		).Label(locales.RecStop()).Tooltip(locales.RecStop())
		stop.Children(func() {
			ui.Box().Style(style.Width(8), style.Height(8), style.Radius(2), style.Background(theme.C.OnAccent))
		})
		stop.OnClick(func() {
			a.rec.Stop()
			a.touch()
		})
	})
}

func (a *App) recView() *mygo.WebView {
	if a.rec == nil || a.capture == nil || !a.rec.Active() {
		return nil
	}
	return a.capture.View()
}

type player struct {
	p       *audio.Player
	loading bool
	from    time.Duration
}

func (a *App) dropGonePlayers() {
	if len(a.players) == 0 {
		return
	}
	shown := map[string]bool{}
	if a.page != nil {
		a.page.editor.Content.Walk(func(n *doc.Node, _ *doc.Node) {
			if n.Type == "recording" {
				shown[n.Str("recording_id")] = true
			}
		})
	}
	changed := false
	for id, pl := range a.players {
		if !shown[id] {
			if pl.p != nil {
				pl.p.Close()
			}
			delete(a.players, id)
			if a.now.rec == id {
				a.now = nowPlaying{}
			}
			changed = true
		}
	}
	if changed && a.revSig != nil {
		a.touch()
	}
}

func (a *App) dropPlayers() {
	for id, pl := range a.players {
		if pl.p != nil {
			pl.p.Close()
		}
		delete(a.players, id)
	}
}

func (a *App) play(rec store.Recording) {
	if rec.Status == "recording" || a.rec != nil && a.rec.Active() && a.rec.State.ID == rec.ID {
		return
	}
	pl := a.players[rec.ID]
	if pl == nil {
		if a.players == nil {
			a.players = map[string]*player{}
		}
		pl = &player{}
		a.players[rec.ID] = pl
	}
	if pl.p != nil {
		if pl.p.Playing() {
			pl.p.Pause()
		} else {
			if pl.p.Position() >= pl.p.Duration() {
				pl.p.Seek(0)
			}
			a.playAlone("", rec.ID)
			pl.p.Play()
		}
		if a.revSig != nil {
			a.touch()
		}
		return
	}
	if pl.loading {
		return
	}
	pl.loading = true
	if a.revSig != nil {
		a.touch()
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), recording.DownloadWait(recording.AudioSize(rec.DurationMs)))
		defer cancel()
		// The player decodes the audio from its file as it plays, rather
		// than holding hours of it in memory, and closes the file with it.
		var p *audio.Player
		f, err := a.playable(ctx, rec)
		if err == nil {
			if p, err = audio.OpenStream(f); err != nil {
				_ = f.Close()
			}
		}
		a.update(func() {
			pl.loading = false
			if a.players[rec.ID] != pl {
				if p != nil {
					p.Close()
				}
				return
			}
			if err != nil {
				a.toast(locales.RecCouldNotPlay(err.Error()))
				return
			}
			pl.p = p.SetSpeed(a.speed()).SetPreservesPitch(true)
			if pl.from > 0 {
				pl.p.Seek(pl.from)
			}
			a.playAlone("", rec.ID)
			pl.p.Play()
		})
	}()
}

// playable opens a recording's audio for a player to read as it plays: its
// file on this device, or else a copy downloaded for the player, deleted
// once closed.
func (a *App) playable(ctx context.Context, rec store.Recording) (io.ReadSeekCloser, error) {
	from, err := a.rec.OpenAudio(ctx, rec)
	if err != nil {
		return nil, err
	}
	if f, ok := from.(io.ReadSeekCloser); ok {
		return f, nil
	}
	defer func() { _ = from.Close() }()
	f, err := os.CreateTemp("", "leaflet-play-*.wav")
	if err != nil {
		return nil, err
	}
	copied := downloaded{f}
	if _, err = io.Copy(f, from); err == nil {
		_, err = f.Seek(0, io.SeekStart)
	}
	if err != nil {
		_ = copied.Close()
		return nil, err
	}
	return copied, nil
}

// downloaded is a recording's audio fetched for a player, deleted once the
// player closes it.
type downloaded struct{ *os.File }

func (d downloaded) Close() error {
	err := d.File.Close()
	_ = os.Remove(d.Name())
	return err
}

type recView struct {
	rec   store.Recording
	err   error
	lines []store.Segment
	gen   int
}

func (a *App) recordingView(id string) recView {
	v, ok := a.recs[id]
	if ok && v.gen == a.recsGen {
		return v
	}
	if a.recsLoading == nil {
		a.recsLoading = map[string]bool{}
	}
	if !a.recsLoading[id] {
		a.recsLoading[id] = true
		st := a.st
		gen := a.recsGen
		var loaded recView
		a.offMain(func() {
			rec, err := st.Recording(id)
			loaded = recView{rec: rec, err: err, gen: gen}
			if err == nil {
				loaded.lines = recording.Tidy(rec.Transcript)
			}
		}, func() {
			if a.recsGen != gen {
				return
			}
			delete(a.recsLoading, id)
			if a.recs == nil {
				a.recs = map[string]recView{}
			}
			a.recs[id] = loaded
		})
		if cached, ok := a.recs[id]; ok && cached.gen == a.recsGen {
			return cached
		}
	}
	if ok {
		return v
	}
	return recView{}
}

type recNoticeState struct {
	id, err, status string
	ro              bool
}

type recTranscriptState struct {
	blockID, recID string
	gen, nLines    int
	durMs          int
	open           bool
	current        int
}

func (a *App) recordingBlock(n *doc.Node) {
	a.ensureMounted()
	if n == nil {
		return
	}
	c := ui.Current()
	blockID := n.ID
	ui.OnCleanup(func() {
		if a.page != nil && !a.page.editor.HasBlock(blockID) {
			a.dropGonePlayers()
		}
	})

	recIDOf := func() string {
		cur := a.liveNode(n)
		if cur == nil {
			return ""
		}
		return cur.Str("recording_id")
	}
	isLive := func() bool {
		id := recIDOf()
		return a.rec != nil && a.rec.Active() && a.rec.State.ID == id
	}
	isReadOnly := func() bool {
		return a.page == nil || a.page.editor.ReadOnly || !a.canEdit(a.page.id)
	}

	tick := ui.NewSignal(0)
	ui.Show(func() bool {
		a.track()
		tick.Get()
		pl := a.players[recIDOf()]
		return pl != nil && pl.p != nil && pl.p.Playing()
	}, func() {
		every(c, lineTick, func() {
			tick.Set(tick.Peek() + 1)
		})
	})

	ui.Column().Key("rec:"+n.ID).Style(
		style.Padding(14, 16), style.Gap(12), style.Radius(10),
		style.BorderWidth(1), style.BorderColor(theme.C.Divider), style.Background(theme.C.Surface),
	).Children(func() {
		ui.Row().Style(style.Gap(10), style.Align(style.Center)).Children(func() {
			ui.Box().Style(
				style.Width(30), style.Height(30), style.Radius(999),
				style.Align(style.Center), style.Justify(style.Center),
				style.Background(func() style.Color {
					a.track()
					if isLive() {
						return theme.Of().DangerBg
					}
					return theme.Of().AccentSoft
				}),
			).Children(func() {
				ui.Icon(theme.Icon("audio-lines")).Style(
					style.FontSize(15),
					style.TextColor(func() style.Color {
						a.track()
						if isLive() {
							return theme.Of().Danger
						}
						return theme.Of().AccentText
					}),
				)
			})
			ui.Column().Style(style.Grow(1)).Children(func() {
				ui.Text(func() string {
					a.track()
					cur := a.liveNode(n)
					v := a.recordingView(cur.Str("recording_id"))
					return a.recordingTitle(cur, v.rec, v.err == nil)
				}).Style(style.FontSize(14), style.FontWeight(600), style.TextColor(theme.C.Text))
				ui.Text(func() string {
					a.track()
					id := recIDOf()
					v := a.recordingView(id)
					switch {
					case v.err != nil:
						return locales.RecNotFound()
					case isLive():
						return a.rec.State.Engine
					case a.rec != nil && a.rec.Finishing[id]:
						return locales.RecAddingTimestamps()
					case a.rec != nil && a.rec.Transcribing[id]:
						return locales.RecTranscribing()
					default:
						return recording.Status(v.rec)
					}
				}).Style(style.FontSize(12), style.TextColor(theme.C.TextMuted))
			})
			ui.Show(func() bool {
				a.track()
				id := recIDOf()
				v := a.recordingView(id)
				return v.err == nil && !isLive() && v.rec.Status != "recording"
			}, func() {
				var more ui.Element
				tools(func() {
					playLabel := func() string {
						a.track()
						tick.Get()
						if pl := a.players[recIDOf()]; pl != nil && pl.p != nil && pl.p.Playing() {
							return locales.CommonPause()
						}
						return locales.RecPlay()
					}
					b := ui.Button("").Key("play").Label(playLabel).Tooltip(playLabel).Style(style.Padding(6)).
						Disabled(func() bool {
							a.track()
							pl := a.players[recIDOf()]
							return pl != nil && pl.loading
						})
					b.Children(func() {
						ui.Icon(func() *ui.SVG {
							a.track()
							tick.Get()
							if pl := a.players[recIDOf()]; pl != nil && pl.p != nil && pl.p.Playing() {
								return theme.Icon("pause")
							}
							return theme.Icon("play")
						}).Style(style.FontSize(16))
					})
					b.OnClick(func() {
						v := a.recordingView(recIDOf())
						if v.err == nil {
							a.play(v.rec)
						}
					})
					more = iconButton("more", "ellipsis", locales.RecActions())
				})
				more.Menu(func(m *ui.Menu) {
					cur := a.liveNode(n)
					id := cur.Str("recording_id")
					v := a.recordingView(id)
					rec := v.rec
					ro := isReadOnly()
					name := a.recordingTitle(cur, rec, true)

					m.Item(locales.RecRename()).Disabled(ro).OnClick(func() {
						a.dialogs.openRenameRecording(cur.ID, name)
						a.touch()
					})
					m.Item(locales.RecCopyTranscript()).Disabled(len(rec.Transcript) == 0).OnClick(func() {
						c.WriteClipboard(recording.TranscriptText(rec))
						c.Toast(locales.CommonCopied())
					})
					m.Item(locales.RecInsertTranscript()).Disabled(len(rec.Transcript) == 0 || ro).OnClick(func() {
						a.insertTranscript(cur.ID, rec)
					})
					m.Item(locales.RecExportAudio()).Disabled(rec.LocalPath == "" && rec.AudioPath == "").OnClick(func() {
						a.exportRecordingAudio(rec, name)
					})
					m.Submenu(locales.RecExportTranscript(), func(m *ui.Menu) {
						for _, f := range []struct{ format, label string }{
							{recording.TranscriptTxt, locales.RecExportText()},
							{recording.TranscriptSrt, locales.RecExportSrt()},
							{recording.TranscriptVtt, locales.RecExportVtt()},
						} {
							m.Item(f.label).OnClick(func() {
								a.exportTranscript(rec, name, f.format)
							})
						}
					}).Disabled(len(rec.Transcript) == 0)
					m.Item(locales.RecSummarize()).Disabled(len(rec.Transcript) == 0 || a.hub == nil || !a.hub.Available() || ro).OnClick(func() {
						a.openPageAgent()
						a.hub.Chat(a.page.id, locales.RecSummarizePrompt(name), []string{cur.ID})
						a.touch()
					})
					m.Item(locales.CardFollowAlong()).Checked(a.followOn()).Disabled(len(rec.Transcript) == 0).OnClick(func() {
						a.setFollow(!a.followOn())
					})
					transcribeLabel := locales.RecTranscribeAgain()
					if len(rec.Transcript) == 0 {
						transcribeLabel = locales.RecTranscribe()
					}
					busy := a.rec != nil && a.rec.Transcribing[id]
					a.transcribeItem(m, a.openPageID(), transcribeLabel, ro || busy, func(provider string) {
						if err := a.rec.Retranscribe(id, a.sttFor(a.openPageID(), provider), a.online && !a.settings.WorkOffline); err != nil {
							a.toast(err.Error())
						}
						a.touch()
					})
					m.Separator()
					m.Item(locales.CommonDelete()).Danger().Disabled(ro).OnClick(func() {
						if a.page != nil {
							a.page.editor.Edit(func(content *doc.Content) { content.Remove(cur.ID) })
							a.touch()
						}
					})
				})
			})
		})

		ui.Show(func() bool {
			a.track()
			return isLive()
		}, func() {
			a.levelMeterFunc(func() []float64 {
				if a.rec == nil {
					return nil
				}
				return a.rec.State.Levels
			})
			ui.Show(func() bool {
				a.track()
				return a.rec != nil && a.rec.State.LiveText != ""
			}, func() {
				ui.Column().Key("live").Style(style.MaxHeight(2*liveLine), style.Reverse(true), style.Overflow(style.Clip)).Children(func() {
					ui.Text(func() string {
						a.track()
						if a.rec == nil {
							return ""
						}
						return a.rec.State.LiveText
					}).Style(
						style.FontSize(13.5), style.FixedLineHeight(liveLine), style.NoShrink(true),
						style.TextColor(theme.C.TextSecondary),
						style.Font(func() string {
							a.track()
							theme.FontsChosen()
							if a.rec == nil {
								return theme.PageFamily("")
							}
							return theme.PageFamily(a.rec.State.LiveText)
						}),
					)
				})
			})
		}, func() {
			ui.Show(func() bool {
				a.track()
				return a.recordingView(recIDOf()).err == nil
			}, func() {
				ui.Show(func() bool {
					a.track()
					pl := a.players[recIDOf()]
					return pl != nil && pl.p != nil
				}, func() {
					a.playerBarFunc(
						func() time.Duration {
							a.track()
							tick.Get()
							if pl := a.players[recIDOf()]; pl != nil && pl.p != nil {
								return pl.p.Position()
							}
							return 0
						},
						func() time.Duration {
							a.track()
							tick.Get()
							if pl := a.players[recIDOf()]; pl != nil && pl.p != nil {
								return pl.p.Duration()
							}
							return 0
						},
						func(t time.Duration) {
							if pl := a.players[recIDOf()]; pl != nil && pl.p != nil {
								pl.p.Seek(t)
								a.watchSystemAudio()
								a.touch()
							}
						},
					)
				})

				ui.DynamicOn(func() recNoticeState {
					a.track()
					id := recIDOf()
					v := a.recordingView(id)
					if v.err != nil || v.rec.Error == "" {
						return recNoticeState{}
					}
					return recNoticeState{
						id:     id,
						err:    v.rec.Error,
						status: v.rec.Status,
						ro:     isReadOnly(),
					}
				}, func(st recNoticeState) {
					if st.err == "" {
						return
					}
					kind := "warn"
					if st.status == "failed" {
						kind = "danger"
					}
					var dismiss func()
					if !st.ro {
						dismiss = func() {
							if err := a.rec.DismissError(st.id); err != nil {
								a.toast(err.Error())
								return
							}
							if cached, ok := a.recs[st.id]; ok {
								cached.rec.Error = ""
								a.recs[st.id] = cached
							}
							a.touch()
						}
					}
					closableNotice(kind, "circle-alert", st.err, nil, dismiss)
				})

				ui.DynamicOn(func() recTranscriptState {
					a.track()
					tick.Get()
					cur := a.liveNode(n)
					id := cur.Str("recording_id")
					v := a.recordingView(id)
					if v.err != nil || len(v.rec.Transcript) == 0 {
						return recTranscriptState{}
					}
					current := -1
					if sec, _, heard := a.playhead(cur.ID); heard {
						for i, s := range v.lines {
							if float64(s.StartMs)/1000 > sec {
								break
							}
							current = i
						}
					}
					return recTranscriptState{
						blockID: cur.ID,
						recID:   id,
						gen:     v.gen,
						nLines:  len(v.lines),
						durMs:   v.rec.DurationMs,
						open:    a.recOpen[cur.ID],
						current: current,
					}
				}, func(st recTranscriptState) {
					if st.nLines == 0 {
						return
					}
					v := a.recordingView(st.recID)
					rec := v.rec
					lines := v.lines
					if len(lines) == 0 {
						return
					}
					long := doc.FoldsTranscript(len(lines))
					col := timeColumn([]string{recording.FormatDuration(time.Duration(rec.DurationMs) * time.Millisecond)}, 12)
					ui.Column().Style(style.Gap(8)).Children(func() {
						line := func(i int) ui.Element {
							s := lines[i]
							at := time.Duration(s.StartMs) * time.Millisecond
							return timedRow(i, recording.FormatDuration(at), col, 12, func() bool {
								if s.Speaker != "" {
									ui.Text(locales.RecSpeaker(s.Speaker)).Style(style.FontSize(11.5), style.FontWeight(600), style.TextColor(theme.C.TextMuted))
								}
								ui.Text(s.Text).Style(
									style.FontSize(14),
									style.Font(func() string {
										theme.FontsChosen()
										return theme.PageFamily(s.Text)
									}),
									style.TextColor(theme.C.Text),
								)
								return false
							}, func() { a.seek(rec, at) })
						}
						if long && !st.open {
							a.rollingLines(st.blockID, st.current, len(lines), func(i int) ui.Element {
								row := line(i)
								if i == st.current {
									lightLine(row)
								}
								return row
							})
						} else {
							for i := range lines {
								row := line(i)
								if i == st.current {
									a.markLine(row, st.blockID, i)
								}
							}
						}
						if long {
							foldButton(len(lines), st.open, col).OnClick(func() {
								if a.recOpen == nil {
									a.recOpen = map[string]bool{}
								}
								a.recOpen[st.blockID] = !st.open
								a.touch()
							})
						}
					})
				})
			})
		})
	})
}

const liveLine = 20

func (d *dialogs) openRenameRecording(id, title string) {
	d.recOpen, d.recBlock, d.recName, d.recSelect = true, id, title, true
	d.touch()
}

func (a *App) recordingDialog() {
	a.ensureMounted()
	d := &a.dialogs
	dialog(&d.recOpen, 380, func() {
		dialogHeader(locales.RecRenameTitle(), "", &d.recOpen)
		ui.Column().Style(style.Padding(0, 20, 20), style.Gap(14)).Children(func() {
			in := field("name", &d.recName, locales.RecName())
			in.AutoFocus()
			in.OnFocus(func(focused bool) {
				if focused && d.recSelect {
					d.recSelect = false
					in.SetTextSelection(0, utf8.RuneCountInString(d.recName))
				}
			})
			save := func() {
				d.recOpen = false
				if a.page != nil && !a.page.editor.ReadOnly {
					n := a.page.editor.Content.Find(d.recBlock)
					if n != nil && n.Type == "recording" {
						name := strings.TrimSpace(d.recName)
						if name != "" && name != n.Str("title") {
							id := n.ID
							a.page.editor.Edit(func(content *doc.Content) { content.Find(id).Set("title", name) })
						}
					}
				}
				a.touch()
			}
			in.OnSubmit(func() {
				save()
			})
			ui.Row().Style(style.Gap(8), style.Justify(style.End)).Children(func() {
				button("cancel", "", locales.CommonCancel()).OnClick(func() {
					d.recOpen = false
					a.touch()
				})
				primary("save", "", locales.CommonRename()).OnClick(func() {
					save()
				})
			})
		})
	})
}

func (a *App) recordingTitle(n *doc.Node, rec store.Recording, found bool) string {
	page := ""
	if a.page != nil {
		page = a.page.title
	}
	return recording.BlockTitle(n.Str("title"), rec.CreatedAt, found, page)
}

func (a *App) seek(rec store.Recording, t time.Duration) {
	pl := a.players[rec.ID]
	if pl == nil || pl.p == nil {
		a.play(rec)
		if pl = a.players[rec.ID]; pl != nil {
			pl.from = t
		}
		return
	}
	pl.p.Seek(t)
	if !pl.p.Playing() {
		a.playAlone("", rec.ID)
		pl.p.Play()
	}
	if a.revSig != nil {
		a.touch()
	}
}

func (a *App) scrubBarFunc(pos, dur func() time.Duration, seek func(time.Duration)) {
	a.ensureMounted()
	ui.Row().Key("scrub").Style(style.Gap(10), style.Align(style.Center)).Children(func() {
		ui.Text(func() string {
			return recording.FormatDuration(pos())
		}).Style(style.FontSize(12), style.TextColor(theme.C.TextMuted), style.FontFeatures("tnum"))

		v := ui.NewSignal(0.0)
		ui.Watch(func() float64 {
			a.track()
			p, d := pos(), dur()
			if d <= 0 {
				return 0
			}
			return max(0, min(1, float64(p)/float64(d)))
		}, func(frac, _ float64) {
			v.Set(frac)
		})

		bar := ui.SliderBase(v, 0, 1).Key("bar").Label(locales.RecPlay()).Style(style.Grow(1), style.Height(14))
		bar.Draw(func(p *ui.Painter, r ui.Rect) {
			pal := theme.Peek()
			val := float32(v.Peek())
			y := r.Y + r.H/2 - 2
			p.Fill(ui.Rect{X: r.X, Y: y, W: r.W, H: 4}, pal.Divider, 2)
			p.Fill(ui.Rect{X: r.X, Y: y, W: r.W * val, H: 4}, pal.Accent, 2)
			p.Fill(ui.Rect{X: r.X + r.W*val - 6, Y: r.Y + r.H/2 - 6, W: 12, H: 12}, pal.Accent, 6)
		})
		ui.Effect(func() {
			v.Get()
			theme.Of()
			bar.Repaint()
		})
		bar.OnChange(func() {
			d := ui.Untrack(dur)
			seek(time.Duration(v.Peek() * float64(d)))
		})

		ui.Text(func() string {
			return recording.FormatDuration(dur())
		}).Style(style.FontSize(12), style.TextColor(theme.C.TextMuted), style.FontFeatures("tnum"))
	})
}

func (a *App) levelMeterFunc(levelsFn func() []float64) {
	a.ensureMounted()
	box := ui.Box().Key("meter").Style(style.Height(36), style.Width(style.Fill))
	box.Draw(func(p *ui.Painter, r ui.Rect) {
		pal := theme.Peek()
		levels := levelsFn()
		const bar, step = 2.5, 4.5
		n := int(r.W / step)
		for i := 0; i < n; i++ {
			v := 0.0
			j := len(levels) - n + i
			if j >= 0 {
				v = levels[j]
			}
			h := max(float32(v)*r.H, 2.5)
			color := pal.Danger.Alpha(0.8)
			if j < 0 {
				color = pal.Divider
			}
			p.Fill(ui.Rect{X: r.X + float32(i)*step, Y: r.Y + (r.H-h)/2, W: bar, H: h}, color, bar/2)
		}
	})
	ui.Effect(func() {
		a.track()
		theme.Of()
		box.Repaint()
	})
}

func (a *App) insertTranscript(blockID string, rec store.Recording) {
	ed := a.page.editor
	if ed.ReadOnly {
		return
	}
	nodes := recording.TranscriptBlocks(rec)
	ed.Edit(func(c *doc.Content) { _ = c.Insert(doc.Position{After: blockID}, nodes...) })
	if a.revSig != nil {
		a.touch()
	}
}

func (a *App) findSpeech() {
	a.rec.FindingEngine()
	dir, err := mygo.App.Path(mygo.PathResources)
	if err != nil {
		a.update(func() { a.rec.SetEngine(nil) })
		return
	}
	h := macspeech.Find(dir)
	if h == nil {
		a.update(func() { a.rec.SetEngine(nil) })
		return
	}
	a.update(func() {
		a.rec.SetEngine(h)
		if recording.PreferOnDevice(&a.settings.Stt) {
			a.saveSettings()
		}
	})
}

type speechState struct {
	key, keyURL         string
	kept                recording.KeptKey
	keyLoaded, keyTyped bool
	keysRead            bool
	keyTimer            *time.Timer
	soniox              string
	sonioxSaved         bool
	moss                string
	mossSaved           bool
	open, adding        string
	saving              bool
	testing             bool
	testSeq             uint64
	testCancel          context.CancelFunc
	testResult          string
	testOK              bool
	micTesting          bool
	micText             string
}

func (s *speechState) cancelTest() {
	s.testSeq++
	if s.testCancel != nil {
		s.testCancel()
		s.testCancel = nil
	}
	s.testing = false
	s.testResult = ""
}

func (s *speechState) keyAt(url string) {
	if url == s.keyURL {
		return
	}
	if !endpoint.SameOrigin(url, s.keyURL) {
		s.key = s.kept.For(url)
	}
	s.keyURL = url
}

const sttControlW = 280

func (a *App) loadSpeechKeys() {
	s := &a.speech
	if s.keyLoaded {
		return
	}
	s.keyLoaded = true
	var kept recording.KeptKey
	var soniox, moss bool
	a.offMain(func() {
		kept, soniox, moss = recording.LoadEndpointKey(), recording.LocalSonioxKey() != "", recording.MossKey() != ""
	}, func() { a.speechKeysRead(kept, soniox, moss) })
}

func (a *App) speechKeysRead(kept recording.KeptKey, soniox, moss bool) {
	s := &a.speech
	if s.keysRead {
		return
	}
	s.keysRead = true
	if !s.keyTyped {
		s.kept, s.keyURL = kept, a.settings.Stt.BaseURL
		s.key = kept.For(s.keyURL)
	}
	s.sonioxSaved, s.mossSaved = soniox, moss
}

func (a *App) currentSpeechKeys() recording.Keys {
	s := &a.speech
	hasEngine := a.rec != nil && a.rec.Engine != nil
	return recording.KeysOf(s.sonioxSaved, s.mossSaved, hasEngine)
}

func (a *App) speechProviderLists() (set, addable []recording.SpeechProvider) {
	s := &a.speech
	stt := a.settings.Stt
	keys := a.currentSpeechKeys()
	set, addable = recording.SpeechProviders(stt, keys)
	adding := s.adding
	if adding == "" && s.open != "" && !recording.SetUp(s.open, stt, keys) {
		adding = s.open
	}
	if adding != "" && !recording.SetUp(adding, stt, keys) {
		set = append(set, recording.SpeechProvider{ID: adding, Name: recording.ProviderName(adding)})
		addable = slices.DeleteFunc(addable, func(p recording.SpeechProvider) bool { return p.ID == adding })
	}
	return set, addable
}

func (a *App) onSpeechChanged() {
	s := &a.speech
	keys := a.currentSpeechKeys()
	if s.adding != "" && recording.SetUp(s.adding, a.settings.Stt, keys) {
		s.adding = ""
	}
	recording.PreferSetUp(&a.settings.Stt, keys)
	a.saveSettings()
}

type speechNoticeState struct {
	res string
	ok  bool
}

func (a *App) speechSettings() {
	a.ensureMounted()
	s := &a.speech
	ui.OnCleanup(s.cancelTest)
	stt := &a.settings.Stt
	a.loadSpeechKeys()
	s.keyAt(stt.BaseURL)

	providersMemo := ui.NewMemoFunc(func() []recording.SpeechProvider {
		a.track()
		set, _ := a.speechProviderLists()
		return set
	}, slices.Equal)

	headingWith(locales.RecSttTitle(), locales.RecSttSubtitle(), func() {
		add := primary("add", "plus", locales.SettingsAddProvider()).Disabled(func() bool {
			a.track()
			_, addable := a.speechProviderLists()
			return len(addable) == 0
		})
		add.Menu(func(m *ui.Menu) {
			_, addable := a.speechProviderLists()
			for _, p := range addable {
				m.Item(p.Name).OnClick(func() {
					s.cancelTest()
					s.adding, s.open = p.ID, p.ID
					a.touch()
				})
			}
		})
	})

	card("engine", func() {
		ui.Show(func() bool {
			return len(providersMemo.Get()) == 0
		}, func() {
			settingRow("none", locales.RecSttNoProviders(), locales.RecSttNoProvidersDesc(), true, nil)
		})

		ui.For(providersMemo, func(p recording.SpeechProvider) string { return p.ID }, func(p recording.SpeechProvider) {
			id := p.ID
			nameFn := func() string {
				for _, cur := range providersMemo.Get() {
					if cur.ID == id {
						return cur.Name
					}
				}
				return p.Name
			}
			row := ui.ButtonBase().Key("sp:"+id).Style(
				style.Justify(style.Start),
				style.Dynamic(func() style.Attr {
					pal := theme.Of()
					st := style.Hover(style.Background(pal.Hover))
					list := providersMemo.Get()
					if len(list) > 0 && list[0].ID != id {
						st = style.Of(st, style.BorderWidth(1, 0, 0, 0), style.BorderColor(pal.Divider))
					}
					return st
				}),
			).Label(nameFn)
			row.Children(func() {
				settingRow("row", nameFn, func() string {
					for _, cur := range providersMemo.Get() {
						if cur.ID == id {
							return cur.Place
						}
					}
					return p.Place
				}, true, func() {
					ui.Icon(func() *ui.SVG {
						a.track()
						if s.open == id {
							return theme.Icon("chevron-down")
						}
						return theme.Icon("chevron-right")
					}).Style(style.FontSize(14), style.TextColor(theme.C.TextMuted))
				})
			})
			row.OnClick(func() {
				s.cancelTest()
				if s.open == id {
					s.open = ""
				} else {
					s.open = id
				}
				a.touch()
			})
			ui.Show(func() bool {
				a.track()
				return s.open == id
			}, func() {
				ui.Column().Key("fields:"+id).Style(style.Width(style.Fill), style.Background(theme.C.Ground)).Children(func() {
					a.speechFields(id, stt, providersMemo)
				})
			})
		})

		ui.Show(func() bool {
			a.track()
			if len(providersMemo.Get()) == 0 {
				return false
			}
			keys := a.currentSpeechKeys()
			return recording.SetUp("soniox", *stt, keys) || recording.SetUp(recording.Moss, *stt, keys)
		}, func() {
			settingRow("speakers", locales.RecSttSpeakers(), "", false, func() {
				toggleSwitch("speakers", locales.RecSttSpeakers(), &stt.SpeakerLabels, func(bool) {
					a.onSpeechChanged()
				})
			})
		})
	})

	ui.DynamicOn(func() speechNoticeState {
		a.track()
		return speechNoticeState{res: s.testResult, ok: s.testOK}
	}, func(st speechNoticeState) {
		if st.res != "" {
			kind, icon := "danger", "circle-alert"
			if st.ok {
				kind, icon = "ok", "check"
			}
			notice(kind, icon, st.res, nil)
		}
	})

	label(locales.CommonRecording())
	card("recording", func() {
		settingRow("lang", locales.RecSttLanguage(), "", true, func() {
			if _, ok := recording.Languages[stt.Language]; !ok {
				stt.Language = "auto"
			}
			selectBox("lang", &stt.Language, recording.LanguageCodes(), recording.LanguageName, sttControlW, func(string) {
				a.onSpeechChanged()
			})
		})
		settingRow("test", locales.RecSttTestMic(), func() string {
			a.track()
			if !s.micTesting {
				return s.micText
			}
			switch {
			case a.rec != nil && a.rec.State.Starting:
				return locales.RecSttMicStarting()
			case a.rec != nil && a.rec.Active() && a.rec.State.LiveText != "":
				return a.rec.State.LiveText
			case a.rec != nil && a.rec.Active():
				return locales.RecSttListening(int(recording.MicTest / time.Second))
			default:
				return locales.RecTranscribing()
			}
		}, false, func() {
			testLabel := func() string {
				a.track()
				if s.micTesting {
					return locales.RecSttTesting()
				}
				return locales.RecSttRecordTest()
			}
			button("test", "record", testLabel).Disabled(func() bool {
				a.track()
				return (a.rec != nil && a.rec.Active()) || s.micTesting
			}).OnClick(func() {
				s.micTesting, s.micText = true, ""
				a.touch()
				err := a.rec.TestMicrophone(a.settings.Stt, a.online && !a.settings.WorkOffline, func(heard string) {
					s.micTesting, s.micText = false, heard
					if a.revSig != nil {
						a.touch()
					}
				})
				if err != nil {
					s.micTesting, s.micText = false, err.Error()
					a.touch()
				}
			})
		})
	})
}

func (a *App) speechFields(id string, stt *store.SttSettings, providersMemo *ui.Memo[[]recording.SpeechProvider]) {
	s := &a.speech
	switch id {
	case recording.OnDevice:
		settingRow("on-device", locales.RecSttOnDevice(), locales.RecSttOnDeviceDesc(), true, nil)
	case recording.Endpoint:
		settingRow("url", locales.CommonEndpoint(), locales.RecSttEndpointDesc(), true, func() {
			field("url", &stt.BaseURL, "http://localhost:8000/v1", func(url string) {
				s.cancelTest()
				s.keyAt(url)
				a.onSpeechChanged()
			}).Style(style.Width(sttControlW - 20))
		})
		settingRow("model", locales.CommonModel(), "", false, func() {
			field("model", &stt.Model, "gpt-transcribe", func(string) {
				s.cancelTest()
				a.onSpeechChanged()
			}).Style(style.Width(sttControlW - 20))
		})
		ui.Show(func() bool {
			a.track()
			return strings.TrimSpace(stt.BaseURL) != ""
		}, func() {
			settingRow("key", locales.RecSttApiKey(), locales.RecSttKeyInKeychain(), false, func() {
				ui.Row().Style(style.Width(sttControlW), style.Gap(8), style.Align(style.Center)).Children(func() {
					growPassword("key", &s.key, locales.RecSttOptional(), func(key string) {
						s.cancelTest()
						a.keepEndpointKey(stt.BaseURL, key)
					})
					a.sttTestButton(func() func(context.Context) error {
						baseURL, model, apiKey := stt.BaseURL, stt.Model, s.key
						return func(ctx context.Context) error {
							return recording.TestEndpoint(ctx, baseURL, model, apiKey)
						}
					})
				})
			})
		})
	case recording.Moss:
		settingRow("moss-key", locales.RecSttMossKey(), locales.RecSttMossDesc(), true, func() {
			ui.Row().Style(style.Width(sttControlW), style.Gap(8), style.Align(style.Center)).Children(func() {
				in := growPassword("moss-key", &s.moss, "", func(string) {
					s.cancelTest()
				})
				in.Placeholder(func() string {
					a.track()
					if s.mossSaved {
						return locales.RecSttKeySaved()
					}
					return locales.RecSttPasteKey()
				})
				a.sttTestButton(func() func(context.Context) error {
					typedKey, saved := strings.TrimSpace(s.moss), s.mossSaved
					return func(ctx context.Context) error {
						key := typedKey
						if key == "" && saved {
							key = recording.MossKey()
						}
						return recording.TestMossKey(ctx, key)
					}
				})
				button("save-moss-key", "", locales.CommonSave()).Disabled(func() bool {
					a.track()
					return s.saving || strings.TrimSpace(s.moss) == ""
				}).OnClick(func() {
					a.saveMossKey()
				})
			})
		})
	case "soniox":
		settingRow("key", locales.RecSttSonioxKey(), locales.RecSttSonioxOnDevice(), true, func() {
			ui.Row().Style(style.Width(sttControlW), style.Gap(8), style.Align(style.Center)).Children(func() {
				in := growPassword("key", &s.soniox, "", func(string) {
					s.cancelTest()
				})
				in.Placeholder(func() string {
					a.track()
					if s.sonioxSaved {
						return locales.RecSttKeySaved()
					}
					return locales.RecSttPasteKey()
				})
				a.sttTestButton(func() func(context.Context) error {
					typedKey, saved := strings.TrimSpace(s.soniox), s.sonioxSaved
					return func(ctx context.Context) error {
						key := typedKey
						if key == "" && saved {
							key = recording.LocalSonioxKey()
						}
						return recording.TestSonioxKey(ctx, key)
					}
				})
				button("save-key", "", locales.CommonSave()).Disabled(func() bool {
					a.track()
					return s.saving || strings.TrimSpace(s.soniox) == ""
				}).OnClick(func() {
					a.saveSonioxKey()
				})
			})
		})
		settingRow("model", locales.CommonModel(), "", false, func() {
			field("model", &stt.SonioxModel, store.SonioxModel, func(string) {
				s.cancelTest()
				a.onSpeechChanged()
			}).Style(style.Width(sttControlW - 20))
		})
	}
	ui.Show(func() bool {
		for _, cur := range providersMemo.Get() {
			if cur.ID == id {
				return cur.Removable
			}
		}
		return false
	}, func() {
		settingRow("remove", "", "", false, func() {
			danger("remove", locales.CommonRemove()).Disabled(func() bool {
				a.track()
				return s.saving
			}).OnClick(func() {
				a.removeSpeechProvider(id)
			})
		})
	})
}

func (a *App) sttTestButton(prepare func() func(ctx context.Context) error) {
	s := &a.speech
	testLabel := func() string {
		a.track()
		if s.testing {
			return locales.RecSttTesting()
		}
		return locales.RecSttTest()
	}
	button("test", "", testLabel).Style(style.MinWidth(82), style.Justify(style.Center)).
		Disabled(func() bool {
			a.track()
			return s.testing
		}).
		OnClick(func() {
			if s.testing {
				return
			}
			run := prepare()
			s.cancelTest()
			seq := s.testSeq
			ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
			s.testing, s.testResult, s.testCancel = true, "", cancel
			a.touch()
			go func() {
				defer cancel()
				err := run(ctx)
				a.update(func() {
					if s.testSeq != seq {
						return
					}
					s.testCancel = nil
					s.testing, s.testOK = false, err == nil
					if err != nil {
						s.testResult = err.Error()
					} else {
						s.testResult = locales.RecSttItWorks()
					}
				})
			}()
		})
}

func (a *App) keepEndpointKey(url, key string) {
	s := &a.speech
	s.keyTyped = true
	s.kept = recording.KeptKey{}
	if key != "" {
		s.kept = recording.KeptKey{Key: key, Address: url}
	}
	if s.keyTimer != nil {
		s.keyTimer.Stop()
	}
	n := a.endpointKeys.Add(1)
	s.keyTimer = time.AfterFunc(500*time.Millisecond, func() {
		defer guard.Recover()
		a.endpointKeyMu.Lock()
		defer a.endpointKeyMu.Unlock()
		if a.endpointKeys.Load() != n {
			return
		}
		if err := recording.SetEndpointKey(url, key); err != nil {
			a.update(func() { a.toast(locales.RecSttKeyNotSaved(err.Error())) })
		}
	})
}

func (a *App) speechKeys() recording.Keys {
	a.loadSpeechKeys()
	return a.currentSpeechKeys()
}

// sttFor is the engine a recording or transcription starts with. Which
// providers are set up has to be known by then, so the keys are read here
// when loadSpeechKeys has not brought them yet.
func (a *App) sttFor(pageID, provider string) store.SttSettings {
	if s := &a.speech; !s.keysRead {
		s.keyLoaded = true
		a.speechKeysRead(recording.LoadEndpointKey(), recording.LocalSonioxKey() != "", recording.MossKey() != "")
	}
	stt, last := a.rec.For(pageID, provider, a.settings.Stt, a.speechKeys())
	if last {
		a.settings.Stt.Provider = provider
		a.saveSettings()
	}
	return stt
}

func (a *App) openPageID() string {
	if a.page == nil {
		return ""
	}
	return a.page.id
}

func (a *App) transcribeItems(m *ui.Menu, pageID string, do func(provider string)) {
	keys := a.speechKeys()
	cur := a.rec.Choice(pageID, a.settings.Stt, keys)
	for _, p := range recording.Choices(a.settings.Stt, keys) {
		m.Item(p.Name).Checked(p.ID == cur).OnClick(func() {
			do(p.ID)
		})
	}
}

func (a *App) transcribeItem(m *ui.Menu, pageID, label string, disabled bool, do func(provider string)) {
	choices := recording.Choices(a.settings.Stt, a.speechKeys())
	if len(choices) < 2 {
		m.Item(label).Disabled(disabled).OnClick(func() {
			do("")
		})
		return
	}
	m.Submenu(label, func(m *ui.Menu) { a.transcribeItems(m, pageID, do) }).Disabled(disabled)
}

func (a *App) preferSetUp() {
	if recording.PreferSetUp(&a.settings.Stt, a.speechKeys()) {
		a.saveSettings()
	}
}

func (a *App) removeSpeechProvider(id string) {
	s := &a.speech
	s.saving = true
	if a.revSig != nil {
		a.touch()
	}
	stt, keys := a.settings.Stt, a.speechKeys()
	var err error
	a.offMain(func() { keys, err = recording.RemoveProvider(id, &stt, keys) }, func() {
		s.saving = false
		if err != nil {
			a.toast(err.Error())
			if a.revSig != nil {
				a.touch()
			}
			return
		}
		s.cancelTest()
		s.sonioxSaved, s.mossSaved, s.open, s.adding = keys.SonioxHere, keys.MossHere, "", ""
		if id == recording.Endpoint {
			s.key, s.kept = "", recording.KeptKey{}
		}
		a.settings.Stt = stt
		a.saveSettings()
		if a.revSig != nil {
			a.touch()
		}
	})
}

func (a *App) saveMossKey() {
	s := &a.speech
	key := strings.TrimSpace(s.moss)
	if key == "" {
		return
	}
	s.saving = true
	if a.revSig != nil {
		a.touch()
	}
	var err error
	a.offMain(func() { err = recording.SetMossKey(key) }, func() {
		s.saving = false
		if err != nil {
			a.toast(locales.RecSttKeyNotSaved(err.Error()))
			if a.revSig != nil {
				a.touch()
			}
			return
		}
		s.cancelTest()
		s.moss, s.mossSaved, s.keysRead, s.adding = "", true, true, ""
		a.preferSetUp()
		a.toast(locales.RecSttSavedOnDevice())
		if a.revSig != nil {
			a.touch()
		}
	})
}

func (a *App) saveSonioxKey() {
	s := &a.speech
	key := strings.TrimSpace(s.soniox)
	if key == "" {
		return
	}
	s.saving = true
	if a.revSig != nil {
		a.touch()
	}
	var err error
	a.offMain(func() { err = recording.SaveSonioxKey(key) }, func() {
		s.saving = false
		if err != nil {
			a.toast(err.Error())
			if a.revSig != nil {
				a.touch()
			}
			return
		}
		s.cancelTest()
		s.soniox, s.sonioxSaved, s.keysRead, s.adding = "", true, true, ""
		a.preferSetUp()
		a.toast(locales.RecSttSavedOnDevice())
		if a.revSig != nil {
			a.touch()
		}
	})
}
