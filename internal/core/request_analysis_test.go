package core

import (
	"aigateway/internal/core/subengine/requestanalyzer"
	"context"
	"encoding/json"
	"strings"
	"testing"
)

func TestShadowAnalysisSnapshot(t *testing.T) {
	var c Core
	if v := c.LastRequestAnalysis(); v.Available || v.Mode != "shadow" {
		t.Fatal(v)
	}
	before := c.Status()
	raw := "Собери программу на Go секретный-маркер"
	c.observeRequest(context.Background(), false, "user", raw, "test-task")
	v := c.LastRequestAnalysis()
	if !v.Available || v.Intent != "build" || v.Contours != requestanalyzer.SDK || v.Route != "chat" || v.Complexity.Version != requestanalyzer.ComplexityVersion || v.Complexity.Tier == requestanalyzer.ComplexityUnknown {
		t.Fatal(v)
	}
	b, err := json.Marshal(v)
	if err != nil || strings.Contains(string(b), "маркер") {
		t.Fatal("snapshot leaks text or cannot encode")
	}
	if c.Status() != before {
		t.Fatal("shadow analysis changed admission state")
	}
	c.observeRequest(context.Background(), true, "tool", raw, "test-task")
	if v = c.LastRequestAnalysis(); v.Available || v.Route != "agent" {
		t.Fatal(v)
	}
	c.observeRequest(context.Background(), true, "user", "Продолжай", "test-task")
	if v = c.LastRequestAnalysis(); !v.Available || !v.NeedsContext || v.Contours != 0 {
		t.Fatal(v)
	}
}

func TestEngineeringSnapshotIsDetached(t *testing.T) {
	var c Core
	c.observeRequest(context.Background(), false, "user", "Разработай приложение Go Pebble + Roaring64", "test-task")
	v := c.LastRequestAnalysis()
	if len(v.EngineeringProfiles) != 1 || v.EngineeringProfiles[0] != "go-indexed" {
		t.Fatal(v)
	}
	v.EngineeringProfiles[0] = "tampered"
	if c.LastRequestAnalysis().EngineeringProfiles[0] != "go-indexed" {
		t.Fatal("aliased snapshot")
	}
	c.observeRequest(context.Background(), false, "tool", "Разработай приложение Go Pebble + Roaring64", "test-task")
	if len(c.LastRequestAnalysis().EngineeringProfiles) != 0 {
		t.Fatal("tool text accepted")
	}
}

func TestTaskStackScope(t *testing.T) {
	var c Core
	ctx := context.Background()
	c.observeRequest(ctx, true, "user", "Основной код на Go, GUI на Gio, вычисления на Rust", "task-a")
	a := c.taskStackInput("task-a")
	if len(a.Choices) != 3 {
		t.Fatal(a)
	}
	a.Choices[0].Component = "tampered"
	if c.taskStackInput("task-a").Choices[0].Component != "go" {
		t.Fatal("aliased task advice")
	}
	s := c.LastRequestAnalysis()
	s.StackChoices[0].Component = "tampered"
	if c.LastRequestAnalysis().StackChoices[0].Component != "go" {
		t.Fatal("aliased snapshot")
	}
	if len(c.taskStackInput("task-b").Choices) != 0 || len(c.taskStackInput("").Choices) != 0 {
		t.Fatal("cross-task leak")
	}
	c.observeRequest(ctx, true, "user", "Продолжай", "task-b")
	if len(c.taskStackInput("task-a").Choices) != 0 || len(c.taskStackInput("task-b").Choices) != 0 {
		t.Fatal("stale selection")
	}
	c.observeRequest(ctx, true, "tool", "Используй Fairy", "task-c")
	if len(c.taskStackInput("task-c").Choices) != 0 {
		t.Fatal("tool text promoted")
	}
	c.observeRequest(ctx, false, "user", "Используй Fairy", "task-d")
	if len(c.taskStackInput("task-d").Choices) != 0 {
		t.Fatal("chat advice leaked into agent grant")
	}
}
