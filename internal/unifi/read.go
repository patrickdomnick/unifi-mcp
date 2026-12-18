package unifi

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"regexp"
	"strings"
)

// maxResultBytes keeps one result well within what a model can take in.
const maxResultBytes = 50_000

// Result is a response with credentials removed.
type Result struct {
	Data any
	// TotalCount is set for lists.
	TotalCount *int64
	// NextOffset is set if a list has more items.
	NextOffset *int64
}

var pathValue = regexp.MustCompile(`^[A-Za-z0-9_-]+$`)

// Read calls one endpoint of the catalogue. params holds both path and query
// parameters. It refuses endpoints that are not listed or not reads.
func (c *Client) Read(ctx context.Context, id string, params map[string]string) (*Result, error) {
	cat, err := c.Catalogue(ctx)
	if err != nil {
		return nil, err
	}
	e, err := cat.Find(id)
	if err != nil {
		return nil, err
	}
	if !e.Readable() {
		return nil, fmt.Errorf("refused: %s is a %s request and this server only reads", e.ID, e.Method)
	}
	path, query, err := e.request(params)
	if err != nil {
		return nil, err
	}
	body, err := c.get(ctx, apiBase+path, query, maxResponseBytes)
	if err != nil {
		return nil, err
	}
	dec := json.NewDecoder(bytes.NewReader(body))
	dec.UseNumber() // Keeps large numbers exact.
	var data any
	if err := dec.Decode(&data); err != nil {
		return nil, err
	}
	// Voucher codes let anyone who has them onto the guest network.
	voucher := strings.Contains(e.Path, "/hotspot/vouchers")
	return paged(redact(data, voucher))
}

func (e *Endpoint) request(params map[string]string) (string, url.Values, error) {
	path, query := e.Path, url.Values{}
	known := map[string]bool{}
	for _, p := range e.Params {
		known[p.Name] = true
		value, given := params[p.Name]
		switch {
		case !given && p.Required:
			return "", nil, fmt.Errorf("parameter %s is required", p.Name)
		case !given:
		case p.In == "path":
			if !pathValue.MatchString(value) {
				return "", nil, fmt.Errorf("parameter %s may only hold letters, digits, - and _", p.Name)
			}
			path = strings.ReplaceAll(path, "{"+p.Name+"}", value)
		case p.In == "query":
			query.Set(p.Name, value)
		}
	}
	for name := range params {
		if !known[name] {
			return "", nil, fmt.Errorf("%s has no parameter %q", e.ID, name)
		}
	}
	return path, query, nil
}

// paged recognises the list format of the API and cuts a list that is too long,
// so that the caller can continue at NextOffset.
func paged(data any) (*Result, error) {
	page, _ := data.(map[string]any)
	items, isList := page["data"].([]any)
	offset, hasOffset := number(page["offset"])
	total, hasTotal := number(page["totalCount"])
	if !isList || !hasOffset || !hasTotal {
		if b, err := json.Marshal(data); err != nil {
			return nil, err
		} else if len(b) > maxResultBytes {
			return nil, fmt.Errorf("the result is too long to return: %d bytes, the limit is %d", len(b), maxResultBytes)
		}
		return &Result{Data: data}, nil
	}

	size, kept := 0, 0
	for _, item := range items {
		b, err := json.Marshal(item)
		if err != nil {
			return nil, err
		}
		if size += len(b) + 1; size > maxResultBytes {
			break
		}
		kept++
	}
	if kept == 0 && len(items) > 0 {
		return nil, fmt.Errorf("the item at offset %d is too long to return, the limit is %d bytes", offset, maxResultBytes)
	}
	res := &Result{Data: items[:kept], TotalCount: &total}
	if next := offset + int64(kept); kept > 0 && next < total {
		res.NextOffset = &next
	}
	return res, nil
}

func number(v any) (int64, bool) {
	n, ok := v.(json.Number)
	if !ok {
		return 0, false
	}
	i, err := n.Int64()
	return i, err == nil
}
