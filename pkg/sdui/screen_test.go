package sdui_test

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"clubmate/pkg/sdui"
)

func TestParamsKeyIsSortedAndEscaped(t *testing.T) {
	assert.Equal(t, "id=a%26b&tab=log", sdui.ParamsKey(sdui.Params{"tab": "log", "id": "a&b"}))
	assert.Empty(t, sdui.ParamsKey(nil))
}
