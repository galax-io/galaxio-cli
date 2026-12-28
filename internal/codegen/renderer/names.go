package renderer

import (
	"strconv"
	"strings"
	"unicode"

	"github.com/galax-io/galaxio-cli/internal/codegen"
)

// reservedNames are the names the generated code cannot give to a value: the
// words of Scala 2.13 and those its -Xfatal-warnings refuses, the members of
// Object, and the names the code of a request is written with.
var reservedNames = setOf(
	"abstract", "case", "catch", "class", "def", "do", "else", "extends", "false", "final", "finally", "for", "forSome",
	"if", "implicit", "import", "lazy", "macro", "match", "new", "null", "object", "override", "package", "private",
	"protected", "return", "sealed", "super", "this", "throw", "trait", "try", "true", "type", "val", "var", "while",
	"with", "yield",
	"enum", "export", "given", "then",
	"clone", "finalize", "getClass", "hashCode", "notify", "notifyAll", "toString", "wait",
	"http", "status", "ElFileBody", "RawFileBody", "StringBody",
)

// scaffoldGroups are the groups of the examples and plugins of the template.
var scaffoldGroups = []string{"Http", "Kafka", "Jdbc", "Amqp"}

const (
	// authObject is the group of the authentication placeholder.
	authObject = "Auth"
	// allObject is the group of the scenario that runs every group.
	allObject = "All"
)

func setOf(names ...string) map[string]struct{} {
	set := make(map[string]struct{}, len(names))
	for _, name := range names {
		set[name] = struct{}{}
	}

	return set
}

// groupNames holds the names of one group: the beginning of its objects and
// files, and the names of its requests in their order.
type groupNames struct {
	object   string
	requests []string
}

// nameProject names the groups and the requests of a project. The names are
// allowed in Scala and do not repeat whatever their case, since some of them
// are names of files too. With scaffold the files are laid over a template.
func nameProject(spec *codegen.Spec, scaffold bool) []groupNames {
	var occupied, objects, requests []string
	if len(spec.AuthSchemes) > 0 {
		occupied = append(occupied, authObject)
	}
	if scaffold {
		occupied = append(occupied, scaffoldGroups...)
	}
	if len(spec.Groups) > 1 {
		occupied = append(occupied, allObject)
	}
	for _, group := range spec.Groups {
		objects = append(objects, objectName(group.Name))
		for _, request := range group.Requests {
			requests = append(requests, valueName(codegen.LowerCamel(request.Name)))
		}
	}
	objects = numberRepeated(objects, occupied)
	requests = numberRepeated(requests, nil)

	names := make([]groupNames, 0, len(spec.Groups))
	for i, group := range spec.Groups {
		count := len(group.Requests)
		names = append(names, groupNames{object: objects[i], requests: requests[:count:count]})
		requests = requests[count:]
	}

	return names
}

// objectName returns the beginning of the names of the objects of a group.
func objectName(group string) string {
	name := pascalCase(group)
	switch {
	case name == "":
		return "Default"
	case startsWithDigit(name):
		return "Request" + name
	default:
		return name
	}
}

// valueName returns name as a value of the generated code can have it.
func valueName(name string) string {
	if name == "" {
		return "request"
	}
	if startsWithDigit(name) {
		return "request" + name
	}
	if _, reserved := reservedNames[name]; reserved {
		return name + "Request"
	}

	return name
}

func startsWithDigit(name string) bool {
	return strings.IndexFunc(name, unicode.IsDigit) == 0
}

// numberRepeated adds a number to every name that is occupied or was there
// before. The number makes no name that the list has too.
func numberRepeated(names []string, occupied []string) []string {
	taken := make(map[string]struct{}, len(names)+len(occupied))
	for _, name := range occupied {
		taken[strings.ToLower(name)] = struct{}{}
	}

	result := make([]string, len(names))
	var repeated []int
	for i, name := range names {
		key := strings.ToLower(name)
		if _, found := taken[key]; found {
			repeated = append(repeated, i)
			continue
		}
		taken[key] = struct{}{}
		result[i] = name
	}
	for _, i := range repeated {
		result[i] = freeName(names[i], func(name string) bool {
			_, found := taken[strings.ToLower(name)]
			return found
		})
		taken[strings.ToLower(result[i])] = struct{}{}
	}

	return result
}

// freeName returns name, or name with the first number from 2 that makes a name
// taken does not report.
func freeName(name string, taken func(string) bool) string {
	candidate := name
	for number := 2; taken(candidate); number++ {
		candidate = name + strconv.Itoa(number)
	}

	return candidate
}
