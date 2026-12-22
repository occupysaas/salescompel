package platform

import (
	"crypto/rand"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"salescompel/internal/duplicates"
	"salescompel/internal/metadata"
	"salescompel/internal/records"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	apicontract "salescompel/api"
)

const apiVersion = "v65.0"
const apiBase = "/services/data/" + apiVersion + "/"

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	if status != 204 {
		_ = json.NewEncoder(w).Encode(v)
	}
}
func writeError(w http.ResponseWriter, err error) {
	var api *APIError
	if !errors.As(err, &api) {
		api = &APIError{Status: 500, Code: "SERVER_UNAVAILABLE", Message: "Request failed"}
	}
	writeJSON(w, api.Status, api.List())
}
func body(r *http.Request) (map[string]any, error) {
	data := map[string]any{}
	dec := json.NewDecoder(r.Body)
	dec.UseNumber()
	start, err := dec.Token()
	if err != nil || start != json.Delim('{') {
		return nil, invalid("JSON_PARSER_ERROR", "Expected a JSON object")
	}
	// Preserve member order until case-insensitive duplicates have collapsed.
	keys := map[string]string{}
	for dec.More() {
		token, err := dec.Token()
		if err != nil {
			return nil, invalid("JSON_PARSER_ERROR", "Invalid JSON member")
		}
		key, ok := token.(string)
		if !ok {
			return nil, invalid("JSON_PARSER_ERROR", "Invalid JSON member")
		}
		var value any
		if err := dec.Decode(&value); err != nil {
			return nil, invalid("JSON_PARSER_ERROR", "Invalid JSON value")
		}
		// foldKey matches strings.EqualFold, including Unicode simple folds.
		folded := foldKey(key)
		if previous, ok := keys[folded]; ok {
			delete(data, previous)
		}
		keys[folded] = key
		data[key] = value
	}
	if end, err := dec.Token(); err != nil || end != json.Delim('}') {
		return nil, invalid("JSON_PARSER_ERROR", "Invalid JSON object")
	}

	var trailing any
	if dec.Decode(&trailing) != io.EOF {
		return nil, invalid("JSON_PARSER_ERROR", "Unexpected trailing JSON")
	}
	return data, nil
}
func method(w http.ResponseWriter, r *http.Request, allowed ...string) bool {
	for _, m := range allowed {
		if r.Method == m {
			return true
		}
	}
	w.Header().Set("Allow", strings.Join(allowed, ", "))
	writeError(w, problem(405, "METHOD_NOT_ALLOWED", "Unsupported method"))
	return false
}
func NewHandler(s *Store, assetDir string) http.Handler {
	return NewHandlerWithOptions(s, assetDir, Options{})
}
func NewHandlerWithOptions(s *Store, assetDir string, o Options) http.Handler {
	if o.PublicURL != "" {
		if _, err := rand.Read(o.sessionRequestKey[:]); err != nil {
			panic("session request key: " + err.Error())
		}
	}
	o.throttleLog = newThrottleLog(o.now)
	o.forwardedIgnored = new(sync.Once)
	candidateRoutes := setupRoutes(o)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// CLI joins its trailing-slash instance URL with absolute service paths.
		// Preserve RawPath so encoded slashes inside external IDs remain data.
		requestPath := "/" + strings.TrimLeft(r.URL.Path, "/")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Content-Security-Policy", "default-src 'self'; script-src 'self'; style-src 'self'; img-src 'self' data:; connect-src 'self'; frame-ancestors 'none'; base-uri 'self'")
		if servePreAuth(s, o, w, r, requestPath) {
			return
		}
		if r.URL.Path == "/healthz" {
			if !method(w, r, "GET") {
				return
			}
			ctx, cancel := timeBound(r)
			defer cancel()
			if err := s.pool.Ping(ctx); err != nil {
				writeError(w, problem(503, "SERVER_UNAVAILABLE", "Database unavailable"))
				return
			}
			writeJSON(w, 200, map[string]any{"status": "ok"})
			return
		}
		if !strings.HasPrefix(requestPath, "/services/") && !(o.PublicURL != "" && strings.HasPrefix(requestPath, "/id/")) {
			if assetDir == "" {
				http.NotFound(w, r)
				return
			}
			if !method(w, r, "GET", "HEAD") {
				return
			}
			if r.URL.Path == "/" {
				http.ServeFile(w, r, filepath.Join(assetDir, "index.html"))
				return
			}
			// Never generate directory listings of the built asset tree.
			if strings.HasSuffix(r.URL.Path, "/") {
				http.NotFound(w, r)
				return
			}
			http.FileServer(http.Dir(assetDir)).ServeHTTP(w, r)
			return
		}
		ctx, cancel := timeBound(r)
		defer cancel()
		ctx = records.WithRequestTime(ctx, time.Now())
		if header := r.Header.Get("Sforce-Duplicate-Rule-Header"); header != "" {
			ctx = duplicates.WithOptions(ctx, duplicates.ParseHeader(header))
		}
		r = r.WithContext(ctx)
		if strings.HasPrefix(requestPath, soapPartnerPrefix) {
			servePartnerSOAP(s, o, w, r)
			return
		}
		if strings.HasPrefix(requestPath, soapPrefix) {
			// The session is in the SOAP header, not a bearer token.
			serveSOAP(s, o, w, r)
			return
		}
		limit := int64(1 << 20)
		if strings.HasPrefix(requestPath, deployRequestPath) {
			limit = restBodyLimit()
		} else if bulkUploadRoute(r, requestPath) {
			limit = bulkBodyLimit
		}
		r.Body = http.MaxBytesReader(w, r.Body, limit)
		auth := r.Header.Get("Authorization")
		token := ""
		if strings.HasPrefix(auth, "Bearer ") {
			token = strings.TrimPrefix(auth, "Bearer ")
		}
		p, err := s.AuthenticateAt(ctx, token, o.now())
		if err != nil {
			writeError(w, err)
			return
		}
		if o.refuseUser(w, p, func(code, msg string) { writeError(w, problem(http.StatusTooManyRequests, code, msg)) }) {
			return
		}
		path := strings.TrimSuffix("/"+strings.TrimLeft(r.URL.EscapedPath(), "/"), "/")
		class := routeData
		if path == "/services/oauth2/userinfo" || strings.HasPrefix(path, "/id/") {
			class = routeIdentity
		}
		if !scopeAllows(p, class) {
			writeError(w, problem(403, "INSUFFICIENT_ACCESS", "Insufficient access"))
			return
		}
		if strings.HasPrefix(path, "/id/") {
			handleIdentity(p, o, w, r)
			return
		}
		if path == "/services/data" || strings.HasPrefix(path, "/services/data/") {
			// Before the charge: a user without API access can't use up
			// the tenant's allowance.
			if e := requireAPIEnabled(p, r); e != nil {
				writeError(w, e)
				return
			}
			if refused := chargeRequests(ctx, s, p, w, 1); refused != nil {
				writeError(w, refused)
				return
			}
		}
		if path == apicontract.CandidateOpenAPIPath {
			if method(w, r, "GET") {
				w.Header().Set("Content-Type", apicontract.CandidateOpenAPIContentType)
				w.WriteHeader(http.StatusOK)
				if _, wErr := io.WriteString(w, apicontract.CandidateOpenAPI()); wErr != nil {
					return
				}
			}
			return
		}
		if path == "/services/data" {
			if method(w, r, "GET") {
				writeJSON(w, 200, []any{map[string]any{"version": "65.0", "label": "SalesCompel candidate", "url": strings.TrimSuffix(apiBase, "/")}})
			}
			return
		}
		if path == "/services/oauth2/userinfo" {
			if method(w, r, "GET") {
				info := map[string]any{"user_id": p.User, "organization_id": p.Tenant, "preferred_username": p.User, "username": p.User}
				if p.Username != "" {
					info["organization_id"] = orgID(p.Tenant)
					info["username"], info["preferred_username"] = p.Username, p.Username
					info["sub"] = identityURL(p, o)
				}
				writeJSON(w, 200, info)
			}
			return
		}
		// The pinned CLI uses v51.0 for this discovery call only. Writes to
		// the caller's own User record take the record route below.
		if path == "/services/data/v51.0/sobjects/User/"+p.User || path == apiBase+"sobjects/User/"+p.User && r.Method == "GET" {
			if method(w, r, "GET") {
				username := p.User
				if p.Username != "" {
					username = p.Username
				}
				writeJSON(w, 200, map[string]any{"Id": p.User, "Username": username, "Name": p.User, "LanguageLocaleKey": "en_US", "LocaleSidKey": "en_US", "TimeZoneSidKey": "UTC", "Email": p.User + "@example.invalid"})
			}
			return
		}
		if path == strings.TrimSuffix(apiBase, "/") {
			if method(w, r, "GET") {
				writeJSON(w, 200, map[string]string{"sobjects": apiBase + "sobjects", "query": apiBase + "query", "recent": apiBase + "recent", "search": apiBase + "search", "parameterizedSearch": apiBase + "parameterizedSearch", "openapi": apicontract.CandidateOpenAPIPath, "composite": apiBase + "composite", "actions": apiBase + "actions", "process": apiBase + "process", "graphql": apiBase + "graphql"})
			}
			return
		}
		if !strings.HasPrefix(path, apiBase) {
			writeError(w, problem(404, "NOT_FOUND", "Unsupported API version or resource"))
			return
		}
		parts := strings.Split(strings.TrimPrefix(path, apiBase), "/")
		for i, part := range parts {
			decoded, decodeErr := url.PathUnescape(part)
			if decodeErr != nil || !utf8.ValidString(decoded) || strings.ContainsRune(decoded, 0) {
				writeError(w, invalid("INVALID_FIELD", "Invalid URL encoding"))
				return
			}
			parts[i] = decoded
		}
		if sourceMemberDescribe(parts) {
			writeError(w, problem(404, "NOT_FOUND", "The requested resource does not exist"))
			return
		}
		if parts[0] == "metadata" && len(parts) >= 2 && parts[1] == "deployRequest" && len(parts) <= 3 {
			id := ""
			if len(parts) == 3 {
				id = parts[2]
			}
			serveDeployRequest(s, p, w, r, id)
			return
		}
		if parts[0] == "limits" && len(parts) == 1 {
			serveLimits(s, o, w, r, p.Tenant)
			return
		}
		catalog, e := s.Catalog(ctx, p)
		if e != nil {
			writeError(w, e)
			return
		}
		p.Catalog = &catalog
		ctx = records.WithAutoAssign(ctx, autoAssignHeader(r))
		if parts[0] == "composite" && (len(parts) == 1 ||
			len(parts) == 2 && (parts[1] == "graph" || parts[1] == "batch") ||
			len(parts) <= 3 && parts[1] == "tree") {
			serveComposite(s, ctx, p, w, r, parts)
			return
		}
		if parts[0] == "actions" {
			serveActions(s, ctx, p, o, w, r, parts)
			return
		}
		if parts[0] == "process" && len(parts) == 2 && parts[1] == "approvals" {
			serveProcessApprovals(s, ctx, p, w, r)
			return
		}
		if parts[0] == "search" || parts[0] == "parameterizedSearch" {
			serveSearch(s, ctx, p, w, r, parts)
			return
		}
		if parts[0] == "recent" {
			serveRecent(s, ctx, p, w, r, parts)
			return
		}
		if parts[0] == "query" || parts[0] == "queryAll" {
			serveQuery(s, ctx, p, w, r, parts)
			return
		}
		if parts[0] == "graphql" && len(parts) == 1 {
			serveGraphQL(s, ctx, p, w, r)
			return
		}
		if parts[0] == "jobs" {
			serveJobs(s, ctx, p, w, r, parts)
			return
		}
		if parts[0] == "composite" && len(parts) >= 2 && parts[1] == "sobjects" {
			serveCollections(s, ctx, p, w, r, parts)
			return
		}
		if parts[0] == "sobjects" && len(parts) >= 3 && parts[2] == "listviews" {
			serveListViews(s, ctx, p, w, r, parts, false)
			return
		}
		if len(parts) == 3 && parts[0] == "candidate" && parts[1] == "leads" && parts[2] == "permissions" {
			serveLeadPermissions(s, ctx, p, w, r)
			return
		}
		if len(parts) == 3 && parts[0] == "candidate" && parts[1] == "email" && parts[2] == "settings" {
			serveEmailSettings(s, ctx, p, o, w, r)
			return
		}
		if len(parts) == 4 && parts[0] == "candidate" && parts[1] == "leads" && parts[3] == "convert" {
			serveLeadConvert(s, ctx, p, w, r, parts[2])
			return
		}
		if len(parts) >= 2 && parts[0] == "candidate" && candidateRoutes[parts[1]] != nil {
			candidateRoutes[parts[1]](s, p, w, r, parts[2:])
			return
		}
		if parts[0] == "candidate" && len(parts) >= 2 && len(parts) <= 3 && parts[1] == "recyclebin" {
			serveRecycleBin(s, ctx, p, w, r, parts)
			return
		}
		if parts[0] == "candidate" && len(parts) >= 2 && (parts[1] == "reports" || parts[1] == "analytics") {
			serveReports(s, ctx, p, w, r, parts)
			return
		}
		if parts[0] == "candidate" && len(parts) >= 2 && parts[1] == "dashboards" {
			serveDashboards(s, ctx, p, w, r, parts)
			return
		}
		if parts[0] == "candidate" && len(parts) >= 4 && parts[1] == "sobjects" && parts[3] == "listviews" {
			if r.Method == "GET" && (len(parts) == 4 || len(parts) == 5) {
				serveCandidateListViewDefinitions(s, ctx, p, w, r, parts)
			} else {
				serveListViews(s, ctx, p, w, r, parts, true)
			}
			return
		}
		if parts[0] == "candidate" && len(parts) == 4 && parts[1] == "sobjects" && parts[3] == "storedFields" {
			// Candidate-only: stored-not-enforced definitions are never described.
			if !method(w, r, "GET") {
				return
			}
			definition, lookupErr := catalog.Object(parts[2])
			if lookupErr != nil || !records.Readable(p, definition.Name) { // D33-02
				writeError(w, problem(404, "NOT_FOUND", "Object not found"))
				return
			}
			stored := []metadata.StoredField{}
			for _, sf := range catalog.Stored {
				if sf.Object == definition.Name && !sf.Live { // a live formula field is described instead
					stored = append(stored, sf)
				}
			}
			writeJSON(w, 200, map[string]any{"storedFields": stored})
			return
		}
		if parts[0] == "candidate" && len(parts) == 4 && parts[1] == "sobjects" && parts[3] == "defaultValues" {
			serveDefaultValues(s, ctx, p, w, r, parts[2])
			return
		}
		if parts[0] == "candidate" && len(parts) == 4 && parts[1] == "sobjects" && parts[3] == "rollups" {
			serveRollups(s, ctx, p, w, r, parts[2])
			return
		}
		if parts[0] != "sobjects" {
			writeError(w, problem(404, "NOT_FOUND", "Resource not implemented by this candidate"))
			return
		}
		if len(parts) == 1 {
			if !method(w, r, "GET") {
				return
			}
			objects := []Object{}
			for _, object := range catalog.Objects {
				if !records.Readable(p, object.Name) {
					continue
				}
				d, dErr := records.Describe(p, object.Name)
				if dErr != nil {
					writeError(w, problem(500, "INTERNAL_ERROR", "Describe failed"))
					return
				}
				objects = append(objects, d)
			}
			changed, cErr := s.CatalogEpoch(ctx, p)
			if cErr != nil {
				writeError(w, problem(500, "INTERNAL_ERROR", "Describe failed"))
				return
			}
			writeDescribe(w, r, map[string]any{"sobjects": objects, "encoding": "UTF-8", "maxBatchSize": 1}, changed)
			return
		}
		definition, lookupErr := catalog.Object(parts[1])
		// D33-02: a hidden object is answered as an unknown one.
		object, known := definition.Name, lookupErr == nil && records.Readable(p, definition.Name)
		if !known {
			writeError(w, problem(404, "NOT_FOUND", "Object not found"))
			return
		}
		if len(parts) >= 4 && parts[2] == "describe" && parts[3] == "layouts" {
			handleDescribeLayouts(s, p, w, r, object, parts)
			return
		}
		if len(parts) == 3 && (parts[2] == "updated" || parts[2] == "deleted") {
			serveChanges(s, ctx, p, w, r, object, parts[2])
			return
		}
		if len(parts) == 3 && parts[2] == "describe" {
			if method(w, r, "GET") {
				d, dErr := s.Describe(ctx, p, object)
				if dErr != nil {
					writeError(w, problem(500, "INTERNAL_ERROR", "Describe failed"))
					return
				}
				changed, cErr := s.CatalogEpoch(ctx, p)
				if cErr != nil {
					writeError(w, problem(500, "INTERNAL_ERROR", "Describe failed"))
					return
				}
				writeDescribe(w, r, d, changed)
			}
			return
		}
		if len(parts) == 2 {
			if !method(w, r, "POST") {
				return
			}
			if _, blob := blobFields[object]; blob && strings.HasPrefix(strings.ToLower(r.Header.Get("Content-Type")), "multipart/") {
				// Not observed (gap G45-04): only the JSON form is built.
				writeError(w, problem(415, "UNSUPPORTED_MEDIA_TYPE", "Multipart create is not supported by this candidate; send JSON with a base64 "+blobFields[object]))
				return
			}
			data, e := body(r)
			if e != nil {
				writeError(w, e)
				return
			}
			id, e := s.Create(ctx, p, object, data)
			if e != nil {
				writeError(w, e)
				return
			}
			writeJSON(w, 201, map[string]any{"id": id, "success": true, "errors": []any{}})
			return
		}
		if isBlobRoute(object, parts) {
			serveBlob(s, ctx, p, w, r, object, parts[2])
			return
		}
		if len(parts) == 4 && (r.Method == "PATCH" || records.IsExternalKey(definition, parts[2])) {
			serveUpsert(s, ctx, p, w, r, object, parts)
			return
		}
		if len(parts) != 3 {
			writeError(w, problem(404, "NOT_FOUND", "Resource not implemented"))
			return
		}
		serveRecord(s, ctx, p, w, r, object, parts[2])
	})
}

// AssetDir validates configuration before any listener starts.
func AssetDir(dir string) error {
	if dir == "" {
		return nil
	}
	info, err := os.Stat(filepath.Join(dir, "index.html"))
	if err != nil || info.IsDir() {
		return errors.New("web assets missing; run the frontend build")
	}
	return nil
}
