package main

// What an install tells the hosted service once a week, where its owner turned that on (internal/weekly).

import (
	"github.com/barancezayirli/formward/internal/config"
	"github.com/barancezayirli/formward/internal/reach"
	"github.com/barancezayirli/formward/internal/store"
	"github.com/barancezayirli/formward/internal/underway"
	"github.com/barancezayirli/formward/internal/weekly"
)

// usageDataTo is where an install sends it. It is a variable only for the tests, and no setting.
var usageDataTo = weekly.Address

// sendsUsageData has an install look by the hour whether its usage data is to go. It is called by main alone, for an
// install. by is how the address is reached: main gives none.
func sendsUsageData(s *store.Store, cfg config.Config, work *underway.Work, by reach.Guard) {
	panic("todo")
}

// usageFeatures is what the settings of an install turn on, by its names in a report. The rest is in its data.
func usageFeatures(cfg config.Config) []weekly.Feature { panic("todo") }
