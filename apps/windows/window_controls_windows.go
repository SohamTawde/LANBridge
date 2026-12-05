package main

import (
	"context"
	"encoding/binary"
	"errors"
	"runtime"
	"sort"
	"sync"
	"sync/atomic"
	"time"

	"github.com/getlantern/systray"
	"github.com/soham/lanbridge/internal/transfer"
	wr "github.com/wailsapp/wails/v2/pkg/runtime"
)

type desktopWindow struct {
	started   atomic.Bool
	trayReady atomic.Bool
	quitting  atomic.Bool

	mu     sync.Mutex
	nextID uint64
	offers map[uint64]fileDecision
}

type IncomingFile struct {
	ID   uint64
	Name string
	Size int64
}

type fileDecision struct {
	file   IncomingFile
	answer chan bool
}

func (d *Desktop) approveFile(ctx context.Context, offer transfer.Offer) bool {
	if ctx.Err() != nil || d.window.quitting.Load() {
		return false
	}
	ctx, cancel := context.WithTimeout(ctx, 60*time.Second)
	defer cancel()

	state := &d.window
	state.mu.Lock()
	state.nextID++
	id := state.nextID
	decision := fileDecision{file: IncomingFile{id, offer.Name, offer.Size}, answer: make(chan bool, 1)}
	if state.offers == nil {
		state.offers = make(map[uint64]fileDecision)
	}
	state.offers[id] = decision
	state.mu.Unlock()

	wr.WindowShow(d.ctx)
	wr.WindowUnminimise(d.ctx)
	wr.EventsEmit(d.ctx, "incoming-files")
	defer func() {
		state.mu.Lock()
		delete(state.offers, id)
		state.mu.Unlock()
		wr.EventsEmit(d.ctx, "incoming-files")
	}()

	select {
	case accepted := <-decision.answer:
		return accepted && ctx.Err() == nil
	case <-ctx.Done():
		return false
	case <-d.ctx.Done():
		return false
	}
}

func (d *Desktop) IncomingFiles() []IncomingFile {
	state := &d.window
	state.mu.Lock()
	defer state.mu.Unlock()
	result := make([]IncomingFile, 0, len(state.offers))
	for _, pending := range state.offers {
		result = append(result, pending.file)
	}
	sort.Slice(result, func(i, j int) bool { return result[i].ID < result[j].ID })
	return result
}

func (d *Desktop) DecideFile(id uint64, accepted bool) error {
	state := &d.window
	state.mu.Lock()
	defer state.mu.Unlock()
	if pending, ok := state.offers[id]; ok {
		delete(state.offers, id)
		pending.answer <- accepted
		return nil
	}
	return errors.New("This file request has expired.")
}

func (d *Desktop) beforeClose(ctx context.Context) bool {
	if d.window.quitting.Load() {
		return false
	}
	wr.EventsEmit(ctx, "close-choice")
	return true
}

func (d *Desktop) QuitDesktop() {
	d.window.quitting.Store(true)
	wr.Quit(d.ctx)
}

func (d *Desktop) HideToTray() error {
	if !d.window.trayReady.Load() {
		return errors.New("The system tray isn’t ready yet.")
	}
	wr.WindowHide(d.ctx)
	return nil
}

func (d *Desktop) startTray(ctx context.Context) {
	if !d.window.started.CompareAndSwap(false, true) {
		return
	}
	icon, err := assets.ReadFile("frontend/lanbridge.png")
	if err != nil {
		return
	}

	// Windows accepts PNG payloads inside a one-entry ICO container.
	header := []byte{0, 0, 1, 0, 1, 0, 144, 144, 0, 0, 1, 0, 32, 0, 0, 0, 0, 0, 22, 0, 0, 0}
	binary.LittleEndian.PutUint32(header[14:18], uint32(len(icon)))
	go func() {
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()
		systray.Run(func() {
			systray.SetIcon(append(header, icon...))
			systray.SetTooltip("LANBridge")
			open := systray.AddMenuItem("Open LANBridge", "Show the desktop window")
			quit := systray.AddMenuItem("Quit", "Stop sharing and close LANBridge")
			d.window.trayReady.Store(true)
			go func() {
				for {
					select {
					case <-open.ClickedCh:
						wr.WindowShow(ctx)
						wr.WindowUnminimise(ctx)
					case <-quit.ClickedCh:
						d.QuitDesktop()
						return
					case <-ctx.Done():
						return
					}
				}
			}()
		}, func() { d.window.trayReady.Store(false) })
	}()
}

func (d *Desktop) stopTray() {
	if d.window.trayReady.Load() {
		systray.Quit()
	}
}
