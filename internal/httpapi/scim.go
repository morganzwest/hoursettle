package httpapi

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/go-chi/chi/v5"

	"github.com/morganzwest/hoursettle/internal/app"
)

// SCIM 2.0 (RFC 7644), for an identity provider to manage accounts and teams.
// It covers what Okta, Microsoft Entra and others send: users and groups, with
// the filters they search by and the several shapes of PATCH they use.

const (
	scimType     = "application/scim+json"
	userSchema   = "urn:ietf:params:scim:schemas:core:2.0:User"
	groupSchema  = "urn:ietf:params:scim:schemas:core:2.0:Group"
	listSchema   = "urn:ietf:params:scim:api:messages:2.0:ListResponse"
	errorSchema  = "urn:ietf:params:scim:api:messages:2.0:Error"
	configSchema = "urn:ietf:params:scim:schemas:core:2.0:ServiceProviderConfig"
	typeSchema   = "urn:ietf:params:scim:schemas:core:2.0:ResourceType"
	scimPage     = 200
)

type object = map[string]any

func (s *server) scimRoutes(r chi.Router) {
	r.Use(s.requireSCIM)
	r.NotFound(func(w http.ResponseWriter, _ *http.Request) {
		scimError(w, http.StatusNotFound, "", "There is nothing at this address.")
	})
	r.Get("/ServiceProviderConfig", s.scimConfig)
	r.Get("/ResourceTypes", s.scimTypes)
	r.Get("/Users", s.scimUsers)
	r.Post("/Users", s.scimCreateUser)
	r.Get("/Users/{id}", s.scimUser)
	r.Put("/Users/{id}", s.scimReplaceUser)
	r.Patch("/Users/{id}", s.scimPatchUser)
	r.Delete("/Users/{id}", s.scimDeleteUser)
	r.Get("/Groups", s.scimGroups)
	r.Post("/Groups", s.scimCreateGroup)
	r.Get("/Groups/{id}", s.scimGroup)
	r.Put("/Groups/{id}", s.scimReplaceGroup)
	r.Patch("/Groups/{id}", s.scimPatchGroup)
	r.Delete("/Groups/{id}", s.scimDeleteGroup)
}

func (s *server) requireSCIM(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		scheme, token, _ := strings.Cut(r.Header.Get("Authorization"), " ")
		ok := false
		if strings.EqualFold(scheme, "Bearer") && token != "" {
			var err error
			if ok, err = s.app.CheckSCIMToken(r.Context(), strings.TrimSpace(token)); err != nil {
				s.scimFail(w, r, err)
				return
			}
		}
		if !ok {
			w.Header().Set("WWW-Authenticate", "Bearer")
			scimError(w, http.StatusUnauthorized, "", "SCIM is off, or the token is wrong.")
			return
		}
		next.ServeHTTP(w, r.WithContext(app.AsProvider(r.Context())))
	})
}

func writeSCIM(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", scimType)
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}

func scimError(w http.ResponseWriter, status int, kind, detail string) {
	body := object{"schemas": []string{errorSchema}, "status": strconv.Itoa(status), "detail": detail}
	if kind != "" {
		body["scimType"] = kind
	}
	writeSCIM(w, status, body)
}

func (s *server) scimFail(w http.ResponseWriter, r *http.Request, err error) {
	var problem *app.Error
	if !errors.As(err, &problem) {
		s.log.Error("SCIM request failed", "error", err)
		scimError(w, http.StatusInternalServerError, "", "Something went wrong.")
		return
	}
	switch problem.Reason {
	case app.NotFound:
		scimError(w, http.StatusNotFound, "", problem.Message)
	case app.Conflict:
		scimError(w, http.StatusConflict, "uniqueness", problem.Message)
	default:
		scimError(w, http.StatusBadRequest, "invalidValue", problem.Message)
	}
}

func readSCIM(w http.ResponseWriter, r *http.Request, v any) bool {
	// Providers add extensions of their own, so unknown fields are allowed.
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(v); err != nil {
		scimError(w, http.StatusBadRequest, "invalidSyntax", "That request could not be read.")
		return false
	}
	return true
}

func scimID(w http.ResponseWriter, r *http.Request) (int64, bool) {
	id, err := strconv.ParseInt(chi.URLParam(r, "id"), 10, 64)
	if err != nil {
		scimError(w, http.StatusNotFound, "", "There is nothing with that ID.")
	}
	return id, err == nil
}

func (s *server) scimConfig(w http.ResponseWriter, _ *http.Request) {
	no := object{"supported": false}
	writeSCIM(w, http.StatusOK, object{
		"schemas": []string{configSchema}, "patch": object{"supported": true},
		"bulk": object{"supported": false, "maxOperations": 0, "maxPayloadSize": 0}, "filter": object{"supported": true, "maxResults": scimPage},
		"changePassword": no, "sort": no, "etag": no,
		"authenticationSchemes": []object{{"type": "oauthbearertoken", "name": "Bearer token", "description": "The token from the authentication panel"}},
	})
}

func (s *server) scimTypes(w http.ResponseWriter, _ *http.Request) {
	writeSCIM(w, http.StatusOK, scimList([]object{
		{"schemas": []string{typeSchema}, "id": "User", "name": "User", "endpoint": "/Users", "schema": userSchema},
		{"schemas": []string{typeSchema}, "id": "Group", "name": "Group", "endpoint": "/Groups", "schema": groupSchema},
	}, 1, scimPage))
}

// scimList pages through resources. SCIM counts from 1.
func scimList(all []object, start, count int) object {
	total := len(all)
	from := min(max(start, 1)-1, total)
	page := all[from:min(from+max(count, 0), total)]
	return object{"schemas": []string{listSchema}, "totalResults": total, "startIndex": from + 1, "itemsPerPage": len(page), "Resources": page}
}

func paging(r *http.Request) (start, count int) {
	start, count = 1, scimPage
	if n, err := strconv.Atoi(r.URL.Query().Get("startIndex")); err == nil {
		start = n
	}
	if n, err := strconv.Atoi(r.URL.Query().Get("count")); err == nil {
		count = min(n, scimPage)
	}
	return start, count
}

var scimFilter = regexp.MustCompile(`(?i)^\s*([a-z.]+)\s+eq\s+("(?:[^"\\]|\\.)*")\s*$`)

// filter reads a filter such as: userName eq "sam@example.com". It returns
// the attribute in lower case. On failure it replies and returns false.
func filter(w http.ResponseWriter, r *http.Request, allowed ...string) (name, value string, ok bool) {
	text := r.URL.Query().Get("filter")
	if text == "" {
		return "", "", true
	}
	if m := scimFilter.FindStringSubmatch(text); m != nil && slices.Contains(allowed, strings.ToLower(m[1])) {
		if json.Unmarshal([]byte(m[2]), &value) == nil {
			return strings.ToLower(m[1]), value, true
		}
	}
	scimError(w, http.StatusBadRequest, "invalidFilter", "Only these can be searched, with eq: "+strings.Join(allowed, ", ")+".")
	return "", "", false
}

// Users.

func userResource(u app.SCIMUser) object {
	id := strconv.FormatInt(u.ID, 10)
	first, last, _ := strings.Cut(u.Name, " ")
	out := object{
		"schemas": []string{userSchema}, "id": id, "userName": u.Email, "displayName": u.Name, "active": u.Active,
		"name":   object{"formatted": u.Name, "givenName": first, "familyName": last},
		"emails": []object{{"value": u.Email, "type": "work", "primary": true}},
		"meta":   object{"resourceType": "User", "location": "/scim/v2/Users/" + id},
	}
	if u.ExternalID != nil {
		out["externalId"] = *u.ExternalID
	}
	return out
}

func (s *server) scimUsers(w http.ResponseWriter, r *http.Request) {
	name, value, ok := filter(w, r, "username", "externalid", "emails.value", "id")
	if !ok {
		return
	}
	var email, external *string
	switch name {
	case "username", "emails.value":
		email = &value
	case "externalid":
		external = &value
	}
	users, err := s.app.SCIMUsers(r.Context(), email, external)
	if err != nil {
		s.scimFail(w, r, err)
		return
	}
	list := []object{}
	for _, u := range users {
		if name != "id" || strconv.FormatInt(u.ID, 10) == value {
			list = append(list, userResource(u))
		}
	}
	start, count := paging(r)
	writeSCIM(w, http.StatusOK, scimList(list, start, count))
}

func (s *server) sendUser(w http.ResponseWriter, r *http.Request, status int, u app.SCIMUser, err error) {
	if err != nil {
		s.scimFail(w, r, err)
		return
	}
	writeSCIM(w, status, userResource(u))
}

func (s *server) scimUser(w http.ResponseWriter, r *http.Request) {
	if id, ok := scimID(w, r); ok {
		u, err := s.app.SCIMUser(r.Context(), id)
		s.sendUser(w, r, http.StatusOK, u, err)
	}
}

func (s *server) scimCreateUser(w http.ResponseWriter, r *http.Request) {
	var body object
	if !readSCIM(w, r, &body) {
		return
	}
	u := app.SCIMUser{Active: true}
	if err := setUser(&u, body); err != nil {
		s.scimFail(w, r, err)
		return
	}
	u, err := s.app.CreateSCIMUser(r.Context(), u)
	s.sendUser(w, r, http.StatusCreated, u, err)
}

func (s *server) scimReplaceUser(w http.ResponseWriter, r *http.Request) {
	var body object
	if id, ok := scimID(w, r); ok && readSCIM(w, r, &body) {
		u, err := s.app.ChangeSCIMUser(r.Context(), id, func(u *app.SCIMUser) error { return setUser(u, body) })
		s.sendUser(w, r, http.StatusOK, u, err)
	}
}

func (s *server) scimPatchUser(w http.ResponseWriter, r *http.Request) {
	id, ok := scimID(w, r)
	if !ok {
		return
	}
	operations, ok := readPatch(w, r)
	if !ok {
		return
	}
	u, err := s.app.ChangeSCIMUser(r.Context(), id, func(u *app.SCIMUser) error {
		for _, o := range operations {
			if o.op == "remove" {
				if strings.EqualFold(o.Path, "externalId") {
					u.ExternalID = nil
				}
				continue // nothing else kept here can be empty
			}
			fields, isObject := o.Value.(object)
			if o.Path != "" {
				if strings.EqualFold(o.Path, "name") && isObject {
					fields = object{"name": fields}
				} else {
					fields = object{o.Path: o.Value}
				}
			} else if !isObject {
				return badPatch
			}
			if err := setUser(u, fields); err != nil {
				return err
			}
		}
		return nil
	})
	s.sendUser(w, r, http.StatusOK, u, err)
}

func (s *server) scimDeleteUser(w http.ResponseWriter, r *http.Request) {
	if id, ok := scimID(w, r); ok {
		if err := s.app.DeleteSCIMUser(r.Context(), id); err != nil {
			s.scimFail(w, r, err)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}
}

// setUser copies the attributes Hoursettle keeps, ignoring the rest. Names
// may be nested or dotted, and in any case, because providers differ.
func setUser(u *app.SCIMUser, fields object) error {
	var given, family, formatted, display string
	for key, value := range fields {
		if nested, ok := value.(object); ok && strings.EqualFold(key, "name") {
			for k, v := range nested {
				t, _ := v.(string)
				switch strings.ToLower(k) {
				case "formatted":
					formatted = t
				case "givenname":
					given = t
				case "familyname":
					family = t
				}
			}
			continue
		}
		t, isText := value.(string)
		t = strings.TrimSpace(t)
		switch strings.ToLower(strings.TrimPrefix(key, userSchema+":")) {
		case "username":
			if !isText {
				return badPatch
			}
			u.Email = t
		case "externalid":
			if u.ExternalID = nil; t != "" {
				u.ExternalID = &t
			}
		case "displayname":
			display = t
		case "name.formatted":
			formatted = t
		case "name.givenname":
			given = t
		case "name.familyname":
			family = t
		case "active":
			switch v := value.(type) {
			case bool:
				u.Active = v
			case string: // Entra sends "True" and "False"
				on, err := strconv.ParseBool(strings.ToLower(v))
				if err != nil {
					return badPatch
				}
				u.Active = on
			default:
				return badPatch
			}
		}
	}
	switch {
	case display != "":
		u.Name = display
	case formatted != "":
		u.Name = formatted
	case given != "" || family != "":
		// A change to one part keeps the other.
		first, last, _ := strings.Cut(u.Name, " ")
		if given == "" {
			given = first
		}
		if family == "" {
			family = last
		}
		u.Name = strings.TrimSpace(given + " " + family)
	}
	return nil
}

// Groups.

func groupResource(g app.SCIMGroup) object {
	id := strconv.FormatInt(g.ID, 10)
	members := []object{}
	for _, m := range g.Members {
		user := strconv.FormatInt(m, 10)
		members = append(members, object{"value": user, "$ref": "/scim/v2/Users/" + user})
	}
	out := object{
		"schemas": []string{groupSchema}, "id": id, "displayName": g.Name, "members": members,
		"meta": object{"resourceType": "Group", "location": "/scim/v2/Groups/" + id},
	}
	if g.ExternalID != nil {
		out["externalId"] = *g.ExternalID
	}
	return out
}

func (s *server) sendGroup(w http.ResponseWriter, r *http.Request, status int, g app.SCIMGroup, err error) {
	if err != nil {
		s.scimFail(w, r, err)
		return
	}
	writeSCIM(w, status, groupResource(g))
}

func (s *server) scimGroups(w http.ResponseWriter, r *http.Request) {
	name, value, ok := filter(w, r, "displayname", "externalid", "id")
	if !ok {
		return
	}
	groups, err := s.app.SCIMGroups(r.Context())
	if err != nil {
		s.scimFail(w, r, err)
		return
	}
	list := []object{}
	for _, g := range groups {
		switch {
		case name == "displayname" && !strings.EqualFold(g.Name, value),
			name == "externalid" && (g.ExternalID == nil || *g.ExternalID != value),
			name == "id" && strconv.FormatInt(g.ID, 10) != value:
			continue
		}
		list = append(list, groupResource(g))
	}
	start, count := paging(r)
	writeSCIM(w, http.StatusOK, scimList(list, start, count))
}

func (s *server) scimGroup(w http.ResponseWriter, r *http.Request) {
	if id, ok := scimID(w, r); ok {
		g, err := s.app.SCIMGroup(r.Context(), id)
		s.sendGroup(w, r, http.StatusOK, g, err)
	}
}

type groupBody struct {
	DisplayName string  `json:"displayName"`
	ExternalID  *string `json:"externalId"`
	Members     any     `json:"members"`
}

func (b groupBody) apply(g *app.SCIMGroup) (err error) {
	g.Name, g.ExternalID = b.DisplayName, b.ExternalID
	g.Members, err = memberIDs(b.Members)
	return err
}

func (s *server) scimCreateGroup(w http.ResponseWriter, r *http.Request) {
	var body groupBody
	if !readSCIM(w, r, &body) {
		return
	}
	var g app.SCIMGroup
	err := body.apply(&g)
	if err == nil {
		g, err = s.app.CreateSCIMGroup(r.Context(), g)
	}
	s.sendGroup(w, r, http.StatusCreated, g, err)
}

func (s *server) scimReplaceGroup(w http.ResponseWriter, r *http.Request) {
	var body groupBody
	if id, ok := scimID(w, r); ok && readSCIM(w, r, &body) {
		g, err := s.app.ChangeSCIMGroup(r.Context(), id, body.apply)
		s.sendGroup(w, r, http.StatusOK, g, err)
	}
}

var oneMember = regexp.MustCompile(`(?i)^members\[value eq "([^"]+)"\]$`)

func (s *server) scimPatchGroup(w http.ResponseWriter, r *http.Request) {
	id, ok := scimID(w, r)
	if !ok {
		return
	}
	operations, ok := readPatch(w, r)
	if !ok {
		return
	}
	g, err := s.app.ChangeSCIMGroup(r.Context(), id, func(g *app.SCIMGroup) error {
		for _, o := range operations {
			if err := patchGroup(g, o); err != nil {
				return err
			}
		}
		return nil
	})
	s.sendGroup(w, r, http.StatusOK, g, err)
}

func patchGroup(g *app.SCIMGroup, o operation) error {
	if o.Path == "" {
		fields, ok := o.Value.(object)
		if !ok {
			return badPatch
		}
		for key, value := range fields {
			if err := patchGroup(g, operation{o.op, key, value}); err != nil {
				return err
			}
		}
		return nil
	}
	if m := oneMember.FindStringSubmatch(o.Path); m != nil && o.op == "remove" {
		id, err := strconv.ParseInt(m[1], 10, 64)
		if err != nil {
			return badPatch
		}
		g.Members = slices.DeleteFunc(g.Members, func(n int64) bool { return n == id })
		return nil
	}
	switch strings.ToLower(o.Path) {
	case "displayname":
		name, ok := o.Value.(string)
		if !ok {
			return badPatch
		}
		g.Name = name
	case "externalid":
		if external, ok := o.Value.(string); ok && o.op != "remove" {
			g.ExternalID = &external
		} else {
			g.ExternalID = nil
		}
	case "members":
		ids, err := memberIDs(o.Value)
		if err != nil {
			return err
		}
		switch {
		case o.op == "add":
			g.Members = append(g.Members, ids...)
		case o.op == "replace":
			g.Members = ids
		case o.Value == nil: // remove everyone
			g.Members = []int64{}
		default:
			g.Members = slices.DeleteFunc(g.Members, func(n int64) bool { return slices.Contains(ids, n) })
		}
	case "id", "schemas", "meta":
	default:
		return badPatch
	}
	return nil
}

func (s *server) scimDeleteGroup(w http.ResponseWriter, r *http.Request) {
	if id, ok := scimID(w, r); ok {
		if err := s.app.DeleteSCIMGroup(r.Context(), id); err != nil {
			s.scimFail(w, r, err)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}
}

// memberIDs reads [{"value": "12"}], or one such object on its own.
func memberIDs(value any) ([]int64, error) {
	ids := []int64{}
	list, ok := value.([]any)
	if one, isObject := value.(object); isObject {
		list, ok = []any{one}, true
	}
	if value == nil {
		return ids, nil
	}
	if !ok {
		return nil, badPatch
	}
	for _, item := range list {
		member, _ := item.(object)
		text, _ := member["value"].(string)
		id, err := strconv.ParseInt(text, 10, 64)
		if err != nil {
			return nil, badPatch
		}
		ids = append(ids, id)
	}
	return ids, nil
}

// PATCH.

var badPatch = &app.Error{Reason: app.Invalid, Message: "That change could not be understood."}

type operation struct {
	op    string
	Path  string
	Value any
}

func readPatch(w http.ResponseWriter, r *http.Request) ([]operation, bool) {
	var body struct {
		Operations []struct {
			Op    string `json:"op"`
			Path  string `json:"path"`
			Value any    `json:"value"`
		} `json:"Operations"`
	}
	if !readSCIM(w, r, &body) {
		return nil, false
	}
	out := []operation{}
	for _, o := range body.Operations {
		op := strings.ToLower(o.Op) // Entra sends "Add" and "Replace"
		if op != "add" && op != "replace" && op != "remove" {
			scimError(w, http.StatusBadRequest, "invalidSyntax", "Use add, replace or remove.")
			return nil, false
		}
		out = append(out, operation{op, strings.TrimSpace(o.Path), o.Value})
	}
	return out, true
}
