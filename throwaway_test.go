package main

import "testing"

func TestThrowawayAlwaysFails(t *testing.T) {
	t.Fatal("fails on purpose, to show that main's ruleset blocks the merge")
}
