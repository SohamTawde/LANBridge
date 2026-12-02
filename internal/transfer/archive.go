package transfer

import (
	"archive/zip"
	"context"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
)

// Prepare gives the sender a regular file. Directories are archived in a private temporary directory.
func Prepare(ctx context.Context, path string) (string, func(), error) {
	info, e := os.Lstat(path)
	if e != nil {
		return "", nil, e
	}
	if info.Mode().IsRegular() {
		return path, func() {}, nil
	}
	if !info.IsDir() {
		return "", nil, errors.New("expected regular file or directory")
	}
	tmp, e := os.MkdirTemp("", "lanbridge-zip-*")
	if e != nil {
		return "", nil, e
	}
	name := filepath.Join(tmp, filepath.Base(filepath.Clean(path))+".zip")
	cleanup := func() { os.Remove(name); os.Remove(tmp) }
	out, e := os.Create(name)
	if e != nil {
		cleanup()
		return "", nil, e
	}
	z := zip.NewWriter(out)
	e = filepath.WalkDir(path, func(p string, d fs.DirEntry, e error) error {
		if e != nil {
			return e
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if p == tmp {
			return filepath.SkipDir
		}
		if p == path {
			return nil
		}
		if !d.IsDir() && !d.Type().IsRegular() {
			return nil
		}
		rel, e := filepath.Rel(path, p)
		if e != nil {
			return e
		}
		member := filepath.ToSlash(rel)
		if d.IsDir() {
			_, e = z.Create(member + "/")
			return e
		}
		f, e := os.Open(p)
		if e != nil {
			return e
		}
		defer f.Close()
		w, e := z.Create(member)
		if e != nil {
			return e
		}
		buf := buffers.Get().(*[]byte)
		defer buffers.Put(buf)
		for {
			if e = ctx.Err(); e != nil {
				return e
			}
			n, r := f.Read(*buf)
			if _, e = w.Write((*buf)[:n]); e != nil {
				return e
			}
			if r == io.EOF {
				return nil
			}
			if r != nil {
				return r
			}
		}
	})
	ze := z.Close()
	fe := out.Close()
	if e = errors.Join(e, ze, fe); e != nil {
		cleanup()
		return "", nil, e
	}
	return name, cleanup, nil
}
