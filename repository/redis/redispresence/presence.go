package redispresence

import (
	"context"
	"log"
	"strconv"
	"time"

	"github.com/SoroushBeigi/knowledge-game/pkg/richerror"
)

func (d DB) Upsert(ctx context.Context, key string, timestamp int64, expireDuration time.Duration) error {
	const op = "redispresence.Upsert"
	_, err := d.adapter.Client().Set(ctx, key, timestamp, expireDuration).Result()

	if err != nil {
		return richerror.New(op).WithErr(err).WithCode(richerror.UnexpectedCode)
	}

	return nil
}

func (d DB) GetBatch(ctx context.Context, keys []string) (map[string]int64, error) {
	const op = "redispresence.GetBatch"
	if len(keys) == 0 {
		return map[string]int64{}, nil
	}

	values, err := d.adapter.Client().MGet(ctx, keys...).Result()
	if err != nil {
		return nil, richerror.New(op).WithErr(err).WithCode(richerror.UnexpectedCode)
	}

	result := make(map[string]int64, len(keys))
	for i, val := range values {
		if val == nil {
			continue
		}

		ts, ok := parseTimestamp(val)
		if !ok {
			log.Printf("%s: unexpected value for key %q: %T", op, keys[i], val)
			continue
		}

		result[keys[i]] = ts
	}

	return result, nil
}

func parseTimestamp(val any) (int64, bool) {
	switch v := val.(type) {
	case int64:
		return v, true
	case string:
		ts, err := strconv.ParseInt(v, 10, 64)
		return ts, err == nil
	case []byte:
		ts, err := strconv.ParseInt(string(v), 10, 64)
		return ts, err == nil
	default:
		return 0, false
	}
}
