package mysqlquestion

import (
	"context"
	"errors"
	"github.com/SoroushBeigi/knowledge-game/entity"
)

func (d *db) Create(ctx context.Context, q entity.Question) (entity.Question, error) {
	tx, err := d.conn.DB().BeginTx(ctx, nil)
	if err != nil {
		return entity.Question{}, err
	}
	defer tx.Rollback()
	created, err := Create(ctx, tx, q)
	if err != nil {
		return entity.Question{}, err
	}
	if err = tx.Commit(); err != nil {
		return entity.Question{}, err
	}
	return created, nil
}

func (d *db) GetRandomByCategory(ctx context.Context, cat entity.Category, limit int) ([]entity.Question, error) {
	if !cat.IsValid() || limit < 1 {
		return nil, errors.New("invalid category or limit")
	}
	rows, err := d.conn.DB().QueryContext(ctx, `
 SELECT q.id,q.content,q.difficulty,q.correct_choice,a.id,a.choice,a.content
 FROM (SELECT id,content,difficulty,correct_choice,RAND() AS position_key
       FROM questions WHERE category=? ORDER BY position_key LIMIT ?) q
 JOIN possible_answers a ON a.question_id=q.id
 ORDER BY q.position_key,q.id,a.choice`, cat, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var questions []entity.Question
	for rows.Next() {
		q := entity.Question{Category: cat}
		var a entity.PossibleAnswer
		if err = rows.Scan(&q.ID, &q.Content, &q.Difficulty, &q.CorrectChoice, &a.ID, &a.Choice, &a.Content); err != nil {
			return nil, err
		}
		if len(questions) == 0 || questions[len(questions)-1].ID != q.ID {
			questions = append(questions, q)
		}
		last := &questions[len(questions)-1]
		last.PossibleAnswers = append(last.PossibleAnswers, a)
	}
	return questions, rows.Err()
}
