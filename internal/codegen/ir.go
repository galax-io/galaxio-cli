// Package codegen defines the intermediate representation used by generate
// parsers before template rendering.
package codegen

// Spec is the top-level intermediate representation of an API specification.
type Spec struct {
	Title       string
	Version     string
	BasePath    string
	Groups      []Group
	AuthSchemes []AuthScheme
	// Variables are the variables the source defines for its requests, by name.
	// Text with OriginVariable names one as {{name}}.
	Variables map[string]Value
	// Warnings name the parts of the source that no request carries.
	Warnings []string
}

// Origin tells where a value comes from. The zero Origin means that the source
// has no value.
type Origin string

const (
	// OriginExample is a value of example or examples.
	OriginExample Origin = "example"
	// OriginDefault is a value of default.
	OriginDefault Origin = "default"
	// OriginEnum is the first value of enum.
	OriginEnum Origin = "enum"
	// OriginRecorded is a value recorded in a HAR.
	OriginRecorded Origin = "recorded"
	// OriginVariable is a value of a Postman collection.
	OriginVariable Origin = "variable"
)

// Value is a value the source gives to a part of a request. An empty Text with
// an Origin is an empty value.
type Value struct {
	Text   string
	Origin Origin
}

// Group collects related requests, usually by tag or a stable path segment.
type Group struct {
	Name     string
	Requests []Request
}

// Request describes one generated API request shape.
type Request struct {
	Method   string
	Path     string
	Name     string
	Summary  string
	Comments []string
	Headers  []Header
	Params   []Param
	Body     *BodySchema
	// MediaType is the content type of the body or the form, empty for
	// application/json.
	MediaType string
	Responses []Response
}

// BodySchema captures a recursive request body schema tree.
type BodySchema struct {
	Name     string
	Type     string
	Format   string
	Required bool
	// Raw is the text of a recorded body.
	Raw     string
	Value   Value
	Minimum *float64
	Maximum *float64
	Fields  []BodySchema
	Items   *BodySchema
}

// AuthScheme describes one supported authentication scheme.
type AuthScheme struct {
	Key      string
	Type     string
	Name     string
	Location string
}

// Param describes one non-header request parameter. The type, the format and the
// value of an array are those of its element.
type Param struct {
	Name     string
	In       string
	Type     string
	Format   string
	Required bool
	Value    Value
	Minimum  *float64
	Maximum  *float64
	// Secret marks a value that is secret by its place, whatever its name.
	Secret bool
}

// Header describes one request header requirement.
type Header struct {
	Name     string
	Type     string
	Format   string
	Required bool
	Value    Value
	Minimum  *float64
	Maximum  *float64
	// Secret marks a value that is secret by its place, whatever its name.
	Secret bool
	// Hint tells how the value of a secret header begins.
	Hint string
}

// Response captures one response status and description from the source spec.
type Response struct {
	StatusCode  string
	Description string
	// Recorded marks the status of a recorded response, which is the one to
	// expect whatever it is.
	Recorded bool
}
