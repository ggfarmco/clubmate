package rpc

import (
	"context"
	"errors"
	"fmt"
	"time"
)

const (
	handleBoardRender = "board.render"
	boardRenderMethod = "board.render"
	boardTimeout      = 85 * time.Second
	boardMaxPNG       = 8 << 20
)

var (
	errNoBoardApp    = errors.New("no Clubmate app is running to draw the board")
	errOldBoardApp   = errors.New("the running Clubmate app is too old to draw boards: update Clubmate")
	errBoardPlugin   = errors.New("board.render is for plugins")
	errBoardResponse = errors.New("the app returned a board that is not a PNG within the limit")
	pngMagic         = []byte("\x89PNG\r\n\x1a\n")
)

type boardRenderParams struct {
	WorkspaceID string `json:"workspaceId"`
	Path        string `json:"path"`
	Root        string `json:"root"`
	Width       int    `json:"width"`
	Height      int    `json:"height,omitempty"`
	MaxBytes    int    `json:"maxBytes"`
}

type boardRenderResult struct {
	PNG    []byte `json:"png"`
	Width  int    `json:"width"`
	Height int    `json:"height"`
	Broken int    `json:"broken,omitempty"`
}

func (s *Server) boardMethods() map[string]handlerFunc {
	return map[string]handlerFunc{boardRenderMethod: method(s.boardRender)}
}

func (s *Server) boardRender(ctx context.Context, p boardRenderParams) (boardRenderResult, error) {
	if !CallerFrom(ctx).IsPlugin() {
		return boardRenderResult{}, errBoardPlugin
	}
	if p.Path == "" || p.Width < 1 || p.MaxBytes < 1 || p.MaxBytes > boardMaxPNG {
		return boardRenderResult{}, invalidParams("path, width and maxBytes are required")
	}
	conn, err := s.clientFor(handleBoardRender, p.WorkspaceID)
	if err != nil {
		return boardRenderResult{}, s.noBoardApp()
	}
	ctx, cancel := context.WithTimeout(ctx, boardTimeout)
	defer cancel()
	var out boardRenderResult
	if err := conn.Call(ctx, handleBoardRender, p, &out); err != nil {
		return boardRenderResult{}, fmt.Errorf("the app could not draw the board: %w", err)
	}
	if len(out.PNG) == 0 || len(out.PNG) > p.MaxBytes || len(out.PNG) < len(pngMagic) || string(out.PNG[:len(pngMagic)]) != string(pngMagic) {
		return boardRenderResult{}, errBoardResponse
	}
	return out, nil
}

func (s *Server) noBoardApp() error {
	s.clientsMu.Lock()
	defer s.clientsMu.Unlock()
	if app, _ := s.pickClient(handleUIConfirm, nil); app != nil {
		return errOldBoardApp
	}
	return errNoBoardApp
}
