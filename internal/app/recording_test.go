package app

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo/audio"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"leaflet/internal/agents"
	"leaflet/internal/doc"
	"leaflet/internal/keychain"
	"leaflet/internal/recording"
	"leaflet/internal/remote"
	"leaflet/internal/store"
	"leaflet/locales"
)

func TestTranscriptLinePlays(t *testing.T) {
	a := templatesApp(t)
	a.rec = recording.NewController(a.st, a.backend)
	a.hub = agents.NewHub(a.st, a.backend, a)
	rec := store.Recording{ID: "r1", PageID: "p", DurationMs: 20000, SttProvider: "soniox", Status: "ready", Transcript: []store.Segment{
		{StartMs: 0, EndMs: 4000, Text: "A client waited for a result."},
		{StartMs: 5000, EndMs: 9000, Text: "She could neither sleep nor concentrate."},
	}}
	if err := a.st.PutRecording(rec); err != nil {
		t.Fatal(err)
	}
	n := &doc.Node{ID: "b1", Type: "recording", Data: map[string]any{"recording_id": rec.ID, "title": "Recording"}}
	var mu sync.Mutex
	var posted []func()
	wake := make(chan struct{}, 1)
	a.post = func(fn func()) {
		mu.Lock()
		posted = append(posted, fn)
		mu.Unlock()
		select {
		case wake <- struct{}{}:
		default:
		}
	}
	drain := func() {
		mu.Lock()
		fns := posted
		posted = nil
		mu.Unlock()
		for _, fn := range fns {
			fn()
		}
	}
	tt := newTester(t, func() {
		drain()
		a.recordingBlock(n)
	}, 700, 400)
	tt.Frame()
	deadline := time.NewTimer(2 * time.Second)
	defer deadline.Stop()
	for !tt.HasText("She could neither sleep nor concentrate.") {
		select {
		case <-wake:
			drain()
			tt.Frame()
		case <-deadline.C:
			t.Fatalf("transcript never loaded: %q", tt.Texts())
		}
	}
	if err := tt.Click("She could neither sleep nor concentrate."); err != nil {
		t.Fatal(err)
	}
	pl := a.players[rec.ID]
	if pl == nil || pl.from != 5*time.Second {
		t.Fatalf("player %+v", pl)
	}
	if err := tt.Click("Recording actions"); err != nil {
		t.Fatal(err)
	}
	if err := tt.ChooseMenuItem("Copy transcript"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if got, want := tt.Clipboard(), "A client waited for a result.\nShe could neither sleep nor concentrate."; got != want {
		t.Errorf("copied %q", got)
	}
}

func TestClosingPageDropsPlayers(t *testing.T) {
	a := templatesApp(t)
	p, err := a.st.CreatePage(store.NewPageOptions{Title: "Notes"})
	if err != nil {
		t.Fatal(err)
	}
	a.reloadAll()
	a.openPage(p.ID)
	a.players = map[string]*player{"r1": {loading: true}}
	a.closePage()
	if len(a.players) != 0 {
		t.Errorf("players kept: %v", a.players)
	}
}

func TestDeletedRecordingStopsPlaying(t *testing.T) {
	a := templatesApp(t)
	n := &doc.Node{ID: "b1", Type: "recording", Data: map[string]any{"recording_id": "r1", "title": "Recording"}}
	p, err := a.st.CreatePage(store.NewPageOptions{Title: "Notes", Content: doc.FromBlocks([]*doc.Node{n})})
	if err != nil {
		t.Fatal(err)
	}
	a.reloadAll()
	a.openPage(p.ID)
	a.players = map[string]*player{"r1": {}, "r2": {}}
	a.dropGonePlayers()
	if a.players["r1"] == nil || a.players["r2"] != nil {
		t.Fatalf("players %v", a.players)
	}
	a.page.editor.Edit(func(c *doc.Content) { c.Children = c.Children[:0] })
	a.dropGonePlayers()
	if len(a.players) != 0 {
		t.Errorf("players kept: %v", a.players)
	}
}

func TestPlaybackFailureShows(t *testing.T) {
	a := templatesApp(t)
	rec := store.Recording{ID: "r1", PageID: "p", DurationMs: 2000, Status: "ready"}
	if err := a.st.PutRecording(rec); err != nil {
		t.Fatal(err)
	}
	posted := make(chan func(), 1)
	a.post = func(fn func()) { posted <- fn }
	a.play(rec)
	(<-posted)()
	if len(a.toasts) != 1 || !strings.HasPrefix(a.toasts[0].text, strings.TrimSuffix(locales.RecCouldNotPlay(""), " ")) {
		t.Errorf("toasts %+v", a.toasts)
	}
}

// heldAudio is a recording's audio kept on the account, not on this device.
type heldAudio struct{ wav []byte }

func (heldAudio) Uploads() bool  { return true }
func (heldAudio) CanFetch() bool { return true }
func (h heldAudio) Fetch(context.Context, string, string) ([]byte, error) {
	return h.wav, nil
}

func TestRecordingPlaysFromAFile(t *testing.T) {
	a := templatesApp(t)
	a.rec = recording.NewController(a.st, a.backend)
	wav := recording.WavFromPCM(make([]byte, 2*recording.SampleRate))
	path := filepath.Join(t.TempDir(), "r1.wav")
	if err := os.WriteFile(path, wav, 0o600); err != nil {
		t.Fatal(err)
	}
	here, err := a.playable(context.Background(), store.Recording{ID: "r1", LocalPath: path})
	if err != nil {
		t.Fatal(err)
	}
	if f, ok := here.(*os.File); !ok || f.Name() != path {
		t.Errorf("a recording here plays from %T", here)
	}
	p, err := audio.OpenStream(here)
	if err != nil {
		t.Fatal(err)
	}
	if d := p.Duration(); d != time.Second {
		t.Errorf("plays for %v", d)
	}
	p.Close()

	a.rec.Blobs = heldAudio{wav}
	there, err := a.playable(context.Background(), store.Recording{ID: "r2", AudioPath: "u/r2.wav"})
	if err != nil {
		t.Fatal(err)
	}
	copied, ok := there.(downloaded)
	if !ok {
		t.Fatalf("a recording elsewhere plays from %T", there)
	}
	if got, err := io.ReadAll(there); err != nil || !bytes.Equal(got, wav) {
		t.Errorf("the copy holds %d bytes, %v", len(got), err)
	}
	if err := there.Close(); err != nil {
		t.Error(err)
	}
	if _, err := os.Stat(copied.Name()); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the copy stays once closed: %v", err)
	}
}

func TestRecordingMenuOnAViewOnlyPage(t *testing.T) {
	a := templatesApp(t)
	a.hub = agents.NewHub(a.st, a.backend, a)
	rec := store.Recording{ID: "r1", PageID: "p", DurationMs: 2000, SttProvider: "soniox", Status: "ready",
		Transcript: []store.Segment{{StartMs: 0, EndMs: 1000, Text: "Hello."}}}
	if err := a.st.PutRecording(rec); err != nil {
		t.Fatal(err)
	}
	n := &doc.Node{ID: "b1", Type: "recording", Data: map[string]any{"recording_id": rec.ID, "title": "Recording"}}
	p, err := a.st.CreatePage(store.NewPageOptions{Title: "Notes", Content: doc.FromBlocks([]*doc.Node{n})})
	if err != nil {
		t.Fatal(err)
	}
	a.reloadAll()
	a.openPage(p.ID)
	a.page.editor.ReadOnly = true
	tt := newTester(t, func() { a.recordingBlock(n) }, 700, 400)
	tt.Frame()
	for _, item := range []string{locales.RecRename(), locales.RecInsertTranscript(), locales.RecSummarize(), locales.RecTranscribeAgain(), locales.CommonDelete()} {
		if err := tt.Click(locales.RecActions()); err != nil {
			t.Fatal(err)
		}
		if err := tt.ChooseMenuItem(item); err == nil {
			t.Errorf("%s is offered", item)
		}
		tt.CloseMenu()
	}
	if err := tt.Click(locales.RecActions()); err != nil {
		t.Fatal(err)
	}
	if err := tt.ChooseMenuItem(locales.RecCopyTranscript()); err != nil {
		t.Error(err)
	}
}

func TestSummarizeRecording(t *testing.T) {
	a := templatesApp(t)
	a.hub = agents.NewHub(a.st, a.backend, a)
	a.post = func(func()) {}
	if err := a.st.PutProvider(store.Provider{ID: "local", Preset: "ollama", Name: "Ollama", AuthKind: "none", DefaultModel: "llama3"}); err != nil {
		t.Fatal(err)
	}
	rec := store.Recording{ID: "r1", PageID: "p", DurationMs: 2000, SttProvider: "soniox", Status: "ready",
		Transcript: []store.Segment{{StartMs: 0, EndMs: 1000, Text: "Hello there."}}}
	if err := a.st.PutRecording(rec); err != nil {
		t.Fatal(err)
	}
	n := &doc.Node{ID: "b1", Type: "recording", Data: map[string]any{"recording_id": rec.ID, "title": "Weekly sync"}}
	p, err := a.st.CreatePage(store.NewPageOptions{Title: "Notes", Content: doc.FromBlocks([]*doc.Node{n})})
	if err != nil {
		t.Fatal(err)
	}
	a.reloadAll()
	a.openPage(p.ID)
	posted := make(chan func(), 4)
	a.post = func(fn func()) { posted <- fn }
	tt := newTester(t, func() { a.recordingBlock(n) }, 700, 400)
	tt.Frame()
	select {
	case fn := <-posted:
		fn()
	case <-time.After(time.Second):
		t.Fatal("recordingView never loaded")
	}
	a.post = func(func()) {}
	tt.Frame()
	if err := tt.Click(locales.RecActions()); err != nil {
		t.Fatal(err)
	}
	if err := tt.ChooseMenuItem(locales.RecSummarize()); err != nil {
		t.Fatal(err)
	}
	msgs := a.hub.Session(p.ID).Messages
	if len(msgs) == 0 || msgs[0].Text != locales.RecSummarizePrompt("Weekly sync") {
		t.Errorf("asked %+v", msgs)
	}
}

func TestSavingSonioxKeyKeepsEndpointKey(t *testing.T) {
	keychain.Use(keys{})
	t.Cleanup(func() { keychain.Use(mygoSecrets{}) })
	a := templatesApp(t)
	a.backend = remote.SignedInForTest("http://127.0.0.1:1", a.st, "u1")
	a.rec = recording.NewController(a.st, a.backend)
	a.speech.keyLoaded = true
	if recording.SetUp("soniox", a.settings.Stt, a.speechKeys()) {
		t.Fatal("Soniox is set up with no key here")
	}
	posted := make(chan func(), 1)
	a.post = func(fn func()) { posted <- fn }
	a.speech.key, a.speech.soniox = "endpoint-key", "soniox-key"
	a.saveSonioxKey()
	(<-posted)()
	if a.speech.soniox != "" || a.speech.key != "endpoint-key" {
		t.Errorf("soniox %q, endpoint key %q", a.speech.soniox, a.speech.key)
	}
	if recording.LocalSonioxKey() != "soniox-key" || !recording.SetUp("soniox", a.settings.Stt, a.speechKeys()) {
		t.Errorf("kept %q, keys %+v", recording.LocalSonioxKey(), a.speechKeys())
	}
}

func TestEndpointKeyFieldFollowsTheOrigin(t *testing.T) {
	s := &speechState{
		key: "ek", keyURL: "https://api.example.com/v1",
		kept: recording.KeptKey{Key: "ek", Address: "https://api.example.com/v1"},
	}
	s.keyAt("https://api.example.com/v2")
	if s.key != "ek" {
		t.Errorf("another path: %q", s.key)
	}
	s.keyAt("https://api.example.co")
	if s.key != "" {
		t.Errorf("another origin shows %q", s.key)
	}
	s.key = "typed"
	s.keyAt("https://api.example.co/v1")
	if s.key != "typed" {
		t.Errorf("typed for it: %q", s.key)
	}
	s.keyAt("https://api.example.com/v1")
	if s.key != "ek" {
		t.Errorf("changed back: %q", s.key)
	}
}

func TestEndpointKeyKeptOncePaused(t *testing.T) {
	keychain.Use(keys{})
	t.Cleanup(func() { keychain.Use(mygoSecrets{}) })
	a := templatesApp(t)
	const url = "https://api.example.com/v1"
	kept := func(want string) {
		t.Helper()
		for end := time.Now().Add(3 * time.Second); recording.EndpointKey(url) != want; {
			if time.Now().After(end) {
				t.Fatalf("kept %q, want %q", recording.EndpointKey(url), want)
			}
			time.Sleep(20 * time.Millisecond)
		}
	}
	for _, k := range []string{"s", "sk", "sk-1"} {
		a.keepEndpointKey(url, k)
	}
	if got := recording.EndpointKey(url); got != "" {
		t.Errorf("kept %q as it was typed", got)
	}
	kept("sk-1")
	if got := recording.EndpointKey("https://elsewhere.example.com/v1"); got != "" {
		t.Errorf("another origin gets %q", got)
	}
	a.keepEndpointKey(url, "")
	kept("")
	if _, err := keychain.Get("stt.endpoint.key"); !errors.Is(err, keychain.ErrNotFound) {
		t.Errorf("an emptied key stays: %v", err)
	}
}

func TestRecordingBlockFollowsChanges(t *testing.T) {
	a := templatesApp(t)
	p, _ := a.st.CreatePage(store.NewPageOptions{Title: "Call"})
	r, err := a.st.CreateRecording(p.ID, "r1", "soniox", "m", "", "en")
	if err != nil {
		t.Fatal(err)
	}
	if v := a.recordingView(r.ID); v.err != nil || len(v.lines) != 0 {
		t.Fatalf("a new recording shows %+v", v)
	}
	if _, err := a.st.UpdateRecording(r.ID, func(r *store.Recording) {
		r.Transcript = []store.Segment{{StartMs: 0, EndMs: 900, Text: "Hello."}}
	}); err != nil {
		t.Fatal(err)
	}
	a.reload(store.Change{Table: "recordings", PageID: p.ID})
	if v := a.recordingView(r.ID); len(v.lines) != 1 || v.lines[0].Text != "Hello." {
		t.Errorf("once transcribed it shows %+v", v.lines)
	}
}

func TestRecordingViewIgnoresStaleLoadAndKeepsPreviousWhileReloading(t *testing.T) {
	a := templatesApp(t)
	p, _ := a.st.CreatePage(store.NewPageOptions{Title: "Call"})
	r, err := a.st.CreateRecording(p.ID, "r1", "soniox", "m", "", "en")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := a.st.UpdateRecording(r.ID, func(r *store.Recording) {
		r.Transcript = []store.Segment{{StartMs: 0, EndMs: 500, Text: "First."}}
	}); err != nil {
		t.Fatal(err)
	}

	posted := make(chan func(), 4)
	a.post = func(fn func()) { posted <- fn }
	drainOne := func() func() {
		t.Helper()
		select {
		case fn := <-posted:
			return fn
		case <-time.After(2 * time.Second):
			t.Fatal("recordingView load never posted")
			return nil
		}
	}

	// First load starts async and returns empty before completion.
	if v := a.recordingView(r.ID); len(v.lines) != 0 {
		t.Fatalf("initial unloaded view: %+v", v)
	}
	drainOne()()
	if v := a.recordingView(r.ID); len(v.lines) != 1 || v.lines[0].Text != "First." {
		t.Fatalf("after first load: %+v", v.lines)
	}

	// Update to "Second.", invalidate, and start reload — must keep showing "First." while reloading.
	if _, err := a.st.UpdateRecording(r.ID, func(r *store.Recording) {
		r.Transcript = []store.Segment{{StartMs: 0, EndMs: 500, Text: "Second."}}
	}); err != nil {
		t.Fatal(err)
	}
	a.reload(store.Change{Table: "recordings", PageID: p.ID})
	if v := a.recordingView(r.ID); len(v.lines) != 1 || v.lines[0].Text != "First." {
		t.Fatalf("while reloading expected previous cached view, got %+v", v.lines)
	}
	staleThen := drainOne()

	// Update to "Third." and invalidate again before staleThen runs.
	if _, err := a.st.UpdateRecording(r.ID, func(r *store.Recording) {
		r.Transcript = []store.Segment{{StartMs: 0, EndMs: 500, Text: "Third."}}
	}); err != nil {
		t.Fatal(err)
	}
	a.reload(store.Change{Table: "recordings", PageID: p.ID})
	_ = a.recordingView(r.ID)
	freshThen := drainOne()

	// Apply fresh first, then stale: stale load must be discarded.
	freshThen()
	staleThen()
	if v := a.recordingView(r.ID); len(v.lines) != 1 || v.lines[0].Text != "Third." {
		t.Errorf("stale load overwrote fresh view: %+v", v.lines)
	}
}

func TestLongTranscriptFolds(t *testing.T) {
	a := templatesApp(t)
	var segs []store.Segment
	for i := range rollRows + 4 {
		segs = append(segs, store.Segment{StartMs: i * 2000, EndMs: i*2000 + 1500, Text: fmt.Sprintf("Line %d.", i+1)})
	}
	rec := store.Recording{ID: "r1", PageID: "p", DurationMs: 30000, SttProvider: "soniox", Status: "ready", Transcript: segs}
	if err := a.st.PutRecording(rec); err != nil {
		t.Fatal(err)
	}
	n := &doc.Node{ID: "b1", Type: "recording", Data: map[string]any{"recording_id": rec.ID, "title": "Call"}}
	tt := newTester(t, func() { a.recordingBlock(n) }, 700, 900)
	tt.Frame()
	last := fmt.Sprintf("Line %d.", len(segs))
	if !tt.HasText(fmt.Sprintf("Line %d.", doc.FoldedLines)) || tt.HasText(last) {
		t.Fatalf("folded, it shows %q", tt.Texts())
	}
	if err := tt.Click(locales.RecShowAll(len(segs))); err != nil {
		t.Fatal(err)
	}
	if !tt.HasText(last) {
		t.Fatalf("opened, it shows %q", tt.Texts())
	}
	if err := tt.Click(locales.RecShowLess()); err != nil {
		t.Fatal(err)
	}
	if tt.HasText(last) {
		t.Errorf("closed again, it shows %q", tt.Texts())
	}
	if doc.FoldsTranscript(doc.FoldedLines + 2) {
		t.Error("a transcript of two lines more than it folds to folds")
	}
}

func TestRenameAndDeleteRecording(t *testing.T) {
	a := templatesApp(t)
	a.hub = agents.NewHub(a.st, a.backend, a)
	rec := store.Recording{ID: "r1", PageID: "p", DurationMs: 2000, SttProvider: "soniox", Status: "ready",
		Transcript: []store.Segment{{StartMs: 0, EndMs: 1000, Text: "Hello."}}}
	if err := a.st.PutRecording(rec); err != nil {
		t.Fatal(err)
	}
	n := &doc.Node{ID: "b1", Type: "recording", Data: map[string]any{"recording_id": rec.ID, "title": "Weekly sync"}}
	p, err := a.st.CreatePage(store.NewPageOptions{Title: "Notes", Content: doc.FromBlocks([]*doc.Node{n, {ID: "p1", Type: "paragraph"}})})
	if err != nil {
		t.Fatal(err)
	}
	a.reloadAll()
	a.openPage(p.ID)
	ed := a.page.editor
	tt := newTester(t, func() {
		if n := ed.Content.Find("b1"); n != nil {
			a.recordingBlock(n)
		}
		a.dialogs.view(a)
	}, 700, 500)
	tt.Frame()
	if err := tt.Click(locales.RecActions()); err != nil {
		t.Fatal(err)
	}
	if err := tt.ChooseMenuItem(locales.RecRename()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	tt.Frame()
	tt.Type("Standup")
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if got := ed.Content.Find("b1").Str("title"); got != "Standup" || a.dialogs.recOpen {
		t.Fatalf("renamed %q, dialog open %v", got, a.dialogs.recOpen)
	}
	if !tt.HasText("Standup") {
		t.Errorf("the block shows %q", tt.Texts())
	}
	ed.Undo()
	if got := ed.Content.Find("b1").Str("title"); got != "Weekly sync" {
		t.Fatalf("after undo %q", got)
	}

	if err := tt.Click(locales.RecActions()); err != nil {
		t.Fatal(err)
	}
	if err := tt.ChooseMenuItem(locales.CommonDelete()); err != nil {
		t.Fatal(err)
	}
	if ed.Content.Find("b1") != nil {
		t.Fatal("the block is still there")
	}
	ed.Undo()
	if ed.Content.Find("b1") == nil {
		t.Fatal("undo did not bring the block back")
	}
	if _, err := a.st.Recording(rec.ID); err != nil {
		t.Errorf("its recording went: %v", err)
	}
}

func TestRecordingNoticeCloses(t *testing.T) {
	a := templatesApp(t)
	a.rec = recording.NewController(a.st, a.backend)
	rec := store.Recording{ID: "r1", PageID: "p", DurationMs: 273000, SttProvider: "soniox", Status: "ready",
		Error: locales.RecErrLiveStopped(locales.RecLostNoEnd()), Transcript: []store.Segment{{StartMs: 0, EndMs: 1000, Text: "Hello."}}}
	if err := a.st.PutRecording(rec); err != nil {
		t.Fatal(err)
	}
	n := &doc.Node{ID: "b1", Type: "recording", Data: map[string]any{"recording_id": rec.ID, "title": "Call"}}
	p, err := a.st.CreatePage(store.NewPageOptions{Title: "Notes", Content: doc.FromBlocks([]*doc.Node{n})})
	if err != nil {
		t.Fatal(err)
	}
	a.reloadAll()
	a.openPage(p.ID)
	tt := newTester(t, func() { a.recordingBlock(n) }, 700, 400)
	tt.Frame()
	if !tt.HasText(rec.Error) || tt.HasText(locales.RecTranscriptionFailed()) || !tt.HasText(locales.RecStatus("4:33", "Soniox")) {
		t.Fatalf("it shows %q", tt.Texts())
	}
	if err := tt.Click(locales.PageDismiss()); err != nil {
		t.Fatal(err)
	}
	a.reload(store.Change{Table: "recordings", PageID: p.ID})
	tt.Frame()
	if got, _ := a.st.Recording(rec.ID); got.Error != "" || tt.HasText(rec.Error) {
		t.Errorf("closed, the recording has %q and the block shows %q", got.Error, tt.Texts())
	}
}

func TestLiveTextKeepsTwoLines(t *testing.T) {
	a := templatesApp(t)
	a.rec = recording.NewController(a.st, a.backend)
	n := &doc.Node{ID: "b1", Type: "recording", Data: map[string]any{"recording_id": "r1", "title": "Call"}}
	a.rec.State = recording.State{Active: true, ID: "r1", BlockID: "b1"}
	tt := newTester(t, func() {
		ui.Column().Children(func() {
			a.recordingBlock(n)
			ui.Text("Below")
		})
	}, 500, 900)
	below := func(words int) float32 {
		a.rec.State.LiveText = strings.TrimSpace(strings.Repeat("words heard live ", words))
		a.touch()
		tt.Frame()
		r, ok := tt.Find("Below")
		if !ok {
			t.Fatalf("no text below the block: %q", tt.Texts())
		}
		return r.Y
	}
	one, two, many := below(1), below(12), below(200)
	if two <= one || many != two {
		t.Errorf("the text below is at %v with a line heard, %v with two and %v with many", one, two, many)
	}
}

func TestFirstRecordingUsesTheKeysKeptHere(t *testing.T) {
	keychain.Use(keys{"stt.soniox.key": []byte("sk")})
	t.Cleanup(func() { keychain.Use(mygoSecrets{}) })
	a := templatesApp(t)
	a.settings.Stt = store.SttSettings{Provider: "soniox", BaseURL: "http://localhost:8000/v1"}
	posted := make(chan func(), 1)
	a.post = func(fn func()) { posted <- fn }
	a.loadSpeechKeys()
	if stt := a.sttFor("p1", ""); stt.Provider != "soniox" {
		t.Errorf("recording with %q while the keys were still being read", stt.Provider)
	}
	(<-posted)()
	if stt := a.sttFor("p1", ""); stt.Provider != "soniox" || !a.speech.sonioxSaved {
		t.Errorf("recording with %q once they were read, Soniox set up %v", stt.Provider, a.speech.sonioxSaved)
	}
}

func TestSpeechProviderTestSnapshotsConfigAndCancelsStaleRun(t *testing.T) {
	keychain.Use(keys{})
	t.Cleanup(func() { keychain.Use(mygoSecrets{}) })

	type seenReq struct {
		auth  string
		model string
	}
	arrived1 := make(chan seenReq, 1)
	canceled1 := make(chan struct{}, 1)
	srv1 := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseMultipartForm(4 << 20)
		arrived1 <- seenReq{auth: r.Header.Get("Authorization"), model: r.FormValue("model")}
		<-r.Context().Done()
		canceled1 <- struct{}{}
	}))
	t.Cleanup(srv1.Close)

	arrived2 := make(chan seenReq, 1)
	release2 := make(chan struct{})
	done2 := make(chan struct{})
	srv2 := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseMultipartForm(4 << 20)
		arrived2 <- seenReq{auth: r.Header.Get("Authorization"), model: r.FormValue("model")}
		select {
		case <-release2:
		case <-r.Context().Done():
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"text":"hello"}`))
		close(done2)
	}))
	t.Cleanup(srv2.Close)

	a := templatesApp(t)
	posted := make(chan func(), 16)
	a.post = func(fn func()) { posted <- fn }
	a.settings.Stt = store.SttSettings{Provider: recording.Endpoint, BaseURL: srv1.URL, Model: "whisper-1"}
	a.speech.keyLoaded, a.speech.keysRead = true, true
	a.speech.keyURL, a.speech.key, a.speech.keyTyped = srv1.URL, "secret-1", true
	a.speech.sonioxSaved = true
	a.speech.open = recording.Endpoint
	t.Cleanup(func() {
		if a.speech.keyTimer != nil {
			a.speech.keyTimer.Stop()
		}
	})

	tt := newTester(t, func() {
		ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill)).Children(func() {
			a.speechSettings()
		})
	}, 800, 900)
	tt.Frame()

	drainPosted := func() {
		t.Helper()
		select {
		case fn := <-posted:
			fn()
		case <-time.After(5 * time.Second):
			t.Fatal("worker did not post update callback")
		}
		tt.Frame()
	}

	if err := tt.Click(locales.RecSttTest()); err != nil {
		t.Fatal(err)
	}

	// Mutate fields immediately after clicking Test (before the worker completes dialing)
	// to verify credentials/config were snapshotted on the UI thread with no data race.
	a.settings.Stt.Model = "mutated-before-connect"
	a.speech.key = "mutated-key"

	select {
	case got := <-arrived1:
		if got.auth != "Bearer secret-1" || got.model != "whisper-1" {
			t.Fatalf("first request saw %+v, want secret-1 and whisper-1", got)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("first test request did not arrive")
	}

	// Edit endpoint config through the UI while the first request is in flight:
	// it must cancel the request and clear testing/result state.
	if err := tt.Focus("http://localhost:8000/v1"); err != nil {
		t.Fatal(err)
	}
	tt.Command("selectAll")
	tt.Type(srv2.URL)
	if err := tt.Focus("gpt-transcribe"); err != nil {
		t.Fatal(err)
	}
	tt.Command("selectAll")
	tt.Type("whisper-2")
	if err := tt.Focus(locales.RecSttOptional()); err != nil {
		t.Fatal(err)
	}
	tt.Command("selectAll")
	tt.Type("secret-2")
	tt.Frame()

	select {
	case <-canceled1:
	case <-time.After(5 * time.Second):
		t.Fatal("editing endpoint config did not cancel in-flight test")
	}
	drainPosted()
	if a.speech.testing || a.speech.testResult != "" {
		t.Fatalf("after config edit: testing=%v result=%q", a.speech.testing, a.speech.testResult)
	}

	// Start a second test on srv2, then switch to Soniox before it completes.
	if err := tt.Click(locales.RecSttTest()); err != nil {
		t.Fatal(err)
	}
	select {
	case got := <-arrived2:
		if got.auth != "Bearer secret-2" || got.model != "whisper-2" {
			t.Fatalf("second request saw %+v, want secret-2 and whisper-2", got)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("second test request did not arrive")
	}
	if err := tt.Click(recording.ProviderName("soniox")); err != nil {
		t.Fatal(err)
	}
	if a.speech.open != "soniox" {
		t.Fatalf("expected provider switch to soniox, open=%q", a.speech.open)
	}
	close(release2)
	select {
	case <-done2:
	case <-time.After(5 * time.Second):
		t.Fatal("second server handler did not finish")
	}
	drainPosted()
	if a.speech.testResult != "" || tt.HasText(locales.RecSttItWorks()) {
		t.Errorf("stale speech test result shown after switching provider: %q (texts=%q)", a.speech.testResult, tt.Texts())
	}
}
