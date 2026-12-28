package parser

import (
	"slices"

	"github.com/galax-io/galaxio-cli/internal/codegen"
	highbase "github.com/pb33f/libopenapi/datamodel/high/base"
	"github.com/pb33f/libopenapi/orderedmap"
	"gopkg.in/yaml.v3"
)

// exampleNode is a value written in a specification: a scalar, a list or an
// object.
type exampleNode struct {
	kind yaml.Kind
	// typ and text are the schema type and the text of a scalar.
	typ  string
	text string
	// keys are the names of the fields of an object, whose values are items.
	keys  []string
	items []*exampleNode
}

// readExample returns the value of source, or nil for none and for null. The
// Example Object carries the value because it is the one exported type of
// libopenapi that holds nothing but a node.
func readExample(source *highbase.Example) *exampleNode {
	if source == nil || source.Value == nil {
		return nil
	}

	node := source.Value
	result := &exampleNode{kind: yaml.Kind(node.Kind)}
	switch result.kind {
	case yaml.AliasNode:
		return readExample(&highbase.Example{Value: node.Alias})
	case yaml.DocumentNode:
		return readExample(&highbase.Example{Value: node.Content[0]})
	case yaml.SequenceNode:
		for _, item := range node.Content {
			result.items = append(result.items, readExample(&highbase.Example{Value: item}))
		}
	case yaml.MappingNode:
		for i := 0; i+1 < len(node.Content); i += 2 {
			result.keys = append(result.keys, node.Content[i].Value)
			result.items = append(result.items, readExample(&highbase.Example{Value: node.Content[i+1]}))
		}
	default:
		result.text = node.Value
		switch node.ShortTag() {
		case "!!null":
			return nil
		case "!!int":
			result.typ = "integer"
		case "!!float":
			result.typ = "number"
		case "!!bool":
			result.typ = "boolean"
		default:
			result.typ = "string"
		}
	}

	return result
}

// valueSource is a value of a specification and the keyword it is written under.
type valueSource struct {
	*exampleNode
	origin codegen.Origin
}

// valueSources are the values given to one schema, the preferred one first.
type valueSources []valueSource

// add appends the values that are there.
func (s valueSources) add(origin codegen.Origin, nodes ...*exampleNode) valueSources {
	for _, node := range nodes {
		if node != nil {
			s = append(s, valueSource{exampleNode: node, origin: origin})
		}
	}

	return s
}

// addExamples appends the values of example and examples.
func (s valueSources) addExamples(single *highbase.Example, named *orderedmap.Map[string, *highbase.Example]) valueSources {
	s = s.add(codegen.OriginExample, readExample(single))
	if named != nil {
		for _, current := range named.FromOldest() {
			s = s.add(codegen.OriginExample, readExample(current))
		}
	}

	return s
}

// addSchema appends the values schema itself has. An example goes before every
// default, and a default before every enum, whoever gave them.
func (s valueSources) addSchema(schema *highbase.Schema) valueSources {
	s = s.add(codegen.OriginExample, readExample(&highbase.Example{Value: schema.Example}))
	for _, current := range schema.Examples {
		s = s.add(codegen.OriginExample, readExample(&highbase.Example{Value: current}))
	}
	s = s.add(codegen.OriginDefault, readExample(&highbase.Example{Value: schema.Default}))
	if len(schema.Enum) > 0 {
		s = s.add(codegen.OriginEnum, readExample(&highbase.Example{Value: schema.Enum[0]}))
	}

	order := []codegen.Origin{codegen.OriginExample, codegen.OriginDefault, codegen.OriginEnum}
	slices.SortStableFunc(s, func(a, b valueSource) int {
		return slices.Index(order, a.origin) - slices.Index(order, b.origin)
	})

	return s
}

// field returns the values of one field of the objects.
func (s valueSources) field(name string) valueSources {
	var result valueSources
	for _, source := range s {
		if index := slices.Index(source.keys, name); index >= 0 {
			result = result.add(source.origin, source.items[index])
		}
	}

	return result
}

// element returns the first elements of the lists.
func (s valueSources) element() valueSources {
	var result valueSources
	for _, source := range s {
		if source.kind == yaml.SequenceNode && len(source.items) > 0 {
			result = result.add(source.origin, source.items[0])
		}
	}

	return result
}

// scalar returns the first value that is no list and no object.
func (s valueSources) scalar() codegen.Value {
	for _, source := range s {
		if source.kind == yaml.ScalarNode {
			return codegen.Value{Text: source.text, Origin: source.origin}
		}
	}

	return codegen.Value{}
}

// schema returns the tree of the first value, with the types of its parts, for a
// schema that does not name them.
func (s valueSources) schema(name string, required bool) *codegen.BodySchema {
	body := &codegen.BodySchema{Name: name, Required: required}
	if len(s) == 0 {
		return body
	}

	first := s[0]
	switch first.kind {
	case yaml.MappingNode:
		body.Type = "object"
		for i, key := range first.keys {
			body.Fields = append(body.Fields, *valueSources{}.add(first.origin, first.items[i]).schema(key, false))
		}
	case yaml.SequenceNode:
		body.Type = "array"
		if element := (valueSources{first}).element(); len(element) > 0 {
			body.Items = element.schema("", false)
		}
	default:
		body.Type = first.typ
		body.Value = codegen.Value{Text: first.text, Origin: first.origin}
	}

	return body
}
