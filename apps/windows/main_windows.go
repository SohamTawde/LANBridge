package main

import (
	"context"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"strings"
	"sync"
	"time"

	"github.com/soham/lanbridge/internal/bridge"
	"github.com/soham/lanbridge/internal/clipboard"
	"github.com/soham/lanbridge/internal/config"
	"github.com/soham/lanbridge/internal/history"
	"github.com/soham/lanbridge/internal/ipc"
	"github.com/soham/lanbridge/internal/transfer"
	"github.com/wailsapp/wails/v2"
	"github.com/wailsapp/wails/v2/pkg/options"
	"github.com/wailsapp/wails/v2/pkg/options/assetserver"
	wr "github.com/wailsapp/wails/v2/pkg/runtime"
)

//go:embed frontend
var assets embed.FS

type Desktop struct {
	ctx  context.Context
	dir  string
	mu   sync.Mutex
	stop context.CancelFunc
	done chan struct{}
}
type Dashboard struct {
	Name                                    string
	Online, Owned, Clipboard, Paused, Phone bool
	Desktops                                int
	Events                                  []history.Event
	Paired, Nearby                          []string
}

func (d *Desktop) call(command string, args ...string) (string, error) {
	return ipc.Call(d.ctx, d.dir, ipc.Request{Command: command, Args: args})
}

func (d *Desktop) State() Dashboard {
	d.mu.Lock()
	owned := d.stop != nil
	d.mu.Unlock()
	s := Dashboard{Owned: owned}
	raw, err := d.call("dashboard")
	if err == nil && json.Unmarshal([]byte(raw), &s) == nil {
		s.Online = true
	}
	if s.Name == "" {
		if cfg, err := config.Load(d.dir); err == nil {
			s.Name = cfg.DeviceName
		}
	}
	paired := map[string]bool{}
	peers, _ := config.LoadPeers(d.dir)
	for _, p := range peers {
		s.Paired = append(s.Paired, p.DisplayName)
		paired[p.DeviceID] = true
	}
	if s.Online {
		var nearby []struct{ ID, Name string }
		raw, err := d.call("peers")
		if err == nil && json.Unmarshal([]byte(raw), &nearby) == nil {
			for _, p := range nearby {
				if !paired[p.ID] {
					s.Nearby = append(s.Nearby, p.Name)
				}
			}
		}
	}
	return s
}

func (d *Desktop) Toggle() error {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.stop != nil {
		d.stop()
		return nil
	}
	if _, err := d.call("dashboard"); err == nil {
		return errors.New("Sharing is already running in another session.")
	}
	cfg, err := config.Load(d.dir)
	if err != nil {
		return errors.New("Couldn’t load sharing preferences.")
	}
	b := bridge.Bridge{Dir: d.dir, Config: cfg}
	backend, err := clipboard.Open()
	if err == nil {
		b.Watcher = &clipboard.Watcher{Backend: backend, Images: cfg.SyncImages, MaxImageBytes: int64(cfg.MaxClipboardImageMB) << 20}
	} else if cfg.ClipboardSyncEnabled {
		return errors.New("Windows clipboard is unavailable.")
	}
	b.Approve = func(ctx context.Context, o transfer.Offer) bool {
		if ctx.Err() != nil {
			return false
		}
		answer, err := wr.MessageDialog(d.ctx, wr.MessageDialogOptions{Type: wr.QuestionDialog, Title: "Incoming file", Message: fmt.Sprintf("Receive %q (%d bytes)?", o.Name, o.Size), Buttons: []string{"Yes", "No"}, DefaultButton: "No", CancelButton: "No"})
		return err == nil && answer == "Yes" && ctx.Err() == nil
	}
	ctx, cancel := context.WithCancel(d.ctx)
	done := make(chan struct{})
	d.stop, d.done = cancel, done
	go func() {
		err := b.Run(ctx)
		if err != nil && ctx.Err() == nil {
			wr.EventsEmit(d.ctx, "notice", "Couldn’t start sharing. Check your network and try again.")
		}
		cancel()
		d.mu.Lock()
		d.stop = nil
		close(done)
		d.mu.Unlock()
	}()
	return nil
}
func (d *Desktop) shutdown(context.Context) {
	d.mu.Lock()
	if d.stop != nil {
		d.stop()
	}
	done := d.done
	d.mu.Unlock()
	if done != nil {
		select {
		case <-done:
		case <-time.After(4 * time.Second):
		}
	}
}
func (d *Desktop) Pause(paused bool) error {
	mode := "resume"
	if paused {
		mode = "pause"
	}
	if _, err := d.call("clip", mode); err != nil {
		return errors.New("Start sharing to change clipboard sync.")
	}
	return nil
}
func (d *Desktop) Pair() (string, error) {
	raw, err := d.call("invitation")
	if err != nil {
		return "", errors.New("Start sharing and connect to Wi-Fi to pair a phone.")
	}
	return raw, nil
}
func (d *Desktop) Browse() ([]string, error) {
	return wr.OpenMultipleFilesDialog(d.ctx, wr.OpenDialogOptions{Title: "Choose files to share"})
}
func (d *Desktop) Send(paths []string) error {
	if len(paths) == 0 {
		return nil
	}
	if _, err := d.call("send", paths...); err != nil {
		return errors.New("Couldn’t share all files. Check that the receiving device is connected.")
	}
	return nil
}
func main() {
	dir, err := config.Dir()
	if err != nil {
		panic(err)
	}
	d := &Desktop{dir: dir}
	ui, err := fs.Sub(assets, "frontend")
	if err != nil {
		panic(err)
	}
	err = wails.Run(&options.App{Title: "LANBridge Desktop", Frameless: true, Width: 1200, Height: 740, MinWidth: 840, MinHeight: 540, BackgroundColour: options.NewRGB(12, 13, 16), AssetServer: &assetserver.Options{Assets: ui}, OnStartup: func(ctx context.Context) { d.ctx = ctx }, OnShutdown: d.shutdown, Bind: []interface{}{d}, DragAndDrop: &options.DragAndDrop{EnableFileDrop: true}})
	if err != nil {
		panic(err)
	}
}

type Preferences struct {
	Name, Folder string
	Sync         bool
}

func (d *Desktop) Preferences() (Preferences, error) {
	cfg, err := config.Load(d.dir)
	if err != nil {
		return Preferences{}, errors.New("Couldn’t load preferences.")
	}
	return Preferences{cfg.DeviceName, cfg.DownloadDir, cfg.ClipboardSyncEnabled}, nil
}
func (d *Desktop) ChooseFolder() (string, error) {
	return wr.OpenDirectoryDialog(d.ctx, wr.OpenDialogOptions{Title: "Choose download folder"})
}
func (d *Desktop) Save(p Preferences) error {
	cfg, err := config.Load(d.dir)
	if err != nil {
		return errors.New("Couldn’t load preferences.")
	}
	cfg.DeviceName, cfg.DownloadDir, cfg.ClipboardSyncEnabled = strings.TrimSpace(p.Name), p.Folder, p.Sync
	if cfg.DeviceName == "" {
		return errors.New("Enter a desktop name.")
	}
	if err := config.Save(d.dir, cfg); err != nil {
		return errors.New("Couldn’t save these preferences.")
	}
	return nil
}
