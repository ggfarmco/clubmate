package asking

import "context"

type Store interface {
	Get(ctx context.Context, key string, out any) (bool, error)
	Set(key string, v any) error
	Delete(key string)
}
