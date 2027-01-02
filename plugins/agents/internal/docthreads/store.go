package docthreads

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"strconv"
	"time"

	"clubmate/pkg/files"
)

const (
	threadPrefix = "docthreads/"
	authorPrefix = "docthreads-author/"
	// A batch of notes and the mark of a read document have their own keys: they belong to more than one thread.
	batchPrefix    = "docbatch/"
	reviewedPrefix = "docreviewed/"
	// reviewedDir stands between the folders of the threads of a workspace.
	reviewedDir = "reviewed"
	// heldDir is there too, with the versions for the fields that are open.
	heldDir    = "held"
	storeLimit = 5 * time.Second
	saveEvery  = 5 * time.Second
)

func threadKey(workspace, thread string) string { return threadPrefix + workspace + "/" + thread }

// AuthorKey is where the author of a document is kept.
func AuthorKey(workspace, path string) string {
	sum := sha256.Sum256([]byte(path))
	return authorPrefix + workspace + "/" + hex.EncodeToString(sum[:])
}

func (s *Service) dir(t *Thread) string { return filepath.Join(s.ports.Dir, t.Workspace, t.ID) }

func messageFile(id string) string { return "m-" + id + ".md" }

// answerFile has the number of the try, so a restart never takes the words of an older try for those of this one.
func answerFile(question string, try int) string {
	return messageFile(answerPrefix + question + "-" + strconv.Itoa(try))
}

func (s *Service) versionPath(t *Thread, sum string) string {
	return filepath.Join(s.dir(t), versionFile(sum))
}

// sumOf is the sum of a text as the docs plugin gives it.
func sumOf(text string) string {
	sum := sha256.Sum256([]byte(text))
	return hex.EncodeToString(sum[:])
}

func versionFile(sum string) string { return "v-" + sum + ".md" }

func (s *Service) saveFile(t *Thread, name, text string) error {
	return files.Save(filepath.Join(s.dir(t), name), []byte(text))
}

func (s *Service) dropFile(t *Thread, name string) {
	if err := os.Remove(filepath.Join(s.dir(t), name)); err != nil {
		s.ports.Log("remove the older words of a note", err)
	}
}

func (s *Service) readFile(t *Thread, name string) (string, error) {
	data, err := os.ReadFile(filepath.Join(s.dir(t), name))
	return string(data), err
}

// textOf is the whole message, or its first line when the file is gone.
func (s *Service) textOf(t *Thread, m Message) string {
	text, err := s.readFile(t, m.File)
	if err != nil {
		s.ports.Log("read a message of a document thread", err)
		return m.First
	}
	return text
}

// save writes the key. The files it names are there before.
func (s *Service) save(ctx context.Context, t Thread) error {
	ctx, cancel := context.WithTimeout(ctx, storeLimit)
	defer cancel()
	return s.ports.Store.StorageSet(ctx, threadKey(t.Workspace, t.ID), t)
}

func (s *Service) erase(ctx context.Context, t Thread) error {
	if err := os.RemoveAll(s.dir(&t)); err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, storeLimit)
	defer cancel()
	return s.ports.Store.StorageDelete(ctx, threadKey(t.Workspace, t.ID))
}

// readAll reads the threads of a workspace with their texts.
func (s *Service) readAll(ctx context.Context, workspace string) (map[string]*live, error) {
	keys, err := s.ports.Store.StorageList(ctx, threadPrefix+workspace+"/")
	if err != nil {
		return nil, err
	}
	out := make(map[string]*live, len(keys))
	for _, key := range keys {
		var t Thread
		if ok, err := s.ports.Store.StorageGet(ctx, key, &t); err != nil {
			return nil, err
		} else if !ok {
			continue
		}
		if s.interrupt(&t) {
			if err := s.save(ctx, t); err != nil {
				s.ports.Log("keep an interrupted answer", err)
			}
		}
		l := newLive(t)
		if t.State != StateDeleted {
			for _, m := range t.Messages {
				l.texts[m.ID] = s.textOf(&t, m)
			}
		}
		out[t.ID] = l
	}
	s.dropStray(workspace, out)
	s.trimHeld(workspace)
	return out, nil
}

// interrupt ends an answer that ran when the last plugin ended, and takes the words that it had kept.
func (s *Service) interrupt(t *Thread) bool {
	to, ok := next(t.Answer.State, changeLost)
	if !ok {
		return false
	}
	now := s.ports.Now().UTC()
	t.Answer.State, t.Answer.Why, t.Answer.EndedAt, t.Answer.Activity = to, whyRestart, now, ""
	if text, err := s.readFile(t, answerFile(t.Answer.Message, t.Answer.Try)); err == nil && text != "" {
		t.insert(answerMessage(t.Answer.Message, t.Answer.Try, text, now))
	}
	return true
}
