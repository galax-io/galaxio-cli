package parser

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"mime"
	"mime/multipart"
	"net/url"
	"path"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"github.com/galax-io/galaxio-cli/internal/codegen"
)

type HARParser struct {
	includeStatic bool
}

var _ Parser = (*HARParser)(nil)

func NewHARParser(includeStatic bool) *HARParser {
	return &HARParser{includeStatic: includeStatic}
}

func (p *HARParser) Parse(_ context.Context, data []byte) (*codegen.Spec, error) {
	var doc harDocument
	if err := json.Unmarshal(data, &doc); err != nil {
		return nil, fmt.Errorf("decode har document: %w", err)
	}

	spec := &codegen.Spec{
		Title:    strings.TrimSpace(firstHARPageTitle(doc.Log.Pages)),
		Version:  strings.TrimSpace(doc.Log.Version),
		BasePath: "",
	}
	if spec.Version == "" {
		spec.Version = "1.2"
	}
	if spec.Title == "" {
		spec.Title = "HAR Recording"
	}
	if len(doc.Log.Entries) == 0 {
		return nil, fmt.Errorf("decode har document: missing log.entries")
	}

	requests := make([]codegen.Request, 0, len(doc.Log.Entries))
	groupName, host := "", ""
	taken := credentials{}
	for _, entry := range doc.Log.Entries {
		if !p.includeStatic && isStaticHAREntry(entry) {
			continue
		}

		request, err := buildHARRequest(entry)
		if err != nil {
			return nil, err
		}
		if request.Name == "" {
			continue
		}
		current := harHost(entry.Request.URL)
		if groupName == "" {
			groupName, host = harGroupName(entry.Request.URL), current
		}
		if current != host {
			spec.Warnings = append(spec.Warnings,
				fmt.Sprintf("%s %s: recorded on %s, will be sent to baseUrl", request.Method, request.Path, current))
		}
		if codegen.IsForm(request.MediaType) && !slices.ContainsFunc(request.Params, isFormField) {
			spec.Warnings = append(spec.Warnings, fmt.Sprintf("%s %s: the form has no fields and is not generated", request.Method, request.Path))
		}
		taken.apply(spec, &request, takeAuthorizationHeader(&request))
		requests = append(requests, request)
	}

	if groupName == "" {
		groupName = "recording"
	}
	if len(requests) > 0 {
		spec.Groups = []codegen.Group{{
			Name:     groupName,
			Requests: requests,
		}}
	}

	return spec, nil
}

type harDocument struct {
	Log harLog `json:"log"`
}

type harLog struct {
	Version string     `json:"version"`
	Pages   []harPage  `json:"pages"`
	Entries []harEntry `json:"entries"`
}

type harPage struct {
	Title string `json:"title"`
}

type harEntry struct {
	Request  harRequest  `json:"request"`
	Response harResponse `json:"response"`
}

type harRequest struct {
	Method      string         `json:"method"`
	URL         string         `json:"url"`
	Headers     []harNameValue `json:"headers"`
	QueryString []harNameValue `json:"queryString"`
	Cookies     []harCookie    `json:"cookies"`
	PostData    *harPostData   `json:"postData"`
}

type harResponse struct {
	Status  int        `json:"status"`
	Content harContent `json:"content"`
}

type harPostData struct {
	MimeType string         `json:"mimeType"`
	Text     string         `json:"text"`
	Params   []harPostParam `json:"params"`
}

type harPostParam struct {
	Name     string `json:"name"`
	Value    string `json:"value"`
	FileName string `json:"fileName"`
}

type harContent struct {
	MimeType string `json:"mimeType"`
}

type harNameValue struct {
	Name  string `json:"name"`
	Value string `json:"value"`
}

type harCookie struct {
	Name  string `json:"name"`
	Value string `json:"value"`
}

func firstHARPageTitle(pages []harPage) string {
	for _, page := range pages {
		if strings.TrimSpace(page.Title) != "" {
			return page.Title
		}
	}
	return ""
}

func buildHARRequest(entry harEntry) (codegen.Request, error) {
	parsedURL, err := url.Parse(entry.Request.URL)
	if err != nil {
		return codegen.Request{}, fmt.Errorf("parse har request url %q: %w", entry.Request.URL, err)
	}

	request := codegen.Request{
		Method:  strings.ToUpper(entry.Request.Method),
		Path:    parsedURL.EscapedPath(),
		Name:    harRequestName(entry.Request.Method, parsedURL.Path),
		Summary: strings.TrimSpace(entry.Request.Method) + " " + parsedURL.EscapedPath(),
	}
	if request.Path == "" {
		request.Path = "/"
	}

	request.Headers = harHeaders(entry.Request.Headers)
	request.Params = append(harQuery(parsedURL, entry.Request.QueryString), secretCookies(harCookieHeader(entry.Request))...)
	addHARContent(&request, entry.Request.PostData)
	if entry.Response.Status > 0 {
		request.Responses = []codegen.Response{{
			StatusCode: strconv.Itoa(entry.Response.Status),
			Recorded:   true,
		}}
	}

	return request, nil
}

func harHeaders(headers []harNameValue) []codegen.Header {
	result := make([]codegen.Header, 0, len(headers))
	seen := make(map[string]struct{})
	for _, header := range headers {
		name := strings.TrimSpace(header.Name)
		value := strings.TrimSpace(header.Value)
		if name == "" || value == "" {
			continue
		}

		lowerName := strings.ToLower(name)
		if _, ok := seen[lowerName]; ok {
			continue
		}
		if shouldSkipHARHeader(lowerName) {
			continue
		}

		result = append(result, codegen.Header{
			Name:  name,
			Type:  "string",
			Value: codegen.Value{Text: value, Origin: codegen.OriginRecorded},
		})
		seen[lowerName] = struct{}{}
	}

	return result
}

func shouldSkipHARHeader(name string) bool {
	switch name {
	case "", "cookie", "content-length", "host", ":authority", ":method", ":path", ":scheme":
		return true
	default:
		return false
	}
}

// harCookieHeader returns the cookies of a request as the header has them. Some
// browsers record only the list, and some only the header.
func harCookieHeader(request harRequest) string {
	if len(request.Cookies) == 0 {
		for _, header := range request.Headers {
			if strings.EqualFold(strings.TrimSpace(header.Name), "Cookie") {
				return header.Value
			}
		}
	}
	names := make([]string, 0, len(request.Cookies))
	for _, cookie := range request.Cookies {
		names = append(names, cookie.Name)
	}

	return strings.Join(names, "; ")
}

// harQuery returns the query of the address, or the recorded list without one:
// the list of some recorders is encoded, and that of others is not.
func harQuery(address *url.URL, list []harNameValue) []codegen.Param {
	pairs := decodePairs(address.RawQuery)
	if len(pairs) == 0 {
		for _, param := range list {
			if name := strings.TrimSpace(param.Name); name != "" {
				pairs = append(pairs, recordedPair{name: name, value: unescape(param.Value, url.PathUnescape)})
			}
		}
	}

	return recordedParams("query", pairs, codegen.OriginRecorded)
}

// addHARContent adds what a request posts: the fields of a form as parameters,
// anything else as a body.
func addHARContent(request *codegen.Request, postData *harPostData) {
	if postData == nil {
		return
	}

	mediaType := recordedMediaType(postData.MimeType, request.Headers, strings.TrimSpace(postData.Text))
	if !codegen.IsForm(mediaType) {
		request.Body = recordedBody(postData.Text, codegen.OriginRecorded)
		if request.Body != nil {
			request.MediaType = mediaType
		}
		return
	}

	request.MediaType = mediaType
	pairs := harForm(mediaType, postData)
	request.Params = append(request.Params, recordedParams("formData", pairs, codegen.OriginRecorded)...)
}

// harForm returns the fields of a form. The parameters of a form that is encoded
// may be recorded encoded or not; its text, where it has the same fields, is
// always encoded.
func harForm(mediaType string, postData *harPostData) []recordedPair {
	var pairs []recordedPair
	inParts := codegen.BaseMediaType(mediaType) == codegen.MediaTypeMultipart
	for _, param := range postData.Params {
		if param.Name == "" {
			continue
		}
		pair := recordedPair{name: param.Name, value: param.Value, file: param.FileName != ""}
		if !inParts {
			pair.name, pair.value = unescape(param.Name, url.PathUnescape), unescape(param.Value, url.PathUnescape)
		}
		pairs = append(pairs, pair)
	}
	if inParts {
		if len(pairs) == 0 {
			return multipartPairs(mediaType, postData.Text)
		}
		return pairs
	}

	encoded := decodePairs(postData.Text)
	sameName := func(a, b recordedPair) bool { return a.name == b.name }
	if len(pairs) == 0 || slices.EqualFunc(pairs, encoded, sameName) {
		return encoded
	}

	return pairs
}

// multipartPairs returns the fields of the text of a form of parts, as many as
// can be read.
func multipartPairs(mediaType string, text string) []recordedPair {
	_, params, err := mime.ParseMediaType(mediaType)
	if err != nil {
		return nil
	}

	var pairs []recordedPair
	reader := multipart.NewReader(strings.NewReader(text), params["boundary"])
	for {
		part, err := reader.NextPart()
		if err != nil {
			return pairs
		}
		value, err := io.ReadAll(part)
		if err != nil {
			return pairs
		}
		pairs = append(pairs, recordedPair{name: part.FormName(), value: string(value), file: part.FileName() != ""})
	}
}

func isStaticHAREntry(entry harEntry) bool {
	mimeType := codegen.BaseMediaType(entry.Response.Content.MimeType)
	for _, prefix := range []string{"image/", "font/", "audio/", "video/"} {
		if strings.HasPrefix(mimeType, prefix) {
			return true
		}
	}
	for _, exact := range []string{
		"text/css",
		"text/javascript",
		"application/javascript",
		"application/x-javascript",
	} {
		if mimeType == exact {
			return true
		}
	}

	parsedURL, err := url.Parse(entry.Request.URL)
	if err != nil {
		return false
	}
	switch strings.ToLower(path.Ext(parsedURL.Path)) {
	case ".css", ".js", ".mjs", ".png", ".jpg", ".jpeg", ".gif", ".svg", ".webp", ".ico", ".woff", ".woff2", ".ttf", ".eot":
		return true
	default:
		return false
	}
}

func isFormField(param codegen.Param) bool {
	return param.In == "formData"
}

// harHost returns the host of an address with its port.
func harHost(rawURL string) string {
	parsedURL, err := url.Parse(rawURL)
	if err != nil {
		return ""
	}

	return parsedURL.Host
}

func harGroupName(rawURL string) string {
	parsedURL, err := url.Parse(rawURL)
	if err == nil {
		host := strings.TrimSpace(parsedURL.Hostname())
		if host != "" {
			return lowerCamelHAR(host)
		}
		if segment := firstMeaningfulHARSegment(parsedURL.Path); segment != "" {
			return lowerCamelHAR(segment)
		}
	}
	return "recording"
}

func harRequestName(method string, rawPath string) string {
	parts := []string{strings.ToLower(strings.TrimSpace(method))}
	parts = append(parts, meaningfulHARSegments(rawPath)...)
	if len(parts) == 1 {
		parts = append(parts, "request")
	}
	return lowerCamelHAR(strings.Join(parts, " "))
}

func firstMeaningfulHARSegment(rawPath string) string {
	segments := meaningfulHARSegments(rawPath)
	if len(segments) == 0 {
		return ""
	}
	return segments[0]
}

func meaningfulHARSegments(rawPath string) []string {
	pieces := strings.Split(rawPath, "/")
	segments := make([]string, 0, len(pieces))
	for _, piece := range pieces {
		piece = strings.TrimSpace(piece)
		if piece == "" {
			continue
		}
		lowerPiece := strings.ToLower(piece)
		if lowerPiece == "api" || versionSegmentPattern.MatchString(lowerPiece) || isNumericHARSegment(lowerPiece) {
			continue
		}
		segments = append(segments, piece)
	}
	return segments
}

func isNumericHARSegment(value string) bool {
	for _, r := range value {
		if !unicode.IsDigit(r) {
			return false
		}
	}
	return value != ""
}

// lowerCamelHAR names a request or a group after a part of an address. An
// address is no identifier, so the case of its letters separates no words.
func lowerCamelHAR(value string) string {
	return codegen.LowerCamel(strings.ToLower(value))
}
