package redis_connection

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/ProTrack-Solutions/protrack-api/internal/config"
	"github.com/redis/go-redis/v9"
	"github.com/rs/zerolog/log"
)

type RedisClient struct {
	Client *redis.Client
}

func NewRedisConnection(cfg *config.Config) (*RedisClient, error) {
	opts, err := redisOptions(cfg)
	if err != nil {
		log.Error().Err(err).Msg("invalid Redis configuration")
		return nil, err
	}

	client := redis.NewClient(opts)

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	_, err = client.Ping(ctx).Result()
	if err != nil {
		log.Error().Err(err).Msg("failed to connect to Redis")
		return nil, err
	}

	log.Info().Msg("Connected to Redis successfully")

	return &RedisClient{
		Client: client,
	}, nil
}

// redisOptions usa REDIS_URL quando definida; senão, monta a conexão a partir
// de REDIS_HOST, REDIS_PORT e REDIS_PASSWORD.
func redisOptions(cfg *config.Config) (*redis.Options, error) {
	opts := &redis.Options{
		Addr:     fmt.Sprintf("%s:%s", cfg.RedisHost, cfg.RedisPort),
		Password: cfg.RedisPassword,
	}

	if cfg.RedisURL != "" {
		parsed, err := redis.ParseURL(cfg.RedisURL)
		if err != nil {
			// O erro original pode conter a URL com a senha, e este erro vai
			// para o log e para o Discord.
			return nil, errors.New("REDIS_URL inválida: use redis://usuario:senha@host:porta/db (ou rediss:// para TLS), com caracteres especiais da senha em URL-encoding")
		}
		opts = parsed
	}

	opts.DialTimeout = 5 * time.Second
	opts.ReadTimeout = 3 * time.Second
	opts.WriteTimeout = 3 * time.Second
	opts.PoolSize = 10
	opts.MinIdleConns = 5

	return opts, nil
}

func (r *RedisClient) Close() error {
	return r.Client.Close()
}

func (r *RedisClient) GetClient() *redis.Client {
	return r.Client
}

func (r *RedisClient) Health(ctx context.Context) error {
	_, err := r.Client.Ping(ctx).Result()
	return err
}
