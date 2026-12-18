package matchingservice

import (
	"context"
	"log"
	"sync"
	"time"

	"github.com/SoroushBeigi/knowledge-game/dto"
	"github.com/SoroushBeigi/knowledge-game/entity"
	"github.com/SoroushBeigi/knowledge-game/pkg/richerror"
	"github.com/SoroushBeigi/knowledge-game/pkg/timestamp"
)

const presenceFreshnessSeconds = 30

type Config struct {
	WaitTimeout time.Duration `koanf:"waiting_timeout"`
}

// TODO: add context
type Repo interface {
	AddToWaitingList(userID uint, cat entity.Category) error
	GetWaitingListByCategory(ctx context.Context, cat entity.Category) ([]entity.WaitingMember, error)
	RemoveUsersFromWaitingList(ctx context.Context, cat entity.Category, userIDs []uint) error
}

type PresenceClient interface {
	GetPresence(ctx context.Context, req dto.GetPresenceRequest) (dto.GetPresenceResponse, error)
}

type GameCreator interface {
	CreateGame(ctx context.Context, cat entity.Category, userIDs []uint) (entity.Game, error)
}

type Service struct {
	config         Config
	repo           Repo
	presenceClient PresenceClient
	gameCreator    GameCreator
}

func New(conf Config, repo Repo, pc PresenceClient) *Service {
	return &Service{
		config:         conf,
		repo:           repo,
		presenceClient: pc,
	}
}

func (s *Service) SetGameCreator(gc GameCreator) {
	s.gameCreator = gc
}

func (s Service) AddToWaitingList(req dto.AddToWaitingListRequest) (dto.AddToWaitingListResponse, error) {
	const op = "matchingservice.addToWaitList"

	err := s.repo.AddToWaitingList(req.UserID, req.Category)

	if err != nil {
		return dto.AddToWaitingListResponse{}, richerror.New(op).WithErr(err).WithCode(richerror.UnexpectedCode)
	}

	return dto.AddToWaitingListResponse{Timeout: s.config.WaitTimeout}, nil

}

func (s Service) MatchWaitedUsers(ctx context.Context, _ dto.MatchWaitedUsersRequest) (dto.MatchWaitedUsersResponse, error) {

	var wg sync.WaitGroup
	for _, cat := range entity.AllCats() {
		wg.Add(1)
		go s.match(ctx, cat, &wg)
	}

	wg.Wait()

	return dto.MatchWaitedUsersResponse{}, nil
}

func (s Service) match(ctx context.Context, cat entity.Category, wg *sync.WaitGroup) {
	const op = "matchingservice.match"

	defer wg.Done()

	waitingMembers, err := s.repo.GetWaitingListByCategory(ctx, cat)
	if err != nil {
		log.Printf("%s: get waiting list error for cat %s: %v", op, cat, err)
		return
	}

	if len(waitingMembers) < 2 {
		return
	}

	userIDs := make([]uint, 0, len(waitingMembers))
	for _, wm := range waitingMembers {
		userIDs = append(userIDs, wm.UserID)
	}

	presList, err := s.presenceClient.GetPresence(ctx, dto.GetPresenceRequest{UserIDs: userIDs})
	if err != nil {
		log.Printf("%s: get presence error for cat %s: %v", op, cat, err)
		return
	}

	presMap := make(map[uint]int64, len(presList.Items))
	for _, item := range presList.Items {
		presMap[item.UserID] = item.Timestamp
	}

	minPresenceTS := timestamp.SecondBeforeNow(presenceFreshnessSeconds)
	var minQueueTS int64
	if s.config.WaitTimeout > 0 {
		minQueueTS = timestamp.Now() - s.config.WaitTimeout.Microseconds()
	}

	eligible := make([]entity.WaitingMember, 0, len(waitingMembers))
	staleUserIDs := make([]uint, 0)

	for _, wm := range waitingMembers {
		if minQueueTS > 0 && wm.Timestamp < minQueueTS {
			staleUserIDs = append(staleUserIDs, wm.UserID)
			continue
		}

		presTS, ok := presMap[wm.UserID]
		if !ok || presTS < minPresenceTS {
			staleUserIDs = append(staleUserIDs, wm.UserID)
			continue
		}

		eligible = append(eligible, wm)
	}

	if len(staleUserIDs) > 0 {
		if err := s.repo.RemoveUsersFromWaitingList(ctx, cat, staleUserIDs); err != nil {
			log.Printf("%s: remove stale users error for cat %s: %v", op, cat, err)
		}
	}

	for i := 0; i < len(eligible)-1; i += 2 {
		pair := []uint{eligible[i].UserID, eligible[i+1].UserID}
		if err := s.repo.RemoveUsersFromWaitingList(ctx, cat, pair); err != nil {
			log.Printf("%s: remove matched pair %v error for cat %s: %v", op, pair, cat, err)
			continue
		}

		if s.gameCreator != nil {
			if _, err := s.gameCreator.CreateGame(ctx, cat, pair); err != nil {
				log.Printf("%s: create game error for cat %s pair %v: %v", op, cat, pair, err)
			}
		} else {
			log.Printf("%s: matched users for cat %s: %v", op, cat, pair)
		}
	}
}
