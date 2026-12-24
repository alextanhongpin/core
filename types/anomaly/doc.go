// Package anomaly detects unusual requests and actions in a stream using a
// fixed amount of memory, however many users or actions it sees.
//
// [Burst] scores a key that occurs far more often than it usually does.
// [Rarity] scores an action that is unusual for the actor performing it.
//
// Both keep approximate counts in count-min sketches and return a score for
// the caller to compare against a threshold.
package anomaly
