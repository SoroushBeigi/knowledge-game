package mysqlquestion

import (
	"context"
	"database/sql"
	"errors"
	"strings"

	"github.com/SoroushBeigi/knowledge-game/entity"
)

// Create inserts a question and its choices in the caller's transaction.
func Create(ctx context.Context, tx *sql.Tx, q entity.Question) (entity.Question, error) {
	if !q.Category.IsValid() || !q.Difficulty.IsValid() || !q.CorrectChoice.IsValid() || strings.TrimSpace(q.Content) == "" || len(q.PossibleAnswers) != 4 {
		return entity.Question{}, errors.New("invalid question")
	}
	for _, a := range q.PossibleAnswers {
		if !a.Choice.IsValid() || strings.TrimSpace(a.Content) == "" {
			return entity.Question{}, errors.New("invalid answer")
		}
	}
	result, err := tx.ExecContext(ctx, "INSERT INTO questions(category,difficulty,content,correct_choice) VALUES(?,?,?,?)", q.Category, q.Difficulty, q.Content, q.CorrectChoice)
	if err != nil {
		return entity.Question{}, err
	}
	id, err := result.LastInsertId()
	if err != nil {
		return entity.Question{}, err
	}
	q.ID = uint(id)
	q.PossibleAnswers = append([]entity.PossibleAnswer(nil), q.PossibleAnswers...)
	for i, a := range q.PossibleAnswers {
		result, err = tx.ExecContext(ctx, "INSERT INTO possible_answers(question_id,choice,content) VALUES(?,?,?)", id, a.Choice, a.Content)
		if err != nil {
			return entity.Question{}, err
		}
		answerID, err := result.LastInsertId()
		if err != nil {
			return entity.Question{}, err
		}
		q.PossibleAnswers[i].ID = uint(answerID)
	}
	return q, nil
}
