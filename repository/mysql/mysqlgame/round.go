package mysqlgame

import (
	"context"
	"database/sql"
	"errors"
	"github.com/go-sql-driver/mysql"
	"time"

	"github.com/SoroushBeigi/knowledge-game/entity"
)

func checkChange(result sql.Result, err error) error {
	if err != nil {
		return err
	}
	count, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if count != 1 {
		return ErrConflict
	}
	return nil
}

func (d *db) UpdateRoundState(ctx context.Context, gameID uint, status string, round int, startedAt, endsAt time.Time) error {
	if status != "in_progress" || round < 1 || endsAt.Unix() <= startedAt.Unix() {
		return ErrConflict
	}
	return checkChange(d.conn.DB().ExecContext(ctx, `UPDATE games SET status=?,current_round=?,
 round_started_at=FROM_UNIXTIME(?),round_ends_at=FROM_UNIXTIME(?)
 WHERE id=? AND status IN ('waiting','in_progress') AND current_round=?
 AND EXISTS(SELECT 1 FROM game_questions WHERE game_id=? AND round_number=?)`,
		status, round, startedAt.Unix(), endsAt.Unix(), gameID, round-1, gameID, round))
}

func (d *db) SubmitAnswerAndAddScore(ctx context.Context, a entity.PlayerAnswer, points int) error {
	if !a.Choice.IsValid() || points < 0 {
		return ErrConflict
	}
	tx, err := d.conn.DB().BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var gameID uint
	var correct entity.PossibleAnswerChoice
	err = tx.QueryRowContext(ctx, `SELECT g.id,q.correct_choice FROM games g
 JOIN players p ON p.game_id=g.id
 JOIN game_questions r ON r.game_id=g.id AND r.round_number=g.current_round
 JOIN questions q ON r.question_id=q.id
 WHERE p.id=? AND q.id=? AND g.status='in_progress'
 AND CURRENT_TIMESTAMP(6) BETWEEN g.round_started_at AND g.round_ends_at FOR UPDATE`, a.PlayerID, a.QuestionID).Scan(&gameID, &correct)
	if err == sql.ErrNoRows {
		return ErrConflict
	}
	if err != nil {
		return err
	}
	if a.GameID != 0 && a.GameID != gameID {
		return ErrConflict
	}
	if a.Choice != correct {
		points = 0
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO player_answers(game_id,player_id,question_id,choice,is_correct,points_awarded)
 VALUES(?,?,?,?,?,?)`, gameID, a.PlayerID, a.QuestionID, a.Choice, a.Choice == correct, points)
	if err != nil {
		var duplicate *mysql.MySQLError
		if errors.As(err, &duplicate) && duplicate.Number == 1062 {
			return ErrConflict
		}
		return err
	}
	if _, err = tx.ExecContext(ctx, "UPDATE players SET score=score+? WHERE id=?", points, a.PlayerID); err != nil {
		return err
	}
	return tx.Commit()
}

// winnerID is a user ID. Zero records a draw.
func (d *db) FinishGame(ctx context.Context, gameID, winnerID uint) error {
	return checkChange(d.conn.DB().ExecContext(ctx, `UPDATE games SET status='finished',
 winner_id=NULLIF(?,0),finished_at=CURRENT_TIMESTAMP WHERE id=? AND status='in_progress'
 AND (?=0 OR EXISTS(SELECT 1 FROM players WHERE game_id=? AND user_id=?))`, winnerID, gameID, winnerID, gameID, winnerID))
}

func (d *db) ExpiredGameIDs(ctx context.Context) ([]uint, error) {
	rows, err := d.conn.DB().QueryContext(ctx, `SELECT id FROM games
 WHERE status='in_progress' AND round_ends_at <= CURRENT_TIMESTAMP ORDER BY round_ends_at`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var ids []uint
	for rows.Next() {
		var id uint
		if err = rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}
