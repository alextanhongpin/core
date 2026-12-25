package cache

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json/v2"
	"fmt"
	"time"
)

// GoFunc memoizes fn in any byte [Storage] (typically [FS]) without expiry.
// The key is derived from name and the JSON form of the argument, so calls
// with equal arguments share one result, also across program runs when the
// storage is persistent. A nil codec defaults to [JSONCodec]. Errors are not
// cached.
//
// name must be unique per function within c: two functions with the same name
// share results. Change it to discard results after changing what fn returns.
func GoFunc[K, V any](name string, fn func(context.Context, K) (V, error), c Storage[[]byte], codec Codec) func(context.Context, K) (V, error) {
	if codec == nil {
		codec = NewJSONCodec()
	}
	return func(ctx context.Context, args K) (V, error) {
		var zero V
		b, err := json.Marshal(args, json.Deterministic(true))
		if err != nil {
			return zero, err
		}
		key := fmt.Sprintf("%s:%x", name, sha256.Sum256(b))
		curr, _, err := c.LoadOrCreate(ctx, key, func(ctx context.Context, key string) ([]byte, time.Duration, error) {
			v, err := fn(ctx, args)
			if err != nil {
				return nil, 0, err
			}
			bb := new(bytes.Buffer)
			err = codec.NewEncoder(bb).Encode(v)
			if err != nil {
				return nil, 0, err
			}
			return bb.Bytes(), 0, nil
		})
		if err != nil {
			return zero, err
		}
		var v V
		err = codec.NewDecoder(bytes.NewBuffer(curr)).Decode(&v)
		if err != nil {
			return zero, err
		}

		return v, nil
	}
}
