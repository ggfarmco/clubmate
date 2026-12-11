package tunnel

import (
	"bytes"
	"encoding/binary"
	"io"
	"runtime"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestPushReaderAllocatesByTheBodyNotTheHeader(t *testing.T) {
	batch := AppendPush(nil, PushItem{Kind: PushData, Data: []byte("short")})
	binary.BigEndian.PutUint32(batch[1+IDSize:], MaxPushItem)
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)

	_, err := NewPushReader(bytes.NewReader(batch)).Next()

	runtime.ReadMemStats(&after)
	require.ErrorIs(t, err, io.ErrUnexpectedEOF)
	require.Less(t, after.TotalAlloc-before.TotalAlloc, uint64(1<<20))
}

func TestRecordReaderRefusesBadLengths(t *testing.T) {
	for _, size := range []int{minRecordWire - 1, MaxRecordWire + 1} {
		_, err := NewRecordReader(bytes.NewReader(AppendRecord(nil, make([]byte, size)))).Next()
		require.ErrorIs(t, err, ErrFrame)
	}
}

func TestSSEDataRoundTrip(t *testing.T) {
	frame := []byte{0, 1, 2, 0xff, '\n'}
	line := SSEData(frame)
	require.Equal(t, "data: AAEC/wo=\n\n", line)
	got, err := ParseSSEData(line)
	require.NoError(t, err)
	require.Equal(t, frame, got)
}
