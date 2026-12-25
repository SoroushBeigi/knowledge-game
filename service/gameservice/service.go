package gameservice

import (
	"context"
	"errors"
	"time"

	"github.com/SoroushBeigi/knowledge-game/entity"
	"github.com/SoroushBeigi/knowledge-game/repository/mysql/mysqlgame"
)

const (
	rounds        = 5
	duration      = 20 * time.Second
	correctPoints = 100
)

var (
	ErrNotPlayer       = errors.New("user is not a player in this game")
	ErrRoundClosed     = errors.New("question is not open for answers")
	ErrAlreadyAnswered = errors.New("player already answered this question")
)

type Games interface {
	CreateGameWithPlayersAndQuestions(context.Context, entity.Game, []uint, []uint) (entity.Game, error)
	GetGameByID(context.Context, uint) (entity.Game, error)
	GetActiveGameForUser(context.Context, uint) (entity.Game, error)
	SubmitAnswerAndAddScore(context.Context, entity.PlayerAnswer, int) error
	UpdateRoundState(context.Context, uint, string, int, time.Time, time.Time) error
	FinishGame(context.Context, uint, uint) error
	ExpiredGameIDs(context.Context) ([]uint, error)
}

type Questions interface {
	GetRandomByCategory(context.Context, entity.Category, int) ([]entity.Question, error)
	GetByID(context.Context, uint) (entity.Question, error)
}

type Service struct {
	games        Games
	questions    Questions
	onTransition func(uint)
}

func New(games Games, questions Questions) *Service {
	return &Service{games: games, questions: questions}
}

// OnTransition registers the game transport before the scheduler starts.
func (s *Service) OnTransition(f func(uint)) { s.onTransition = f }

func (s *Service) CreateGame(ctx context.Context, cat entity.Category, users []uint) (entity.Game, error) {
	if !cat.IsValid() || len(users) != 2 || users[0] == 0 || users[1] == 0 || users[0] == users[1] {
		return entity.Game{}, errors.New("expected a category and two distinct players")
	}
	questions, err := s.questions.GetRandomByCategory(ctx, cat, rounds)
	if err != nil {
		return entity.Game{}, err
	}
	if len(questions) != rounds {
		return entity.Game{}, errors.New("not enough questions in category")
	}
	ids := make([]uint, rounds)
	for i, q := range questions {
		if len(q.PossibleAnswers) != 4 {
			return entity.Game{}, errors.New("incomplete question")
		}
		ids[i] = q.ID
	}
	now := time.Now()
	g := entity.Game{Category: cat, Status: "in_progress", CurrentRound: 1, RoundStartedAt: now, RoundEndsAt: now.Add(duration)}
	// The repository checks for existing matches while holding both user locks.
	return s.games.CreateGameWithPlayersAndQuestions(ctx, g, users, ids)
}

func (s *Service) SubmitAnswer(ctx context.Context, userID, gameID, questionID uint, choice entity.PossibleAnswerChoice) error {
	if !choice.IsValid() {
		return errors.New("invalid choice")
	}
	g, err := s.games.GetGameByID(ctx, gameID)
	if err != nil {
		return err
	}
	player, err := participant(g, userID)
	if err != nil {
		return err
	}
	if g.Status != "in_progress" || g.CurrentRound < 1 || g.CurrentRound > len(g.QuestionIDs) || g.QuestionIDs[g.CurrentRound-1] != questionID || time.Now().After(g.RoundEndsAt) {
		return ErrRoundClosed
	}
	if answered(player, questionID) {
		return ErrAlreadyAnswered
	}
	a := entity.PlayerAnswer{GameID: gameID, PlayerID: player.ID, QuestionID: questionID, Choice: choice}
	// MySQL checks the choice and deadline while locking the round. Wrong answers earn zero.
	if err = s.games.SubmitAnswerAndAddScore(ctx, a, correctPoints); err != nil {
		return err
	}
	return s.advance(ctx, gameID)
}

func (s *Service) AdvanceExpired(ctx context.Context) error {
	ids, err := s.games.ExpiredGameIDs(ctx)
	if err != nil {
		return err
	}
	var failures []error
	for _, id := range ids {
		if err = s.advance(ctx, id); err != nil {
			failures = append(failures, err)
		}
	}
	return errors.Join(failures...)
}

func (s *Service) advance(ctx context.Context, id uint) error {
	g, err := s.games.GetGameByID(ctx, id)
	if err != nil || g.Status != "in_progress" {
		return err
	}
	if len(g.PlayerIDs) != 2 || g.CurrentRound < 1 || g.CurrentRound > len(g.QuestionIDs) {
		return ErrRoundClosed
	}
	now := time.Now()
	if now.Before(g.RoundEndsAt) {
		for _, p := range g.PlayerIDs {
			if !answered(p, g.QuestionIDs[g.CurrentRound-1]) {
				return nil
			}
		}
	}
	if g.CurrentRound == len(g.QuestionIDs) {
		first, second := g.PlayerIDs[0], g.PlayerIDs[1]
		var winner uint
		if first.Score > second.Score {
			winner = first.UserID
		} else if second.Score > first.Score {
			winner = second.UserID
		}
		err = s.games.FinishGame(ctx, id, winner)
	} else {
		err = s.games.UpdateRoundState(ctx, id, "in_progress", g.CurrentRound+1, now, now.Add(duration))
	}
	if err == nil && s.onTransition != nil {
		s.onTransition(id)
	}
	// A concurrent answer or timer may have already closed this round.
	if errors.Is(err, mysqlgame.ErrConflict) {
		return nil
	}
	return err
}
