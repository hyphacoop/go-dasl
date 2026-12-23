/*
Package masl is an implementation of MASL (Metadata for Arbitrary Structures & Links),
the metadata system from DASL.

MASL provides a CBOR-based metadata format for content-addressed and decentralized systems.
It enables self-contained, self-certified content distribution by bundling resources with
their metadata.

https://dasl.ing/masl.html

# Document Modes

MASL documents can operate in two modes:

Single Mode: Metadata for a single resource, identified by the Src field.
The document directly contains metadata fields for that resource.

Bundle Mode: Metadata for multiple resources, organized in a Resources map.
Each resource is keyed by its path (must start with "/") and contains its own metadata.

# Usage

Basic single-mode document:

	doc := masl.Document{
		Resource: masl.Resource{
			Src: someCid,
			ContentType: "text/html",
			ContentLanguage: "en",
		},
	}
	data, err := drisl.Marshal(doc)

Bundle-mode document with multiple resources:

	doc := masl.Document{
		Resources: map[string]*masl.Resource{
			"/": {
				Src: indexCid,
				ContentType: "text/html",
			},
			"/app.js": {
				Src: jsCid,
				ContentType: "application/javascript",
				Sourcemap: "/app.js.map",
			},
		},
	}

# Well-Known Attributes

MASL defines several categories of well-known attributes:

HTTP Response Headers: ContentType, ContentLanguage, etc.
These map to standard HTTP headers for web content delivery. Names are case-sensitive and
must be lowercase, a header with any other casing is treated as an unknown attribute.

Web App Manifest: Name, Icons, Screenshots, BackgroundColor, etc.
These enable Progressive Web App (PWA) metadata.

Versioning: Prev field links to previous document version via CID.

Compatibility Fields:
  - CAR: Version and Roots for CAR file metadata
  - AT Protocol: Type field (typically "ing.dasl.masl")

# Validation

Documents can be validated using the Valid() method, which checks:
  - CAR version must be 1 if present, and requires roots (which can be empty)
  - AT type must be empty or "ing.dasl.masl"
  - Bundle mode: resource paths must start with "/"
  - Bundle mode: all resources must have Src CID
  - Bundle mode: speculation-rules of each resource must reference another existing resource
  - Bundle mode: icon/screenshot src is required and must reference existing resources
  - Single mode: icons/screenshots cannot have src references
  - Single mode: speculation-rules must be empty

# Encoding

MASL documents are encoded using DRISL (dag-cbor). All fields use omitempty
or omitzero to minimize encoding size. Unknown attributes of documents and resources
are stored in the Attributes map and preserved during roundtrip encoding.

Decoding a document and then encoding it again doesn't always result in the same CID.

MASL requires some fields to be ignored, so they are removed when decoding:
  - content-encoding, which MASL doesn't support
  - sourcemap, if it doesn't reference another resource in the document

Unknown fields in icons and screenshots are also removed. This includes type, which MASL
requires to be ignored there.

Well-known fields can also change when encoding:
  - Fields with an empty value (like "", null, or an empty array or map) are omitted, except
    for empty roots
  - Icons and screenshots without a src, which are invalid in bundle mode, get an empty one
*/
package masl

import (
	"strings"

	"github.com/hyphacoop/go-dasl/cid"
	"github.com/hyphacoop/go-dasl/drisl"
)

// decMode is used for decoding inside of UnmarshalCBOR.
var decMode drisl.DecMode

func init() {
	var err error
	decMode, err = drisl.DecOptions{
		// MASL requires ignoring HTTP headers that aren't lowercase
		CaseSensitiveFields: true,
		// Use the highest limits possible. The decoder that calls UnmarshalCBOR has
		// already checked all the data against its own limits, which might have been
		// raised by the user. UnmarshalCBOR can't know what they are, so any lower
		// limits here could reject documents the user has chosen to allow.
		MaxNestedLevels:  65535,
		MaxArrayElements: 2147483647,
		MaxMapPairs:      2147483647,
	}.DecMode()
	if err != nil {
		panic(err)
	}
}

// Icon represents an icon entry in a Web App Manifest.
//
// In bundle mode, Src references a path in the Resources map (e.g., "/icon.png").
// In single mode, Src must be empty as there is no Resources map to reference.
//
// Sizes specifies image dimensions (e.g., "512x512" or "192x192 512x512").
// Purpose indicates icon usage context (e.g., "any", "maskable", "monochrome").
type Icon struct {
	Src     string `cbor:"src"`
	Sizes   string `cbor:"sizes,omitempty"`
	Purpose string `cbor:"purpose,omitempty"`
}

// Screenshot represents a screenshot entry in a Web App Manifest.
//
// In bundle mode, Src references a path in the Resources map (e.g., "/screenshot1.png").
// In single mode, Src must be empty as there is no Resources map to reference.
//
// Sizes specifies image dimensions (e.g., "1280x720").
// Label provides an accessible description of the screenshot.
// FormFactor indicates the display format (e.g., "wide", "narrow").
// Platform specifies the target platform (e.g., "windows", "macos", "android").
type Screenshot struct {
	Src        string `cbor:"src"`
	Sizes      string `cbor:"sizes,omitempty"`
	Label      string `cbor:"label,omitempty"`
	FormFactor string `cbor:"form_factor,omitempty"`
	Platform   string `cbor:"platform,omitempty"`
}

// Resource represents metadata for a single resource in a MASL document.
//
// Resources can exist standalone (in single mode) or as part of a bundle.
// Each resource contains metadata describing its content type, encoding,
// language, security policies, and other HTTP-like headers.
//
// The Src field identifies the resource content by CID. In bundle mode,
// all resources must have a defined Src. In single mode, Src identifies
// the document's single resource.
//
// HTTP response headers map to standard web headers and control how the
// resource should be served and processed:
//   - ContentType: MIME type (e.g., "text/html", "application/javascript")
//   - ContentLanguage: Language code (e.g., "en", "fr")
//   - ContentSecurityPolicy: CSP directives for security
//   - Sourcemap: Path to source map file (must reference existing resource in bundle)
//   - SpeculationRules: Path to speculation rules (must reference existing resource in bundle)
//
// Web App Manifest fields enable PWA metadata:
//   - Name, ShortName: Application names
//   - Description: Application description
//   - Icons, Screenshots: Visual assets (paths must reference existing resources in bundle)
//   - BackgroundColor, ThemeColor: Color scheme
//   - Categories: App categories (e.g., "productivity", "games")
//
// The Attributes map captures any additional metadata not covered by
// well-known fields. All unknown CBOR fields during unmarshaling are
// preserved in this map, enabling extensibility while maintaining
// roundtrip fidelity.
type Resource struct {
	Src  cid.Cid `cbor:"src,omitzero"`
	Name string  `cbor:"name,omitempty"`

	// HTTP response headers
	ContentType           string `cbor:"content-type,omitempty"`
	ContentDisposition    string `cbor:"content-disposition,omitempty"`
	ContentLanguage       string `cbor:"content-language,omitempty"`
	ContentSecurityPolicy string `cbor:"content-security-policy,omitempty"`
	Link                  string `cbor:"link,omitempty"`
	PermissionsPolicy     string `cbor:"permissions-policy,omitempty"`
	ReferrerPolicy        string `cbor:"referrer-policy,omitempty"`
	ServiceWorkerAllowed  string `cbor:"service-worker-allowed,omitempty"`
	Sourcemap             string `cbor:"sourcemap,omitempty"`
	SpeculationRules      string `cbor:"speculation-rules,omitempty"`
	SupportsLoadingMode   string `cbor:"supports-loading-mode,omitempty"`
	XContentTypeOptions   string `cbor:"x-content-type-options,omitempty"`

	// Web App Manifest fields
	BackgroundColor string       `cbor:"background_color,omitempty"`
	Categories      []string     `cbor:"categories,omitempty"`
	Description     string       `cbor:"description,omitempty"`
	Icons           []Icon       `cbor:"icons,omitempty"`
	ID              string       `cbor:"id,omitempty"`
	Screenshots     []Screenshot `cbor:"screenshots,omitempty"`
	ShortName       string       `cbor:"short_name,omitempty"`
	ThemeColor      string       `cbor:"theme_color,omitempty"`

	Attributes map[string]any `cbor:",unknown"`
}

// plainResource has the same fields as Resource, but no methods.
//
// Resource.UnmarshalCBOR decodes into this type. If it decoded into a Resource, the
// decoder would call Resource.UnmarshalCBOR again, recursing forever.
type plainResource Resource

// UnmarshalCBOR fulfills the drisl.Unmarshaler interface.
//
// Use drisl.Unmarshal instead of calling this directly, otherwise there are effectively
// no limits on nesting or the size of arrays and maps.
//
// The data is always decoded as strict DRISL, so the UseRawCid and AllowUndefined options in
// drisl.DecOptions have no effect.
func (r *Resource) UnmarshalCBOR(b []byte) error {
	res := plainResource(*r)
	if err := decMode.Unmarshal(b, &res); err != nil {
		return err
	}
	delete(res.Attributes, "content-encoding")
	*r = Resource(res)
	return nil
}

// Document represents a MASL document, which can operate in single mode or bundle mode.
//
// Document embeds Resource, so all Resource fields (Src, Name, ContentType, etc.)
// are directly accessible on the Document. This means a Document IS-A Resource
// with additional fields for organizing multiple resources and compatibility.
//
// # Single Mode
//
// Single mode is used when Src is set and Resources is nil. The Document's Resource
// fields describe metadata for the single resource identified by Src:
//
//	doc := masl.Document{
//		Resource: masl.Resource{
//			Src: contentCid,
//			ContentType: "text/html",
//		},
//	}
//
// # Bundle Mode
//
// Bundle mode is used when Resources is non-nil. Each entry in Resources describes
// metadata for one resource in the bundle, keyed by path. Paths must start with "/":
//
//	doc := masl.Document{
//		Resources: map[string]*masl.Resource{
//			"/": { Src: indexCid, ContentType: "text/html" },
//			"/app.js": { Src: jsCid, ContentType: "application/javascript" },
//		},
//	}
//
// # Compatibility Fields
//
// Additional document-level fields support versioning and ecosystem compatibility:
//
// CAR Compatibility (Version, Roots):
//   - Version: CAR format version (must be 1, or 0 to omit it)
//   - Roots: Root CIDs for CAR files. Omitted if nil, but not if empty. CAR requires
//     this field, so set it to []cid.Cid{} if there are no roots.
//
// AT Protocol Compatibility (Type):
//   - Type: AT Protocol type identifier (typically "ing.dasl.masl")
//
// Versioning (Prev):
//   - Prev: Links to previous document version CID, creating version chains
//
// Use IsBundle() to check the document mode, and Valid() to validate
// according to the MASL specification.
type Document struct {
	Resource
	Resources map[string]*Resource `cbor:"resources,omitempty"`

	// CAR compatibility fields
	Version int       `cbor:"version,omitempty"`
	Roots   []cid.Cid `cbor:"roots,omitzero"`

	// AT Protocol compatibility fields
	Type string `cbor:"$type,omitempty"`

	// Versioning fields
	Prev cid.Cid `cbor:"prev,omitzero"`

	// hadZeroVersion is true if the decoded document contained "version": 0.
	// This is invalid, but can't be told apart from an absent version otherwise.
	hadZeroVersion bool
}

// plainDocument has the same fields as Document, but no methods. It exists for the same
// reason as plainResource.
//
// It can't be defined as "type plainDocument Document", because that would still embed
// Resource and so inherit its UnmarshalCBOR method. The decoder would call that, and
// only the Resource fields would be decoded.
//
// Any field added to Document must also be added here and in Document.UnmarshalCBOR.
type plainDocument struct {
	plainResource
	Resources map[string]*Resource `cbor:"resources"`
	Version   *int                 `cbor:"version"`
	Roots     []cid.Cid            `cbor:"roots"`
	Type      string               `cbor:"$type"`
	Prev      cid.Cid              `cbor:"prev"`
}

// UnmarshalCBOR fulfills the drisl.Unmarshaler interface.
//
// Use drisl.Unmarshal instead of calling this directly, otherwise there are effectively
// no limits on nesting or the size of arrays and maps.
//
// The data is always decoded as strict DRISL, so the UseRawCid and AllowUndefined options in
// drisl.DecOptions have no effect.
func (d *Document) UnmarshalCBOR(b []byte) error {
	doc := plainDocument{
		plainResource: plainResource(d.Resource),
		Resources:     d.Resources,
		Roots:         d.Roots,
		Type:          d.Type,
		Prev:          d.Prev,
	}
	if err := decMode.Unmarshal(b, &doc); err != nil {
		return err
	}
	delete(doc.Attributes, "content-encoding")

	// A sourcemap is only allowed to point to another resource. That's never possible
	// for the root of the document.
	doc.Sourcemap = ""
	for path, resource := range doc.Resources {
		if resource == nil {
			continue
		}
		if _, exists := doc.Resources[resource.Sourcemap]; !exists || resource.Sourcemap == path {
			resource.Sourcemap = ""
		}
	}

	d.Resource = Resource(doc.plainResource)
	d.Resources = doc.Resources
	d.Roots = doc.Roots
	d.Type = doc.Type
	d.Prev = doc.Prev
	d.hadZeroVersion = false
	if doc.Version != nil {
		d.Version = *doc.Version
		d.hadZeroVersion = *doc.Version == 0
	}
	return nil
}

// IsBundle returns true if this document operates in bundle mode.
//
// Bundle mode is indicated by a non-nil Resources map, which contains
// multiple resources organized by path. Single mode documents have
// Resources == nil and describe metadata for one resource.
//
// Example:
//
//	if doc.IsBundle() {
//		// Access resources via doc.Resources map
//		rootResource := doc.Resources["/"]
//	} else {
//		// Access single resource via doc.Src and other Resource fields
//		fmt.Println(doc.Src)
//	}
func (d *Document) IsBundle() bool {
	return d.Resources != nil
}

// Valid validates the MASL document according to the MASL specification.
//
// Validation checks depend on document mode (single vs bundle) and include:
//
// CAR Compatibility:
//   - Version must be 1 (if specified)
//   - Roots must not be nil if Version is specified, but it can be empty
//
// AT Protocol Compatibility:
//   - Type must be empty or "ing.dasl.masl" (if specified)
//
// Bundle Mode Validation:
//   - All resource paths must start with "/"
//   - All resource paths must be non-empty
//   - All resources must have a defined Src CID
//   - SpeculationRules fields of resources must reference another resource in the Resources map
//   - Icon Src fields are required and must reference existing resources in the Resources map
//   - Screenshot Src fields are required and must reference existing resources in the Resources map
//
// In bundle mode, MASL requires ignoring HTTP headers on the document itself, and app manifest
// fields (like icons) on resources. So these don't affect validity.
//
// Single Mode Validation:
//   - Icon Src fields must be empty (no Resources map to reference)
//   - Screenshot Src fields must be empty (no Resources map to reference)
//   - SpeculationRules must be empty (no Resources map to reference)
//
// A Sourcemap that doesn't reference an existing resource does not make the document
// invalid, but it must be ignored. Decoding a document already removes these.
//
// Returns true if the document is valid according to all applicable rules,
// false otherwise. This method does not return specific validation errors;
// it is intended for quick validity checks.
func (d *Document) Valid() bool {
	// Validate CAR compatibility fields
	switch d.Version {
	case 0:
		if d.hadZeroVersion {
			return false
		}
	case 1:
		if d.Roots == nil {
			return false
		}
	default:
		return false
	}

	// Validate AT compatibility fields
	if d.Type != "" && d.Type != "ing.dasl.masl" {
		return false
	}

	// Validate versioning fields
	// Prev field validation is handled by CID type itself

	if d.IsBundle() {
		// Bundle mode validation
		return d.validateBundle()
	} else {
		// Single mode validation
		return d.validateSingle()
	}
}

func (d *Document) validateBundle() bool {
	// Bundle mode: validate resources map
	for path, resource := range d.Resources {
		// Resource paths MUST start with /
		if path == "" || !strings.HasPrefix(path, "/") {
			return false
		}

		// Resources MUST have a src field
		if resource == nil || !resource.Src.Defined() {
			return false
		}

		// Validate HTTP header references within this resource
		if !d.validateResourceReferences(path, resource) {
			return false
		}
	}

	// Validate app manifest references (icons, screenshots)
	return d.validateAppManifestReferences()
}

func (d *Document) validateSingle() bool {
	// Speculation rules must be another resource, but there's no resources map
	if d.SpeculationRules != "" {
		return false
	}

	// Single mode: app manifest icons/screenshots should not reference paths
	// since there's no resources map to resolve them against
	for _, icon := range d.Icons {
		if icon.Src != "" {
			return false
		}
	}

	for _, screenshot := range d.Screenshots {
		if screenshot.Src != "" {
			return false
		}
	}

	return true
}

func (d *Document) validateResourceReferences(path string, resource *Resource) bool {
	// Validate speculation-rules references
	if resource.SpeculationRules != "" {
		// Must be another resource, not itself
		if resource.SpeculationRules == path {
			return false
		}
		if _, exists := d.Resources[resource.SpeculationRules]; !exists {
			return false
		}
	}

	return true
}

func (d *Document) validateAppManifestReferences() bool {
	// Validate icon references
	for _, icon := range d.Icons {
		if icon.Src == "" {
			return false
		}
		if _, exists := d.Resources[icon.Src]; !exists {
			return false
		}
	}

	// Validate screenshot references
	for _, screenshot := range d.Screenshots {
		if screenshot.Src == "" {
			return false
		}
		if _, exists := d.Resources[screenshot.Src]; !exists {
			return false
		}
	}

	return true
}
