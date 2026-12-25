package mysqlgame

import (
	"context"
	"database/sql"
	"errors"
	"slices"
	"time"

	"github.com/SoroushBeigi/knowledge-game/entity"
)

var ErrConflict = errors.New("game state conflicts with requested operation")

func (d *db) CreateGameWithPlayersAndQuestions(ctx context.Context, game entity.Game, userIDs, questionIDs []uint) (entity.Game, error) {
	if !game.Category.IsValid() || len(userIDs) < 2 || len(questionIDs) == 0 {
		return entity.Game{}, errors.New("invalid game")
	}
	tx, err := d.conn.DB().BeginTx(ctx, nil)
	if err != nil {
		return entity.Game{}, err
	}
	defer tx.Rollback()
	// Lock in a stable order so overlapping matches cannot enroll the same user.
	ordered := slices.Clone(userIDs)
	slices.Sort(ordered)
	for _, id := range ordered {
		var locked uint
		if err = tx.QueryRowContext(ctx, "SELECT id FROM users WHERE id=? FOR UPDATE", id).Scan(&locked); err != nil {
			return entity.Game{}, err
		}
	}
	for _, id := range ordered {
		var active bool
		err = tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM players p JOIN games g ON g.id=p.game_id WHERE p.user_id=? AND g.status!='finished')`, id).Scan(&active)
		if err != nil {
			return entity.Game{}, err
		}
		if active {
			return entity.Game{}, ErrConflict
		}
	}
	result, err := tx.ExecContext(ctx, "INSERT INTO games(category) VALUES(?)", game.Category)
	if err != nil {
		return entity.Game{}, err
	}
	id, err := result.LastInsertId()
	if err != nil {
		return entity.Game{}, err
	}
	for _, user := range userIDs {
		if _, err = tx.ExecContext(ctx, "INSERT INTO players(game_id,user_id) VALUES(?,?)", id, user); err != nil {
			return entity.Game{}, err
		}
	}
	for i, q := range questionIDs {
		result, err = tx.ExecContext(ctx, `INSERT INTO game_questions(game_id,question_id,round_number)
 SELECT ?,id,? FROM questions WHERE id=? AND category=?`, id, i+1, q, game.Category)
		if err = checkChange(result, err); err != nil {
			return entity.Game{}, err
		}
	}
	// Publish the first round in the same transaction as its players and questions.
	if game.Status == "in_progress" {
		if game.RoundEndsAt.Unix() <= game.RoundStartedAt.Unix() {
			return entity.Game{}, ErrConflict
		}
		_, err = tx.ExecContext(ctx, `UPDATE games SET status='in_progress',current_round=1,
 round_started_at=FROM_UNIXTIME(?), round_ends_at=FROM_UNIXTIME(?) WHERE id=?`,
			game.RoundStartedAt.Unix(), game.RoundEndsAt.Unix(), id)
		if err != nil {
			return entity.Game{}, err
		}
	}
	return readGame(ctx, tx, uint(id))
}

func (d *db) GetGameByID(ctx context.Context, id uint) (entity.Game, error) {
	tx, err := d.conn.DB().BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return entity.Game{}, err
	}
	defer tx.Rollback()
	return readGame(ctx, tx, id)
}

func (d *db) GetActiveGameForUser(ctx context.Context, user uint) (entity.Game, error) {
	tx, err := d.conn.DB().BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return entity.Game{}, err
	}
	defer tx.Rollback()
	var id uint
	err = tx.QueryRowContext(ctx, `SELECT g.id FROM games g JOIN players p ON p.game_id=g.id
 WHERE p.user_id=? AND g.status!='finished' ORDER BY g.id DESC LIMIT 1`, user).Scan(&id)
	if err != nil {
		return entity.Game{}, err
	}
	return readGame(ctx, tx, id)
}

func timestamp(seconds sql.NullInt64) time.Time {
	if !seconds.Valid {
		return time.Time{}
	}
	return time.Unix(seconds.Int64, 0).UTC()
}

// readGame commits only after loading the full game from a single snapshot.
func readGame(ctx context.Context, tx *sql.Tx, id uint) (entity.Game, error) {
	var g entity.Game
	var start, end, finished sql.NullInt64
	err := tx.QueryRowContext(ctx, `SELECT id,category,status,current_round,UNIX_TIMESTAMP(round_started_at),
 UNIX_TIMESTAMP(round_ends_at),COALESCE(winner_id,0),UNIX_TIMESTAMP(finished_at) FROM games WHERE id=?`, id).Scan(&g.ID, &g.Category, &g.Status, &g.CurrentRound, &start, &end, &g.WinnerID, &finished)
	if err != nil {
		return entity.Game{}, err
	}
	g.RoundStartedAt, g.RoundEndsAt, g.FinishedAt = timestamp(start), timestamp(end), timestamp(finished)
	rows, err := tx.QueryContext(ctx, "SELECT question_id FROM game_questions WHERE game_id=? ORDER BY round_number", id)
	if err != nil {
		return entity.Game{}, err
	}
	defer rows.Close()
	for rows.Next() {
		var q uint
		if err = rows.Scan(&q); err != nil {
			return entity.Game{}, err
		}
		g.QuestionIDs = append(g.QuestionIDs, q)
	}
	if err = rows.Err(); err != nil {
		return entity.Game{}, err
	}
	rows, err = tx.QueryContext(ctx, `SELECT p.id,p.user_id,p.score,COALESCE(a.id,0),COALESCE(a.question_id,0),
 COALESCE(a.choice,0),COALESCE(a.is_correct,0),COALESCE(a.points_awarded,0),UNIX_TIMESTAMP(a.answered_at)
 FROM players p LEFT JOIN player_answers a ON a.player_id=p.id WHERE p.game_id=? ORDER BY p.id,a.id`, id)
	if err != nil {
		return entity.Game{}, err
	}
	defer rows.Close()
	for rows.Next() {
		p := entity.Player{GameID: id}
		a := entity.PlayerAnswer{GameID: id}
		var answered sql.NullInt64
		if err = rows.Scan(&p.ID, &p.UserID, &p.Score, &a.ID, &a.QuestionID, &a.Choice, &a.IsCorrect, &a.PointsAwarded, &answered); err != nil {
			return entity.Game{}, err
		}
		if len(g.PlayerIDs) == 0 || g.PlayerIDs[len(g.PlayerIDs)-1].ID != p.ID {
			g.PlayerIDs = append(g.PlayerIDs, p)
		}
		if a.ID != 0 {
			a.PlayerID = p.ID
			a.AnsweredAt = timestamp(answered)
			player := &g.PlayerIDs[len(g.PlayerIDs)-1]
			player.Answers = append(player.Answers, a)
		}
	}
	if err = rows.Err(); err != nil {
		return entity.Game{}, err
	}
	if err = tx.Commit(); err != nil {
		return entity.Game{}, err
	}
	return g, nil
}
