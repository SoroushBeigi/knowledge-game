package main

import (
	"context"

	"github.com/SoroushBeigi/knowledge-game/adapter/redis"
	"github.com/SoroushBeigi/knowledge-game/config"
)

func main() {
	cfg := config.Load("config.yml")
	redisAdapter := redis.New(cfg.Redis)

	topic := "matching.users_matched"
	payload := ""
	redisAdapter.Client().Publish(context.Background(), topic, payload)
}
