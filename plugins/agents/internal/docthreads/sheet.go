package docthreads

import (
	"sync"

	"clubmate/pkg/docrender"
	"clubmate/pkg/texts"
)

// sheet is one version of a document. Its lines and blocks are read once, so many passages can use them.
type sheet struct {
	lines  []string
	blocks func() ([]docrender.Block, bool)
}

func sheetOf(src string) *sheet {
	return &sheet{lines: texts.Lines(src), blocks: sync.OnceValues(func() ([]docrender.Block, bool) { return docrender.Blocks([]byte(src)) })}
}
