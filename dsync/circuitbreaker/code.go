package circuitbreaker

import (
	"context"
	_ "embed"
	"errors"
	"fmt"
	"reflect"
	"strings"

	redis "github.com/redis/go-redis/v9"
)

//go:embed code.lua
var code string

// LibraryName is the name of the Redis function library installed by Setup.
// It provides the functions cb_begin, cb_commit and cb_set_status.
const LibraryName = "circuitbreaker"

// Setup installs the breaker's Lua functions into Redis using
// FUNCTION LOAD REPLACE. It must succeed before Do or SetStatus is used.
// Redis 7.4 or newer is required (hash-field expiration); Setup returns an
// error if the server lacks the HPEXPIRE command.
//
// Setup is idempotent: calling it at every application start is safe and
// recommended, because it also upgrades the functions after a new release
// of this package. Function names and arguments are kept backward compatible,
// so instances running an older version keep working during a rolling deploy.
//
// For a *redis.ClusterClient the library is loaded on every master, and for a
// *redis.Ring on every shard.
func Setup(ctx context.Context, client redis.UniversalClient) error {
	if isNil(client) {
		return fmt.Errorf("circuitbreaker: nil client")
	}
	load := func(ctx context.Context, c *redis.Client) error { return install(ctx, c) }
	var err error
	switch c := client.(type) {
	case *redis.ClusterClient:
		err = c.ForEachMaster(ctx, load)
	case *redis.Ring:
		err = c.ForEachShard(ctx, load)
	default:
		err = install(ctx, client)
	}
	if err != nil {
		return fmt.Errorf("circuitbreaker: setup: %w", err)
	}
	return nil
}

func install(ctx context.Context, client redis.UniversalClient) error {
	// Without HPEXPIRE the functions load but fail on every commit, so the
	// breaker would never open. If the check itself fails (COMMAND may be
	// restricted), carry on: loading reports any connection problem.
	info, err := client.Do(ctx, "COMMAND", "INFO", "HPEXPIRE").Slice()
	if err == nil && (len(info) == 0 || info[0] == nil) {
		return errors.New("the server has no HPEXPIRE command, Redis 7.4 or newer is required")
	}
	return client.FunctionLoadReplace(ctx, code).Err()
}

// ErrNotSetup is returned (wrapped) by Do and SetStatus when the Lua
// functions are not loaded on the Redis server, for example because Setup was
// never run or the server lost its data. FLUSHALL keeps functions; FUNCTION
// FLUSH removes them. Detect it with errors.Is and call Setup.
var ErrNotSetup = errors.New("circuitbreaker: Redis function missing, call circuitbreaker.Setup first")

// wrapErr adds ErrNotSetup to the error Redis returns when Setup was not run.
func wrapErr(err error) error {
	if err != nil && strings.Contains(err.Error(), "Function not found") {
		return fmt.Errorf("%w: %w", ErrNotSetup, err)
	}
	return err
}

func isNil(client redis.UniversalClient) bool {
	if client == nil {
		return true
	}
	v := reflect.ValueOf(client)
	return v.Kind() == reflect.Pointer && v.IsNil()
}
