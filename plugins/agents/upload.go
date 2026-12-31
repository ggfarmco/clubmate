package main

import (
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"

	"clubmate/pkg/files"
	"clubmate/plugins/agents/internal/transcript"
)

const (
	uploadsDir   = "uploads"
	uploadedName = "file"

	queuedImageBytes = 10 << 20
)

var errBadUpload = errors.New("attached file data is not base64")

func uploads(stateDir, session string) string {
	return filepath.Join(stateDir, uploadsDir, session)
}

func (a *app) saveUploads(session string, atts []attachment) error {
	for i := range atts {
		att := &atts[i]
		if att.Kind != "file" && att.Kind != "image" || att.Data == "" {
			continue
		}
		if att.Kind == "image" {
			path := transcript.SentImagePath(uploads(a.stateDir, session), att.Data)
			var bad base64.CorruptInputError
			if err := transcript.SaveSentImage(path, att.Data); errors.As(err, &bad) {
				return fmt.Errorf("%w: %s", errBadUpload, att.Name)
			} else if err != nil {
				return err
			}
			att.Path = path
			continue
		}
		data, err := base64.StdEncoding.DecodeString(att.Data)
		if err != nil {
			return fmt.Errorf("%w: %s", errBadUpload, att.Name)
		}
		name := filepath.Base(att.Name)
		if name == "." || name == ".." || name == string(filepath.Separator) {
			name = uploadedName
		}
		dir := filepath.Join(uploads(a.stateDir, session), rand.Text())
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return err
		}
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, data, 0o600); err != nil {
			return err
		}
		att.Path, att.Data = path, ""
	}
	return nil
}

func (a *app) withImages(session string, args promptArgs) promptArgs {
	args.Attachments = slices.Clone(args.Attachments)
	for i, att := range args.Attachments {
		if att.Kind == "image" && att.Data == "" && att.Path != "" {
			args.Attachments[i].Data = a.uploadedImage(session, att.Path)
		}
	}
	return args
}

func (a *app) uploadedImage(session, path string) string {
	base, err := filepath.EvalSymlinks(uploads(a.stateDir, session))
	if err != nil {
		return ""
	}
	if path, err = filepath.EvalSymlinks(path); err != nil {
		return ""
	}
	if rel, err := filepath.Rel(base, path); err != nil || !filepath.IsLocal(rel) {
		return ""
	}
	f, err := os.Open(path)
	if err != nil {
		return ""
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, queuedImageBytes+1))
	if err != nil || len(data) > queuedImageBytes {
		return ""
	}
	return base64.StdEncoding.EncodeToString(data)
}

// passUploads copies the files of waiting prompts to the folder of the next session, and names the copies. The old files stay with
// the old session.
func passUploads(stateDir, from, to string, queue []queuedPrompt) ([]queuedPrompt, error) {
	base, next := uploads(stateDir, from), uploads(stateDir, to)
	out := slices.Clone(queue)
	for i := range out {
		out[i].Attachments = slices.Clone(out[i].Attachments)
		for j := range out[i].Attachments {
			att := &out[i].Attachments[j]
			path, err := passUpload(base, next, att.Path)
			if err != nil {
				return nil, err
			}
			att.Path = path
		}
	}
	return out, nil
}

// passUpload gives the path back as it is when the file is no upload, and when it is not there any more, as the queue does.
func passUpload(base, next, path string) (string, error) {
	rel, err := filepath.Rel(base, path)
	if path == "" || err != nil || !filepath.IsLocal(rel) {
		return path, nil
	}
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return path, nil
	}
	if err != nil {
		return "", err
	}
	copied := filepath.Join(next, rel)
	return copied, files.Save(copied, data)
}

func (a *app) dropUploads(session string) error {
	return os.RemoveAll(uploads(a.stateDir, session))
}
