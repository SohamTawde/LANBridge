// LANBridge Desktop hosts the same Go service as the CLI and controls it through local IPC.
package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"image/png"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/lxn/walk"
	ui "github.com/lxn/walk/declarative"
	"github.com/soham/lanbridge/internal/bridge"
	"github.com/soham/lanbridge/internal/clipboard"
	"github.com/soham/lanbridge/internal/config"
	"github.com/soham/lanbridge/internal/history"
	"github.com/soham/lanbridge/internal/ipc"
	"github.com/soham/lanbridge/internal/transfer"
)

type dashboard struct {
	Name                     string
	Clipboard, Paused, Phone bool
	Desktops                 int
	Events                   []history.Event
}
type desktop struct {
	ctx                           context.Context
	dir                           string
	window                        *walk.MainWindow
	device, status, peers, notice *walk.Label
	service, invite, clip, send   *walk.PushButton
	events                        *walk.ListBox
	cancelService                 context.CancelFunc
	offline, busy                 bool
	last                          dashboard
	displayedRows                 []string
	stopped                       chan struct{}
}

func (d *desktop) background(fn func() error) {
	go func() {
		if e := fn(); e != nil && d.ctx.Err() == nil {
			d.window.Synchronize(func() { d.notice.SetText(e.Error()) })
		}
	}()
}
func (d *desktop) call(ctx context.Context, name string, args ...string) (string, error) {
	return ipc.Call(ctx, d.dir, ipc.Request{Command: name, Args: args})
}
func (d *desktop) refresh() {
	tick := time.NewTicker(time.Second)
	defer tick.Stop()
	for d.ctx.Err() == nil {
		ctx, cancel := context.WithTimeout(d.ctx, 2*time.Second)
		data, e := d.call(ctx, "dashboard")
		cancel()
		var s dashboard
		if e == nil {
			e = json.Unmarshal([]byte(data), &s)
		}
		if d.ctx.Err() != nil {
			return
		}
		d.window.Synchronize(func() {
			if d.offline && e == nil {
				d.notice.SetText("Ready to pair and share.")
			}
			d.last = s
			d.offline = e != nil
			d.paint()
		})
		select {
		case <-tick.C:
		case <-d.ctx.Done():
			return
		}
	}
}
func (d *desktop) paint() {
	live := !d.offline
	if live {
		d.device.SetText(d.last.Name)
		d.status.SetText("Service online")
	} else {
		d.status.SetText("Service offline")
	}
	owned := d.cancelService != nil
	switch {
	case owned:
		d.service.SetText("Stop service")
	case live:
		d.service.SetText("Running in another session")
	default:
		d.service.SetText("Start service")
	}
	d.service.SetEnabled(owned || !live)
	d.invite.SetEnabled(live)
	d.clip.SetEnabled(live && d.last.Clipboard)
	d.send.SetEnabled(live && !d.busy)
	if d.last.Paused {
		d.clip.SetText("Resume clipboard sync")
	} else {
		d.clip.SetText("Pause clipboard sync")
	}
	phone := "offline"
	if d.last.Phone {
		phone = "connected"
	}
	d.peers.SetText(fmt.Sprintf("Android / browser %s     •     Connected desktops: %d", phone, d.last.Desktops))
	var rows []string
	for _, e := range d.last.Events {
		rows = append(rows, e.Time.Local().Format("15:04")+"     "+e.Kind+"     "+e.Name)
	}
	if len(rows) == 0 {
		rows = []string{"Shared items will appear here."}
	}
	if !slices.Equal(rows, d.displayedRows) {
		d.events.SetModel(rows)
		d.displayedRows = rows
	}
}
func (d *desktop) toggle() {
	if d.cancelService != nil {
		d.cancelService()
		return
	}
	cfg, e := config.Load(d.dir)
	if e != nil {
		d.notice.SetText(e.Error())
		return
	}
	backend, e := clipboard.Open()
	if e != nil && cfg.ClipboardSyncEnabled {
		d.notice.SetText(e.Error())
		return
	}
	b := bridge.Bridge{Dir: d.dir, Config: cfg}
	if backend != nil {
		b.Watcher = &clipboard.Watcher{Backend: backend, Images: cfg.SyncImages, MaxImageBytes: int64(cfg.MaxClipboardImageMB) << 20}
	}
	ctx, cancel := context.WithCancel(d.ctx)
	d.cancelService = cancel
	b.Approve = func(ctx context.Context, o transfer.Offer) bool {
		answer := make(chan bool, 1)
		d.window.Synchronize(func() {
			if ctx.Err() != nil {
				return
			}
			answer <- walk.MsgBox(d.window, "Incoming file", fmt.Sprintf("Receive %q (%d bytes)?", o.Name, o.Size), walk.MsgBoxYesNo|walk.MsgBoxIconQuestion) == walk.DlgCmdYes
		})
		select {
		case yes := <-answer:
			return yes
		case <-ctx.Done():
			return false
		}
	}
	d.stopped = make(chan struct{})
	done := d.stopped
	d.notice.SetText("Starting LANBridge…")
	d.paint()
	go func() {
		err := b.Run(ctx)
		cancel()
		close(done)
		if d.ctx.Err() == nil {
			d.window.Synchronize(func() {
				d.cancelService = nil
				d.notice.SetText("Service stopped.")
				if err != nil && !errors.Is(err, context.Canceled) {
					d.notice.SetText(err.Error())
				}
				d.paint()
			})
		}
	}()
}
func (d *desktop) pair() {
	d.background(func() error {
		data, e := d.call(d.ctx, "invitation")
		if e != nil {
			return e
		}
		var v struct {
			PNG []byte
			URL string
		}
		if e = json.Unmarshal([]byte(data), &v); e != nil {
			return e
		}
		image, e := png.Decode(bytes.NewReader(v.PNG))
		if e != nil {
			return e
		}
		d.window.Synchronize(func() {
			bmp, e := walk.NewBitmapFromImage(image)
			if e != nil {
				d.notice.SetText(e.Error())
				return
			}
			defer bmp.Dispose()
			var dialog *walk.Dialog
			_, e = (ui.Dialog{AssignTo: &dialog, Title: "Pair Android", Layout: ui.VBox{}, MinSize: ui.Size{Width: 350, Height: 370}, Children: []ui.Widget{
				ui.Label{Text: "Scan with LANBridge on Android", Font: ui.Font{Family: "Segoe UI", PointSize: 16, Bold: true}},
				ui.ImageView{Image: bmp, Mode: ui.ImageViewModeCenter, MinSize: ui.Size{Width: 260, Height: 260}},
				ui.Label{Text: "Same Wi-Fi • Valid once for two minutes"},
				ui.LineEdit{ReadOnly: true, Text: v.URL},
				ui.PushButton{Text: "Done", OnClicked: func() { dialog.Accept() }},
			}}).Run(d.window)
			if e != nil {
				d.notice.SetText(e.Error())
			}
		})
		return nil
	})
}
func (d *desktop) share(paths []string) {
	if d.offline || d.busy || len(paths) == 0 {
		return
	}
	d.busy = true
	d.paint()
	d.notice.SetText("Sharing files…")
	d.background(func() error {
		response, e := d.call(d.ctx, "send", paths...)
		d.window.Synchronize(func() {
			d.busy = false
			d.paint()
			if e == nil {
				d.notice.SetText(response)
			}
		})
		return e
	})
}
func (d *desktop) choose() {
	picker := walk.FileDialog{Title: "Choose files to share"}
	ok, e := picker.ShowOpenMultiple(d.window)
	if e != nil {
		d.notice.SetText(e.Error())
		return
	}
	if ok {
		d.share(picker.FilePaths)
	}
}
func (d *desktop) pause() {
	mode := "pause"
	if d.last.Paused {
		mode = "resume"
	}
	d.background(func() error { _, e := d.call(d.ctx, "clip", mode); return e })
}
func run() error {
	dir, e := config.Dir()
	if e != nil {
		return e
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	d := &desktop{ctx: ctx, dir: dir, offline: true}
	host, _ := os.Hostname()
	heading := ui.Font{Family: "Segoe UI", PointSize: 15, Bold: true}
	e = (ui.MainWindow{AssignTo: &d.window, Title: "LANBridge Desktop", Size: ui.Size{Width: 760, Height: 590}, MinSize: ui.Size{Width: 530, Height: 460}, Font: ui.Font{Family: "Segoe UI", PointSize: 10}, Layout: ui.VBox{Margins: ui.Margins{Left: 24, Right: 24, Top: 18, Bottom: 18}, Spacing: 12}, OnDropFiles: d.share, Children: []ui.Widget{
		ui.Composite{Layout: ui.HBox{MarginsZero: true}, Children: []ui.Widget{ui.Label{Text: "⇄  LANBridge", Font: ui.Font{Family: "Segoe UI", PointSize: 20, Bold: true}, TextColor: walk.RGB(25, 79, 155)}, ui.HSpacer{}, ui.Label{AssignTo: &d.status, Text: "Checking service…"}}},
		ui.HSeparator{},
		ui.Composite{Layout: ui.HBox{MarginsZero: true}, Children: []ui.Widget{ui.Label{AssignTo: &d.device, Text: strings.TrimSpace(host), Font: heading}, ui.HSpacer{}, ui.PushButton{AssignTo: &d.service, Text: "Start service", OnClicked: d.toggle}}},
		ui.Label{AssignTo: &d.peers},
		ui.Composite{Layout: ui.HBox{MarginsZero: true}, Children: []ui.Widget{ui.PushButton{AssignTo: &d.invite, Text: "Pair Android", OnClicked: d.pair}, ui.PushButton{AssignTo: &d.clip, Text: "Pause clipboard sync", OnClicked: d.pause}, ui.HSpacer{}}},
		ui.GroupBox{Title: "Share files", Layout: ui.HBox{}, Children: []ui.Widget{ui.Label{Text: "Drop files or folders into this window."}, ui.HSpacer{}, ui.PushButton{AssignTo: &d.send, Text: "Choose files…", OnClicked: d.choose}}},
		ui.Label{Text: "Recent activity", Font: heading}, ui.ListBox{AssignTo: &d.events, StretchFactor: 1}, ui.Label{AssignTo: &d.notice, Text: "Start the service to pair a device."},
	}}).Create()
	if e != nil {
		return e
	}
	d.paint()
	go d.refresh()
	d.window.Run()
	cancel()
	if d.stopped != nil {
		<-d.stopped
	}
	return nil
}
func main() {
	if e := run(); e != nil {
		walk.MsgBox(nil, "LANBridge", e.Error(), walk.MsgBoxIconError)
	}
}
