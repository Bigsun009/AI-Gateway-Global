// Package requestanalyzer classifies user intent without executing operations.
// The result is advisory; it must never be treated as an authorization.
package requestanalyzer

import (
	"context"
	"strings"
	"unicode"
	"unicode/utf8"
)

const MaxInputBytes = 32 << 10
const MaxTokens = 4096
const RuleVersion = 3

type Intent uint8

const (
	Unknown Intent = iota
	Consult
	Generate
	Build
	Test
	Diagnose
	Continue
	Cancel
	Complex
)

func (i Intent) String() string {
	switch i {
	case Consult:
		return "consult"
	case Generate:
		return "generate"
	case Build:
		return "build"
	case Test:
		return "test"
	case Diagnose:
		return "diagnose"
	case Continue:
		return "continue"
	case Cancel:
		return "cancel"
	case Complex:
		return "complex"
	default:
		return "unknown"
	}
}

type Contours uint8

const (
	Model Contours = 1 << iota
	Agent
	SDK
)

type Reason uint8

const (
	Unclassified Reason = iota
	ExplicitPhrase
	WeightedEvidence
	Informational
	NegativeOrConditional
	Ambiguous
	MissingContext
	TooLarge
	InvalidInput
	Cancelled
	QuotedOrCode
	VerifiedContinuation
)

type Certainty uint8

const (
	Uncertain Certainty = iota
	Heuristic
	Explicit
)

type Continuation struct {
	// Must be populated only from a Core-validated task/session binding.
	Verified bool
	Next     Intent
	Contours Contours
}
type Input struct {
	Text         string
	Continuation Continuation
}
type Result struct {
	Intent    Intent
	Contours  Contours
	Certainty Certainty
	Reason    Reason
	// Advisory restrictions, never permission to execute.
	NoBuild          bool
	OfflineRequested bool
	// Scores are bounded rule weights, not probabilities.
	BuildScore, TestScore, GenerateScore, FixScore uint8
	NeedsContext                                   bool
	RuleVersion                                    uint8
	Complexity                                     ComplexityProfile
	EngineeringProfiles                            EngineeringHints // advisory candidates only, no execution authority
}

func base(reason Reason) Result { return Result{Reason: reason, RuleVersion: RuleVersion} }
func result(i Intent, c Contours, certainty Certainty, reason Reason) Result {
	r := base(reason)
	r.Intent = i
	r.Contours = c
	r.Certainty = certainty
	return r
}

// Analyzer has no mutable state, network, filesystem, or executor dependencies.
type Analyzer struct{}

// tokens returns bounded word tokens. Punctuation acts as a separator. We
// deliberately abstain on quoted/code-rich messages rather than misinterpret
// text examples or shell commands as user instructions.
func tokens(ctx context.Context, s string) ([]string, Reason) {
	if ctx.Err() != nil {
		return nil, Cancelled
	}
	if len(s) > MaxInputBytes {
		return nil, TooLarge
	}
	if !utf8.ValidString(s) {
		return nil, InvalidInput
	}
	if strings.ContainsAny(s, "`\"«»“”‘’'") {
		return nil, QuotedOrCode
	}
	ts := make([]string, 0, min(64, len(s)))
	var word strings.Builder
	flush := func() bool {
		if word.Len() == 0 {
			return true
		}
		if len(ts) >= MaxTokens {
			return false
		}
		ts = append(ts, word.String())
		word.Reset()
		return true
	}
	for n, r := range s {
		if n%256 < 4 && ctx.Err() != nil {
			return nil, Cancelled
		}
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			r = unicode.ToLower(r)
			if r == 'ё' {
				r = 'е'
			}
			word.WriteRune(r)
		} else if !flush() {
			return nil, TooLarge
		}
	}
	if !flush() {
		return nil, TooLarge
	}
	if ctx.Err() != nil {
		return nil, Cancelled
	}
	return ts, Unclassified
}
func has(t []string, words ...string) bool {
	for _, s := range t {
		for _, w := range words {
			if s == w {
				return true
			}
		}
	}
	return false
}
func phrase(t []string, p ...string) bool {
	if len(p) == 0 {
		return false
	}
	for i := 0; i+len(p) <= len(t); i++ {
		ok := true
		for j, w := range p {
			if t[i+j] != w {
				ok = false
				break
			}
		}
		if ok {
			return true
		}
	}
	return false
}
func oneOf(t []string, ps ...[]string) bool {
	for _, p := range ps {
		if phrase(t, p...) {
			return true
		}
	}
	return false
}
func exact(t []string, ps ...string) bool {
	joined := strings.Join(t, " ")
	for _, p := range ps {
		if joined == p {
			return true
		}
	}
	return false
}

// Analyze intentionally favors abstention over guessing. Confidence is an
// ordinal evidence class, NOT a calibrated probability. Rules are versioned.
func (Analyzer) Analyze(ctx context.Context, in Input) (out Result) {
	defer func() {
		if ctx.Err() != nil {
			out = base(Cancelled)
		}
	}()
	t, why := tokens(ctx, in.Text)
	if why != Unclassified {
		return base(why)
	}
	if len(t) == 0 {
		return base(InvalidInput)
	}
	profile := complexityProfile(t, in.Text)
	defer func() { out.Complexity = profile }()
	// Only exact, trailing offline constraints are peeled off. All other
	// negations/conditions remain conservative abstentions in this version.
	offline := false
	for _, suffix := range [][]string{{"без", "сети"}, {"без", "интернета"}, {"offline"}, {"without", "network"}, {"without", "internet"}} {
		if len(t) > len(suffix) && exact(t[len(t)-len(suffix):], strings.Join(suffix, " ")) {
			t = t[:len(t)-len(suffix)]
			offline = true
			break
		}
	}
	defer func() {
		out.OfflineRequested = offline
		if !out.NeedsContext && !out.NoBuild && out.Certainty != Uncertain && out.Intent != Cancel && out.Intent != Continue {
			out.EngineeringProfiles = engineeringProfiles(t, in.Text)
		}
	}()
	// Restrictions outrank action cues, including mixed or conditional requests.
	negative := has(t, "не", "нельзя", "запрещено", "без", "not", "never", "no", "dont", "without")
	conditional := has(t, "если", "после", "когда", "потом", "прежде", "if", "after", "before", "when", "unless", "later")
	if exact(t, "check if it compiles") && !negative {
		conditional = false
	}
	if negative || conditional {
		r := base(NegativeOrConditional)
		r.NoBuild = true
		return r
	}
	if exact(t, "продолжай", "продолжить", "continue", "continue please", "продолжай пожалуйста") {
		r := result(Continue, 0, Explicit, MissingContext)
		r.NeedsContext = true
		c := in.Continuation
		if c.Verified && c.Contours != 0 && c.Contours & ^(Model|Agent|SDK) == 0 {
			switch c.Next {
			case Consult, Generate, Build, Test, Diagnose, Complex:
				r.Contours = c.Contours
				r.NeedsContext = false
				r.Reason = VerifiedContinuation
			}
		}
		return r
	}
	if exact(t, "стоп", "отмена", "отмени", "остановись", "stop", "cancel", "cancel task", "отмени задачу") {
		return result(Cancel, 0, Explicit, ExplicitPhrase)
	}
	// Informational requests precede weighted action detection.
	if has(t, "расскажи", "объясни", "поясни", "инструкция", "explain", "describe", "tutorial") || oneOf(t, []string{"как", "собрать"}, []string{"как", "скомпилировать"}, []string{"как", "запустить"}, []string{"что", "такое"}, []string{"how", "to"}, []string{"what", "is"}, []string{"покажи", "команду"}, []string{"show", "command"}, []string{"show", "me", "the", "command"}) {
		return result(Consult, Model, Explicit, Informational)
	}
	// Historical/quoted descriptions are not requests for execution.
	if has(t, "раньше", "вчера", "ранее", "собирали", "собрал", "previously", "yesterday", "built", "compiled") {
		return base(Ambiguous)
	}
	if oneOf(t, []string{"почему", "программа"}, []string{"why", "does"}, []string{"why", "is"}) {
		return result(Diagnose, Model, Heuristic, WeightedEvidence)
	}
	// Keep narrowly recognized verification requests ahead of general questions.
	if oneOf(t, []string{"проверь", "собирается", "ли"}, []string{"проверь", "компилируется", "ли"}, []string{"check", "whether", "it", "compiles"}, []string{"check", "if", "it", "compiles"}) {
		return result(Build, SDK, Heuristic, WeightedEvidence)
	}
	if strings.Contains(in.Text, "?") || has(t, "можно", "можешь", "сможешь", "can", "could", "would", "should", "как", "что", "how", "what", "why") {
		return base(Ambiguous)
	}
	b := has(t, "собери", "скомпилируй", "build", "compile")
	test := has(t, "протестируй", "тестируй", "test") || oneOf(t, []string{"запусти", "тесты"}, []string{"выполни", "тесты"}, []string{"run", "tests"})
	gen := has(t, "напиши", "разработай", "write", "implement", "develop")
	fix := has(t, "исправь", "устрани", "fix", "repair")
	obj := has(t, "программу", "программа", "проект", "код", "exe", "бинарник", "приложение", "project", "program", "app", "application", "binary", "code", "it")
	// Require an explicit action at the start (or after a polite prefix).
	// A mentioned command in ordinary prose must not be interpreted as intent.
	i := 0
	for i < len(t) && i < 3 && has(t[i:i+1], "пожалуйста", "please", "теперь", "now") {
		i++
	}
	if i == len(t) || !has(t[i:i+1], "собери", "скомпилируй", "build", "compile", "протестируй", "тестируй", "test", "запусти", "выполни", "run", "напиши", "разработай", "write", "implement", "develop", "исправь", "устрани", "fix", "repair") {
		return base(Unclassified)
	}
	// Weights: action = 3, explicit object = 2, initial action = 1.
	// Recognized test nouns count as a test object. A score >=5 is
	// sufficient evidence only after the conservative gates above.
	score := func(action, object, initial bool) uint8 {
		var v uint8
		if action {
			v += 3
		}
		if object {
			v += 2
		}
		if initial {
			v++
		}
		return v
	}
	bs := score(b, obj, has(t[i:i+1], "собери", "скомпилируй", "build", "compile"))
	ts := score(test, obj || has(t, "тесты", "tests"), has(t[i:i+1], "протестируй", "тестируй", "test", "запусти", "выполни", "run"))
	gs := score(gen, obj, has(t[i:i+1], "напиши", "разработай", "write", "implement", "develop"))
	fs := score(fix, obj, has(t[i:i+1], "исправь", "устрани", "fix", "repair"))
	defer func() { out.BuildScore = bs; out.TestScore = ts; out.GenerateScore = gs; out.FixScore = fs }()
	b, test, gen, fix = bs >= 5, ts >= 5, gs >= 5, fs >= 5
	if (gen || fix) && (b || test) && obj {
		return result(Complex, Model|Agent|SDK, Heuristic, WeightedEvidence)
	}
	if b && obj && test {
		return result(Complex, SDK, Heuristic, WeightedEvidence)
	}
	if b && obj {
		return result(Build, SDK, Heuristic, WeightedEvidence)
	}
	if test && (obj || has(t, "тесты", "tests")) {
		return result(Test, SDK, Heuristic, WeightedEvidence)
	}
	if gen && obj {
		return result(Generate, Model, Heuristic, WeightedEvidence)
	}
	if fix && obj {
		return result(Diagnose, Model|Agent, Heuristic, WeightedEvidence)
	}
	return base(Unclassified)
}
