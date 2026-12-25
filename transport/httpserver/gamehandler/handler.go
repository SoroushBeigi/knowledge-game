package gamehandler

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"strconv"
	"sync"

	"github.com/SoroushBeigi/knowledge-game/entity"
	"github.com/SoroushBeigi/knowledge-game/pkg/claims"
	"github.com/SoroushBeigi/knowledge-game/repository/mysql/mysqlgame"
	"github.com/SoroushBeigi/knowledge-game/service/authnservice"
	"github.com/SoroushBeigi/knowledge-game/service/gameservice"
	"github.com/SoroushBeigi/knowledge-game/service/presenceservice"
	"github.com/SoroushBeigi/knowledge-game/transport/httpserver/middleware"
	"github.com/labstack/echo/v5"
)

type Handler struct {
	games          *gameservice.Service
	auth, presence echo.MiddlewareFunc
	mu             sync.RWMutex
	subscribers    map[uint]map[chan struct{}]struct{}
	done           chan struct{}
}

func New(games *gameservice.Service, auth authnservice.Service, cfg authnservice.Config, presence presenceservice.Service) *Handler {
	h := &Handler{
		games:       games,
		auth:        accessAuth(auth, cfg),
		presence:    middleware.UpsertPresence(presence),
		subscribers: make(map[uint]map[chan struct{}]struct{}),
		done:        make(chan struct{}),
	}
	games.OnTransition(h.notify)
	return h
}

func (h *Handler) SetRoutes(e *echo.Echo) {
	group := e.Group("/games", h.auth, h.presence)
	group.GET("/active", h.active)
	group.GET("/:id", h.state)
	group.POST("/:id/answers", h.answer)
	group.GET("/:id/ws", h.socket)
}

func gameID(c *echo.Context) (uint, error) {
	id, err := strconv.ParseUint(c.Param("id"), 10, 32)
	if err != nil || id == 0 {
		return 0, echo.NewHTTPError(400, "invalid game ID")
	}
	return uint(id), nil
}

var invalidAnswer = errors.New("invalid question ID or choice")

func failure(err error) (int, string) {
	switch {
	case errors.Is(err, sql.ErrNoRows):
		return http.StatusNotFound, "game not found"
	case errors.Is(err, gameservice.ErrNotPlayer):
		return http.StatusForbidden, err.Error()
	case errors.Is(err, invalidAnswer):
		return http.StatusBadRequest, err.Error()
	case errors.Is(err, gameservice.ErrAlreadyAnswered), errors.Is(err, gameservice.ErrRoundClosed), errors.Is(err, mysqlgame.ErrConflict):
		return http.StatusConflict, err.Error()
	default:
		return http.StatusInternalServerError, "game operation failed"
	}
}

func respond(c *echo.Context, state gameservice.State, err error) error {
	if err != nil {
		code, msg := failure(err)
		return echo.NewHTTPError(code, msg)
	}
	return c.JSON(http.StatusOK, state)
}

func (h *Handler) active(c *echo.Context) error {
	state, err := h.games.GetActiveGame(c.Request().Context(), claims.GetClaimsFromEchoContext(c).UserID)
	return respond(c, state, err)
}

func (h *Handler) state(c *echo.Context) error {
	id, err := gameID(c)
	if err != nil {
		return err
	}
	state, err := h.games.GetGameState(c.Request().Context(), claims.GetClaimsFromEchoContext(c).UserID, id)
	return respond(c, state, err)
}

type answer struct {
	GameID     uint                        `json:"game_id"`
	QuestionID uint                        `json:"question_id"`
	Choice     entity.PossibleAnswerChoice `json:"choice"`
}

func (h *Handler) submit(ctx context.Context, user, id uint, a answer) error {
	if a.QuestionID == 0 || !a.Choice.IsValid() || a.GameID != 0 && a.GameID != id {
		return invalidAnswer
	}
	return h.games.SubmitAnswer(ctx, user, id, a.QuestionID, a.Choice)
}

func (h *Handler) answer(c *echo.Context) error {
	id, err := gameID(c)
	if err != nil {
		return err
	}
	var a answer
	if err = c.Bind(&a); err != nil {
		return echo.NewHTTPError(400, "invalid answer")
	}
	if err = h.submit(c.Request().Context(), claims.GetClaimsFromEchoContext(c).UserID, id, a); err != nil {
		code, msg := failure(err)
		return echo.NewHTTPError(code, msg)
	}
	return c.NoContent(http.StatusNoContent)
}

func accessAuth(auth authnservice.Service, cfg authnservice.Config) echo.MiddlewareFunc {
	verify := middleware.Auth(auth, cfg)
	return func(next echo.HandlerFunc) echo.HandlerFunc {
		return verify(func(c *echo.Context) error {
			token := claims.GetClaimsFromEchoContext(c)
			if token.Subject != cfg.AccessSubject || token.ExpiresAt == nil {
				return echo.NewHTTPError(401, "access token required")
			}
			return next(c)
		})
	}
}
