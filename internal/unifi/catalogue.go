package unifi

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"
	"unicode"
)

// Catalogue lists the endpoints in the console's own API documentation.
type Catalogue struct {
	endpoints []*Endpoint
	byID      map[string]*Endpoint
	schemas   map[string]schema
}

type Endpoint struct {
	ID          string
	Method      string
	Path        string
	Summary     string
	Description string
	Tags        []string
	Params      []Param
	response    schema
}

type Param struct {
	Name     string `json:"name"`
	In       string `json:"in"`
	Required bool   `json:"required"`
	Schema   schema `json:"schema"`
}

// Readable reports whether the client will call the endpoint.
func (e *Endpoint) Readable() bool { return e.Method == http.MethodGet }

// Catalogue loads the console's documentation, and again after a while because
// the console updates itself.
func (c *Client) Catalogue(ctx context.Context) (*Catalogue, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.catalogue != nil && time.Since(c.loadedAt) < catalogueMaxAge {
		return c.catalogue, nil
	}
	body, err := c.get(ctx, specPath, nil, maxSpecBytes)
	if err != nil {
		return nil, fmt.Errorf("loading the console's API documentation: %w", err)
	}
	cat, err := parseCatalogue(body)
	if err != nil {
		return nil, fmt.Errorf("reading the console's API documentation: %w", err)
	}
	c.catalogue, c.loadedAt = cat, time.Now()
	return cat, nil
}

func parseCatalogue(spec []byte) (*Catalogue, error) {
	type content map[string]struct {
		Schema schema `json:"schema"`
	}
	var doc struct {
		Paths map[string]map[string]json.RawMessage `json:"paths"`
		// Only schemas are shared in this document; parameters are written out.
		Components struct {
			Schemas map[string]schema `json:"schemas"`
		} `json:"components"`
	}
	if err := json.Unmarshal(spec, &doc); err != nil {
		return nil, err
	}
	cat := &Catalogue{byID: map[string]*Endpoint{}, schemas: doc.Components.Schemas}
	for path, item := range doc.Paths {
		for method, raw := range item {
			method = strings.ToUpper(method)
			switch method {
			case http.MethodGet, http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete:
			default:
				continue // Not an operation.
			}
			var op struct {
				OperationID string   `json:"operationId"`
				Summary     string   `json:"summary"`
				Description string   `json:"description"`
				Tags        []string `json:"tags"`
				Parameters  []Param  `json:"parameters"`
				Responses   map[string]struct {
					Content content `json:"content"`
				} `json:"responses"`
			}
			if err := json.Unmarshal(raw, &op); err != nil {
				return nil, fmt.Errorf("%s %s: %w", method, path, err)
			}
			cat.endpoints = append(cat.endpoints, &Endpoint{
				ID: op.OperationID, Method: method, Path: path, Summary: op.Summary,
				Description: op.Description, Tags: op.Tags, Params: op.Parameters,
				response: op.Responses["200"].Content["application/json"].Schema,
			})
		}
	}
	if len(cat.endpoints) == 0 {
		return nil, errors.New("it lists no endpoints")
	}
	slices.SortFunc(cat.endpoints, func(a, b *Endpoint) int {
		return cmp.Or(cmp.Compare(a.Path, b.Path), cmp.Compare(a.Method, b.Method))
	})
	for _, e := range cat.endpoints {
		if _, taken := cat.byID[e.ID]; taken || e.ID == "" {
			e.ID = e.Method + " " + e.Path
		}
		cat.byID[e.ID] = e
	}
	return cat, nil
}

// Find returns the endpoint with the given ID.
func (c *Catalogue) Find(id string) (*Endpoint, error) {
	if e, ok := c.byID[id]; ok {
		return e, nil
	}
	return nil, fmt.Errorf("no endpoint %q in the console's API documentation", id)
}

// Search returns the endpoints with a word that starts like any word of the
// query, best match first.
// An empty query matches everything.
func (c *Catalogue) Search(query string) []*Endpoint {
	words := splitWords(query)
	if len(words) == 0 {
		return slices.Clone(c.endpoints)
	}
	scores := map[*Endpoint]int{}
	var found []*Endpoint
	for _, e := range c.endpoints {
		title := splitWords(strings.Join(append([]string{e.ID, e.Path, e.Summary}, e.Tags...), " "))
		description := splitWords(e.Description)
		for _, w := range words {
			w = strings.TrimSuffix(w, "s") // Match singular and plural.
			startsLike := func(word string) bool { return strings.HasPrefix(word, w) }
			switch {
			case slices.ContainsFunc(title, startsLike):
				scores[e] += 3
			case slices.ContainsFunc(description, startsLike):
				scores[e]++
			}
		}
		if scores[e] > 0 {
			found = append(found, e)
		}
	}
	slices.SortStableFunc(found, func(a, b *Endpoint) int { return cmp.Compare(scores[b], scores[a]) })
	return found
}

func splitWords(s string) []string {
	return strings.FieldsFunc(strings.ToLower(s), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) })
}
