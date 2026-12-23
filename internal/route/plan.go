// SPDX-License-Identifier: Apache-2.0

package route

import (
	"bytes"
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
)

// RegistryVersion is the only registry version this package reads.
const RegistryVersion = 1

// Plan is one subscription with included usage.
type Plan struct {
	// ID names the plan in readings and in a decision.
	ID string `json:"id"`
	// Provider is the vendor that bills the plan. It is a label only.
	Provider string `json:"provider"`
	// Model is the model a job runs on.
	Model string `json:"model"`
	// ReviewModel replaces Model for a review kind when set.
	ReviewModel string `json:"review_model,omitempty"`
	// Kinds lists the job kinds the plan takes. "*" means every kind, and
	// "review" also covers every "review-" kind.
	Kinds []string `json:"kinds"`
	// Prefers lists the kinds that land on this plan first while it fills.
	Prefers []string `json:"prefers,omitempty"`
	// Order breaks a tie between plans at the same pace: lower goes first.
	Order int `json:"order"`
	// Headroom is the percentage points kept free in every window.
	Headroom float64 `json:"headroom"`
}

// Registry is the parsed plan file.
type Registry struct {
	Version int `json:"version"`
	// FlexibleKinds are the job kinds a plan burning ahead of pace may hold
	// back. Every other kind only sorts such a plan last.
	FlexibleKinds []string `json:"flexible_kinds,omitempty"`
	Plans         []Plan   `json:"plans"`
}

var idForm = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]*$`)

// ParseRegistry reads a plan registry. It refuses an unknown field, an
// unknown version and a plan it could not route on.
func ParseRegistry(data []byte) (Registry, error) {
	var reg Registry
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&reg); err != nil {
		return Registry{}, fmt.Errorf("registry: %w", err)
	}
	if dec.More() {
		return Registry{}, fmt.Errorf("registry: text after the closing brace")
	}
	if reg.Version != RegistryVersion {
		return Registry{}, fmt.Errorf("registry: version %d is not supported, want %d", reg.Version, RegistryVersion)
	}
	if len(reg.Plans) == 0 {
		return Registry{}, fmt.Errorf("registry: no plans")
	}
	seen := map[string]bool{}
	for i, p := range reg.Plans {
		where := fmt.Sprintf("registry: plan %d", i+1)
		if !idForm.MatchString(p.ID) {
			return Registry{}, fmt.Errorf("%s: id %q must be lower case letters, digits, dot, dash or underscore", where, p.ID)
		}
		where = "registry: plan " + p.ID
		if seen[p.ID] {
			return Registry{}, fmt.Errorf("%s: listed twice", where)
		}
		seen[p.ID] = true
		if strings.TrimSpace(p.Model) == "" {
			return Registry{}, fmt.Errorf("%s: model is empty", where)
		}
		if len(p.Kinds) == 0 {
			return Registry{}, fmt.Errorf("%s: kinds is empty", where)
		}
		for _, k := range append(append([]string{}, p.Kinds...), p.Prefers...) {
			if strings.TrimSpace(k) == "" {
				return Registry{}, fmt.Errorf("%s: an empty kind", where)
			}
		}
		if !(p.Headroom >= 0 && p.Headroom < 100) {
			return Registry{}, fmt.Errorf("%s: headroom %v must be at least 0 and under 100", where, p.Headroom)
		}
	}
	return reg, nil
}

// isReview reports whether kind is a review kind.
func isReview(kind string) bool {
	return kind == "review" || strings.HasPrefix(kind, "review-")
}

// runs reports whether the plan takes kind.
func (p Plan) runs(kind string) bool {
	for _, k := range p.Kinds {
		if k == "*" || k == kind || (k == "review" && isReview(kind)) {
			return true
		}
	}
	return false
}

// modelFor is the model a job of kind runs on.
func (p Plan) modelFor(kind string) string {
	if isReview(kind) && p.ReviewModel != "" {
		return p.ReviewModel
	}
	return p.Model
}

func contains(list []string, s string) bool {
	for _, v := range list {
		if v == s {
			return true
		}
	}
	return false
}
