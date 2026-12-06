// Extracted from OmniLoom OModel Builder 9.3.6 AI; see UPSTREAM.md.
package modelinspect

import (
	"fmt"
	"strings"
)

// OmniLoom's decision-model integration is intentionally pinned to the
// llama.cpp capability baseline agreed for this Builder generation.  The
// .omodel container format is unchanged; this gate only decides whether a GGUF
// can be proven runnable by the target llama.cpp runtime.
const omniloomLlamaDecisionBaselinePR = 30383

type decisionCapability struct {
	Type       string
	Endpoint   string
	RequiredPR int
}

// This is the supported decision.type set at the accepted #30383 baseline.
// Do not infer support from a filename, architecture, classifier tensors or an
// embedding-style backbone.  Newer upstream decision types must be added only
// together with an explicit runtime-baseline update.
var decisionCapabilities = map[string]decisionCapability{
	"openjev": {Type: "openjev", Endpoint: "/v1/systemone", RequiredPR: 29818},
	"lev":     {Type: "lev", Endpoint: "/v1/systemone", RequiredPR: 29818},
	"kev":     {Type: "kev", Endpoint: "/v1/systemone", RequiredPR: 29818},
	"laya":    {Type: "laya", Endpoint: "/v1/systemone", RequiredPR: 29818},
	"clef":    {Type: "clef", Endpoint: "/v1/systemone", RequiredPR: 29831},
	"vllm-d3": {Type: "vllm-d3", Endpoint: "/v1/systemone", RequiredPR: 30383},
}

func ggufDecisionType(info *GGUFInfo) (string, bool) {
	if info == nil {
		return "", false
	}
	arch := strings.ToLower(strings.TrimSpace(info.Architecture))
	if arch == "" {
		return "", false
	}
	v, ok := ggufMetaExact(info, arch+".decision.type")
	if !ok {
		return "", false
	}
	v = strings.ToLower(strings.TrimSpace(v))
	if v == "" {
		return "", false
	}
	return v, true
}

func decisionCapabilityForType(decisionType string, runtimeBaselinePR int) (decisionCapability, error) {
	t := strings.ToLower(strings.TrimSpace(decisionType))
	cap, ok := decisionCapabilities[t]
	if !ok {
		return decisionCapability{}, fmt.Errorf("decision.type=%q не поддерживается целевым llama.cpp baseline OmniLoom", t)
	}
	if runtimeBaselinePR < cap.RequiredPR {
		return decisionCapability{}, fmt.Errorf("decision.type=%s требует llama.cpp, включающего PR #%d; целевой capability baseline #%d недостаточен", t, cap.RequiredPR, runtimeBaselinePR)
	}
	return cap, nil
}

func ggufHasSystemOneTemplate(info *GGUFInfo) bool {
	if info == nil {
		return false
	}
	v, ok := ggufMetaExact(info, "tokenizer.chat_template.systemone")
	return ok && strings.TrimSpace(v) != ""
}

func applyNativeDecisionSemantics(c *Component, findings *[]Finding) {
	if c == nil || c.GGUF == nil {
		return
	}
	decisionType, present := ggufDecisionType(c.GGUF)
	if !present {
		return
	}

	setRole(c, RoleDecisionModel, 100, "gguf:decision.type="+decisionType)
	c.Runtime = "llama.cpp"
	c.RuntimeOwner = "llama.cpp"
	c.DecisionType = decisionType
	c.DecisionEndpoint = "/v1/systemone"

	typ := strings.ToLower(strings.TrimSpace(c.GGUF.Type))
	if typ != "" && typ != "model" {
		*findings = append(*findings, Finding{Error, "DECISION_GENERAL_TYPE",
			fmt.Sprintf("Native decision GGUF должен быть моделью, но general.type=%q: %s", typ, c.Name)})
		return
	}

	cap, err := decisionCapabilityForType(decisionType, omniloomLlamaDecisionBaselinePR)
	if err != nil {
		*findings = append(*findings, Finding{Error, "DECISION_TYPE_UNSUPPORTED", err.Error() + ": " + c.Name})
		return
	}
	c.DecisionEndpoint = cap.Endpoint
	c.DecisionRequiredPR = cap.RequiredPR

	if !ggufHasSystemOneTemplate(c.GGUF) {
		*findings = append(*findings, Finding{Error, "DECISION_SYSTEMONE_TEMPLATE",
			"Native decision GGUF объявляет decision.type, но не содержит tokenizer.chat_template.systemone: " + c.Name})
		return
	}

	*findings = append(*findings, Finding{Info, "DECISION_NATIVE",
		fmt.Sprintf("Native decision model подтверждена: decision.type=%s, endpoint=%s, минимальный llama.cpp PR #%d.", cap.Type, cap.Endpoint, cap.RequiredPR)})
}

// Native decision semantics are used for classification and runtime compatibility only.
// A standalone GGUF is never wrapped into .omodel: packaging is reserved for
// multi-file logical models. The only supported single-file packaging exception
// is a proven self-contained PyTorch model, handled by standalonePyTorchPackable.
func standalonePackable(c Component) bool {
	return standalonePyTorchPackable(c)
}
