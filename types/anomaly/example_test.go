package anomaly_test

import (
	"fmt"
	"time"

	"github.com/alextanhongpin/core/types/anomaly"
)

func ExampleBurst() {
	now := time.Unix(0, 0)
	burst, err := anomaly.NewBurst(anomaly.BurstConfig{
		Window: time.Minute,
		Now:    func() time.Time { return now },
	})
	if err != nil {
		panic(err)
	}

	// Alice makes 20 requests a minute, then 100.
	for minute, requests := range []int{20, 20, 20, 100} {
		var score float64
		for range requests {
			score = burst.Add("alice")
		}
		fmt.Printf("minute %d: unusual=%t\n", minute, score > 8)
		now = now.Add(time.Minute)
	}
	// Output:
	// minute 0: unusual=false
	// minute 1: unusual=false
	// minute 2: unusual=false
	// minute 3: unusual=true
}

func ExampleRarity() {
	rarity, err := anomaly.NewRarity(anomaly.RarityConfig{})
	if err != nil {
		panic(err)
	}

	for range 1000 {
		rarity.Add("alice", "invoice.read")
		rarity.Add("bob", "user.delete")
	}

	fmt.Println("bob deletes:", rarity.Add("bob", "user.delete") > 10)
	fmt.Println("alice deletes:", rarity.Add("alice", "user.delete") > 10)
	// Output:
	// bob deletes: false
	// alice deletes: true
}
