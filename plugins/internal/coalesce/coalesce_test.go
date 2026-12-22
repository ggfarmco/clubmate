package coalesce_test

import (
	"sync/atomic"
	"testing"
	"testing/synctest"

	"github.com/stretchr/testify/assert"

	"clubmate/plugins/internal/coalesce"
)

func TestCallsDuringARunShareOneRunAfterIt(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var k coalesce.Keyed
		var runs atomic.Int32
		gates := []chan struct{}{make(chan struct{}), make(chan struct{})}
		work := func() { <-gates[runs.Add(1)-1] }
		running := k.Go("a", work)
		synctest.Wait()
		pending := k.Go("a", work)
		assert.Equal(t, pending, k.Go("a", work))
		<-k.Go("b", func() {})

		close(gates[0])
		<-running
		synctest.Wait()
		select {
		case <-pending:
			t.Error("done before the run that started after the call")
		default:
		}
		close(gates[1])
		k.Wait()

		<-pending
		assert.EqualValues(t, 2, runs.Load())
	})
}
