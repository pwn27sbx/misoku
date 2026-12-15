package main

import (
	"errors"
	"testing"
)

func TestViewDue(t *testing.T) {
	base := learnCheck{
		Choice:     workspaceChoice{Dir: "/notes", Source: fromNotesDir},
		ConfigPath: "/config/config.json",
		Terminal:   true,
	}
	for _, source := range []workspaceSource{fromNotesDir, fromCwd, fromEnv} {
		c := base
		c.Choice.Source = source
		if !viewDue(c) {
			t.Errorf("source %v: the view chooser should be offered", source)
		}
	}

	cases := []struct {
		name  string
		check func(*learnCheck)
	}{
		{"--dir", func(c *learnCheck) { c.Choice.Source = fromFlag }},
		{"a folder argument", func(c *learnCheck) { c.Choice.Source = fromArg }},
		{"a missing notes folder", func(c *learnCheck) { c.Choice.Source = notesDirMissing }},
		{"no terminal", func(c *learnCheck) { c.Terminal = false }},
		{"no config file", func(c *learnCheck) { c.ConfigPath = "" }},
		{"an unreadable config", func(c *learnCheck) { c.ConfigErr = errors.New("boom") }},
		{"already chosen", func(c *learnCheck) { c.Config.DefaultView = "mixed" }},
		{"a tutorial session", func(c *learnCheck) { c.TutorDir = "/config/tutor" }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c := base
			tc.check(&c)
			if viewDue(c) {
				t.Errorf("%s: the view chooser should not be offered", tc.name)
			}
		})
	}
}
