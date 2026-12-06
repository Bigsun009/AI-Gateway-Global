package modelinspect

import "strings"

// Composition is a bounded summary of structural evidence. Package roles are
// declared by the manifest; they do not prove executable multimodal support.
type Composition struct {
	Roles         string `json:"roles,omitempty"`
	Components    int    `json:"components,omitempty"`
	Projector     bool   `json:"projector,omitempty"`
	Audio         bool   `json:"audio,omitempty"`
	ExternalMTP   bool   `json:"external_mtp,omitempty"`
	Vision        bool   `json:"vision,omitempty"`
	IntegratedMTP bool   `json:"integrated_mtp,omitempty"`
	Draft         bool   `json:"draft,omitempty"`
	Embedding     bool   `json:"embedding,omitempty"`
	Reranker      bool   `json:"reranker,omitempty"`
	Speculative   string `json:"speculative,omitempty"`
}

func (r LocalReport) Composition() Composition {
	c := Composition{IntegratedMTP: r.IntegratedMTP, Speculative: r.SpeculativeType}
	seen := map[string]bool{}
	add := func(role string) {
		switch role {
		case "mmproj":
			c.Projector = true
		case RoleVisionProjector:
			c.Projector = true
			c.Vision = true
		case RoleAudioProjector:
			c.Projector = true
			c.Audio = true
		case RoleMTPHead, "mtp":
			c.ExternalMTP = true
			c.Draft = true
		case RoleDraftModel, RoleEagle3Draft, RoleDSparkDraft, RoleDFlashDraft, "draft", "draft-head":
			c.Draft = true
		case RoleEmbeddingModel, "embedding":
			c.Embedding = true
		case RoleReranker:
			c.Reranker = true
		}
		if role != "" && !seen[role] && len(c.Roles)+len(role)+2 <= 512 {
			seen[role] = true
			if c.Roles != "" {
				c.Roles += ", "
			}
			c.Roles += role
		}
	}
	if r.Kind == InspectionPackage {
		c.Components = len(r.Payloads)
		for _, p := range r.Payloads {
			add(p.Role)
			add(p.IdentifiedRole)
			c.Vision = c.Vision || p.VisionEvidence
			c.Audio = c.Audio || p.AudioEvidence
			c.IntegratedMTP = c.IntegratedMTP || p.IntegratedMTP
			if c.Speculative == "" && p.SpeculativeType != "" {
				c.Speculative = p.SpeculativeType
			}
		}
	} else {
		c.Components = 1
		add(r.Role)
	}
	c.Draft = c.Draft || strings.HasPrefix(c.Speculative, "draft-")
	c.ExternalMTP = c.ExternalMTP || c.Speculative == "draft-mtp"
	return c
}

// A generic mmproj declaration alone does not distinguish vision from audio.
func projectorEvidence(g *GGUFInfo) (vision, audio bool) {
	if g == nil {
		return
	}
	for k, v := range g.Metadata {
		k = strings.ToLower(k)
		v = strings.ToLower(strings.TrimSpace(v))
		if v == "false" || v == "0" {
			continue
		}
		if strings.HasPrefix(k, "clip.vision.") || k == "clip.has_vision_encoder" {
			vision = true
		}
		if strings.HasPrefix(k, "clip.audio.") || k == "clip.has_audio_encoder" {
			audio = true
		}
	}
	for _, n := range g.TensorNames {
		n = strings.ToLower(n)
		if strings.HasPrefix(n, "v.") || strings.HasPrefix(n, "vision.") || strings.HasPrefix(n, "vision_model.") {
			vision = true
		}
		if strings.HasPrefix(n, "a.") || strings.HasPrefix(n, "audio.") || strings.HasPrefix(n, "audio_model.") {
			audio = true
		}
	}
	return
}
