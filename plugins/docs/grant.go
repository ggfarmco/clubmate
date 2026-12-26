package main

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"

	"clubmate/pkg/pluginsdk"
	"clubmate/plugins/internal/gitrepo"
)

const grantKey = "grant-key"

var errNoGrantKey = errors.New("the key of the document grants could not be read")

func (d *docs) loadGrantKey(ctx context.Context, h *pluginsdk.Host) error {
	defer close(d.keyRead)
	found, err := h.StorageGet(ctx, grantKey, &d.key)
	if err != nil || found && len(d.key) == sha256.Size {
		return err
	}
	d.key = make([]byte, sha256.Size)
	_, _ = rand.Read(d.key)
	return h.StorageSet(ctx, grantKey, d.key)
}

func (d *docs) waitGrantKey(ctx context.Context) error {
	select {
	case <-d.keyRead:
		if len(d.key) != sha256.Size {
			return errNoGrantKey
		}
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (d *docs) grant(workspaceID, path, board string) string {
	return base64.RawURLEncoding.EncodeToString(append(d.sign(workspaceID, path, board), board...))
}

func (d *docs) granted(workspaceID, path, grant string) (board, root string, ok bool) {
	raw, err := base64.RawURLEncoding.DecodeString(grant)
	if err != nil || len(raw) <= sha256.Size {
		return "", "", false
	}
	board, root = string(raw[sha256.Size:]), d.sharedBoard(path)
	return board, root, root != "" && hmac.Equal(raw[:sha256.Size], d.sign(workspaceID, path, board))
}

func (d *docs) sign(workspaceID, path, board string) []byte {
	mac := hmac.New(sha256.New, d.key)
	mac.Write([]byte(workspaceID + "\x00" + gitrepo.Canonical(path) + "\x00" + board))
	return mac.Sum(nil)
}
