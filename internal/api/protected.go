package api

import (
	"encoding/json"
	"net/http"
	"strings"

	"github.com/leejianrong/gitlabanak/internal/accounts"
	"github.com/leejianrong/gitlabanak/internal/errs"
	"github.com/leejianrong/gitlabanak/internal/gitstore"
)

var levelNames = map[int]string{0: "No one", accounts.Developer: "Developers + Maintainers", accounts.Maintainer: "Maintainers"}

func protectedJSON(p accounts.Protection) map[string]any {
	level := func(l int) []map[string]any {
		return []map[string]any{{"access_level": l, "access_level_description": levelNames[l]}}
	}
	return map[string]any{
		"name": p.Name, "push_access_levels": level(p.Push), "merge_access_levels": level(p.Merge),
		"allow_force_push": p.AllowForcePush, "code_owner_approval_required": false,
	}
}

// accessTo says what the caller may do to branch. The test double has no accounts, so every
// branch there is open.
func (s *Server) accessTo(r *http.Request, p *Project, branch string) (accounts.Branch, error) {
	who, ok := caller(r)
	if !ok || s.cfg.Users == nil {
		return accounts.Access(nil, branch, accounts.Owner), nil
	}
	level, err := s.cfg.Users.Role(r.Context(), who.user, p.ID, p.Path)
	if err != nil {
		return accounts.Branch{}, err
	}
	rules, err := s.cfg.Users.Protections(r.Context(), p.ID)
	if err != nil {
		return accounts.Branch{}, err
	}
	return accounts.Access(rules, branch, level), nil
}

// mayPush answers 403 with text and returns false when the caller may not write to branch.
func (s *Server) mayPush(w http.ResponseWriter, r *http.Request, p *Project, branch, text string) bool {
	a, err := s.accessTo(r, p, branch)
	switch {
	case err != nil:
		errs.Internal(err.Error()).Write(w)
	case !a.MayPush:
		errs.Err{Status: http.StatusForbidden, Key: "message", Text: text}.Write(w)
	default:
		return true
	}
	return false
}

// pushRules is what git push may do to each branch for the caller, taken once per request.
func (s *Server) pushRules(r *http.Request, p *Project) (gitstore.PushRules, error) {
	who, ok := caller(r)
	if !ok || s.cfg.Users == nil {
		return nil, nil
	}
	level, err := s.cfg.Users.Role(r.Context(), who.user, p.ID, p.Path)
	if err != nil {
		return nil, err
	}
	rules, err := s.cfg.Users.Protections(r.Context(), p.ID)
	if err != nil {
		return nil, err
	}
	return func(ref string, create, del bool) gitstore.PushRule {
		branch, ok := strings.CutPrefix(ref, "refs/heads/")
		if !ok {
			return gitstore.PushRule{}
		}
		a := accounts.Access(rules, branch, level)
		switch {
		case !a.Protected:
			return gitstore.PushRule{}
		case del:
			return gitstore.PushRule{Deny: "You are not allowed to delete protected branches from this project. Only a project maintainer or owner can delete a protected branch."}
		case !a.MayPush && create:
			return gitstore.PushRule{Deny: "You are not allowed to create protected branches on this project."}
		case !a.MayPush:
			return gitstore.PushRule{Deny: "You are not allowed to push code to protected branches on this project."}
		case !a.MayForcePush:
			return gitstore.PushRule{NoForce: "You are not allowed to force push code to a protected branch on this project."}
		}
		return gitstore.PushRule{}
	}, nil
}

type protectionInput struct {
	Name           string `json:"name"`
	PushLevel      *int   `json:"push_access_level"`
	MergeLevel     *int   `json:"merge_access_level"`
	AllowForcePush *bool  `json:"allow_force_push"`
}

func (in protectionInput) apply(p accounts.Protection) accounts.Protection {
	if in.PushLevel != nil {
		p.Push = *in.PushLevel
	}
	if in.MergeLevel != nil {
		p.Merge = *in.MergeLevel
	}
	if in.AllowForcePush != nil {
		p.AllowForcePush = *in.AllowForcePush
	}
	return p
}

var errProtectionNotFound = errs.Err{Status: http.StatusNotFound, Key: "message", Text: "404 Not found"}

func (s *Server) listProtected(w http.ResponseWriter, r *http.Request) {
	p, ok := s.protectedScope(w, r)
	if !ok {
		return
	}
	all, err := s.cfg.Users.Protections(r.Context(), p.ID)
	if err != nil {
		errs.Internal(err.Error()).Write(w)
		return
	}
	out := []map[string]any{}
	for _, x := range all {
		out = append(out, protectedJSON(x))
	}
	from, to := paginate(w, r, len(out))
	writeJSON(w, http.StatusOK, out[from:to])
}

func (s *Server) getProtected(w http.ResponseWriter, r *http.Request) {
	p, ok := s.protectedScope(w, r)
	if !ok {
		return
	}
	x, found, err := s.cfg.Users.Protection(r.Context(), p.ID, r.PathValue("name"))
	switch {
	case err != nil:
		errs.Internal(err.Error()).Write(w)
	case !found:
		errProtectionNotFound.Write(w)
	default:
		writeJSON(w, http.StatusOK, protectedJSON(x))
	}
}

// protect serves POST (create) and PATCH (change). A new rule starts as GitLab's default for a
// protected branch: maintainers push and merge, and nobody force-pushes.
func (s *Server) protect(create bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		p, ok := s.protectedScope(w, r)
		if !ok {
			return
		}
		var in protectionInput
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
			errs.BadRequest("invalid JSON body").Write(w)
			return
		}
		rule := accounts.Protection{Name: in.Name, Push: accounts.Maintainer, Merge: accounts.Maintainer}
		if !create {
			cur, found, err := s.cfg.Users.Protection(r.Context(), p.ID, r.PathValue("name"))
			if err != nil {
				errs.Internal(err.Error()).Write(w)
				return
			}
			if !found {
				errProtectionNotFound.Write(w)
				return
			}
			rule = cur
		} else if in.Name == "" {
			errs.Missing("name").Write(w)
			return
		} else if _, exists, _ := s.cfg.Users.Protection(r.Context(), p.ID, in.Name); exists {
			errs.Err{Status: http.StatusConflict, Key: "message", Text: "Protected branch '" + in.Name + "' already exists"}.Write(w)
			return
		}
		rule = in.apply(rule)
		if err := s.cfg.Users.SetProtection(r.Context(), p.ID, rule); err != nil {
			errs.BadRequest("access level does not have a valid value").Write(w)
			return
		}
		status := http.StatusOK
		if create {
			status = http.StatusCreated
		}
		writeJSON(w, status, protectedJSON(rule))
	}
}

func (s *Server) unprotect(w http.ResponseWriter, r *http.Request) {
	p, ok := s.protectedScope(w, r)
	if !ok {
		return
	}
	found, err := s.cfg.Users.DeleteProtection(r.Context(), p.ID, r.PathValue("name"))
	switch {
	case err != nil:
		errs.Internal(err.Error()).Write(w)
	case !found:
		errProtectionNotFound.Write(w)
	default:
		w.WriteHeader(http.StatusNoContent)
	}
}

// protectedScope returns the project, or answers 501 in the test double, which has no accounts.
func (s *Server) protectedScope(w http.ResponseWriter, r *http.Request) (*Project, bool) {
	if _, ok := s.service(w, r); !ok {
		return nil, false
	}
	p := s.project(w, r)
	return p, p != nil
}

// isProtected reports whether any rule covers the branch; always false in the test double.
func (s *Server) isProtected(r *http.Request, p *Project, branch string) bool {
	a, err := s.accessTo(r, p, branch)
	return err == nil && a.Protected
}
