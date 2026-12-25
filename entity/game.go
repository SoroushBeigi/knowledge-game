package entity

import "time"

type Game struct {
	ID             uint
	Category       Category
	QuestionIDs    []uint
	PlayerIDs      []Player
	WinnerID       uint
	Status         string
	CurrentRound   int
	RoundStartedAt time.Time
	RoundEndsAt    time.Time
	FinishedAt     time.Time
}

type Player struct {
	ID      uint
	UserID  uint
	GameID  uint
	Score   uint
	Answers []PlayerAnswer
}

type PlayerAnswer struct {
	ID            uint
	PlayerID      uint
	QuestionID    uint
	Choice        PossibleAnswerChoice
	GameID        uint
	IsCorrect     bool
	PointsAwarded int
	AnsweredAt    time.Time
}
