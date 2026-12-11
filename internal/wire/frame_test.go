package wire_test

import (
	"bytes"
	"testing"

	"github.com/stretchr/testify/assert"

	"clubmate/internal/wire"
)

func TestReadFrameRejectsOversize(t *testing.T) {
	hdr := []byte{byte(wire.FrameData), 0x00, 0x20, 0x00, 0x00}
	_, err := wire.ReadFrame(bytes.NewReader(hdr))
	assert.ErrorIs(t, err, wire.ErrFrameTooLarge)
}
