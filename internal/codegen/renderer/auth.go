package renderer

import (
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/galax-io/galaxio-cli/internal/codegen"
)

// authorizationPlan is what the authorization of a project reads and signs.
type authorizationPlan struct {
	// settings are the names of the settings in the order of their first use, and
	// held those of them that go into the session.
	settings []string
	held     []string
	// tokens are the signatures, each once.
	tokens []signedToken
}

// signedToken is a JWT and the attribute of the session it is put in.
type signedToken struct {
	signature codegen.Signature
	attribute string
}

// planAuthorization reads what the requests are sent with.
func planAuthorization(groups []codegen.Group) authorizationPlan {
	var plan authorizationPlan
	add := func(list []string, names ...string) []string {
		for _, name := range names {
			if !slices.Contains(list, name) {
				list = append(list, name)
			}
		}
		return list
	}
	for _, group := range groups {
		for _, request := range group.Requests {
			authorization := request.Authorization
			switch {
			case authorization == nil:
			case authorization.Signature == nil:
				plan.settings = add(plan.settings, authorization.Settings...)
				plan.held = add(plan.held, authorization.Settings...)
			default:
				signature := *authorization.Signature
				plan.settings = add(add(plan.settings, signature.Settings...), signature.Key)
				plan.held = add(plan.held, signature.Settings...)
				if plan.token(signature) < 0 {
					plan.tokens = append(plan.tokens, signedToken{signature: signature})
				}
			}
		}
	}

	taken := setOf(plan.settings...)
	for i := range plan.tokens {
		plan.tokens[i].attribute = freeName("jwt", func(name string) bool {
			_, found := taken[name]
			return found
		})
		taken[plan.tokens[i].attribute] = struct{}{}
	}

	return plan
}

func (p authorizationPlan) empty() bool {
	return len(p.settings) == 0
}

// token returns the place of the token of a signature, or -1.
func (p authorizationPlan) token(signature codegen.Signature) int {
	return slices.IndexFunc(p.tokens, func(current signedToken) bool {
		return current.signature.Algorithm == signature.Algorithm && current.signature.Header == signature.Header &&
			current.signature.Payload == signature.Payload && current.signature.Key == signature.Key
	})
}

// attributes returns the attributes of the session that a request is sent with.
func (p authorizationPlan) attributes(authorization codegen.Authorization) []string {
	if authorization.Signature == nil {
		return authorization.Settings
	}

	return []string{p.tokens[p.token(*authorization.Signature)].attribute}
}

// reserved returns the names of the session that authorize fills.
func (p authorizationPlan) reserved() map[string]struct{} {
	reserved := setOf(p.held...)
	for _, token := range p.tokens {
		reserved[token.attribute] = struct{}{}
	}

	return reserved
}

// standingFor returns the variables of the source that a value of the session
// stands for.
func (p authorizationPlan) standingFor(variables map[string]string) map[string]string {
	result := make(map[string]string, len(variables))
	for variable, setting := range variables {
		if slices.Contains(p.held, setting) {
			result[variable] = setting
		}
	}

	return result
}

// steps returns what a scenario does before its requests.
func (p authorizationPlan) steps() []expression {
	if p.empty() {
		return nil
	}

	return []expression{call("exec", plain(authObject+"Actions.authorize"))}
}

// authNames are the names AuthActions is written with.
var authNames = setOf("authorize", "exec", "getStringParam", "jwt")

// authValueName returns a name as a value of AuthActions can have it.
func authValueName(name string) string {
	_, own := authNames[name]
	if _, reserved := reservedNames[name]; own || reserved || codegen.IsScalaWord(name) {
		return name + "Value"
	}

	return name
}

// signingKeys are the readers of the private keys of picatinny, by the
// beginning of the algorithm.
var signingKeys = map[string]string{"RS": "JwtKeys.rsaPrivateKeyFromFile", "ES": "JwtKeys.ecPrivateKeyFromFile"}

// authActions returns the code of AuthActions, the zero value without settings.
func (p authorizationPlan) authActions() authActionsTemplateData {
	if p.empty() {
		return authActionsTemplateData{}
	}

	names := make([]string, 0, len(p.held)+len(p.tokens))
	taken := make(map[string]struct{}, cap(names))
	add := func(name string) {
		name = freeName(name, func(name string) bool {
			_, found := taken[name]
			return found
		})
		taken[name] = struct{}{}
		names = append(names, name)
	}
	for _, setting := range p.held {
		add(authValueName(setting))
	}
	for _, token := range p.tokens {
		add(token.attribute + "Token")
	}

	data := authActionsTemplateData{Signs: len(p.tokens) > 0}
	width := widest(names)
	define := func(name string, value string) {
		data.Values = append(data.Values, "private val "+padded(name, width)+" = "+value)
	}
	attributes := make([]string, 0, len(p.held))
	for i, setting := range p.held {
		define(names[i], "getStringParam("+scalaString(setting)+")")
		attributes = append(attributes, scalaString(setting))
	}

	var steps []string
	if len(attributes) > 0 {
		var builder strings.Builder
		builder.WriteString("exec(\n    _.setAll(\n")
		for i, attribute := range attributes {
			builder.WriteString("      " + padded(attribute, widest(attributes)) + " -> " + names[i] + ",\n")
		}
		builder.WriteString("    ),\n  )")
		steps = append(steps, builder.String())
	}
	for i, token := range p.tokens {
		name := names[len(p.held)+i]
		define(name, signer(token.signature))
		steps = append(steps, "exec(_.setJwt("+name+", "+scalaString(token.attribute)+"))")
	}
	data.Authorize = strings.Join(steps, ".")

	return data
}

// signer returns the code of the JWT of a signature.
func signer(signature codegen.Signature) string {
	key := "getStringParam(" + scalaString(signature.Key) + ")"
	if reader, found := signingKeys[signature.Algorithm[:2]]; found {
		key = reader + "(" + key + ")"
	}
	header := ".defaultHeader"
	if signature.Header != "" {
		header = "\n    .header(" + scalaString(signature.Header) + ")"
	}

	return "jwt(" + scalaString(signature.Algorithm) + ", " + key + ")" + header + "\n    .payload(" + scalaString(signature.Payload) + ")"
}

// addAuthorization adds the authorization of the request, whose values are
// attributes of the session.
func (r *requestCode) addAuthorization(authorization codegen.Authorization) {
	values := make([]fragments, 0, len(r.attributes))
	for _, attribute := range r.attributes {
		values = append(values, fragments{{variable: &variable{name: attribute}}})
	}
	switch authorization.Kind {
	case codegen.AuthorizationBasic:
		r.add("basicAuth", values...)
	case codegen.AuthorizationQuery:
		r.add("queryParam", r.literalText("query", authorization.Name, authorization.Name), values[0])
	default:
		value := append(r.literalText("header", authorization.Name, authorization.Prefix), values[0]...)
		r.add("header", r.literalText("header", authorization.Name, authorization.Name), value)
	}
}

func widest(names []string) int {
	width := 0
	for _, name := range names {
		width = max(width, utf8.RuneCountInString(name))
	}

	return width
}

func padded(name string, width int) string {
	return name + strings.Repeat(" ", width-utf8.RuneCountInString(name))
}
