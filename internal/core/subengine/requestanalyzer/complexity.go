package requestanalyzer

import "strings"

// Complexity is a separate advisory estimate of reasoning demand. It is not
// intent, probability of success, authorization, a tokenizer estimate or a
// model selection. Only user text accepted by the existing bounded lexer is used.
type ComplexityTier uint8

const (
	ComplexityUnknown ComplexityTier = iota
	ComplexitySimple
	ComplexityMedium
	ComplexityComplex
	ComplexityReasoning
)

const ComplexityVersion = 1

type ComplexityProfile struct {
	Version uint8          `json:"version"`
	Tier    ComplexityTier `json:"tier"`
	Score   int8           `json:"score"`
	// Independent bounded dimensions, no text or matched keywords in diagnostics.
	Length    int8 `json:"length"`
	Code      int8 `json:"code"`
	Reasoning int8 `json:"reasoning"`
	Technical int8 `json:"technical"`
	Simple    int8 `json:"simple"`
	MultiStep int8 `json:"multi_step"`
	Questions int8 `json:"questions"`
}

// The dimensions are inspired by LiteLLM's public Complexity Router. Our
// RU/EN vocabulary, integer weights and thresholds are independent, provisional
// and must be calibrated on our own corpus before active model routing.
func complexityProfile(t []string, text string) ComplexityProfile {
	p := ComplexityProfile{Version: ComplexityVersion}
	if len(t) == 0 {
		return p
	}
	// Word count, not estimated LLM tokens. Count each feature at most once.
	if len(t) <= 5 {
		p.Length = -1
	} else if len(t) >= 160 {
		p.Length = 2
	}
	features := func(groups ...[]string) int8 {
		var n int8
		for _, g := range groups {
			if phrase(t, g...) {
				n++
				if n == 3 {
					break
				}
			}
		}
		return n
	}
	p.Code = features([]string{"код"}, []string{"code"}, []string{"go"}, []string{"python"}, []string{"function"}, []string{"функция"}, []string{"компиляция"}, []string{"compile"}, []string{"сборка"}, []string{"build"}, []string{"тесты"}, []string{"tests"})
	p.Reasoning = features([]string{"проанализируй"}, []string{"analyze"}, []string{"докажи"}, []string{"prove"}, []string{"сравни"}, []string{"compare"}, []string{"обоснуй"}, []string{"justify"}, []string{"step", "by", "step"}, []string{"по", "шагам"})
	p.Technical = features([]string{"архитектура"}, []string{"архитектуру"}, []string{"architecture"}, []string{"протокол"}, []string{"protocol"}, []string{"конкурентность"}, []string{"concurrency"}, []string{"синхронизация"}, []string{"синхронизацию"}, []string{"synchronization"}, []string{"шифрование"}, []string{"encryption"}, []string{"рантайм"}, []string{"runtime"})
	if len(t) <= 12 && (oneOf(t, []string{"что", "такое"}, []string{"what", "is"}, []string{"define"}, []string{"определи"}) || exact(t, "привет", "hello", "hi", "спасибо", "thanks")) {
		p.Simple = -2
	}
	if (has(t, "сначала", "first") && has(t, "затем", "потом", "then")) || (has(t, "исправь", "fix", "напиши", "write") && has(t, "собери", "build", "скомпилируй", "compile", "протестируй", "test")) {
		p.MultiStep = 2
	}
	if strings.Count(text, "?") >= 3 {
		p.Questions = 1
	}
	p.Score = p.Length + p.Code + 2*p.Reasoning + p.Technical + p.Simple + p.MultiStep + p.Questions
	switch {
	case p.Score >= 9:
		p.Tier = ComplexityReasoning
	case p.Score >= 5:
		p.Tier = ComplexityComplex
	case p.Score >= 2:
		p.Tier = ComplexityMedium
	default:
		p.Tier = ComplexitySimple
	}
	return p
}
