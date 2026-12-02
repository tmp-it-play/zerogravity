// Package router maps zgy work roles to agy models, efforts and fallback chains.
package router

import (
	"strings"
)

// ModelSpec is a base model ID plus an optional effort level.
type ModelSpec struct {
	Model  string
	Effort string
}

// ID is the agy model ID: "<model>-<effort>", or the base ID when there is no effort.
func (s ModelSpec) ID() string {
	if s.Effort == "" {
		return s.Model
	}
	return s.Model + "-" + s.Effort
}

func (s ModelSpec) String() string {
	if s.Effort == "" {
		return s.Model
	}
	return s.Model + " (" + s.Effort + ")"
}

type Role struct {
	Name     string
	Purpose  string
	Primary  ModelSpec
	Fallback []ModelSpec
	// Auto marks a role whose model is derived from another role (verifier).
	Auto bool
}

// Chain is the primary spec followed by its fallbacks.
func (r Role) Chain() []ModelSpec { return append([]ModelSpec{r.Primary}, r.Fallback...) }

// Matrix is the ordered role table.
type Matrix struct {
	roles []Role
}

func Default() Matrix {
	return Matrix{roles: []Role{
		{Name: "scout", Purpose: "fast exploration and summaries",
			Primary: ModelSpec{"gemini-4-carbon", "low"}, Fallback: []ModelSpec{{"gemini-4-hydrogen", "low"}}},
		{Name: "builder", Purpose: "code implementation",
			Primary: ModelSpec{"claude-opus-5-5", "medium"}, Fallback: []ModelSpec{{"claude-sonnet-5-5", "high"}}},
		{Name: "planner", Purpose: "design and planning",
			Primary: ModelSpec{"gemini-4-neon", "high"}, Fallback: []ModelSpec{{"claude-opus-5-5", "high"}}},
		{Name: "verifier", Purpose: "cross-model review of builder output", Auto: true},
	}}
}

// CrossCheck picks a verifier from the other model family than the builder so a
// review does not share the builder's blind spots.
func CrossCheck(builder ModelSpec) (ModelSpec, []ModelSpec) {
	if strings.HasPrefix(builder.Model, "claude-") {
		return ModelSpec{"gemini-4-neon", "high"}, []ModelSpec{{"gemini-4-hydrogen", "high"}}
	}
	return ModelSpec{"claude-opus-5-5", "medium"}, []ModelSpec{{"claude-sonnet-5-5", "high"}}
}

// FromConfig applies flat overrides onto the defaults:
//
//	role.<name>.model    = "gemini-4-carbon"
//	role.<name>.effort   = "low"          ("" for effortless models)
//	role.<name>.fallback = "gemini-4-hydrogen:low, claude-sonnet-5-5:high"
//
// Setting role.verifier.model pins the verifier; "auto" (default) keeps cross-model mapping.
func FromConfig(kv map[string]string) Matrix {
	m := Default()
	for i := range m.roles {
		r := &m.roles[i]
		prefix := "role." + r.Name + "."
		if v, ok := kv[prefix+"model"]; ok {
			if v == "auto" && r.Name == "verifier" {
				r.Auto = true
			} else if v != "" {
				r.Primary.Model = v
				r.Auto = false
			}
		}
		if v, ok := kv[prefix+"effort"]; ok {
			r.Primary.Effort = v
		}
		if v, ok := kv[prefix+"fallback"]; ok {
			r.Fallback = parseChain(v)
		}
	}
	return m
}

func parseChain(s string) []ModelSpec {
	var out []ModelSpec
	for _, part := range strings.Split(s, ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		model, effort, _ := strings.Cut(part, ":")
		out = append(out, ModelSpec{strings.TrimSpace(model), strings.TrimSpace(effort)})
	}
	return out
}

// Roles returns all roles with auto roles resolved.
func (m Matrix) Roles() []Role {
	out := make([]Role, 0, len(m.roles))
	for _, r := range m.roles {
		out = append(out, m.resolve(r))
	}
	return out
}

// Get returns a role by name with auto roles resolved.
func (m Matrix) Get(name string) (Role, bool) {
	for _, r := range m.roles {
		if r.Name == strings.ToLower(name) {
			return m.resolve(r), true
		}
	}
	return Role{}, false
}

func (m Matrix) resolve(r Role) Role {
	if !r.Auto {
		return r
	}
	for _, b := range m.roles {
		if b.Name == "builder" {
			r.Primary, r.Fallback = CrossCheck(b.Primary)
		}
	}
	return r
}

// Candidates filters a chain to model IDs the agent offers, keeping order. When
// available is nil the chain is returned unfiltered.
func Candidates(chain []ModelSpec, available func(id string) bool) []ModelSpec {
	if available == nil {
		return chain
	}
	var out []ModelSpec
	for _, s := range chain {
		if available(s.ID()) {
			out = append(out, s)
		}
	}
	return out
}
