package main

import (
	"sync"
	"testing"

	"github.com/mraj602/watchyard/internal/config"
)

// wy account mode and drain run at the same moment each keep their change.
func TestAccountModeConcurrent(t *testing.T) {
	f := newNextFixture(t)
	for range 10 {
		cmds := [][]string{{"claude", "off"}, {"claude-2", "protected"}}
		var wg sync.WaitGroup
		for _, args := range cmds {
			wg.Add(1)
			go func() {
				defer wg.Done()
				var r nextRun
				if err := accountMode(f.env(&r), args); err != nil {
					t.Error(err)
				}
			}()
		}
		wg.Wait()
		cf, err := config.Load(f.dirs.Config.Path)
		if err != nil {
			t.Fatal(err)
		}
		for _, args := range cmds {
			if v, _ := cf.Get("next.accounts." + args[0] + ".mode"); v != args[1] {
				t.Fatalf("%s mode = %v, want %s", args[0], v, args[1])
			}
			var r nextRun
			if err := accountMode(f.env(&r), []string{args[0], "none"}); err != nil {
				t.Fatal(err)
			}
		}
	}
}
