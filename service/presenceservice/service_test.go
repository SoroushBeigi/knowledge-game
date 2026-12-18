package presenceservice_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/SoroushBeigi/knowledge-game/dto"
	"github.com/SoroushBeigi/knowledge-game/service/presenceservice"
	"github.com/knadh/koanf/parsers/yaml"
	"github.com/knadh/koanf/providers/file"
	"github.com/knadh/koanf/v2"
)

type fakePresenceRepo struct {
	data      map[string]int64
	lastTTL   time.Duration
	lastKeys  []string
	upsertErr error
	getErr    error
}

func (f *fakePresenceRepo) Upsert(_ context.Context, key string, timestamp int64, expireDuration time.Duration) error {
	if f.upsertErr != nil {
		return f.upsertErr
	}
	if f.data == nil {
		f.data = make(map[string]int64)
	}
	f.data[key] = timestamp
	f.lastTTL = expireDuration
	return nil
}

func (f *fakePresenceRepo) GetBatch(_ context.Context, keys []string) (map[string]int64, error) {
	f.lastKeys = append([]string(nil), keys...)
	if f.getErr != nil {
		return nil, f.getErr
	}
	out := make(map[string]int64, len(keys))
	for _, k := range keys {
		if ts, ok := f.data[k]; ok {
			out[k] = ts
		}
	}
	return out, nil
}

func TestConfigUnmarshalExpire(t *testing.T) {
	cfgPath := filepath.Join(t.TempDir(), "presence.yml")
	if err := os.WriteFile(cfgPath, []byte("prefix: presence\nexpire: 60m\n"), 0o600); err != nil {
		t.Fatalf("write temp yaml: %v", err)
	}
	k := koanf.New(".")
	if err := k.Load(file.Provider(cfgPath), yaml.Parser()); err != nil {
		t.Fatalf("load yaml: %v", err)
	}
	var cfg presenceservice.Config
	if err := k.Unmarshal("", &cfg); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if cfg.Prefix != "presence" {
		t.Fatalf("expected prefix %q, got %q", "presence", cfg.Prefix)
	}
	if cfg.Expire != 60*time.Minute {
		t.Fatalf("expected expire 60m, got %v", cfg.Expire)
	}
}

func TestUpsertAndGetPresence(t *testing.T) {
	ctx := context.Background()
	repo := &fakePresenceRepo{}
	svc := presenceservice.New(presenceservice.Config{
		Prefix: "presence",
		Expire: 60 * time.Minute,
	}, repo)

	if _, err := svc.UpsertPresence(ctx, dto.UpsertPresenceRequest{UserID: 7, Timestamp: 1001}); err != nil {
		t.Fatalf("upsert 7: %v", err)
	}
	if repo.lastTTL != 60*time.Minute {
		t.Fatalf("expected ttl 60m, got %v", repo.lastTTL)
	}
	if _, err := svc.UpsertPresence(ctx, dto.UpsertPresenceRequest{UserID: 9, Timestamp: 2002}); err != nil {
		t.Fatalf("upsert 9: %v", err)
	}

	resp, err := svc.GetPresence(ctx, dto.GetPresenceRequest{UserIDs: []uint{7, 8, 9, 7}})
	if err != nil {
		t.Fatalf("get presence: %v", err)
	}

	wantKeys := []string{"presence:7", "presence:8", "presence:9"}
	if !reflect.DeepEqual(repo.lastKeys, wantKeys) {
		t.Fatalf("expected deduplicated keys %v, got %v", wantKeys, repo.lastKeys)
	}

	wantItems := []dto.GetPresenceItem{
		{UserID: 7, Timestamp: 1001},
		{UserID: 9, Timestamp: 2002},
	}
	if !reflect.DeepEqual(resp.Items, wantItems) {
		t.Fatalf("expected items %+v, got %+v", wantItems, resp.Items)
	}
}

func TestGetPresenceEmptyAndError(t *testing.T) {
	ctx := context.Background()
	repo := &fakePresenceRepo{getErr: errors.New("redis down")}
	svc := presenceservice.New(presenceservice.Config{Prefix: "presence"}, repo)

	resp, err := svc.GetPresence(ctx, dto.GetPresenceRequest{})
	if err != nil {
		t.Fatalf("expected nil err on empty input, got %v", err)
	}
	if len(resp.Items) != 0 {
		t.Fatalf("expected 0 items, got %d", len(resp.Items))
	}

	if _, err := svc.GetPresence(ctx, dto.GetPresenceRequest{UserIDs: []uint{1}}); err == nil {
		t.Fatal("expected error when repo fails, got nil")
	}
}
