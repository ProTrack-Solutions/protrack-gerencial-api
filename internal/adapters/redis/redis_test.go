package redis_connection

import (
	"strings"
	"testing"

	"github.com/ProTrack-Solutions/protrack-api/internal/config"
)

func TestRedisOptions_URLTemPrioridade(t *testing.T) {
	opts, err := redisOptions(&config.Config{
		RedisURL:      "rediss://user:p%40ss@redis.example.com:6380/2",
		RedisHost:     "localhost",
		RedisPort:     "6379",
		RedisPassword: "outra",
	})
	if err != nil {
		t.Fatal(err)
	}
	if opts.Addr != "redis.example.com:6380" || opts.Username != "user" || opts.Password != "p@ss" || opts.DB != 2 {
		t.Errorf("opções inesperadas: addr=%s user=%s db=%d", opts.Addr, opts.Username, opts.DB)
	}
	if opts.TLSConfig == nil {
		t.Error("rediss:// deveria habilitar TLS")
	}
}

func TestRedisOptions_FallbackHostPorta(t *testing.T) {
	opts, err := redisOptions(&config.Config{RedisHost: "localhost", RedisPort: "6379", RedisPassword: "senha"})
	if err != nil {
		t.Fatal(err)
	}
	if opts.Addr != "localhost:6379" || opts.Password != "senha" {
		t.Errorf("opções inesperadas: addr=%s", opts.Addr)
	}
}

func TestRedisOptions_ErroNaoVazaSenha(t *testing.T) {
	_, err := redisOptions(&config.Config{RedisURL: "redis://user:segredo#1@host:6379"})
	if err == nil {
		t.Fatal("esperava erro para URL inválida")
	}
	if strings.Contains(err.Error(), "segredo") {
		t.Error("o erro expõe a senha")
	}
}
