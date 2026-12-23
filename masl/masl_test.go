package masl_test

import (
	"reflect"
	"testing"

	"github.com/hyphacoop/go-dasl/cid"
	"github.com/hyphacoop/go-dasl/drisl"
	"github.com/hyphacoop/go-dasl/masl"
	"pgregory.net/rapid"
)

// TestMASLRoundtrip tests that MASL documents can be marshaled and unmarshaled
// while preserving their content using property-based testing
func TestMASLRoundtrip(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		// Generate a random MASL document
		doc := maslDocumentGenerator().Draw(t, "document")

		// Marshal the document
		data, err := drisl.Marshal(doc)
		if err != nil {
			t.Fatalf("failed to marshal document: %v", err)
		}

		// Unmarshal the data back into a document
		unmarshaled := masl.Document{Resources: make(map[string]*masl.Resource)}
		err = drisl.Unmarshal(data, &unmarshaled)
		if err != nil {
			t.Fatalf("failed to unmarshal document: %v", err)
		}

		if !reflect.DeepEqual(doc, unmarshaled) {
			t.Fatalf("documents not equal after roundtrip:\noriginal: %+v\nunmarshaled: %+v", doc, unmarshaled)
		}
	})
}

// maslDocumentGenerator creates a generator for MASL documents
func maslDocumentGenerator() *rapid.Generator[masl.Document] {
	return rapid.Custom(func(t *rapid.T) masl.Document {
		// Generate either a single-mode or bundle-mode document
		isBundleMode := rapid.Bool().Draw(t, "is_bundle_mode")

		doc := masl.Document{Resources: make(map[string]*masl.Resource), Resource: masl.Resource{Attributes: make(map[string]any)}}

		if isBundleMode {
			// Bundle mode: generate resources map (ensure at least one resource)
			resources := rapid.MapOfN(
				pathGenerator(),
				resourceGenerator(),
				1, 5, // At least 1, at most 5 resources
			).Draw(t, "resources")

			// Set the resources on the document
			for path, resource := range resources {
				doc.Resources[path] = &resource
			}
		} else {
			doc.Resource = resourceGenerator().Draw(t, "single_resource")
		}

		return doc
	})
}

// resourceGenerator creates a generator for MASL resources
func resourceGenerator() *rapid.Generator[masl.Resource] {
	return rapid.Custom(func(t *rapid.T) masl.Resource {
		resource := masl.Resource{Attributes: make(map[string]any)}

		// Generate a CID for the resource
		resourceCid := cidGenerator().Draw(t, "cid")
		resource.Src = resourceCid

		// Generate arbitrary attributes
		numAttributes := rapid.IntRange(0, 5).Draw(t, "num_attributes")
		for i := 0; i < numAttributes; i++ {
			attrName := rapid.String().Draw(t, "attr_name")
			attrValue := rapid.String().Draw(t, "attr_value")
			resource.Attributes[attrName] = attrValue
		}

		return resource
	})
}

// pathGenerator creates a generator for arbitrary resource paths
func pathGenerator() *rapid.Generator[string] {
	return rapid.String()
}

// cidGenerator creates a generator for CIDs
func cidGenerator() *rapid.Generator[cid.Cid] {
	return rapid.Custom(func(t *rapid.T) cid.Cid {
		// Generate random bytes for CID content, ensuring we have enough for a valid CID
		data := rapid.SliceOfN(rapid.Byte(), 32, 32).Draw(t, "cid_data")

		// Create a CID by hashing the data (this always produces a valid CID)
		return cid.HashBytes(data)
	})
}

// decodeDocument encodes the map as DRISL and decodes that into a Document.
func decodeDocument(t *testing.T, m map[string]any) masl.Document {
	t.Helper()
	data, err := drisl.Marshal(m)
	if err != nil {
		t.Fatalf("failed to marshal map: %v", err)
	}
	var doc masl.Document
	if err := drisl.Unmarshal(data, &doc); err != nil {
		t.Fatalf("failed to unmarshal document: %v", err)
	}
	return doc
}

// TestMASLHeaderCaseSensitive tests that HTTP headers that aren't lowercase are not
// recognized as headers.
//
// https://github.com/darobin/dasl.ing/commit/d941466c1041bb1b48b0651a0b6594e48862e357
func TestMASLHeaderCaseSensitive(t *testing.T) {
	doc := decodeDocument(t, map[string]any{
		"src":              cid.HashBytes([]byte("test")),
		"Content-Type":     "text/evil",
		"content-type":     "text/html",
		"Content-Language": "en",
		"resources": map[string]any{
			"/": map[string]any{
				"src":          cid.HashBytes([]byte("test")),
				"Content-Type": "text/evil",
			},
		},
	})
	if doc.ContentType != "text/html" {
		t.Errorf("got ContentType %q, want text/html", doc.ContentType)
	}
	if doc.ContentLanguage != "" {
		t.Errorf("got ContentLanguage %q, want it to be empty", doc.ContentLanguage)
	}
	if got := doc.Resources["/"].ContentType; got != "" {
		t.Errorf("got resource ContentType %q, want it to be empty", got)
	}
	if doc.Attributes["Content-Type"] != "text/evil" {
		t.Errorf("unknown attributes not preserved: %v", doc.Attributes)
	}
}

func TestMASLContentEncodingIgnored(t *testing.T) {
	resource := map[string]any{
		"src":              cid.HashBytes([]byte("test")),
		"content-encoding": "gzip",
	}
	doc := decodeDocument(t, map[string]any{
		"content-encoding": "gzip",
		"resources":        map[string]any{"/": resource},
	})
	if _, ok := doc.Attributes["content-encoding"]; ok {
		t.Error("content-encoding kept on document")
	}
	if _, ok := doc.Resources["/"].Attributes["content-encoding"]; ok {
		t.Error("content-encoding kept on resource")
	}
}

func TestMASLSourcemapIgnored(t *testing.T) {
	src := cid.HashBytes([]byte("test"))
	doc := decodeDocument(t, map[string]any{
		"resources": map[string]any{
			"/good.js":     map[string]any{"src": src, "sourcemap": "/good.js.map"},
			"/good.js.map": map[string]any{"src": src},
			"/bad.js":      map[string]any{"src": src, "sourcemap": "/missing.map"},
			"/self.js":     map[string]any{"src": src, "sourcemap": "/self.js"},
		},
	})
	for path, want := range map[string]string{
		"/good.js": "/good.js.map",
		"/bad.js":  "",
		"/self.js": "",
	} {
		if got := doc.Resources[path].Sourcemap; got != want {
			t.Errorf("%s: got Sourcemap %q, want %q", path, got, want)
		}
	}
	if !doc.Valid() {
		t.Error("document should be valid")
	}
}

func TestMASLEmptyRoots(t *testing.T) {
	data, err := drisl.Marshal(masl.Document{Version: 1, Roots: []cid.Cid{}})
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	if err := drisl.Unmarshal(data, &m); err != nil {
		t.Fatal(err)
	}
	if roots, ok := m["roots"].([]any); !ok || len(roots) != 0 {
		t.Errorf("got roots %#v, want empty array", m["roots"])
	}

	var doc masl.Document
	if err := drisl.Unmarshal(data, &doc); err != nil {
		t.Fatal(err)
	}
	if doc.Roots == nil || !doc.Valid() {
		t.Errorf("empty roots not preserved by decoding: %+v", doc)
	}
}

func TestMASLDecodedValidity(t *testing.T) {
	src := cid.HashBytes([]byte("test"))
	tests := []struct {
		name string
		in   map[string]any
		want bool
	}{
		{"null resource", map[string]any{"resources": map[string]any{"/": nil}}, false},
		{"version 0", map[string]any{"src": src, "version": 0, "roots": []any{}}, false},
		{"version 1", map[string]any{"src": src, "version": 1, "roots": []any{}}, true},
		{"version without roots", map[string]any{"src": src, "version": 1}, false},
		{"no version", map[string]any{"src": src}, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			doc := decodeDocument(t, tt.in)
			if got := doc.Valid(); got != tt.want {
				t.Errorf("got %v, want %v", got, tt.want)
			}
		})
	}
}

// TestMASLAllFields tests that every field survives a roundtrip. It exists to catch fields
// that were added to Document or Resource, but not to the UnmarshalCBOR code.
func TestMASLAllFields(t *testing.T) {
	src := cid.HashBytes([]byte("test"))
	newResource := func() masl.Resource {
		return masl.Resource{
			Src:                   src,
			Name:                  "name",
			ContentType:           "text/html",
			ContentDisposition:    "inline",
			ContentLanguage:       "en",
			ContentSecurityPolicy: "default-src 'self'",
			Link:                  "</>; rel=preload",
			PermissionsPolicy:     "camera=()",
			ReferrerPolicy:        "no-referrer",
			ServiceWorkerAllowed:  "/",
			Sourcemap:             "/other",
			SpeculationRules:      "/other",
			SupportsLoadingMode:   "credentialed-prerender",
			XContentTypeOptions:   "nosniff",
			BackgroundColor:       "#fff",
			Categories:            []string{"games"},
			Description:           "description",
			Icons:                 []masl.Icon{{Src: "/other", Sizes: "1x1", Purpose: "any"}},
			ID:                    "id",
			Screenshots: []masl.Screenshot{{
				Src: "/other", Sizes: "1x1", Label: "label", FormFactor: "wide", Platform: "ios",
			}},
			ShortName:  "short",
			ThemeColor: "#000",
			Attributes: map[string]any{"custom": "value"},
		}
	}

	resource := newResource()
	doc := masl.Document{
		Resource: newResource(),
		Resources: map[string]*masl.Resource{
			"/":      &resource,
			"/other": {Src: src, Attributes: map[string]any{}},
		},
		Version: 1,
		Roots:   []cid.Cid{src},
		Type:    "ing.dasl.masl",
		Prev:    src,
	}

	// Make sure new fields get added to this test
	for _, v := range []any{doc, resource, resource.Icons[0], resource.Screenshots[0]} {
		rv := reflect.ValueOf(v)
		for i := range rv.NumField() {
			if f := rv.Type().Field(i); f.IsExported() && rv.Field(i).IsZero() {
				t.Errorf("%s.%s is not set in this test", rv.Type(), f.Name)
			}
		}
	}

	data, err := drisl.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	var got masl.Document
	if err := drisl.Unmarshal(data, &got); err != nil {
		t.Fatal(err)
	}

	// The sourcemap of the document itself is always removed by decoding
	doc.Sourcemap = ""
	if !reflect.DeepEqual(doc, got) {
		t.Errorf("documents not equal after roundtrip:\ngot:  %+v\nwant: %+v", got, doc)
	}
}
