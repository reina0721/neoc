// Package rediscoordination 演示独立工程只选择 Redis 执行权能力。
package rediscoordination

import (
	"github.com/redis/go-redis/v9"
	"github.com/rin721/go-scaffold-template/pkg/coordination"
	"github.com/rin721/go-scaffold-template/pkg/coordination/redislease"
)

func newContenders(client redis.UniversalClient) (coordination.Manager, coordination.Manager, error) {
	first, err := redislease.New(client)
	if err != nil {
		return nil, nil, err
	}
	second, err := redislease.New(client)
	if err != nil {
		return nil, nil, err
	}
	return first, second, nil
}
