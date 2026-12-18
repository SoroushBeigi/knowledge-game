package matchingservice_test

import (
	"context"
	"errors"
	"reflect"
	"sync"
	"testing"
	"time"

	"github.com/SoroushBeigi/knowledge-game/dto"
	"github.com/SoroushBeigi/knowledge-game/entity"
	"github.com/SoroushBeigi/knowledge-game/pkg/timestamp"
	"github.com/SoroushBeigi/knowledge-game/service/matchingservice"
)

type fakeMatchingRepo struct {
	mu      sync.Mutex
	lists   map[entity.Category][]entity.WaitingMember
	removed map[entity.Category][][]uint
}

func (f *fakeMatchingRepo) AddToWaitingList(userID uint, cat entity.Category) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.lists == nil {
		f.lists = make(map[entity.Category][]entity.WaitingMember)
	}
	f.lists[cat] = append(f.lists[cat], entity.WaitingMember{
		UserID:    userID,
		Timestamp: timestamp.Now(),
		Category:  cat,
	})
	return nil
}

func (f *fakeMatchingRepo) GetWaitingListByCategory(_ context.Context, cat entity.Category) ([]entity.WaitingMember, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]entity.WaitingMember(nil), f.lists[cat]...), nil
}

func (f *fakeMatchingRepo) RemoveUsersFromWaitingList(_ context.Context, cat entity.Category, userIDs []uint) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.removed == nil {
		f.removed = make(map[entity.Category][][]uint)
	}
	f.removed[cat] = append(f.removed[cat], append([]uint(nil), userIDs...))
	return nil
}

type fakePresenceClient struct {
	resp dto.GetPresenceResponse
	err  error
}

func (f *fakePresenceClient) GetPresence(_ context.Context, _ dto.GetPresenceRequest) (dto.GetPresenceResponse, error) {
	return f.resp, f.err
}

type fakeGameCreator struct {
	mu      sync.Mutex
	created []entity.MatchedUsers
}

func (f *fakeGameCreator) CreateGame(_ context.Context, cat entity.Category, userIDs []uint) (entity.Game, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.created = append(f.created, entity.MatchedUsers{
		Category: cat,
		UserIDs:  append([]uint(nil), userIDs...),
	})
	return entity.Game{ID: 1, Category: cat}, nil
}

func TestMatchWaitedUsers_MatchesFreshAndRemovesStale(t *testing.T) {
	now := timestamp.Now()
	repo := &fakeMatchingRepo{
		lists: map[entity.Category][]entity.WaitingMember{
			entity.HistoryCat: {
				{UserID: 1, Timestamp: now, Category: entity.HistoryCat},
				{UserID: 2, Timestamp: timestamp.SecondBeforeNow(300), Category: entity.HistoryCat}, // expired queue
				{UserID: 3, Timestamp: now, Category: entity.HistoryCat},                          // offline presence
				{UserID: 4, Timestamp: now, Category: entity.HistoryCat},
			},
		},
	}

	pc := &fakePresenceClient{
		resp: dto.GetPresenceResponse{
			Items: []dto.GetPresenceItem{
				{UserID: 1, Timestamp: now},
				{UserID: 2, Timestamp: now},
				{UserID: 3, Timestamp: timestamp.SecondBeforeNow(120)}, // stale presence
				{UserID: 4, Timestamp: now},
			},
		},
	}

	gc := &fakeGameCreator{}
	svc := matchingservice.New(matchingservice.Config{WaitTimeout: 2 * time.Minute}, repo, pc)
	svc.SetGameCreator(gc)

	if _, err := svc.MatchWaitedUsers(context.Background(), dto.MatchWaitedUsersRequest{}); err != nil {
		t.Fatalf("MatchWaitedUsers: %v", err)
	}

	wantCreated := []entity.MatchedUsers{
		{Category: entity.HistoryCat, UserIDs: []uint{1, 4}},
	}
	if !reflect.DeepEqual(gc.created, wantCreated) {
		t.Fatalf("expected created games %+v, got %+v", wantCreated, gc.created)
	}

	wantRemoved := [][]uint{{2, 3}, {1, 4}}
	if !reflect.DeepEqual(repo.removed[entity.HistoryCat], wantRemoved) {
		t.Fatalf("expected removed batches %v, got %v", wantRemoved, repo.removed[entity.HistoryCat])
	}
}

func TestMatchWaitedUsers_PresenceErrorSkipsMatch(t *testing.T) {
	now := timestamp.Now()
	repo := &fakeMatchingRepo{
		lists: map[entity.Category][]entity.WaitingMember{
			entity.SportsCat: {
				{UserID: 10, Timestamp: now, Category: entity.SportsCat},
				{UserID: 11, Timestamp: now, Category: entity.SportsCat},
			},
		},
	}

	pc := &fakePresenceClient{err: errors.New("grpc unavailable")}
	gc := &fakeGameCreator{}
	svc := matchingservice.New(matchingservice.Config{WaitTimeout: 2 * time.Minute}, repo, pc)
	svc.SetGameCreator(gc)

	if _, err := svc.MatchWaitedUsers(context.Background(), dto.MatchWaitedUsersRequest{}); err != nil {
		t.Fatalf("MatchWaitedUsers: %v", err)
	}

	if len(gc.created) != 0 {
		t.Fatalf("expected 0 games created on presence error, got %d", len(gc.created))
	}
	if len(repo.removed[entity.SportsCat]) != 0 {
		t.Fatalf("expected 0 removals on presence error, got %v", repo.removed[entity.SportsCat])
	}
}
