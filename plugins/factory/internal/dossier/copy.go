package dossier

import (
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"clubmate/pkg/docext"
	"clubmate/pkg/docrender"
	"clubmate/pkg/files"
	"clubmate/plugins/internal/gitrepo"
)

const (
	NoCopyTooLarge = "too large"
	NoCopyUnread   = "unreadable"

	readOnly   = 0o444
	folderMode = 0o700
	tempPrefix = ".new-"
	tempAge    = time.Hour
	hashLen    = 32
	maxNamed   = 3

	readTries = 5
	readPause = 20 * time.Millisecond
)

var (
	ErrNoFile  = errors.New("there is no such document in the folders of this workspace: write the file first, or take it out of docs")
	ErrOwnCopy = errors.New("this is the copy that Clubmate keeps, not a file of yours: name the file that you wrote, or take it out of docs when you did not change it")
	errMoving  = errors.New("the file is empty or is being written now")
	errNoPlace = errors.New("there is no folder for the copies of documents")
)

type File struct {
	Source Source
	Tree   string
	Size   int64

	noCopy string
	main   []byte
	base   string
	images []image
}

type image struct {
	path string
	data []byte
}

func Read(s Source) (File, error) {
	f, err := readOnce(s)
	for try := 1; try < readTries && errors.Is(err, errMoving); try++ {
		time.Sleep(readPause)
		f, err = readOnce(s)
	}
	return f, err
}

func readOnce(s Source) (File, error) {
	info, err := os.Stat(s.Path)
	if err != nil || !info.Mode().IsRegular() {
		return File{}, ErrNoFile
	}
	f := File{Source: s, Size: info.Size(), base: filepath.Dir(s.Path)}
	if f.Size <= docext.MaxBytes {
		if f.main, err = files.ReadAtMost(s.Path, docext.MaxBytes); err != nil {
			return f.without(NoCopyUnread, err)
		}
		if !s.named() && (len(f.main) == 0 || changedSince(info, s.Path)) {
			return File{}, errMoving
		}
		f.Size = max(f.Size, int64(len(f.main)))
	}
	if f.Size > docext.MaxBytes {
		return f.without(NoCopyTooLarge, fmt.Errorf("it is %.1f MB and Clubmate opens a document of at most %d MB: make it smaller, for example with smaller images, or split it", float64(f.Size)/(1<<20), docext.MaxBytes>>20))
	}
	f.Size = int64(len(f.main))
	switch docext.Kind(s.Path) {
	case docext.KindArtifact:
		if beside := f.beside(); s.named() && len(beside) > 0 {
			return File{}, fmt.Errorf("it shows images that are files next to it (%s), and the viewer opens an HTML page alone: put the images into the page as data: URLs", listed(beside))
		}
	case docext.KindMarkdown:
		f.readImages()
	}
	f.Tree = f.hash()
	return f, nil
}

func changedSince(before os.FileInfo, path string) bool {
	now, err := os.Stat(path)
	return err != nil || now.Size() != before.Size() || !now.ModTime().Equal(before.ModTime())
}

func (m *Module) Copy(ctx context.Context, ws, card string, sources []Source, at time.Time) ([]Copy, error) {
	read := make([]File, 0, len(sources))
	for i, s := range sources {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		f, err := Read(s)
		switch {
		case err != nil && s.named():
			return nil, fmt.Errorf("invalid_params: docs[%d] %s: %w", i, s.Path, err)
		case err == nil:
			read = append(read, f)
		}
	}
	return m.Keep(ctx, ws, card, read, at)
}

func (m *Module) Keep(ctx context.Context, ws, card string, read []File, at time.Time) ([]Copy, error) {
	folder := m.Folder(ws, card)
	if folder == "" || card == "" {
		return nil, errNoPlace
	}
	have := m.Of(ws, card)
	out := make([]Copy, 0, len(read))
	for _, f := range read {
		c := Copy{Source: f.Source, Tree: f.Tree, Ext: strings.ToLower(filepath.Ext(f.Source.Path)), Title: cmp.Or(f.Source.Title, docext.FileTitle(f.Source.Path)), Size: f.Size, NoCopy: f.noCopy}
		c.Origin = Origin{Path: f.Source.Path}
		if _, held := have.Holds(c); !held || f.Source.named() {
			c.Origin = m.origin(ctx, f)
		}
		if f.noCopy == "" {
			c.Place = have.placeOf(c, f.folder(), at)
			if err := f.put(ctx, folder, c.Place, at); err != nil {
				return nil, fmt.Errorf("keep a copy of %s: %w", f.Source.Path, err)
			}
		}
		out = append(out, c)
	}
	return out, nil
}

func (m *Module) origin(ctx context.Context, f File) Origin {
	paths := []string{f.Source.Path}
	for _, img := range f.images {
		paths = append(paths, img.path)
	}
	facts := m.ports.Origins(ctx, f.Source.Root, paths)
	if len(facts) != len(paths) {
		return Origin{Path: f.Source.Path}
	}
	out := facts[0]
	for i, img := range f.images {
		facts[i+1].Place = f.placeOf(img)
		out.Images = append(out.Images, facts[i+1])
	}
	return out
}

func (f File) without(why string, refusal error) (File, error) {
	if f.Source.named() {
		return File{}, refusal
	}
	return File{Source: f.Source, Size: f.Size, noCopy: why}, nil
}

func (f File) beside() []string {
	var out []string
	for _, ref := range localImages(f.main) {
		path := ref
		if !filepath.IsAbs(path) {
			path = filepath.Join(filepath.Dir(f.Source.Path), path)
		}
		if files.IsFile(path) {
			out = append(out, ref)
		}
	}
	return out
}

func (f *File) readImages() {
	within := func(path string) bool { return f.Source.Root != "" && gitrepo.Within(path, f.Source.Root) }
	for _, path := range docrender.Images(f.main, f.Source.Path, within) {
		data, err := files.ReadAtMost(path, docrender.MaxImage)
		if err != nil || len(data) > docrender.MaxImage {
			continue
		}
		f.images = append(f.images, image{path: path, data: data})
		for !gitrepo.Within(path, f.base) && f.base != filepath.Dir(f.base) {
			f.base = filepath.Dir(f.base)
		}
	}
	slices.SortFunc(f.images, func(a, b image) int { return cmp.Compare(a.path, b.path) })
}

func (f File) hash() string {
	sum := sha256.New()
	add := func(name string, data []byte) {
		one := sha256.Sum256(data)
		fmt.Fprintf(sum, "%q %x\n", name, one)
	}
	add(strings.ToLower(filepath.Ext(f.Source.Path)), f.main)
	for _, img := range f.images {
		add(relative(filepath.Dir(f.Source.Path), img.path), img.data)
	}
	return hex.EncodeToString(sum.Sum(nil))[:hashLen]
}

func (f File) folder() string {
	return relative(f.base, filepath.Dir(f.Source.Path))
}

func (f File) placeOf(img image) string {
	return relative(f.base, img.path)
}

func (f File) put(ctx context.Context, folder, place string, now time.Time) error {
	tree := filepath.Join(folder, f.Tree)
	if files.IsDir(tree) {
		return f.join(tree, place)
	}
	if err := os.MkdirAll(folder, folderMode); err != nil {
		return err
	}
	dropLeftovers(folder, now)
	temp, err := os.MkdirTemp(folder, tempPrefix+"*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(temp)
	if err := write(filepath.Join(temp, place), f.main); err != nil {
		return err
	}
	for _, img := range f.images {
		if err := write(filepath.Join(temp, f.placeOf(img)), img.data); err != nil {
			return err
		}
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := os.Rename(temp, tree); err != nil {
		if files.IsDir(tree) {
			return f.join(tree, place)
		}
		return err
	}
	return nil
}

func (f File) join(tree, place string) error {
	target := filepath.Join(tree, place)
	if files.IsFile(target) {
		return nil
	}
	dir := filepath.Dir(target)
	there, err := os.ReadDir(dir)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	for _, e := range there {
		if e.Type().IsRegular() && filepath.Ext(e.Name()) == filepath.Ext(target) && os.Link(filepath.Join(dir, e.Name()), target) == nil {
			return nil
		}
	}
	return write(target, f.main)
}

func write(path string, data []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), folderMode); err != nil {
		return err
	}
	return files.ReplaceSynced(path, data, readOnly)
}

func dropLeftovers(folder string, now time.Time) {
	there, err := os.ReadDir(folder)
	if err != nil {
		return
	}
	for _, e := range there {
		if info, err := e.Info(); err == nil && strings.HasPrefix(e.Name(), tempPrefix) && now.Sub(info.ModTime()) > tempAge {
			_ = os.RemoveAll(filepath.Join(folder, e.Name()))
		}
	}
}

func relative(base, path string) string {
	rel, err := filepath.Rel(base, path)
	if err != nil {
		return filepath.Base(path)
	}
	return rel
}

func listed(names []string) string {
	if n := len(names); n > maxNamed {
		return fmt.Sprintf("%s and %d more", strings.Join(names[:maxNamed], ", "), n-maxNamed)
	}
	return strings.Join(names, ", ")
}
