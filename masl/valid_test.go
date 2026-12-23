package masl_test

import (
	"testing"

	"github.com/hyphacoop/go-dasl/cid"
	"github.com/hyphacoop/go-dasl/masl"
)

func TestDocument_Valid_References(t *testing.T) {
	src := cid.EmptyCid
	tests := []struct {
		name  string
		doc   masl.Document
		valid bool
	}{
		{"speculation-rules to another resource", masl.Document{
			Resources: map[string]*masl.Resource{
				"/":      {Src: src, SpeculationRules: "/rules"},
				"/rules": {Src: src},
			},
		}, true},
		{"speculation-rules to missing resource", masl.Document{
			Resources: map[string]*masl.Resource{"/": {Src: src, SpeculationRules: "/nope"}},
		}, false},
		{"speculation-rules to itself", masl.Document{
			Resources: map[string]*masl.Resource{"/": {Src: src, SpeculationRules: "/"}},
		}, false},
		{"speculation-rules in single mode", masl.Document{
			Resource: masl.Resource{Src: src, SpeculationRules: "/rules"},
		}, false},
		{"ignored speculation-rules on bundle root", masl.Document{
			Resource:  masl.Resource{SpeculationRules: "/nope"},
			Resources: map[string]*masl.Resource{"/": {Src: src}},
		}, true},
		{"ignored icon on bundled resource", masl.Document{
			Resources: map[string]*masl.Resource{"/": {Src: src, Icons: []masl.Icon{{Src: "/nope"}}}},
		}, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := tt.doc.Valid(); got != tt.valid {
				t.Errorf("got %v, want %v", got, tt.valid)
			}
		})
	}
}
