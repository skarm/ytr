package ytr

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"strconv"
	"strings"

	"github.com/skarm/ytr/internal/httpheader"
)

type linkState struct{ angle, quoted, escaped bool }

// NextLink reads Link rel=next, including multiple Link headers and relation
// lists. It returns an untrusted URL; Paginate validates it before sending auth.
// An empty next reference points back to this page and returns ErrPaginationCycle.
// Links with an anchor parameter are ignored; anchor contexts are unsupported.
func (r *Response) NextLink() (string, error) {
	var next string

	for _, header := range r.Header.Values("Link") {
		links, err := splitLinks(header)
		if err != nil {
			return "", err
		}

		for _, link := range links {
			if strings.Trim(link, " \t") == "" {
				continue
			}

			target, err := parseNextLink(link)
			if err != nil {
				return "", err
			}

			if target == "" {
				continue
			}

			if next != "" {
				return "", errors.New("ytr: multiple next links")
			}

			next = target
		}
	}

	return next, nil
}

// Paginate visits JSON responses of GET operations and POST search/list
// operations. It follows same-resource Link headers or X-Total-Pages. The HTTP
// method and JSON body are preserved on every page. Cursor-in-body APIs remain
// explicit calls: their pagination conventions differ. Return ErrStopPagination
// from visit to finish successfully. Path parameters follow catalog order.
func (c *Client) Paginate(ctx context.Context, name OperationName, args []string, body any, visit func(*Response) error, options ...CallOption) error {
	operation, err := LookupOperation(name)
	if err != nil {
		return err
	}

	if visit == nil || !operation.SupportsPagination() {
		return fmt.Errorf("%w: pagination needs a read-only JSON operation and visitor", ErrOperationKind)
	}

	if operation.Request == "none" && body != nil {
		return fmt.Errorf("%w: %s does not accept a request body", ErrOperationKind, operation.Name)
	}

	path, err := renderPath(operation.Path, args)
	if err != nil {
		return err
	}

	data, err := encodeJSON(body)
	if err != nil {
		return err
	}

	opts, err := optionsFor(options)
	if err != nil {
		return err
	}

	return c.visitPages(ctx, operation.Method, path, data, opts, visit)
}

func (c *Client) visitPages(ctx context.Context, method, path string, body []byte, options callOptions, visit func(*Response) error) error {
	seen := map[string]bool{}

	for {
		key := options.query.Encode()
		if seen[key] {
			return ErrPaginationCycle
		}

		seen[key] = true

		response, err := c.jsonRequest(ctx, method, path, body, options)
		if err != nil {
			return err
		}

		if err = visit(response); err != nil {
			return paginationVisitorError(err)
		}

		next, err := c.nextQuery(response, path, options.query)
		if err != nil {
			return err
		}

		if next == nil {
			return nil
		}

		options.query = next
	}
}

func (c *Client) nextQuery(response *Response, path string, current url.Values) (url.Values, error) {
	link, err := response.NextLink()
	if err != nil {
		return nil, err
	}

	if link != "" {
		return c.safeNextQuery(path, link)
	}

	return numberedNext(response.Header.Get("X-Total-Pages"), current)
}

func (c *Client) safeNextQuery(path, link string) (url.Values, error) {
	if strings.HasPrefix(link, c.base.Host+"/") {
		link = c.base.Scheme + "://" + link
	}

	relative, err := url.Parse(link)
	if err != nil {
		return nil, ErrUnsafeLink
	}

	base, err := url.Parse(c.base.String() + path)
	if err != nil {
		return nil, err
	}

	next := base.ResolveReference(relative)
	if next.Scheme != base.Scheme || !strings.EqualFold(next.Hostname(), base.Hostname()) || originPort(next) != originPort(base) {
		return nil, ErrUnsafeLink
	}

	if !sameResource(next, base) {
		return nil, ErrUnsafeLink
	}

	query, err := url.ParseQuery(next.RawQuery)
	if err != nil {
		return nil, fmt.Errorf("%w: invalid pagination query: %w", ErrUnsafeLink, err)
	}

	return query, nil
}

// RFC 9110 section 4.3.1 normalizes omitted ports and leading zeros.
func originPort(u *url.URL) string {
	if port := u.Port(); port != "" {
		return strings.TrimLeft(port, "0")
	}

	if u.Scheme == "https" {
		return "443"
	}

	return "80"
}

func (s *linkState) separator(ch byte) bool {
	if s.escaped {
		s.escaped = false
		return false
	}

	if s.quoted {
		return s.inQuote(ch)
	}

	switch ch {
	case '<':
		s.angle = true
	case '>':
		s.angle = false
	case '"':
		s.quoted = true
	case ',':
		return !s.angle
	}

	return false
}

func (s *linkState) inQuote(ch byte) bool {
	if ch == '\\' {
		s.escaped = true
	}

	if ch == '"' {
		s.quoted = false
	}

	return false
}

func parseNextLink(link string) (string, error) {
	link = strings.Trim(link, " \t")

	end := strings.IndexByte(link, '>')
	if !strings.HasPrefix(link, "<") || end < 1 || strings.ContainsAny(link[1:end], " \t\r\n<\"\\") {
		return "", errors.New("ytr: malformed Link header")
	}

	params, err := parseLinkParameters(link[end+1:])
	if err != nil {
		return "", fmt.Errorf("ytr: malformed Link parameters: %w", err)
	}

	if params.anchored {
		return "", nil
	}

	for relation := range strings.SplitSeq(params.relation, " ") {
		if strings.EqualFold(relation, "next") {
			if end == 1 {
				return "", ErrPaginationCycle
			}

			return link[1:end], nil
		}
	}

	return "", nil
}

type linkParameters struct {
	relation string
	anchored bool
}

func parseLinkParameters(raw string) (linkParameters, error) {
	parameters, err := splitLinkParameters(raw)
	if err != nil {
		return linkParameters{}, err
	}

	var (
		values      linkParameters
		hasRelation bool
	)

	for _, parameter := range parameters {
		name, rawValue, hasValue := strings.Cut(parameter, "=")

		name = strings.ToLower(strings.Trim(name, " \t"))
		if !httpheader.ValidToken(name) {
			return linkParameters{}, errors.New("invalid Link parameter name")
		}

		value := ""

		if hasValue {
			var err error

			value, err = parseLinkParameterValue(rawValue)
			if err != nil {
				return linkParameters{}, err
			}
		}

		// Validate every parameter, but retain only the first rel and
		// the presence of anchor (including a bare anchor).
		switch name {
		case "anchor":
			values.anchored = true
		case "rel":
			if !hasRelation {
				values.relation, hasRelation = value, true
			}
		}
	}

	return values, nil
}

// Link uses HTTP token/quoted-string syntax, including quoted-pair escapes.
// Extended attribute names remain distinct; rel* and anchor* are unsupported.
func parseLinkParameterValue(raw string) (string, error) {
	raw = strings.Trim(raw, " \t")
	if raw == "" {
		return "", errors.New("empty Link parameter value")
	}

	if raw[0] != '"' {
		if !httpheader.ValidToken(raw) {
			return "", errors.New("invalid Link parameter token")
		}

		return raw, nil
	}

	var value strings.Builder

	for index := 1; index < len(raw); index++ {
		ch := raw[index]
		if ch == '"' {
			if index != len(raw)-1 {
				return "", errors.New("bytes after quoted Link parameter")
			}

			return value.String(), nil
		}

		if ch == '\\' {
			index++
			if index == len(raw) {
				return "", errors.New("incomplete Link quoted pair")
			}

			ch = raw[index]
		}

		// Both qdtext and quoted-pair permit HTAB, SP, visible bytes and
		// obs-text. Quotes and backslashes were already handled above.
		if ch != '\t' && (ch < 32 || ch == 127) {
			return "", errors.New("invalid quoted Link parameter byte")
		}

		value.WriteByte(ch)
	}

	return "", errors.New("unterminated quoted Link parameter")
}

func splitLinkParameters(raw string) ([]string, error) {
	raw = strings.Trim(raw, " \t")
	if raw == "" {
		return nil, nil
	}

	if raw[0] != ';' {
		return nil, errors.New("missing Link parameter separator")
	}

	var parameters []string

	start := 1
	quoted, escaped := false, false

	for index := 1; index < len(raw); index++ {
		switch {
		case escaped:
			escaped = false
		case quoted && raw[index] == '\\':
			escaped = true
		case raw[index] == '"':
			quoted = !quoted
		case !quoted && raw[index] == ';':
			parameters = append(parameters, strings.Trim(raw[start:index], " \t"))
			start = index + 1
		}
	}

	if quoted {
		return nil, errors.New("unterminated Link parameter")
	}

	return append(parameters, strings.Trim(raw[start:], " \t")), nil
}

func splitLinks(header string) ([]string, error) {
	var result []string

	start := 0

	state := linkState{}
	for i := range len(header) {
		if state.separator(header[i]) {
			result = append(result, header[start:i])
			start = i + 1
		}
	}

	if state.angle || state.quoted {
		return nil, errors.New("ytr: unterminated Link header")
	}

	return append(result, header[start:]), nil
}

// SupportsPagination reports whether Client.Paginate accepts this operation.
// It does not guarantee that the server will return pagination headers.
func (o Operation) SupportsPagination() bool {
	if o.Response != "json" || o.Request == "multipart" {
		return false
	}

	return o.Method == "GET" || o.Method == "POST" && (strings.HasSuffix(o.Path, "/_search") || strings.HasSuffix(o.Path, "/_list"))
}

func paginationVisitorError(err error) error {
	if errors.Is(err, ErrStopPagination) {
		return nil
	}

	return err
}

func sameResource(next, base *url.URL) bool {
	return next.User == nil && next.Fragment == "" && next.Opaque == "" && next.EscapedPath() == base.EscapedPath()
}

func numberedNext(raw string, current url.Values) (url.Values, error) {
	if raw == "" {
		return nil, nil
	}

	total, err := strconv.Atoi(raw)
	if err != nil || total < 0 {
		return nil, errors.New("ytr: invalid X-Total-Pages header")
	}

	page, err := currentPage(current.Get("page"))
	if err != nil {
		return nil, err
	}

	if page >= total {
		return nil, nil
	}

	next := cloneValues(current)
	next.Set("page", strconv.Itoa(page+1))

	return next, nil
}

func currentPage(raw string) (int, error) {
	if raw == "" {
		return 1, nil
	}

	page, err := strconv.Atoi(raw)
	if err != nil || page < 1 {
		return 0, errors.New("ytr: invalid page number")
	}

	return page, nil
}
