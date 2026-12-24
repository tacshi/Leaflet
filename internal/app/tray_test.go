package app

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/plugins/updater"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"leaflet/internal/doc"
	"leaflet/internal/store"
	"leaflet/locales"
)

var useUpdaterOnce sync.Once

func standInForUpdates(t *testing.T, look func(context.Context) (*newerVersion, error)) (a *App, posted chan func()) {
	t.Helper()
	old, every := lookForUpdate, updateEvery
	t.Cleanup(func() { lookForUpdate, updateEvery = old, every })
	lookForUpdate = look
	posted = make(chan func(), 64)
	a = &App{updatable: true}
	a.post = func(fn func()) { posted <- fn }
	return a, posted
}

func TestLooksForUpdatesWhileRunning(t *testing.T) {
	looks := make(chan struct{}, 8)
	a, posted := standInForUpdates(t, func(context.Context) (*newerVersion, error) {
		looks <- struct{}{}
		return nil, nil
	})
	updateEvery = time.Millisecond
	a.keepLookingForUpdates()
	deadline := time.After(5 * time.Second)
	for n := 0; n < 3; {
		select {
		case <-looks:
			n++
		case fn := <-posted:
			fn()
		case <-deadline:
			t.Fatalf("%d looks for a newer version, want 3", n)
		}
	}
	if len(a.toasts) != 0 {
		t.Errorf("looking on its own said %+v", a.toasts)
	}
}

func TestNoUpdatesNoTimer(t *testing.T) {
	(&App{}).keepLookingForUpdates()
}

func TestUpdateThatFailsToInstallSaysSo(t *testing.T) {
	version := "2.0.0"
	a, posted := standInForUpdates(t, func(context.Context) (*newerVersion, error) {
		return &newerVersion{version, func(context.Context) error { return errors.New("bin is in use") }}, nil
	})
	look := func(want ...string) {
		t.Helper()
		a.findUpdate()
		for a.updateLooking {
			(<-posted)()
		}
		var got []string
		for _, said := range a.toasts {
			got = append(got, said.text)
		}
		a.toasts = nil
		if len(got) != len(want) || len(want) == 1 && got[0] != want[0] {
			t.Errorf("said %q, want %q", got, want)
		}
		if a.updateReady != "" || a.updateBusy != "" {
			t.Errorf("%q waits as if it installed, %q still downloads", a.updateReady, a.updateBusy)
		}
	}
	failed := locales.SidebarInstallUpdateFailed
	look(failed("2.0.0"))
	look()
	version = "2.0.1"
	look(failed("2.0.1"))
}

func TestCheckThatFailsSaysNothing(t *testing.T) {
	a, posted := standInForUpdates(t, func(context.Context) (*newerVersion, error) {
		return nil, errors.New("offline")
	})
	a.findUpdate()
	for a.updateLooking {
		(<-posted)()
	}
	if len(a.toasts) != 0 || a.updateBusy != "" || a.updateReady != "" {
		t.Errorf("a failed check said %+v, shows %q, waits with %q", a.toasts, a.updateBusy, a.updateReady)
	}
}

func TestOnlyAnUpdateFoundShows(t *testing.T) {
	found, installing, finish := make(chan struct{}), make(chan struct{}), make(chan struct{})
	a, posted := standInForUpdates(t, func(context.Context) (*newerVersion, error) {
		<-found
		return &newerVersion{"2.0.0", func(context.Context) error {
			close(installing)
			<-finish
			return nil
		}}, nil
	})
	a.findUpdate()
	if !a.updateLooking || a.updateBusy != "" {
		t.Errorf("checking shows %q", a.updateBusy)
	}
	a.findUpdate() // a second look while the first runs does nothing
	close(found)
	(<-posted)()
	<-installing
	if want := locales.SidebarDownloadingUpdate("2.0.0"); a.updateBusy != want {
		t.Errorf("downloading shows %q, want %q", a.updateBusy, want)
	}
	close(finish)
	for a.updateLooking {
		(<-posted)()
	}
	if a.updateBusy != "" || a.updateReady != "2.0.0" || len(a.toasts) != 0 {
		t.Errorf("installed: shows %q, waits with %q, said %+v", a.updateBusy, a.updateReady, a.toasts)
	}
}

func TestUpdateDownloadAndRestartThroughUI(t *testing.T) {
	useUpdaterOnce.Do(func() {
		mygo.Use(updater.New(updater.Options{DisableAutomaticChecks: true}))
	})
	oldLook := lookForUpdate
	oldRelaunch := relaunchApp
	t.Cleanup(func() {
		lookForUpdate = oldLook
		relaunchApp = oldRelaunch
	})

	found := make(chan struct{})
	installing := make(chan struct{})
	finish := make(chan struct{})
	lookForUpdate = func(context.Context) (*newerVersion, error) {
		<-found
		return &newerVersion{"2026.12.2", func(context.Context) error {
			close(installing)
			<-finish
			return nil
		}}, nil
	}
	relaunched := 0
	var storedAtRelaunch string
	var a *App
	var pageID string
	relaunchApp = func() {
		relaunched++
		if a != nil && pageID != "" {
			storedAtRelaunch = a.st.Content(pageID).PlainText()
		}
	}

	a = templatesApp(t)
	a.settings.SidebarOpen, a.updatable = true, true
	p, err := a.st.CreatePage(store.NewPageOptions{
		Title:   "Draft",
		Content: doc.FromBlocks([]*doc.Node{textNode("Before update")}),
	})
	if err != nil {
		t.Fatal(err)
	}
	pageID = p.ID
	a.reloadAll()
	a.openPage(p.ID)

	tt := newTester(t, func() {
		ui.Column().Style(style.Width(260), style.Height(style.Fill)).Children(func() { a.sidebar() })
	}, 260, 600)
	tt.Frame()

	if item := a.updateMenuItem(); item == nil || item.Label == locales.TrayRestartToUpdate() {
		t.Fatalf("before update ready, menu item = %+v", item)
	}

	a.findUpdate()
	close(found)
	select {
	case <-installing:
	case <-time.After(5 * time.Second):
		t.Fatal("install did not start")
	}
	for deadline := time.Now().Add(2 * time.Second); ; {
		tt.Frame()
		if _, ok := tt.Find(locales.SidebarDownloadingUpdate("2026.12.2")); ok {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("sidebar did not show downloading state; texts = %q", tt.Texts())
		}
		time.Sleep(5 * time.Millisecond)
	}

	close(finish)
	restartLabel := locales.SidebarRestartToUpdate("2026.12.2")
	for deadline := time.Now().Add(2 * time.Second); ; {
		tt.Frame()
		if _, ok := tt.Find(restartLabel); ok {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("sidebar did not show restart button; texts = %q", tt.Texts())
		}
		time.Sleep(5 * time.Millisecond)
	}

	if item := a.updateMenuItem(); item == nil || item.Label != locales.TrayRestartToUpdate() {
		t.Fatalf("once update ready, menu item = %+v, want %q", item, locales.TrayRestartToUpdate())
	}

	// Dirty the open page and verify clicking Restart to Update flushes it before relaunching.
	a.page.editor.Edit(func(c *doc.Content) {
		c.Children = append(c.Children, textNode("Saved across upgrade"))
	})
	a.page.live.Changed()

	if err := tt.Click(restartLabel); err != nil {
		t.Fatal(err)
	}
	if relaunched != 1 {
		t.Fatalf("relaunched %d times, want 1", relaunched)
	}
	if storedAtRelaunch != "Before update\nSaved across upgrade" {
		t.Errorf("stored content at the moment relaunchApp ran = %q", storedAtRelaunch)
	}
}
