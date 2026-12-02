package clipboard

import (
	"context"
	"errors"
	native "golang.design/x/clipboard"
)

type desktop struct{}

func Open() (Backend, error) { return desktop{}, native.Init() }
func (desktop) Read(_ context.Context, f Format) ([]byte, error) {
	return native.Read(native.Format(f)), nil
}
func (desktop) Write(_ context.Context, i Item) error {
	if native.Write(native.Format(i.Format), i.Data) == nil {
		return errors.New("clipboard write failed")
	}
	return nil
}
