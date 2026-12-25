package gameservice

import (
	"context"
	"errors"
	"time"

	"github.com/SoroushBeigi/knowledge-game/entity"
)

type State struct {
	GameID           uint            `json:"game_id"`
	Category         entity.Category `json:"category"`
	Status           string          `json:"status"`
	Round            int             `json:"round"`
	EndsAt           time.Time       `json:"ends_at"`
	RemainingSeconds int             `json:"remaining_seconds"`
	Question         *Question       `json:"question,omitempty"`
	Scores           map[uint]uint   `json:"scores"`
	Answered         bool            `json:"answered"`
	Previous         *Result         `json:"previous,omitempty"`
	WinnerID         uint            `json:"winner_id"`
}

type Question struct {
	ID      uint                                   `json:"id"`
	Content string                                 `json:"content"`
	Choices map[entity.PossibleAnswerChoice]string `json:"choices"`
}

type Result struct {
	QuestionID    uint                        `json:"question_id"`
	CorrectChoice entity.PossibleAnswerChoice `json:"correct_choice"`
}

func participant(g entity.Game, userID uint) (entity.Player, error) {
	for _, p := range g.PlayerIDs {
		if p.UserID == userID {
			return p, nil
		}
	}
	return entity.Player{}, ErrNotPlayer
}

func answered(p entity.Player, id uint) bool {
	for _, answer := range p.Answers {
		if answer.QuestionID == id {
			return true
		}
	}
	return false
}

func (s *Service) GetActiveGame(ctx context.Context, userID uint) (State, error) {
	g, err := s.games.GetActiveGameForUser(ctx, userID)
	if err != nil {
		return State{}, err
	}
	return s.state(ctx, userID, g)
}

func (s *Service) GetGameState(ctx context.Context, userID, gameID uint) (State, error) {
	g, err := s.games.GetGameByID(ctx, gameID)
	if err != nil {
		return State{}, err
	}
	return s.state(ctx, userID, g)
}

func (s *Service) state(ctx context.Context, userID uint, g entity.Game) (State, error) {
	player, err := participant(g, userID)
	if err != nil {
		return State{}, err
	}
	if g.CurrentRound < 0 || g.CurrentRound > len(g.QuestionIDs) {
		return State{}, errors.New("invalid stored round")
	}
	state := State{GameID: g.ID, Status: g.Status, Category: g.Category, Round: g.CurrentRound, WinnerID: g.WinnerID, Scores: make(map[uint]uint)}
	completed := g.CurrentRound
	if g.Status == "in_progress" {
		if g.CurrentRound == 0 {
			return State{}, ErrRoundClosed
		}
		completed--
		id := g.QuestionIDs[completed]
		q, err := s.questions.GetByID(ctx, id)
		if err != nil {
			return State{}, err
		}
		state.Question = &Question{ID: id, Content: q.Content, Choices: make(map[entity.PossibleAnswerChoice]string)}
		for _, a := range q.PossibleAnswers {
			state.Question.Choices[a.Choice] = a.Content
		}
		state.Answered = answered(player, id)
		state.EndsAt = g.RoundEndsAt
		state.RemainingSeconds = max(0, int(g.RoundEndsAt.Unix()-time.Now().Unix()))
	}
	for _, p := range g.PlayerIDs {
		// Show only settled scores so the first answer cannot give away the result.
		score := p.Score
		if state.Question != nil {
			for _, a := range p.Answers {
				if a.QuestionID == state.Question.ID {
					score -= uint(a.PointsAwarded)
				}
			}
		}
		state.Scores[p.UserID] = score
	}
	if completed > 0 {
		previous, err := s.questions.GetByID(ctx, g.QuestionIDs[completed-1])
		if err != nil {
			return State{}, err
		}
		state.Previous = &Result{QuestionID: previous.ID, CorrectChoice: previous.CorrectChoice}
	}
	return state, nil
}
