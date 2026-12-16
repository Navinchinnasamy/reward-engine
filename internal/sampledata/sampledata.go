// Package sampledata embeds the demo transaction files used by dry runs and
// the demo seed campaigns.
package sampledata

import (
	"embed"
	"fmt"
)

//go:embed data/*.csv
var files embed.FS

// Dataset describes one bundled CSV file.
type Dataset struct {
	Name        string `json:"name"`
	Title       string `json:"title"`
	Description string `json:"description"`
	Rows        int    `json:"rows"`
}

// Datasets lists the bundled files.
var Datasets = []Dataset{
	{Name: "mixed-500", Title: "Mixed traffic, 500 transactions", Description: "80 users, 1 to 15 December 2026: UPI, cards, bill pay, recharge, wallet loads and P2P with segment, tier and city.", Rows: 500},
	{Name: "nth-bill-pay-12", Title: "One user, 12 bill payments", Description: "Shows every-Nth and first-N rules: one bill payment a day for 12 days.", Rows: 12},
	{Name: "budget-stress-300", Title: "Budget stress, 300 large UPI payments", Description: "5 users paying every 2 minutes on 12 December, to show per-user daily caps and campaign budgets running out.", Rows: 300},
}

// CSV returns a bundled file by name.
func CSV(name string) ([]byte, error) {
	for _, d := range Datasets {
		if d.Name == name {
			return files.ReadFile("data/" + name + ".csv")
		}
	}
	return nil, fmt.Errorf("no sample dataset named %q", name)
}
