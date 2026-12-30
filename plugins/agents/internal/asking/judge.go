package asking

import (
	"context"
	"time"
)

const judgeLimit = 12 * time.Second

func Judge(quit <-chan struct{}, model func(ctx context.Context, system, input string) (string, error), text string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), judgeLimit)
	defer cancel()
	go func() {
		select {
		case <-quit:
			cancel()
		case <-ctx.Done():
		}
	}()
	reply, err := model(ctx, judgeSystem, judgeInput(text))
	if err != nil {
		return "", err
	}
	return verdictOf(reply, text)
}
