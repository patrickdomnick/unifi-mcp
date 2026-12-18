package unifi

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
)

const (
	planTTL         = 5 * time.Minute
	maxPendingPlans = 64
)

var (
	// ErrWritesDisabled is returned when a write operation is attempted while ALLOW_WRITES is false.
	ErrWritesDisabled = errors.New("writes are disabled (set ALLOW_WRITES=true to enable)")
	// ErrPlanNotFound is returned when apply_write references an unknown or already-used plan ID.
	ErrPlanNotFound = errors.New("write plan not found or already applied")
	// ErrPlanExpired is returned when apply_write references a plan past its expiration time.
	ErrPlanExpired = errors.New("write plan has expired; call unifi_plan_write again")
)

// WritePlan describes a staged UniFi write operation waiting for explicit user approval.
type WritePlan struct {
	PlanID      string            `json:"plan_id"`
	EndpointID  string            `json:"endpoint_id"`
	API         APITier           `json:"api"`
	Method      string            `json:"method"`
	Path        string            `json:"path"`
	Query       map[string]string `json:"query,omitempty"`
	Body        any               `json:"body,omitempty"`
	Summary     string            `json:"summary"`
	Destructive bool              `json:"destructive"`
	RiskNote    string            `json:"risk_note,omitempty"`
	CreatedAt   time.Time         `json:"created_at"`
	ExpiresAt   time.Time         `json:"expires_at"`
}

// ApplyResult holds the sanitized response from applying an approved write plan.
type ApplyResult struct {
	PlanID     string  `json:"plan_id"`
	EndpointID string  `json:"endpoint_id"`
	API        APITier `json:"api"`
	Method     string  `json:"method"`
	Path       string  `json:"path"`
	Data       any     `json:"data"`
	Truncated  bool    `json:"truncated,omitempty"`
	Hint       string  `json:"hint,omitempty"`
}

type pendingPlan struct {
	plan         WritePlan
	ep           Endpoint
	resolvedPath string
	query        url.Values
	body         any
}

type planStore struct {
	mu    sync.Mutex
	plans map[string]pendingPlan
	now   func() time.Time
}

func newPlanStore() *planStore {
	return &planStore{
		plans: make(map[string]pendingPlan),
		now:   time.Now,
	}
}

func (s *planStore) put(ep Endpoint, resolvedPath string, query url.Values, body any, displayQuery map[string]string, displayBody any) (WritePlan, error) {
	idBytes := make([]byte, 16)
	if _, err := rand.Read(idBytes); err != nil {
		return WritePlan{}, fmt.Errorf("generating plan ID: %w", err)
	}
	id := hex.EncodeToString(idBytes)

	s.mu.Lock()
	defer s.mu.Unlock()

	now := s.now().UTC()
	s.pruneExpiredLocked(now)
	if len(s.plans) >= maxPendingPlans {
		return WritePlan{}, errors.New("too many pending write plans; wait for existing plans to expire or apply them")
	}

	wp := WritePlan{
		PlanID:      id,
		EndpointID:  ep.ID,
		API:         ep.API,
		Method:      ep.Method,
		Path:        resolvedPath,
		Query:       displayQuery,
		Body:        displayBody,
		Summary:     ep.Summary,
		Destructive: ep.Destructive,
		RiskNote:    ep.RiskNote,
		CreatedAt:   now,
		ExpiresAt:   now.Add(planTTL),
	}

	clonedQuery := make(url.Values, len(query))
	for k, vals := range query {
		clonedQuery[k] = append([]string(nil), vals...)
	}

	s.plans[id] = pendingPlan{
		plan:         wp,
		ep:           cloneEndpoint(ep),
		resolvedPath: resolvedPath,
		query:        clonedQuery,
		body:         body,
	}
	return wp, nil
}

func (s *planStore) take(planID string) (pendingPlan, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	now := s.now().UTC()
	item, ok := s.plans[planID]
	if !ok {
		return pendingPlan{}, ErrPlanNotFound
	}
	delete(s.plans, planID)
	if now.After(item.plan.ExpiresAt) {
		return pendingPlan{}, ErrPlanExpired
	}
	return item, nil
}

func (s *planStore) pruneExpiredLocked(now time.Time) {
	for id, item := range s.plans {
		if now.After(item.plan.ExpiresAt) {
			delete(s.plans, id)
		}
	}
}

// PlanWrite validates and stages an allowlisted write operation without mutating UniFi.
func (c *Client) PlanWrite(ctx context.Context, endpointID string, opts CallOptions) (WritePlan, error) {
	if !c.WritesEnabled() {
		return WritePlan{}, ErrWritesDisabled
	}

	ep, ok := LookupWriteEndpoint(endpointID)
	if !ok {
		if _, isRead := LookupReadEndpoint(endpointID); isRead {
			return WritePlan{}, fmt.Errorf("%w: %s is a read-only endpoint; use unifi_call", ErrWriteNotAllowed, endpointID)
		}
		return WritePlan{}, fmt.Errorf("%w: %q is not in the write allowlist", ErrWriteNotAllowed, endpointID)
	}

	switch ep.Method {
	case http.MethodDelete:
		if opts.Body != nil {
			return WritePlan{}, fmt.Errorf("%w: DELETE endpoint %s does not accept a request body", ErrInvalidParam, ep.ID)
		}
	case http.MethodPost, http.MethodPut, http.MethodPatch:
		if opts.Body == nil {
			return WritePlan{}, fmt.Errorf("%w: %s endpoint %s requires a JSON body", ErrInvalidParam, ep.Method, ep.ID)
		}
	}

	var storedBody any
	var displayBody any
	if opts.Body != nil {
		rawBytes, err := json.Marshal(opts.Body)
		if err != nil {
			return WritePlan{}, fmt.Errorf("%w: invalid request body: %v", ErrInvalidParam, err)
		}
		if err := json.Unmarshal(rawBytes, &storedBody); err != nil {
			return WritePlan{}, fmt.Errorf("%w: invalid JSON body: %v", ErrInvalidParam, err)
		}
		displayBody = Sanitize(storedBody, c.apiKey.Reveal())
	}

	pathParams, err := c.resolvePathParams(ctx, ep, opts.PathParams)
	if err != nil {
		return WritePlan{}, err
	}
	resolvedPath, err := buildPath(ep.Path, ep.PathParams, pathParams)
	if err != nil {
		return WritePlan{}, err
	}

	query := url.Values{}
	var displayQuery map[string]string
	if len(opts.Query) > 0 {
		displayQuery = make(map[string]string, len(opts.Query))
		for k, v := range opts.Query {
			k = strings.TrimSpace(k)
			if k != "" {
				query.Set(k, v)
				displayQuery[k] = c.scrubText(v)
			}
		}
		if len(displayQuery) == 0 {
			displayQuery = nil
		} else {
			maps.Copy(displayQuery, displayQuery)
		}
	}

	return c.plans.put(ep, resolvedPath, query, storedBody, displayQuery, displayBody)
}

// ApplyWrite executes a previously staged write plan exactly once.
func (c *Client) ApplyWrite(ctx context.Context, planID string, maxBytes int) (ApplyResult, error) {
	if !c.WritesEnabled() {
		return ApplyResult{}, ErrWritesDisabled
	}
	planID = strings.TrimSpace(planID)
	if planID == "" {
		return ApplyResult{}, fmt.Errorf("%w: plan_id is required", ErrInvalidParam)
	}

	item, err := c.plans.take(planID)
	if err != nil {
		return ApplyResult{}, err
	}

	c.log.Info("applying approved write plan",
		"plan_id", item.plan.PlanID,
		"endpoint_id", item.plan.EndpointID,
		"method", item.plan.Method,
		"path", item.plan.Path,
	)

	decoded, err := c.doWriteJSON(ctx, item.ep.ID, item.ep.Method, item.ep.Path, item.resolvedPath, item.query, item.body)
	if err != nil {
		return ApplyResult{}, err
	}

	shaped := ShapeResponse(decoded, item.ep, CallOptions{MaxBytes: maxBytes})
	return ApplyResult{
		PlanID:     item.plan.PlanID,
		EndpointID: item.plan.EndpointID,
		API:        item.plan.API,
		Method:     item.plan.Method,
		Path:       item.plan.Path,
		Data:       shaped.Data,
		Truncated:  shaped.Truncated,
		Hint:       shaped.Hint,
	}, nil
}
