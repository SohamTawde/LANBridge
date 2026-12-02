package clipboard

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
)

type desktop struct{ wayland bool }

func Open() (Backend, error) {
	wayland := os.Getenv("WAYLAND_DISPLAY") != ""
	cmds := []string{"xclip"}
	if wayland {
		cmds = []string{"wl-paste", "wl-copy"}
	}
	for _, c := range cmds {
		if _, err := exec.LookPath(c); err != nil {
			return nil, err
		}
	}
	return desktop{wayland}, nil
}
func (d desktop) command(ctx context.Context, f Format, write bool) *exec.Cmd {
	mime := "text/plain;charset=utf-8"
	if f == PNG {
		mime = "image/png"
	}
	if d.wayland {
		if write {
			return exec.CommandContext(ctx, "wl-copy", "--type", mime)
		}
		return exec.CommandContext(ctx, "wl-paste", "--no-newline", "--type", mime)
	}
	mode := "-o"
	if write {
		mode = "-i"
	}
	if f == Text {
		mime = "UTF8_STRING"
	}
	return exec.CommandContext(ctx, "xclip", "-selection", "clipboard", "-target", mime, mode)
}
func (d desktop) Read(ctx context.Context, f Format) ([]byte, error) {
	c := d.command(ctx, f, false)
	out, e := c.StdoutPipe()
	if e != nil {
		return nil, e
	}
	if e = c.Start(); e != nil {
		return nil, e
	}
	limit := int64(1 << 20)
	if f == PNG {
		limit = 10 << 20
	}
	b, e := io.ReadAll(io.LimitReader(out, limit+1))
	out.Close()
	wait := c.Wait()
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if e != nil {
		return nil, e
	}
	if int64(len(b)) > limit {
		return nil, nil
	}
	var exit *exec.ExitError
	if errors.As(wait, &exit) {
		return nil, nil
	}
	return b, wait
}
func (d desktop) Write(ctx context.Context, i Item) error {
	c := d.command(ctx, i.Format, true)
	c.Stdin = bytes.NewReader(i.Data)
	return c.Run()
}
