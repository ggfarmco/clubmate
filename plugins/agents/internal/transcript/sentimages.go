package transcript

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"slices"

	"clubmate/pkg/files"
	"clubmate/pkg/sdui"
	"clubmate/plugins/agents/harness"
	"clubmate/plugins/agents/internal/imaging"
)

const (
	sentImagesDir = "images"
	sentImageName = "image"
	sniffChars    = 680
)

type SentImages struct {
	dir  string
	lost LostImages
}

type LostImages map[string][]lostImage

type lostImage struct {
	path string
	data string
}

func NewSentImages(uploads string) SentImages {
	return SentImages{dir: uploads}
}

func (i *SentImages) Show(entry string, blocks []harness.ContentBlock) []sdui.ImageRef {
	var paths []string
	var sent []lostImage
	lost := false
	for _, b := range blocks {
		if b.Type != "image" || b.Data == "" {
			continue
		}
		path := SentImagePath(i.dir, b.Data)
		paths = append(paths, path)
		sent = append(sent, lostImage{path: path, data: b.Data})
		lost = lost || imaging.Is(path) && !files.IsFile(path)
	}
	if lost {
		if i.lost == nil {
			i.lost = LostImages{}
		}
		i.lost[entry] = sent
	}
	return SentImageRefs(paths)
}

func (i *SentImages) TakeLost() LostImages {
	lost := i.lost
	i.lost = nil
	return lost
}

func (l LostImages) Restore() map[string][]sdui.ImageRef {
	refs := map[string][]sdui.ImageRef{}
	for entry, images := range l {
		var paths []string
		for _, image := range images {
			paths = append(paths, image.path)
			if !imaging.Is(image.path) {
				continue
			}
			if err := SaveSentImage(image.path, image.data); err != nil {
				fmt.Fprintln(os.Stderr, "agents: restore a sent image:", err)
			}
		}
		refs[entry] = SentImageRefs(paths)
	}
	return refs
}

func SentImagePath(uploads, data string) string {
	sum := sha256.Sum256([]byte(data))
	head, _ := base64.StdEncoding.DecodeString(data[:min(len(data), sniffChars)])
	return filepath.Join(uploads, sentImagesDir, hex.EncodeToString(sum[:16]), sentImageName+imaging.Ext(http.DetectContentType(head)))
}

func SaveSentImage(path, data string) error {
	if files.IsFile(path) {
		return nil
	}
	raw, err := base64.StdEncoding.DecodeString(data)
	if err != nil {
		return err
	}
	return files.Save(path, raw)
}

func SentImageRefs(paths []string) []sdui.ImageRef {
	var refs []sdui.ImageRef
	for _, path := range paths {
		if !imaging.Is(path) || !files.IsFile(path) || slices.ContainsFunc(refs, func(r sdui.ImageRef) bool { return r.Path == path }) {
			continue
		}
		refs = append(refs, imaging.Ref(path, filepath.Base(path)))
	}
	return refs
}
