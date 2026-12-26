// Package killswitch turns features and routes off on every replica through
// Redis, without a deploy.
//
// All switches live in one Redis hash: a field that is present is switched
// off, and its value is an optional reason for operators. Each process polls
// the hash into memory with [Switches.Run]. Requests only read that memory and
// never wait for Redis.
//
// When Redis fails, the last known state stays in effect. Before the first
// successful load nothing is switched off; call [Switches.Load] at startup to
// find out if that load failed.
package killswitch
