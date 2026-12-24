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

// Detect password guessing by counting only failed logins, per IP address.
func ExampleBurst_failedLogins() {
	now := time.Unix(0, 0)
	failures, err := anomaly.NewBurst(anomaly.BurstConfig{
		Window: 5 * time.Minute,
		Floor:  3, // a few typos are normal for anyone
		Now:    func() time.Time { return now },
	})
	if err != nil {
		panic(err)
	}

	failures.Add("198.51.100.7") // the first window only learns
	now = now.Add(5 * time.Minute)

	for attempt := 1; attempt <= 100; attempt++ {
		if failures.Add("203.0.113.9") > 8 {
			fmt.Println("challenge 203.0.113.9 after failed attempt", attempt)
			break
		}
	}
	// Output:
	// challenge 203.0.113.9 after failed attempt 17
}

// Detect a possible account takeover by treating the login country as the
// action.
func ExampleRarity_loginCountry() {
	logins, err := anomaly.NewRarity(anomaly.RarityConfig{})
	if err != nil {
		panic(err)
	}

	for range 200 {
		logins.Add("alice", "SG")
		logins.Add("bob", "BR")
	}

	fmt.Println("alice from SG:", logins.Add("alice", "SG") > 8)
	fmt.Println("alice from BR:", logins.Add("alice", "BR") > 8)
	// Output:
	// alice from SG: false
	// alice from BR: true
}

// Detect staff acting outside their job by using the role as the actor, so
// that new staff are judged by what their colleagues do.
func ExampleRarity_role() {
	audit, err := anomaly.NewRarity(anomaly.RarityConfig{})
	if err != nil {
		panic(err)
	}

	for range 5000 {
		audit.Add("support", "ticket.reply")
		audit.Add("finance", "invoice.export")
	}

	fmt.Println("support replies:", audit.Add("support", "ticket.reply") > 12)
	fmt.Println("support exports invoices:", audit.Add("support", "invoice.export") > 12)
	// Output:
	// support replies: false
	// support exports invoices: true
}
