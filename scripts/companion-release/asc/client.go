package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"slices"
	"strings"
	"time"
)

const (
	apiHost = "api.appstoreconnect.apple.com"
	apiBase = "https://" + apiHost
)

var errNotFound = errors.New("not found")

type resource struct {
	Type          string                  `json:"type"`
	ID            string                  `json:"id"`
	Attributes    map[string]any          `json:"attributes"`
	Relationships map[string]relationship `json:"relationships"`
}

type relationship struct {
	Data json.RawMessage `json:"data"`
}

type document struct {
	Data     json.RawMessage `json:"data"`
	Included []resource      `json:"included"`
	Links    struct {
		Next string `json:"next"`
	} `json:"links"`
}

type apiError struct {
	Status string `json:"status"`
	Code   string `json:"code"`
	Title  string `json:"title"`
	Detail string `json:"detail"`
	Meta   struct {
		AssociatedErrors map[string][]apiError `json:"associatedErrors"`
	} `json:"meta"`
}

type client struct {
	base   string
	host   string
	http   *http.Client
	tokens *tokenSource
}

func newClient(tokens *tokenSource) *client {
	return &client{base: apiBase, host: apiHost, http: &http.Client{Timeout: 2 * time.Minute}, tokens: tokens}
}

func (c *client) one(ctx context.Context, path string) (*resource, []resource, error) {
	doc, err := c.do(ctx, http.MethodGet, path, nil)
	if errors.Is(err, errNotFound) {
		return nil, nil, nil
	}
	if err != nil {
		return nil, nil, err
	}
	if len(doc.Data) == 0 || string(doc.Data) == "null" {
		return nil, doc.Included, nil
	}
	var r resource
	if err := json.Unmarshal(doc.Data, &r); err != nil {
		return nil, nil, fmt.Errorf("GET %s: %w", path, err)
	}
	return &r, doc.Included, nil
}

func (c *client) all(ctx context.Context, path string) ([]resource, []resource, error) {
	var items, included []resource
	for path != "" {
		doc, err := c.do(ctx, http.MethodGet, path, nil)
		if errors.Is(err, errNotFound) {
			return nil, nil, nil
		}
		if err != nil {
			return nil, nil, err
		}
		var page []resource
		if err := json.Unmarshal(doc.Data, &page); err != nil {
			return nil, nil, fmt.Errorf("GET %s: %w", path, err)
		}
		items = append(items, page...)
		included = append(included, doc.Included...)
		path = strings.TrimPrefix(doc.Links.Next, c.base)
	}
	return items, included, nil
}

func (c *client) send(ctx context.Context, method, path string, body any) (*resource, error) {
	doc, err := c.do(ctx, method, path, body)
	if err != nil {
		return nil, err
	}
	if len(doc.Data) == 0 || string(doc.Data) == "null" {
		return nil, nil
	}
	var r resource
	if err := json.Unmarshal(doc.Data, &r); err != nil {
		return nil, fmt.Errorf("%s %s: %w", method, path, err)
	}
	return &r, nil
}

func (c *client) raw(ctx context.Context, path string) ([]byte, error) {
	resp, err := c.request(ctx, http.MethodGet, path, nil)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("GET %s: %w", path, err)
	}
	if resp.StatusCode >= 300 {
		return nil, fmt.Errorf("GET %s: %s", path, describeErrors(resp.Status, data))
	}
	return data, nil
}

func (c *client) do(ctx context.Context, method, path string, body any) (document, error) {
	var doc document
	resp, err := c.request(ctx, method, path, body)
	if err != nil {
		return doc, err
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(resp.Body)
	if err != nil {
		return doc, fmt.Errorf("%s %s: %w", method, path, err)
	}
	if resp.StatusCode == http.StatusNotFound && method == http.MethodGet {
		return doc, errNotFound
	}
	if resp.StatusCode >= 300 {
		return doc, fmt.Errorf("%s %s: %s", method, path, describeErrors(resp.Status, data))
	}
	if len(data) == 0 {
		return doc, nil
	}
	if err := json.Unmarshal(data, &doc); err != nil {
		return doc, fmt.Errorf("%s %s: %w", method, path, err)
	}
	return doc, nil
}

func (c *client) request(ctx context.Context, method, path string, body any) (*http.Response, error) {
	var reader io.Reader
	if body != nil {
		data, err := json.Marshal(body)
		if err != nil {
			return nil, err
		}
		reader = bytes.NewReader(data)
	}
	if !strings.HasPrefix(path, "/") {
		return nil, fmt.Errorf("%s %s: path must start with /", method, path)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.base+path, reader)
	if err != nil {
		return nil, err
	}
	if req.URL.Host != c.host {
		return nil, fmt.Errorf("%s %s: host %q is not the API host %q", method, path, req.URL.Host, c.host)
	}
	token, err := c.tokens.Token()
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, fmt.Errorf("%s %s: %w", method, path, err)
	}
	return resp, nil
}

func describeErrors(status string, data []byte) string {
	var body struct {
		Errors []apiError `json:"errors"`
	}
	if json.Unmarshal(data, &body) != nil || len(body.Errors) == 0 {
		return status + " " + string(data)
	}
	parts := make([]string, 0, len(body.Errors))
	for _, e := range body.Errors {
		parts = append(parts, fmt.Sprintf("%s %s: %s", e.Status, e.Code, e.Detail))
		for _, path := range slices.Sorted(maps.Keys(e.Meta.AssociatedErrors)) {
			for _, a := range e.Meta.AssociatedErrors[path] {
				parts = append(parts, fmt.Sprintf("blocker %s: %s", a.Code, a.Detail))
			}
		}
	}
	return strings.Join(parts, "; ")
}

func ref(kind, id string) map[string]any {
	return map[string]any{"data": map[string]any{"type": kind, "id": id}}
}

func optionalRef(kind, id string) map[string]any {
	if id == "" {
		return map[string]any{"data": nil}
	}
	return ref(kind, id)
}

func (r *resource) str(key string) string {
	if r == nil {
		return ""
	}
	v, ok := r.Attributes[key].(string)
	if !ok {
		return ""
	}
	return v
}

func (r *resource) rel(name string) string {
	if r == nil {
		return ""
	}
	rel, ok := r.Relationships[name]
	if !ok || len(rel.Data) == 0 {
		return ""
	}
	var data struct {
		ID string `json:"id"`
	}
	if json.Unmarshal(rel.Data, &data) != nil {
		return ""
	}
	return data.ID
}
