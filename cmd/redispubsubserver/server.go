package main

import (
	"context"
	"log"

	"github.com/SoroushBeigi/knowledge-game/adapter/redis"
	"github.com/SoroushBeigi/knowledge-game/config"
)

func main() {
	cfg, err := config.Load("config.yml")
	if err != nil {
		log.Fatalf("configuration error: %v", err)
	}
	redisAdapter := redis.New(cfg.Redis)

	topic := "matching.users_matched"
	payload := ""
	redisAdapter.Client().Publish(context.Background(), topic, payload)
}
