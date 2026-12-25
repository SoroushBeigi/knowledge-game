package mysqlquestion

import (
	"context"
	"database/sql"

	"github.com/SoroushBeigi/knowledge-game/entity"
)

// Create inserts a question and its choices in the caller's transaction.
func Create(ctx context.Context, tx *sql.Tx, q entity.Question) (entity.Question, error) {
	result, err := tx.ExecContext(ctx, "INSERT INTO questions(category,difficulty,content,correct_choice) VALUES(?,?,?,?)", q.Category, q.Difficulty, q.Content, q.CorrectChoice)
	if err != nil {
		return entity.Question{}, err
	}
	id, err := result.LastInsertId()
	if err != nil {
		return entity.Question{}, err
	}
	q.ID = uint(id)
	for _, a := range q.PossibleAnswers {
		if _, err = tx.ExecContext(ctx, "INSERT INTO possible_answers(question_id,choice,content) VALUES(?,?,?)", id, a.Choice, a.Content); err != nil {
			return entity.Question{}, err
		}
	}
	return q, nil
}
