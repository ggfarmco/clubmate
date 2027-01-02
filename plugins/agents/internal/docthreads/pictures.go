package docthreads

import (
	"crypto/sha256"
	"encoding/hex"
	"path/filepath"
	"slices"

	"clubmate/pkg/files"
)

// Picture finds a file of a thread by its sum. Another person's thread and a sum that no message names give nothing.
func (s *Service) Picture(workspace, by, thread, sum string) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	l, err := s.ownLocked(workspace, by, thread)
	if err != nil {
		return "", err
	}
	return s.pictureIn(&l.thread, l.thread.Messages, sum)
}

func (s *Service) pictureIn(t *Thread, messages []Message, sum string) (string, error) {
	for _, m := range messages {
		if slices.ContainsFunc(m.Pictures, func(p Picture) bool { return p.Sum == sum }) {
			return s.pictureFile(t, sum), nil
		}
	}
	return "", refuse(RefuseGone)
}

func (s *Service) pictureFile(t *Thread, sum string) string { return filepath.Join(s.dir(t), sum) }

// KeepPicture writes a picture into the folder of a thread. The same bytes are one file.
func KeepPicture(dir, name string, data []byte) (path string, p Picture, err error) {
	sum := sha256.Sum256(data)
	p = Picture{Sum: hex.EncodeToString(sum[:]), Name: name}
	path = filepath.Join(dir, p.Sum)
	return path, p, files.Save(path, data)
}
