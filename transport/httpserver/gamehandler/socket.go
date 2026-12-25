package gamehandler

import (
	"context"
	"encoding/json"
	"time"

	"github.com/SoroushBeigi/knowledge-game/pkg/claims"
	"github.com/SoroushBeigi/knowledge-game/service/gameservice"
	"github.com/gorilla/websocket"
	"github.com/labstack/echo/v5"
)

func (h *Handler) Close() { close(h.done) }

// Notify each connection without blocking the scheduler on a slow client.
func (h *Handler) notify(id uint) {
	h.mu.RLock()
	defer h.mu.RUnlock()
	for updates := range h.subscribers[id] {
		select {
		case updates <- struct{}{}:
		default:
		}
	}
}

func (h *Handler) subscribe(id uint) (chan struct{}, func()) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.subscribers[id] == nil {
		h.subscribers[id] = make(map[chan struct{}]struct{})
	}
	updates := make(chan struct{}, 1)
	h.subscribers[id][updates] = struct{}{}
	return updates, func() {
		h.mu.Lock()
		defer h.mu.Unlock()
		delete(h.subscribers[id], updates)
		if len(h.subscribers[id]) == 0 {
			delete(h.subscribers, id)
		}
	}
}

type event map[string]any

func send(conn *websocket.Conn, e event) error {
	conn.SetWriteDeadline(time.Now().Add(5 * time.Second))
	return conn.WriteJSON(e)
}

func publish(conn *websocket.Conn, state gameservice.State, user uint, initial bool) error {
	if initial {
		var opponents []uint
		for id := range state.Scores {
			if id != user {
				opponents = append(opponents, id)
			}
		}
		if err := send(conn, event{"type": "match_found", "game_id": state.GameID, "category": state.Category, "opponents": opponents, "scores": state.Scores}); err != nil {
			return err
		}
	}
	if state.Previous != nil {
		round := state.Round
		if state.Question != nil {
			round--
		}
		if err := send(conn, event{"type": "round_ended", "round": round, "correct_choice": state.Previous.CorrectChoice, "scores": state.Scores}); err != nil {
			return err
		}
	}
	if state.Status == "finished" {
		return send(conn, event{"type": "game_finished", "winner_id": state.WinnerID, "final_scores": state.Scores})
	}
	if q := state.Question; q != nil {
		return send(conn, event{"type": "round_started", "round": state.Round, "question_id": q.ID, "question": q.Content, "possible_answers": q.Choices, "ends_at": state.EndsAt, "answered": state.Answered})
	}
	return nil
}

func readMessages(ctx context.Context, conn *websocket.Conn, messages chan<- []byte) {
	defer close(messages)
	conn.SetReadLimit(4096)
	for {
		_, data, err := conn.ReadMessage()
		if err != nil {
			return
		}
		select {
		case messages <- data:
		case <-ctx.Done():
			return
		}
	}
}

func (h *Handler) socket(c *echo.Context) error {
	id, err := gameID(c)
	if err != nil {
		return err
	}
	token := claims.GetClaimsFromEchoContext(c)
	user := token.UserID
	ctx, cancel := context.WithDeadline(c.Request().Context(), token.ExpiresAt.Time)
	defer cancel()
	// Subscribe before reading the snapshot so a simultaneous transition is queued.
	updates, unsubscribe := h.subscribe(id)
	defer unsubscribe()
	state, err := h.games.GetGameState(ctx, user, id)
	if err != nil {
		return respond(c, state, err)
	}
	upgrader := websocket.Upgrader{HandshakeTimeout: 5 * time.Second}
	conn, err := upgrader.Upgrade(c.Response(), c.Request(), nil)
	if err != nil {
		return nil
	}
	defer conn.Close()
	if publish(conn, state, user, true) != nil || state.Status == "finished" {
		return nil
	}
	messages := make(chan []byte)
	go readMessages(ctx, conn, messages)
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-h.done:
			return nil
		case <-updates:
			next, err := h.games.GetGameState(ctx, user, id)
			if err != nil {
				return nil
			}
			if next.Round == state.Round && next.Status == state.Status {
				continue
			}
			if publish(conn, next, user, false) != nil || next.Status == "finished" {
				return nil
			}
			state = next
		case data, ok := <-messages:
			if !ok {
				return nil
			}
			var msg struct {
				Type string `json:"type"`
				answer
			}
			err := invalidAnswer
			if json.Unmarshal(data, &msg) == nil && msg.Type == "submit_answer" && msg.GameID == id {
				err = h.submit(ctx, user, id, msg.answer)
			}
			if err != nil {
				code, message := failure(err)
				if send(conn, event{"type": "error", "code": code, "message": message}) != nil {
					return nil
				}
			}
		}
	}
}
