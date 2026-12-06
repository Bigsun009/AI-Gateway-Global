// Extracted from OmniLoom OModel Builder 9.3.6 AI; see UPSTREAM.md.
package modelinspect

const (
	RoleMainModel            = "main-model"
	RoleDecisionModel        = "decision-model"
	RoleVisionProjector      = "vision-projector"
	RoleAudioProjector       = "audio-projector"
	RoleEmbeddingModel       = "embedding-model"
	RoleReranker             = "reranker"
	RoleDraftModel           = "draft-model"
	RoleEagle3Draft          = "eagle3-draft"
	RoleDFlashDraft          = "dflash-draft"
	RoleDSparkDraft          = "dspark-draft"
	RoleMTPHead              = "mtp-head"
	RoleDiffusionModel       = "diffusion-model"
	RoleTextEncoder          = "text-encoder"
	RoleVAE                  = "vae"
	RoleImageEncoder         = "image-encoder"
	RoleControlNet           = "controlnet"
	RolePipelineAdapter      = "pipeline-adapter"
	RoleConditioningPositive = "conditioning-positive"
	RoleConditioningNegative = "conditioning-negative"
	RoleUpscaler             = "upscaler"
	RoleAudioEncoder         = "audio-encoder"
	RoleNeMoVAD              = "nemo-vad"
	RoleNeMoDiarizer         = "nemo-diarizer"
	RoleNeMoPnC              = "nemo-pnc"
	RoleNeMoCodec            = "nemo-codec"
	RoleNeMoTokenizer        = "nemo-tokenizer"
	RoleNeMoSpeechEnc        = "nemo-speech-encoder"
	RoleNeMoS2S              = "nemo-s2s-component"
	RoleNeMoManifest         = "nemo-manifest"
)

func setRole(c *Component, role string, confidence int, source string) {
	if role == "" {
		return
	}
	if confidence < c.RoleConfidence {
		return
	}
	c.Role = role
	c.RoleConfidence = confidence
	c.RoleSource = source
}

func isMainModelRole(role string) bool {
	switch role {
	case RoleMainModel, RoleDecisionModel, "model", "asr-model", "tts-model":
		return true
	}
	return false
}

func isProjectorRole(role string) bool {
	switch role {
	case RoleVisionProjector, RoleAudioProjector, "mmproj":
		return true
	}
	return false
}

func isDraftRole(role string) bool {
	switch role {
	case RoleDraftModel, RoleEagle3Draft, RoleDFlashDraft, RoleDSparkDraft, RoleMTPHead, "draft-head":
		return true
	}
	return false
}

func isEmbeddingRole(role string) bool {
	return role == RoleEmbeddingModel || role == "embedding"
}

func isRerankerRole(role string) bool {
	return role == RoleReranker || role == "reranker"
}

func componentIncluded(c Component) bool {
	if !c.Selected {
		return false
	}
	return c.Role != "unknown" && c.Role != "ignored" && c.Role != "alternative"
}
