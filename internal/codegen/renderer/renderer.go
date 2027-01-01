package renderer

import (
	"bytes"
	"fmt"
	"io/fs"
	"path"
	"slices"
	"strings"
	"text/template"

	"github.com/galax-io/galaxio-cli/internal/codegen"
	cgtemplates "github.com/galax-io/galaxio-cli/internal/codegen/templates"
)

// Kind tells what a generated file holds.
type Kind int

const (
	// KindActions is a file of requests or the authentication placeholder.
	KindActions Kind = iota + 1
	// KindScenario is a file with a scenario.
	KindScenario
	// KindBody is a file with the body of a request.
	KindBody
	// KindSupport is a file the scenarios need: the values of a group and the
	// scenario of all groups.
	KindSupport
)

// AuthActionsPath is the path of the file of the authorization.
const AuthActionsPath = "cases/" + authObject + "Actions.scala"

// OutputFile describes one generated file.
type OutputFile struct {
	Path    string
	Content []byte
	Kind    Kind
}

// Output is what the renderer makes of a specification.
type Output struct {
	Files []OutputFile
	// Scenario is the object whose scenario runs every request, empty without
	// requests.
	Scenario string
	// Requests is the number of requests that scenario sends.
	Requests int
	// Warnings name the parts of the specification that are not in Files.
	Warnings []string
	// Settings are the settings the run has to give the project, in the order of
	// their first use.
	Settings []string
}

// RenderOptions configures the generated source layout.
type RenderOptions struct {
	Package string
	// Source names the specification in the files of values.
	Source string
	// Scaffold tells that the files are laid over a project template.
	Scaffold bool
}

// Renderer renders codegen IR into language-specific output files.
type Renderer struct {
	templates fs.FS
}

// NewRenderer constructs a renderer backed by the embedded template pack.
func NewRenderer() *Renderer {
	return &Renderer{templates: cgtemplates.Files}
}

// Render emits Scala/sbt Gatling files for the supplied IR spec.
func (r *Renderer) Render(spec *codegen.Spec, opts RenderOptions) (Output, error) {
	if spec == nil {
		return Output{}, fmt.Errorf("render spec: spec is nil")
	}
	opts.Package = strings.TrimSpace(opts.Package)
	if opts.Package == "" {
		return Output{}, fmt.Errorf("render spec: package is required")
	}

	described := *spec
	described.Groups = slices.DeleteFunc(slices.Clone(spec.Groups), func(group codegen.Group) bool { return len(group.Requests) == 0 })
	plan := planAuthorization(described.Groups)
	groups := buildGroups(&described, opts.Scaffold, plan)

	output := Output{Warnings: slices.Clone(spec.Warnings), Settings: plan.settings}
	for _, group := range groups {
		files, err := r.renderGroup(group, opts, plan)
		if err != nil {
			return Output{}, err
		}
		output.Files = append(output.Files, files...)
		output.Requests += len(group.requests)
		output.Warnings = append(output.Warnings, group.variables.warnings...)
	}

	switch len(groups) {
	case 0:
	case 1:
		output.Scenario = groups[0].object + "Scenario"
	default:
		output.Scenario = allObject + "Scenario"
		file, err := r.renderAllScenario(groups, opts, plan)
		if err != nil {
			return Output{}, err
		}
		output.Files = append(output.Files, file)
	}

	if len(spec.AuthSchemes) > 0 || !plan.empty() {
		data := plan.authActions()
		data.Package, data.Schemes = opts.Package+".cases", spec.AuthSchemes
		file, err := r.renderFile(KindActions, AuthActionsPath, "auth_actions.scala.tmpl", data)
		if err != nil {
			return Output{}, err
		}
		output.Files = append(output.Files, file)
	}

	slices.SortStableFunc(output.Files, func(a, b OutputFile) int { return strings.Compare(a.Path, b.Path) })

	return output, nil
}

// groupCode is the code of one group.
type groupCode struct {
	groupNames
	comments  [][]string
	requests  []*requestCode
	variables *groupVariables
}

// buildGroups reads the groups of a specification into code whose variables have
// their final names.
func buildGroups(spec *codegen.Spec, scaffold bool, plan authorizationPlan) []groupCode {
	names := nameProject(spec, scaffold)
	project := projectCode{basePath: spec.BasePath, collection: collectVariables(spec), plan: plan}
	project.collection.settings = plan.standingFor(spec.CredentialVariables)
	reserved := plan.reserved()

	groups := make([]groupCode, 0, len(spec.Groups))
	variables := make([]*groupVariables, 0, len(spec.Groups))
	for i, group := range spec.Groups {
		current := groupCode{groupNames: names[i], variables: newGroupVariables(reserved)}
		for j, request := range group.Requests {
			current.requests = append(current.requests, project.buildRequest(request, names[i].requests[j], current.variables))
			current.comments = append(current.comments, request.Comments)
		}
		groups = append(groups, current)
		variables = append(variables, current.variables)
	}
	separate(names, variables)

	return groups
}

func (r *Renderer) renderGroup(group groupCode, opts RenderOptions, plan authorizationPlan) ([]OutputFile, error) {
	var files []OutputFile
	add := func(kind Kind, name string, template string, data any) error {
		file, err := r.renderFile(kind, name, template, data)
		files = append(files, file)
		return err
	}

	actions := actionsTemplateData{Package: opts.Package + ".cases", ObjectName: group.object + "Actions"}
	scenario := scenarioTemplateData{
		Package:     opts.Package + ".scenarios",
		CasesImport: opts.Package + ".cases._",
		ObjectName:  group.object + "Scenario",
	}
	var steps []expression
	if len(group.variables.variables) > 0 {
		feeder := feederTemplateData{
			Package:    opts.Package + ".feeders",
			Source:     oneLine(opts.Source),
			ObjectName: group.object + "Feeder",
			ValueName:  valueName(codegen.LowerFirst(group.object)),
		}
		for _, current := range group.variables.variables {
			feeder.Entries = append(feeder.Entries, current.entry())
		}
		if err := add(KindSupport, path.Join("feeders", feeder.ObjectName+".scala"), "feeder.scala.tmpl", feeder); err != nil {
			return nil, err
		}
		scenario.FeederImport = opts.Package + ".feeders._"
		steps = append(steps, call("feed", plain(feeder.ObjectName+"."+feeder.ValueName)))
	}

	for i, request := range group.requests {
		actions.Requests = append(actions.Requests, actionsRequestTemplateData{Code: request.code(), Comments: group.comments[i]})
		steps = append(steps, call("exec", plain(actions.ObjectName+"."+request.name)))
		if request.bodyFile == "" {
			continue
		}
		files = append(files, OutputFile{
			Path:    path.Join("resources", "bodies", request.bodyFile),
			Content: []byte(request.body.String() + "\n"),
			Kind:    KindBody,
		})
	}
	scenario.Chain = formatChain("chain: ChainBuilder", steps[0], steps[1:]...)
	scenario.Scenario = formatChain("scn: ScenarioBuilder", call("scenario", plain(scalaString(group.object+" Scenario"))),
		append(plan.steps(), call("exec", plain("chain")))...)

	if err := add(KindActions, path.Join("cases", actions.ObjectName+".scala"), "actions.scala.tmpl", actions); err != nil {
		return nil, err
	}
	if err := add(KindScenario, path.Join("scenarios", scenario.ObjectName+".scala"), "scenario.scala.tmpl", scenario); err != nil {
		return nil, err
	}

	return files, nil
}

// renderAllScenario returns the scenario that runs the groups one after another.
func (r *Renderer) renderAllScenario(groups []groupCode, opts RenderOptions, plan authorizationPlan) (OutputFile, error) {
	name := allObject + "Scenario"
	data := allScenarioTemplateData{Package: opts.Package + ".scenarios", ObjectName: name}
	if !plan.empty() {
		data.CasesImport = opts.Package + ".cases._"
	}
	steps := plan.steps()
	for _, group := range groups {
		steps = append(steps, call("exec", plain("new "+group.object+"Scenario().chain")))
	}

	data.Scenario = formatChain("scn: ScenarioBuilder", call("scenario", plain(scalaString(allObject+" Scenario"))), steps...)

	return r.renderFile(KindSupport, path.Join("scenarios", name+".scala"), "all_scenario.scala.tmpl", data)
}

// renderFile returns a file made of one of the templates of scala-sbt.
func (r *Renderer) renderFile(kind Kind, name string, template string, data any) (OutputFile, error) {
	content, err := r.renderTemplate(path.Join("scala-sbt", template), data)
	if err != nil {
		return OutputFile{}, fmt.Errorf("render %s: %w", name, err)
	}

	return OutputFile{Path: name, Content: content, Kind: kind}, nil
}

func (r *Renderer) renderTemplate(name string, data any) ([]byte, error) {
	tmpl, err := template.New(path.Base(name)).Funcs(template.FuncMap{"oneLine": oneLine}).ParseFS(r.templates, name)
	if err != nil {
		return nil, err
	}

	var buf bytes.Buffer
	if err := tmpl.Execute(&buf, data); err != nil {
		return nil, err
	}

	content := buf.Bytes()
	if len(content) == 0 || content[len(content)-1] != '\n' {
		content = append(content, '\n')
	}

	return content, nil
}
