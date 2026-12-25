package main

import (
	"bufio"
	"context"
	"crypto/sha256"
	"database/sql"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/SoroushBeigi/knowledge-game/entity"
	"github.com/SoroushBeigi/knowledge-game/repository/mysql/mysqlquestion"
	"github.com/go-sql-driver/mysql"
)

func main() {
	if err := start(); err != nil {
		log.Fatal(err)
	}
}

func start() error {
	target := 50
	if raw := os.Getenv("QUESTION_TARGET"); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n < 1 || n > 75 {
			return errors.New("QUESTION_TARGET must be 1 to 75")
		}
		target = n
	}
	raw := os.Getenv("GEMINI_MODELS")
	if raw == "" {
		raw = os.Getenv("GEMINI_MODEL")
	}
	g := gemini{client: &http.Client{Timeout: 3 * time.Minute}, models: strings.Split(raw, ","), key: os.Getenv("GEMINI_API_KEY")}
	valid := regexp.MustCompile("^(gemini|gemma)-[a-zA-Z0-9.-]+$")
	for i, name := range g.models {
		g.models[i] = strings.TrimSpace(name)
		if g.key == "" || !valid.MatchString(g.models[i]) {
			return errors.New("set GEMINI_API_KEY and GEMINI_MODELS (comma-separated model IDs)")
		}
	}
	cfg := mysql.NewConfig()
	cfg.Net = "tcp"
	cfg.Addr = os.Getenv("MYSQL_ADDR")
	cfg.User = os.Getenv("MYSQL_USER")
	cfg.Passwd = os.Getenv("MYSQL_PASSWORD")
	cfg.DBName = os.Getenv("MYSQL_DATABASE")
	connector, err := mysql.NewConnector(cfg)
	if err != nil {
		return err
	}
	db := sql.OpenDB(connector)
	defer db.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Minute)
	defer cancel()
	var review *bufio.Scanner
	if os.Getenv("QUESTION_AUTO_APPROVE") != "true" {
		review = bufio.NewScanner(os.Stdin)
	}
	return run(ctx, db, target, g, review)
}

func run(ctx context.Context, db *sql.DB, target int, g gemini, review *bufio.Scanner) error {
	conn, err := db.Conn(ctx)
	if err != nil {
		return err
	}
	defer conn.Close()
	var locked int
	if err = conn.QueryRowContext(ctx, "SELECT GET_LOCK('knowledge_game.questionworker',0)").Scan(&locked); err != nil {
		return err
	}
	if locked != 1 {
		return errors.New("another worker is running")
	}
	defer conn.ExecContext(context.Background(), "SELECT RELEASE_LOCK('knowledge_game.questionworker')")
	day := time.Now().UTC().Format(time.DateOnly)
	if _, err = conn.ExecContext(ctx, "INSERT IGNORE INTO question_generation_runs(run_date) VALUES(?)", day); err != nil {
		return err
	}
	var accepted, rejected int
	if err = conn.QueryRowContext(ctx, "SELECT COUNT(*) FROM question_generation_log WHERE run_date=?", day).Scan(&accepted); err != nil {
		return err
	}
	defer func() {
		log.Printf("date=%s accepted_today=%d rejected_this_run=%d missing=%d", day, accepted, rejected, max(0, target-accepted))
	}()
	if accepted >= target {
		return nil
	}
	counts := map[entity.Category]int{}
	seen := map[[32]byte]bool{}
	rows, err := conn.QueryContext(ctx, "SELECT category,content FROM questions")
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var cat entity.Category
		var content string
		if err = rows.Scan(&cat, &content); err != nil {
			return err
		}
		counts[cat]++
		seen[sha256.Sum256([]byte(normalize(content)))] = true
	}
	if err = rows.Err(); err != nil {
		return err
	}
	cats := entity.AllCats()
	next := 0
	for i, cat := range cats {
		if counts[cat] < counts[cats[next]] {
			next = i
		}
	}
	modelIndex := 0
	for accepted < target {
		res, err := conn.ExecContext(ctx, "UPDATE question_generation_runs SET requests=requests+1 WHERE run_date=? AND requests<15", day)
		if err != nil {
			return err
		}
		changed, err := res.RowsAffected()
		if err != nil {
			return err
		}
		if changed == 0 {
			return errors.New("daily request limit reached")
		}
		cat := cats[next]
		n := min(5, target-accepted)
		batch, err := g.generate(ctx, g.models[modelIndex], cat, n)
		if err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			if !errors.Is(err, transient) || modelIndex+1 == len(g.models) {
				return fmt.Errorf("%s: %w", g.models[modelIndex], err)
			}
			log.Printf("%s failed: %v. Trying %s", g.models[modelIndex], err, g.models[modelIndex+1])
			modelIndex++
			continue
		}
		modelIndex = 0
		next = (next + 1) % len(cats)
		for _, item := range batch[:min(len(batch), n)] {
			q, valid := item.question(cat)
			hash := sha256.Sum256([]byte(normalize(q.Content)))
			if !valid || seen[hash] {
				rejected++
				continue
			}
			if review != nil {
				fmt.Printf("%q %q (correct %d) Publish? [y/N] ", q.Content, item.Answers, q.CorrectChoice)
				if !review.Scan() {
					return errors.New("review requires interactive input")
				}
				if !strings.EqualFold(strings.TrimSpace(review.Text()), "y") {
					rejected++
					continue
				}
			}
			if err = save(ctx, conn, q, hash, day); err != nil {
				return err
			}
			accepted++
			seen[hash] = true
		}
	}
	return nil
}

func save(ctx context.Context, conn *sql.Conn, q entity.Question, hash [32]byte, day string) error {
	tx, err := conn.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	created, err := mysqlquestion.Create(ctx, tx, q)
	if err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, "INSERT INTO question_generation_log(prompt_hash,question_id,run_date) VALUES(?,?,?)", hash[:], created.ID, day); err != nil {
		return err
	}
	return tx.Commit()
}
