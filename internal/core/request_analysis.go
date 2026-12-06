package core

import (
	"aigateway/internal/core/subengine/requestanalyzer"
	"aigateway/internal/devkit"
	"context"
)

// RequestAnalysisSnapshot contains no message text, identifiers, paths or secrets.
// A single bounded snapshot is kept in memory; no persistent history is added.
type RequestAnalysisSnapshot struct {
	Available           bool                              `json:"available"`
	Mode                string                            `json:"mode"`
	Route               string                            `json:"route,omitempty"`
	Intent              string                            `json:"intent,omitempty"`
	Contours            requestanalyzer.Contours          `json:"contours"`
	Certainty           requestanalyzer.Certainty         `json:"certainty"`
	Reason              requestanalyzer.Reason            `json:"reason"`
	NoBuild             bool                              `json:"no_build"`
	OfflineRequested    bool                              `json:"offline_requested"`
	NeedsContext        bool                              `json:"needs_context"`
	RuleVersion         uint8                             `json:"rule_version"`
	BuildScore          uint8                             `json:"build_score"`
	TestScore           uint8                             `json:"test_score"`
	GenerateScore       uint8                             `json:"generate_score"`
	FixScore            uint8                             `json:"fix_score"`
	Complexity          requestanalyzer.ComplexityProfile `json:"complexity"`
	StackChoices        []requestanalyzer.StackChoice     `json:"stack_choices,omitempty"`
	StackAmbiguous      bool                              `json:"stack_ambiguous,omitempty"`
	EngineeringProfiles []string                          `json:"engineering_profiles,omitempty"`
}
type requestAnalysisState struct {
	engine requestanalyzer.Analyzer
	last   RequestAnalysisSnapshot // protected by Core.mu
	taskID string                  // not exported; only for the currently admitted task
	stack  requestanalyzer.StackSelection
}

// observeRequest is called only for an admitted UI request. Inference callbacks
// bypass it. It cannot change destinations, grants, checkpoints or execution.
// No session binding is currently verified, so continuation remains unresolved.
func (c *Core) observeRequest(ctx context.Context, agent bool, role string, text string, taskID string) {
	v := RequestAnalysisSnapshot{Mode: "shadow", Route: "chat", RuleVersion: requestanalyzer.RuleVersion}
	if agent {
		v.Route = "agent"
	}
	var selection requestanalyzer.StackSelection
	if role == "user" {
		r := c.analysis.engine.Analyze(ctx, requestanalyzer.Input{Text: text})
		v.Available = true
		v.Intent = r.Intent.String()
		v.Contours = r.Contours
		v.Certainty = r.Certainty
		v.Reason = r.Reason
		v.NoBuild = r.NoBuild
		v.OfflineRequested = r.OfflineRequested
		v.NeedsContext = r.NeedsContext
		v.RuleVersion = r.RuleVersion
		v.BuildScore = r.BuildScore
		v.TestScore = r.TestScore
		v.GenerateScore = r.GenerateScore
		v.FixScore = r.FixScore
		v.Complexity = r.Complexity
		v.EngineeringProfiles = r.EngineeringProfiles.List()
		selection = c.analysis.engine.ParseStackSelection(ctx, text)
		v.StackChoices = selection.List()
		v.StackAmbiguous = selection.Ambiguous
	}
	c.mu.Lock()
	c.analysis.last = v
	c.analysis.taskID = taskID
	c.analysis.stack = selection
	c.mu.Unlock()
}

// LastRequestAnalysis is passive and does not grant any execution permission.
func (c *Core) LastRequestAnalysis() RequestAnalysisSnapshot {
	c.mu.Lock()
	defer c.mu.Unlock()
	v := c.analysis.last
	v.StackChoices = append([]requestanalyzer.StackChoice(nil), v.StackChoices...)
	v.EngineeringProfiles = append([]string(nil), v.EngineeringProfiles...)
	if v.Mode == "" {
		v.Mode = "shadow"
		v.RuleVersion = requestanalyzer.RuleVersion
	}
	return v
}

// Only the grant's admitted task can read its own hints. No global last-request
// fallback, raw conversation text, unverified session persistence or write path.
func (c *Core) taskStackInput(taskID string) devkit.TaskAdviceInput {
	c.mu.Lock()
	defer c.mu.Unlock()
	if taskID == "" || c.analysis.taskID != taskID || c.analysis.last.Route != "agent" || !c.analysis.last.Available {
		return devkit.TaskAdviceInput{}
	}
	s := c.analysis.stack
	out := devkit.TaskAdviceInput{Desktop: s.Desktop, Web: s.Web, Ambiguous: s.Ambiguous}
	if c.analysis.last.Intent == "generate" || c.analysis.last.Intent == "complex" {
		out.MentionProfiles = append([]string(nil), c.analysis.last.EngineeringProfiles...)
	}
	for _, v := range s.List() {
		out.Choices = append(out.Choices, devkit.TaskPreference{Role: v.Role, Component: v.Component, Replaces: v.Replaces})
	}
	return out
}
