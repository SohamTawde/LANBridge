package clipboard

import (
	"context"
	"errors"

	native "golang.design/x/clipboard"
)

type desktop struct{}

func Open() (Backend, error) { return desktop{}, native.Init() }
func (desktop) Read(ctx context.Context, f Format) ([]byte, error) {
	data, err := native.Read(ctx, native.Format(f))
	if errors.Is(err, native.ErrNoData) {
		return nil, nil
	}
	return data, err
}
func (desktop) Write(ctx context.Context, i Item) error {
	_, err := native.Write(ctx, native.Format(i.Format), i.Data)
	return err
}
