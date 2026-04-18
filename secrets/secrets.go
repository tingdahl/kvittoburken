package secrets

import (
	"context"
	"errors"
)

var handler func(ctx context.Context, key string) (string, error)

func SetHandler(h func(ctx context.Context, key string) (string, error)) {
	handler = h
}

func GetSecret(ctx context.Context, key string) (string, error) {
	if handler == nil {
		return "", errors.New("no secret handler is installed")
	}
	return handler(ctx, key)
}
