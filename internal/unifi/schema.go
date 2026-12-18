package unifi

import (
	"encoding/json"
	"fmt"
	"maps"
	"reflect"
	"slices"
	"strings"
)

// schema is a JSON Schema as found in the OpenAPI document.
type schema map[string]any

const (
	maxShapeDepth = 8
	maxShapeBytes = 24_000
)

// ResponseShape outlines what an endpoint returns: field names with a short text
// on each value. Deeply nested parts are left out if it would get too long.
func (c *Catalogue) ResponseShape(e *Endpoint) any {
	for depth := maxShapeDepth; ; depth-- {
		shape := c.shape(e.response, depth, nil)
		if b, err := json.Marshal(shape); depth == 1 || err == nil && len(b) <= maxShapeBytes {
			return shape
		}
	}
}

func (c *Catalogue) shape(s schema, depth int, seen []string) any {
	if name := refName(s); name != "" {
		target, ok := c.schemas[name]
		if !ok || slices.Contains(seen, name) {
			return "object, see " + name
		}
		return c.shape(target, depth, append(slices.Clip(seen), name))
	}

	fields := c.fields(s, nil)
	variants := c.variants(s, fields)
	extra, _ := s["additionalProperties"].(map[string]any)
	items, isArray := s["items"].(map[string]any)
	var choices []any
	for _, key := range []string{"oneOf", "anyOf"} {
		list, _ := s[key].([]any)
		choices = append(choices, list...)
	}
	nested := len(fields)+len(variants)+len(extra)+len(choices) > 0
	switch {
	case !nested && !isArray:
		return scalar(s)
	case depth == 0:
		return "not expanded here"
	case isArray:
		return []any{c.shape(items, depth, seen)}
	}

	out := map[string]any{}
	for name, field := range fields {
		out[name] = c.shape(field, depth-1, seen)
	}
	for value, own := range variants {
		v := map[string]any{}
		for name, field := range own {
			v[name] = c.shape(field, depth-1, seen)
		}
		out["(if "+value+")"] = v
	}
	if len(extra) > 0 {
		out["(any key)"] = c.shape(extra, depth-1, seen)
	}
	for i, choice := range choices {
		if m, ok := choice.(map[string]any); ok {
			out[fmt.Sprintf("(option %d)", i+1)] = c.shape(m, depth-1, seen)
		}
	}
	return out
}

// fields merges the properties of a schema with those it takes over via allOf.
func (c *Catalogue) fields(s schema, seen []string) map[string]schema {
	out := map[string]schema{}
	if name := refName(s); name != "" {
		if slices.Contains(seen, name) {
			return out
		}
		return c.fields(c.schemas[name], append(slices.Clip(seen), name))
	}
	parts, _ := s["allOf"].([]any)
	for _, part := range parts {
		if m, ok := part.(map[string]any); ok {
			maps.Copy(out, c.fields(m, seen))
		}
	}
	props, _ := s["properties"].(map[string]any)
	for name, p := range props {
		if m, ok := p.(map[string]any); ok {
			out[name] = m
		}
	}
	return out
}

// variants returns, for each value of the discriminator field, the fields that
// differ from the common ones. The subtypes name their parent, not the other way
// round, so without this step their fields would be missing.
func (c *Catalogue) variants(s schema, common map[string]schema) map[string]map[string]schema {
	disc, _ := s["discriminator"].(map[string]any)
	mapping, _ := disc["mapping"].(map[string]any)
	field, _ := disc["propertyName"].(string)
	out := map[string]map[string]schema{}
	for value, ref := range mapping {
		own := c.fields(schema{"$ref": ref}, nil)
		maps.DeleteFunc(own, func(name string, f schema) bool { return reflect.DeepEqual(common[name], f) })
		out[field+"="+value] = own
	}
	return out
}

func refName(s schema) string {
	ref, _ := s["$ref"].(string)
	return strings.TrimPrefix(ref, "#/components/schemas/")
}

func scalar(s schema) string {
	text := "any"
	if t, ok := s["type"]; ok {
		text = fmt.Sprint(t)
	}
	if f, ok := s["format"].(string); ok {
		text += " (" + f + ")"
	}
	if enum, ok := s["enum"].([]any); ok {
		text += fmt.Sprintf(", one of %v", enum)
	}
	if d, ok := s["description"].(string); ok {
		text += ": " + d
	}
	return text
}
