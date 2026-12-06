// Extracted from OmniLoom OModel Builder 9.3.6 AI; see UPSTREAM.md.
package modelinspect

import (
	"context"
	"time"
)

type Severity int

const (
	Info Severity = iota
	Warning
	Error
)

type Finding struct {
	Severity Severity
	Code     string
	Message  string
}

type Component struct {
	Path                           string
	Rel                            string
	Name                           string
	Ext                            string
	Size                           int64
	Role                           string
	Quant                          string
	Variant                        string
	Format                         string
	Runtime                        string
	RuntimeOwner                   string
	Family                         string
	Group                          string
	RoleSource                     string
	RoleConfidence                 int
	Selected                       bool
	AlternativeGroup               string
	SelectionReason                string
	IntegratedMTP                  bool
	SpeculativeType                string
	SpeculativeVocabPolicy         string
	SpeculativeTargetBinding       string
	SpeculativeBindingSource       string
	SpeculativeTargetTopology      string
	SpeculativeTargetLayers        []int64
	SpeculativeTargetBlocks        int
	SpeculativeTargetContract      string
	SpeculativeTargetHidden        uint64
	SpeculativeDraftHidden         uint64
	SpeculativeFusionInput         uint64
	SpeculativeD2TRows             uint64
	SpeculativeProtocolContract    string
	SpeculativeProtocolVariant     string
	SpeculativeBlockSize           uint64
	SpeculativeBlockSizeSource     string
	SpeculativeConvKernel          uint64
	SpeculativeConvGroup           uint64
	SpeculativeSelectorRank        uint64
	SpeculativeSelectorTopK        uint64
	SpeculativeConfidence          string
	SpeculativeProtocolTopology    string
	SpeculativeHCCount             uint64
	SpeculativeSlidingWindow       uint64
	SpeculativeOutputGroups        uint64
	SpeculativeOutputLoraRank      uint64
	SpeculativeTargetIdentity      string
	SpeculativeTokenizerBinding    string
	SpeculativeVocabTypeBinding    string
	SpeculativeSpecialTokenBinding string
	SpeculativeTargetVocabType     string
	SpeculativeTargetAddBOS        bool
	SpeculativeTargetBOSID         int64
	SpeculativeTargetAddEOS        bool
	SpeculativeTargetEOSID         int64
	SpeculativeTargetFingerprint   string
	SpeculativeTargetVocab         uint64
	SpeculativeD2TMapping          string
	SpeculativeD2TMinTargetID      int64
	SpeculativeD2TMaxTargetID      int64
	GGUF                           *GGUFInfo
	ONNX                           *ONNXInfo
	Torch                          *TorchInfo
	Safetensors                    *SafetensorsInfo
	AudioCPP                       *AudioCppInfo
	PipelineFamily                 string
	PipelineComponent              string
	PipelineSlot                   string
	DecisionType                   string
	DecisionEndpoint               string
	DecisionRequiredPR             int
	TextSample                     string
}

type AdvisorCheck struct {
	Name   string
	Status string
	Detail string
}

type AdvisorReport struct {
	Used               bool
	Attempted          bool
	Completed          bool
	Available          bool
	ResponseComplete   bool
	VerdictExplicit    bool
	ProtocolEnd        bool
	Attempts           int
	Retried            bool
	Transport          string
	ContextSize        int
	Status             string
	Reason             string
	Model              string
	Runtime            string
	Verdict            string
	Family             string
	Confidence         int // legacy/free-form only; atomic Advisor does not synthesize a probability
	CoverageKnown      int
	CoverageTotal      int
	CoverageUnknown    int
	ConflictCount      int
	Checks             []AdvisorCheck
	MissingChecks      []string
	Missing            []string
	Mismatch           []string
	Notes              []string
	RawFinal           string
	Unavailable        string
	Unresolved         bool
	Disagreement       bool
	Duration           time.Duration
	RejectedCandidates []string
}

type Analysis struct {
	Source                     string
	TargetProfile              string
	Family                     string
	Kind                       string
	Runtime                    string
	SuggestedName              string
	PipelineRecipe             string
	PipelineCompatibility      string
	PipelineCapabilityContract string
	PipelineExecutorContract   string
	Components                 []Component
	Findings                   []Finding
	Valid                      bool
	Confidence                 int
	Advisor                    AdvisorReport
	NeedsResolution            bool
	StructuralStatus           string
	RuntimeCandidate           string
	RuntimeQualification       string
	TrustedProvenance          string
}

type Health struct {
	Started        time.Time
	Phase          string
	Operation      string
	Source         string
	Output         string
	Package        string
	Runtime        string
	Current        string
	Temp           string
	LastCheckpoint string
	ProgressDone   int64
	ProgressTotal  int64
	GoVersion      string
	OSArch         string
	AdvisorState   string
}

type App struct {
	ctx        context.Context
	onProgress func(InspectionProgress)
	Health     Health
	Progress   *Progress
}
