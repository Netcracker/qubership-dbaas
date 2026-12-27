/*
Copyright 2026.

Licensed under the Apache License, Version 2.0 (the "License");
you may not use this file except in compliance with the License.
You may obtain a copy of the License at

    http://www.apache.org/licenses/LICENSE-2.0

Unless required by applicable law or agreed to in writing, software
distributed under the License is distributed on an "AS IS" BASIS,
WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
See the License for the specific language governing permissions and
limitations under the License.
*/

// Package client provides an HTTP client for the dbaas-aggregator REST API.
package client

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/go-resty/resty/v2"
	"github.com/netcracker/qubership-core-lib-go-error-handling/v3/tmf"
	"github.com/netcracker/qubership-core-lib-go/v3/context-propagation/baseproviders/xrequestid"
	"github.com/netcracker/qubership-core-lib-go/v3/context-propagation/ctxhelper"
	"github.com/netcracker/qubership-core-lib-go/v3/logging"
	"github.com/netcracker/qubership-core-lib-go/v3/security/tokensource"
	"github.com/netcracker/qubership-dbaas/dbaas-operator/internal/requestcontext"
)

const defaultTimeout = 30 * time.Second

var log = logging.GetLogger("dbaas-operator/aggregator-client")

// AggregatorClient is an HTTP client for the dbaas-aggregator REST API.
// It authenticates in one of two mutually exclusive modes, selected at
// construction to mirror the aggregator's M2M_AUTH_MODE setting:
//   - M2M (Bearer): a Kubernetes projected service account token with audience
//     "dbaas", fetched fresh on every request via the tokensource library;
//   - Basic Auth: a username/password pair loaded from the mounted security
//     Secret, hot-swappable at runtime via SetCredentials.
//
// It is safe for concurrent use.
type AggregatorClient struct {
	rc *resty.Client
	// getToken is set in M2M mode and nil in Basic Auth mode.
	getToken func(ctx context.Context) (string, error)
	// creds holds the Basic Auth pair in Basic Auth mode; nil in M2M mode.
	creds atomic.Pointer[credentials]
}

// credentials holds the HTTP Basic Auth pair as an immutable value, swapped
// atomically on credential reload.
type credentials struct {
	username, password string
}

// NewAggregatorClient creates a new AggregatorClient.
//
//   - baseURL — base URL of dbaas-aggregator without a trailing slash
//     (e.g. "http://dbaas-aggregator:8080").
//
// The client fetches a fresh Kubernetes service account token with audience
// "dbaas" on every outgoing request from the projected volume mounted at
// /var/run/secrets/tokens/dbaas/token. The pod deployment must include a
// projected volume with serviceAccountToken.audience=dbaas at that path.
func NewAggregatorClient(baseURL string) *AggregatorClient {
	return newClient(baseURL, func(ctx context.Context) (string, error) {
		return tokensource.GetAudienceToken(ctx, tokensource.AudienceDBaaS)
	})
}

// NewClientWithTokenFunc creates an AggregatorClient that uses the given function
// to obtain a Bearer token on every request. Intended for use in tests where the
// global tokensource state (projected volume file) is not available.
func NewClientWithTokenFunc(baseURL string, getToken func(ctx context.Context) (string, error)) *AggregatorClient {
	return newClient(baseURL, getToken)
}

// NewBasicAuthClient creates an AggregatorClient that authenticates with HTTP
// Basic Auth. Used when M2M token auth is disabled (M2M_AUTH_MODE=legacy),
// in which case the aggregator rejects Bearer tokens and expects Basic credentials.
// The credentials can be hot-swapped at runtime via SetCredentials, so a mounted
// Secret update is picked up without a pod restart.
func NewBasicAuthClient(baseURL, username, password string) *AggregatorClient {
	c := newClient(baseURL, nil)
	c.creds.Store(&credentials{username: username, password: password})
	return c
}

// SetCredentials atomically replaces the Basic Auth credentials used for all
// subsequent requests. Safe for concurrent use.
func (c *AggregatorClient) SetCredentials(username, password string) {
	c.creds.Store(&credentials{username: username, password: password})
}

// newClient is the internal constructor used in package-level tests. A non-nil
// getToken selects M2M (Bearer) mode; nil selects Basic Auth mode, in which case
// the caller must seed credentials via creds.Store / SetCredentials.
func newClient(baseURL string, getToken func(ctx context.Context) (string, error)) *AggregatorClient {
	c := &AggregatorClient{getToken: getToken}

	c.rc = resty.New().
		SetBaseURL(baseURL).
		SetTimeout(defaultTimeout).
		SetHeader("Accept", "application/json").
		// Suppress resty's per-request "Using Basic Auth in HTTP mode is not
		// secure, use HTTPS" warning. Operator→aggregator traffic is in-cluster
		// and Basic Auth over HTTP is the intended default (M2M_AUTH_MODE=legacy),
		// so the warning is pure noise logged on every call (incl. the rotation poll loop).
		SetDisableWarn(true).
		OnBeforeRequest(func(_ *resty.Client, r *resty.Request) error {
			if err := applyRequestContext(r); err != nil {
				return err
			}

			// M2M mode — fetch a fresh dbaas-audience token per request.
			if c.getToken != nil {
				token, err := c.getToken(r.Context())
				if err != nil {
					return fmt.Errorf("get dbaas audience token: %w", err)
				}
				r.SetAuthToken(token)
				return nil
			}
			// Basic Auth mode — apply the currently loaded credentials.
			if cr := c.creds.Load(); cr != nil {
				r.SetBasicAuth(cr.username, cr.password)
			}
			return nil
		})

	return c
}

// applyRequestContext copies the serializable request context (X-Request-Id and
// the other registered providers) onto an outgoing request. It returns a
// *RequestContextError when the context carries no request ID or propagation
// does not produce the X-Request-Id header, so that a broken wiring surfaces as
// InvalidConfiguration instead of an untraceable call.
func applyRequestContext(r *resty.Request) error {
	if _, err := requestcontext.RequestID(r.Context()); err != nil {
		return &RequestContextError{Cause: err}
	}
	if err := ctxhelper.AddSerializableContextData(r.Context(), func(name, value string) {
		r.SetHeader(name, value)
	}); err != nil {
		return &RequestContextError{Cause: fmt.Errorf("serialize request context: %w", err)}
	}
	if r.Header.Get(xrequestid.X_REQUEST_ID_HEADER_NAME) == "" {
		return &RequestContextError{Cause: fmt.Errorf(
			"serialization did not add required header %s; verify that request-ID propagation is not restricted",
			xrequestid.X_REQUEST_ID_HEADER_NAME)}
	}
	return nil
}

// doRequest sends method+path to the aggregator through the shared resty client
// (so the auth OnBeforeRequest hook applies), with ctx, an optional JSON body, and
// an optional prep hook to tweak the request (e.g. query params). It returns the
// response only when its status is in okCodes; otherwise an *AggregatorError. It
// centralizes the transport + status-check boilerplate shared by every endpoint;
// per-endpoint semantics (verb, OK codes, whether/what to decode) stay at the call site.
func (c *AggregatorClient) doRequest(
	ctx context.Context, method, path string, body any, prep func(*resty.Request), okCodes ...int,
) (*resty.Response, error) {
	r := c.rc.R().SetContext(ctx)
	if body != nil {
		r.SetBody(body)
	}
	if prep != nil {
		prep(r)
	}
	debugEnabled := log.GetLevel() >= logging.LvlDebug
	if debugEnabled {
		log.DebugC(ctx, "Sending aggregator request method=%s path=%s query=%q body=%s",
			method, path, r.QueryParam.Encode(), jsonForLog(body))
	}
	start := time.Now()
	resp, err := r.Execute(method, path)
	if debugEnabled {
		switch {
		case err != nil:
			log.DebugC(ctx, "Aggregator request failed method=%s path=%s duration=%s error=%v",
				method, path, time.Since(start), err)
		default:
			log.DebugC(ctx, "Received aggregator response method=%s path=%s status=%d duration=%s body=%s",
				method, path, resp.StatusCode(), time.Since(start), maskJSONPasswords(resp.Body()))
		}
	}
	if err != nil {
		return nil, err
	}
	if slices.Contains(okCodes, resp.StatusCode()) {
		return resp, nil
	}
	return nil, newAggregatorError(resp)
}

func jsonForLog(body any) string {
	if body == nil {
		return "null"
	}
	raw, err := json.Marshal(body)
	if err != nil {
		return fmt.Sprintf("marshal failed: %v", err)
	}
	return maskJSONPasswords(raw)
}

func maskJSONPasswords(raw []byte) string {
	if len(raw) == 0 {
		return "null"
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var v any
	if err := dec.Decode(&v); err != nil {
		return string(raw)
	}
	maskPasswordValues(v)
	out, err := json.Marshal(v)
	if err != nil {
		return string(raw)
	}
	return string(out)
}

func maskPasswordValues(v any) {
	switch t := v.(type) {
	case map[string]any:
		for k, child := range t {
			if strings.EqualFold(k, "password") {
				t[k] = "***"
				continue
			}
			maskPasswordValues(child)
		}
	case []any:
		for _, child := range t {
			maskPasswordValues(child)
		}
	}
}

// decodeInto unmarshals an aggregator response body into a *T.
//
// When allowEmpty is true an empty body yields the zero value — the declarative
// apply/operation-status endpoints may legitimately return a success status with
// no payload. When allowEmpty is false an empty body is a decode error: callers
// that always expect a JSON object (get-by-classifier, the changed-databases feed)
// must NOT treat an empty 200 as a valid zero value. For the feed in particular a
// zero value reads as "no rotation history" and would seed the poller cursor at
// epoch, triggering a full replay instead of a retry. label names the endpoint.
//
// When useNumber is true JSON numbers decode as json.Number rather than float64.
// The changed-databases feed needs this so large integers in a classifier
// identity field keep their exact value, matching the precision-preserving
// ClassifierFlatMap on the controller side (otherwise the poller's index key
// would diverge for such databases and the rotation would be silently missed).
func decodeInto[T any](body []byte, label string, allowEmpty, useNumber bool) (*T, error) {
	var result T
	if len(body) == 0 {
		if allowEmpty {
			return &result, nil
		}
		return nil, fmt.Errorf("decode %s response: empty body", label)
	}
	dec := json.NewDecoder(bytes.NewReader(body))
	if useNumber {
		dec.UseNumber()
	}
	if err := dec.Decode(&result); err != nil {
		return nil, fmt.Errorf("decode %s response: %w", label, err)
	}
	return &result, nil
}

// ApplyConfig posts a declarative payload to POST /api/declarations/v1/apply.
//
// The caller constructs the payload with the appropriate kind/subKind/spec for
// the resource (InternalDatabase or DatabaseAccessPolicy).
//
// Return semantics:
//   - response.TrackingID != "" → operation is asynchronous (HTTP 202 from the
//     aggregator); call GetOperationStatus to poll for completion.
//   - response.TrackingID == "" → operation completed synchronously (HTTP 200);
//     inspect response.Conditions for the outcome.
//   - error (*AggregatorError) → non-2xx response; IsSpecRejection() distinguishes
//     a permanent spec error (400/403/409/410/422) from a transient failure.
func (c *AggregatorClient) ApplyConfig(ctx context.Context, payload *DeclarativePayload) (*DeclarativeResponse, error) {
	resp, err := c.doRequest(ctx, http.MethodPost, "/api/declarations/v1/apply", payload, nil,
		http.StatusOK, http.StatusAccepted)
	if err != nil {
		return nil, err
	}
	return decodeInto[DeclarativeResponse](resp.Body(), "apply", true, false)
}

// GetOperationStatus polls the status of an asynchronous operation.
//
// The trackingId is obtained from a previous ApplyConfig call.  The caller
// should keep calling this method while the returned Status is TaskStateInProgress.
//
// Returns *AggregatorError on non-2xx.
func (c *AggregatorClient) GetOperationStatus(ctx context.Context, trackingID string) (*DeclarativeResponse, error) {
	resp, err := c.doRequest(ctx, http.MethodGet,
		fmt.Sprintf("/api/declarations/v1/operation/%s/status", trackingID), nil, nil,
		http.StatusOK)
	if err != nil {
		return nil, err
	}
	return decodeInto[DeclarativeResponse](resp.Body(), "operation status", true, false)
}

// RegisterExternalDatabase sends a PUT request to register an externally managed
// database at PUT /api/v3/dbaas/{namespace}/databases/registration/externally_manageable.
//
// The namespace argument is used in the URL path and must match
// req.Classifier["namespace"].
//
// The call is synchronous; no polling is needed.
// Returns *AggregatorError on non-2xx.
func (c *AggregatorClient) RegisterExternalDatabase(ctx context.Context, namespace string, req *ExternalDatabaseRequest) error {
	_, err := c.doRequest(ctx, http.MethodPut,
		fmt.Sprintf("/api/v3/dbaas/%s/databases/registration/externally_manageable", namespace), req, nil,
		http.StatusOK, http.StatusCreated)
	return err
}

// CreateDatabase materializes (get-or-create) a logical database for the given classifier at
// PUT /api/v3/dbaas/{namespace}/databases — the same call a microservice's dbaas client makes at
// runtime. The operator uses it to materialize a concrete {scope=tenant, tenantId} database for a
// pinned tenant InternalDatabase or a Tenant registration.
//
// The aggregator answers 200/201 when the database is ready and 202 Accepted when it started
// creating it asynchronously — in that case the body carries no usable credentials (password is
// null and the requested role is absent), so the caller must retry rather than treat the call as
// done. pending reports that case; the response body is otherwise not needed.
//
// Returns *AggregatorError on any other non-2xx.
func (c *AggregatorClient) CreateDatabase(ctx context.Context, namespace string, req *CreateDatabaseRequest) (pending bool, err error) {
	resp, err := c.doRequest(ctx, http.MethodPut,
		fmt.Sprintf("/api/v3/dbaas/%s/databases", namespace), req, nil,
		http.StatusOK, http.StatusCreated, http.StatusAccepted)
	if err != nil {
		return false, err
	}
	return resp.StatusCode() == http.StatusAccepted, nil
}

// ListDatabases returns every logical database in the namespace.
// GET /api/v3/dbaas/{namespace}/databases/list
// Returns *AggregatorError on non-2xx.
func (c *AggregatorClient) ListDatabases(ctx context.Context, namespace string) ([]DatabaseRecord, error) {
	resp, err := c.doRequest(ctx, http.MethodGet,
		fmt.Sprintf("/api/v3/dbaas/%s/databases/list", namespace), nil, nil,
		http.StatusOK)
	if err != nil {
		return nil, err
	}
	// useNumber preserves large integer classifier values when the classifier
	// is sent back unchanged in a delete request.
	dbs, err := decodeInto[[]DatabaseRecord](resp.Body(), "list databases", false, true)
	if err != nil {
		return nil, err
	}
	return *dbs, nil
}

// DeleteDatabase drops one logical database identified by its classifier.
// DELETE /api/v3/dbaas/{namespace}/databases/{type}
// The aggregator answers 200 when the database is absent, so deletion is
// idempotent. Returns *AggregatorError on non-2xx.
func (c *AggregatorClient) DeleteDatabase(ctx context.Context, namespace, dbType string, req *DeleteDatabaseRequest) error {
	_, err := c.doRequest(ctx, http.MethodDelete,
		fmt.Sprintf("/api/v3/dbaas/%s/databases/%s", namespace, url.PathEscape(dbType)), req, nil,
		http.StatusOK, http.StatusNotFound)
	return err
}

// RegisterPhysicalDatabase registers or updates a physical database at
// PUT /api/v3/dbaas/{type}/physical_databases/{phydbid}?internalMigration=true.
// dbType and physicalDatabaseID come from the adapter, so they are path-escaped.
//
// The aggregator answers 201 for a new registration and 200 for an existing one,
// whether it had to write anything. It answers 202 Accepted when the
// reported roles need a role migration of existing logical databases; the
// request is then parked until the migration completes, and accepted reports
// that case. internalMigration=true asks the aggregator to run that migration
// itself, so the 202 body is not decoded.
//
// Returns *AggregatorError on any other non-2xx.
func (c *AggregatorClient) RegisterPhysicalDatabase(
	ctx context.Context, dbType, physicalDatabaseID string, req *PhysicalDatabaseRegistrationRequest,
) (accepted bool, err error) {
	resp, err := c.doRequest(ctx, http.MethodPut,
		fmt.Sprintf("/api/v3/dbaas/%s/physical_databases/%s", url.PathEscape(dbType), url.PathEscape(physicalDatabaseID)),
		req,
		func(r *resty.Request) { r.SetQueryParam("internalMigration", "true") },
		http.StatusOK, http.StatusCreated, http.StatusAccepted)
	if err != nil {
		return false, err
	}
	return resp.StatusCode() == http.StatusAccepted, nil
}

// ApplyMicroserviceBalancingRules sends on-microservice balancing rules to
// PUT /api/v3/dbaas/{namespace}/physical_databases/rules/onMicroservices.
func (c *AggregatorClient) ApplyMicroserviceBalancingRules(ctx context.Context, namespace string, req []OnMicroserviceRuleRequest) error {
	_, err := c.doRequest(ctx, http.MethodPut,
		fmt.Sprintf("/api/v3/dbaas/%s/physical_databases/rules/onMicroservices", namespace), req, nil,
		http.StatusOK, http.StatusCreated)
	return err
}

// ApplyNamespaceBalancingRule sends one namespace balancing rule to
// PUT /api/v3/dbaas/{namespace}/physical_databases/balancing/rules/{ruleName}.
func (c *AggregatorClient) ApplyNamespaceBalancingRule(ctx context.Context, namespace, ruleName string, req *NamespaceBalancingRuleRequest) error {
	_, err := c.doRequest(ctx, http.MethodPut,
		fmt.Sprintf("/api/v3/dbaas/%s/physical_databases/balancing/rules/%s", namespace, ruleName), req, nil,
		http.StatusOK, http.StatusCreated)
	return err
}

// DeleteNamespaceBalancingRule deletes one namespace balancing rule with
// DELETE /api/v3/dbaas/{namespace}/physical_databases/balancing/rules/{ruleName}.
func (c *AggregatorClient) DeleteNamespaceBalancingRule(ctx context.Context, namespace, ruleName string) error {
	_, err := c.doRequest(ctx, http.MethodDelete,
		fmt.Sprintf("/api/v3/dbaas/%s/physical_databases/balancing/rules/%s", namespace, ruleName), nil, nil,
		http.StatusOK, http.StatusNoContent, http.StatusNotFound)
	return err
}

// ApplyPermanentBalancingRules sends permanent balancing rules to
// PUT /api/v3/dbaas/balancing/rules/permanent.
func (c *AggregatorClient) ApplyPermanentBalancingRules(ctx context.Context, req []PermanentBalancingRuleRequest) error {
	_, err := c.doRequest(ctx, http.MethodPut, "/api/v3/dbaas/balancing/rules/permanent", req, nil,
		http.StatusOK, http.StatusCreated)
	return err
}

// DeletePermanentBalancingRules deletes permanent balancing rules with
// DELETE /api/v3/dbaas/balancing/rules/permanent.
func (c *AggregatorClient) DeletePermanentBalancingRules(ctx context.Context, req []PermanentBalancingRuleDeleteRequest) error {
	_, err := c.doRequest(ctx, http.MethodDelete, "/api/v3/dbaas/balancing/rules/permanent", req, nil,
		http.StatusOK, http.StatusNoContent)
	return err
}

// GetDatabaseByClassifier fetches connection properties for a database.
// POST /api/v3/dbaas/{namespace}/databases/get-by-classifier/{dbType}
// Returns *AggregatorError on non-2xx.
func (c *AggregatorClient) GetDatabaseByClassifier(
	ctx context.Context, namespace, dbType string, req *GetByClassifierRequest,
) (*DatabaseResponseSingleCP, error) {
	resp, err := c.doRequest(ctx, http.MethodPost,
		fmt.Sprintf("/api/v3/dbaas/%s/databases/get-by-classifier/%s", namespace, dbType), req, nil,
		http.StatusOK)
	if err != nil {
		return nil, err
	}
	return decodeInto[DatabaseResponseSingleCP](resp.Body(), "get-by-classifier", false, false)
}

// ListCompositeStructures fetches every composite structure registered in the
// aggregator. GET /api/composite/v1/structures
// The aggregator has no lookup by member namespace, and fetching by id only finds
// a composite by its baseline, so membership checks need the full list.
// Returns *AggregatorError on non-2xx.
func (c *AggregatorClient) ListCompositeStructures(ctx context.Context) ([]CompositeStructure, error) {
	resp, err := c.doRequest(ctx, http.MethodGet, "/api/composite/v1/structures", nil, nil, http.StatusOK)
	if err != nil {
		return nil, err
	}
	structures, err := decodeInto[[]CompositeStructure](resp.Body(), "composite structures", false, false)
	if err != nil {
		return nil, err
	}
	return *structures, nil
}

// GetChangedSince fetches databases whose credentials changed (password rotation
// or restore) strictly after the given keyset cursor, ordered by (lastRotatedAt,
// id). GET /api/v3/dbaas/databases/changed?sinceTs={iso}&sinceId={uuid}&limit={n}
//
// Pass cursor=nil on the first call to receive only the current high-water mark
// (an empty Items list) — use it to seed the cursor without replaying history.
// limit <= 0 lets the aggregator apply its default page size.
// Requires the caller identity to hold the CLUSTER_OPERATOR role.
// Returns *AggregatorError on non-2xx.
func (c *AggregatorClient) GetChangedSince(ctx context.Context, cursor *ChangeCursor, limit int) (*ChangedDatabasesResponse, error) {
	resp, err := c.doRequest(ctx, http.MethodGet, "/api/v3/dbaas/databases/changed", nil,
		func(r *resty.Request) {
			if cursor != nil {
				r.SetQueryParam("sinceTs", cursor.LastRotatedAt.UTC().Format(time.RFC3339Nano))
				r.SetQueryParam("sinceId", cursor.ID)
			}
			if limit > 0 {
				r.SetQueryParam("limit", strconv.Itoa(limit))
			}
		},
		http.StatusOK)
	if err != nil {
		return nil, err
	}
	// useNumber=true: keep large integers in a classifier identity field exact so
	// the poller's index key matches the precision-preserving controller side.
	return decodeInto[ChangedDatabasesResponse](resp.Body(), "changed-databases", false, true)
}

func newAggregatorError(resp *resty.Response) *AggregatorError {
	code, message := parseTmf(resp.Body())
	return &AggregatorError{
		StatusCode: resp.StatusCode(),
		Body:       string(resp.Body()),
		TmfCode:    code,
		TmfMessage: message,
	}
}

// parseTmf extracts the TMF error code and message from an error response body.
// Both are empty when the body is not a TMF error response.
func parseTmf(body []byte) (code, message string) {
	var tmfResp tmf.Response
	if json.Unmarshal(body, &tmfResp) != nil {
		return "", ""
	}
	return tmfResp.Code, tmfResp.Message
}
