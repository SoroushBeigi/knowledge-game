package gameservice

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/SoroushBeigi/knowledge-game/entity"
)

type gameFixture struct {
	Games
	game entity.Game
}

func (f *gameFixture) GetGameByID(context.Context, uint) (entity.Game, error) { return f.game, nil }

func (f *gameFixture) FinishGame(_ context.Context, _ uint, winner uint) error {
	f.game.Status = "finished"
	f.game.WinnerID = winner
	return nil
}

type questionFixture struct{ Questions }

func (questionFixture) GetByID(_ context.Context, id uint) (entity.Question, error) {
	return entity.Question{ID: id, CorrectChoice: 2}, nil
}

func TestFinalRoundReveal(t *testing.T) {
	ctx := context.Background()
	fixture := &gameFixture{game: entity.Game{
		ID: 1, CurrentRound: 1, QuestionIDs: []uint{42}, Status: "in_progress", RoundEndsAt: time.Now().Add(time.Minute),
		PlayerIDs: []entity.Player{
			{UserID: 7, Score: 100, Answers: []entity.PlayerAnswer{{QuestionID: 42, PointsAwarded: 100}}},
			{UserID: 8},
		},
	}}
	svc := New(fixture, questionFixture{})
	if err := svc.advance(ctx, 1); err != nil {
		t.Fatal(err)
	}
	state, err := svc.GetGameState(ctx, 8, 1)
	if err != nil {
		t.Fatal(err)
	}
	data, err := json.Marshal(state)
	if err != nil {
		t.Fatal(err)
	}
	if state.Question == nil || state.Scores[7] != 0 || strings.Contains(string(data), "correct_choice") {
		t.Fatalf("premature result: %s", data)
	}
	fixture.game.PlayerIDs[1].Answers = []entity.PlayerAnswer{{QuestionID: 42}}
	if err = svc.advance(ctx, 1); err != nil {
		t.Fatal(err)
	}
	state, err = svc.GetGameState(ctx, 8, 1)
	if err != nil {
		t.Fatal(err)
	}
	if state.Status != "finished" || state.WinnerID != 7 || state.Scores[7] != 100 || state.Previous == nil || state.Previous.CorrectChoice != 2 || state.Question != nil {
		t.Fatalf("unexpected result: %+v", state)
	}
}
