package ownermcp

// The form that a complaint names: its id, or the whole address of one of this service.

import (
	"errors"
	"net/url"
	"strings"

	"github.com/barancezayirli/formward/internal/sender"
	"github.com/barancezayirli/formward/internal/service"
)

const (
	noSuchForm = refusal("there is no such form")
	formGone   = refusal("that form is deleted")
	notOurForm = refusal("that is not the address of a form of this service: give the form's id, or its whole address here, which has /f/ and the id")
)

// formID is the id that was typed, or that the address typed leads to. An address is of a form only where it is
// on host, as our pages are: a page of somebody else that looks like ours is nobody's here. What has no "/" and
// no ":" is taken as an id.
func formID(typed, host string) (string, error) {
	typed = sender.TrimBlank(typed)
	if !strings.ContainsAny(typed, "/:") {
		return typed, nil
	}
	if !strings.Contains(typed, "://") {
		typed = "https://" + typed
	}
	u, err := url.Parse(typed)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.User != nil || !strings.EqualFold(u.Host, host) {
		return "", notOurForm
	}
	// As it was written, so that a "/" which stands as %2F stays a part of the id.
	parts := strings.Split(strings.TrimSuffix(u.EscapedPath(), "/"), "/")
	ofAForm := len(parts) == 3 || len(parts) == 4 && (parts[3] == "form" || parts[3] == "thanks")
	if !ofAForm || parts[1] != "f" || parts[2] == "" {
		return "", notOurForm
	}
	return parts[2], nil
}

// byForm is the organization of the form that was typed.
func (s *Server) byForm(typed string) (service.FoundOrganization, error) {
	id, err := formID(typed, s.host)
	if err != nil {
		return service.FoundOrganization{}, err
	}
	o, err := s.main.FindByForm(id)
	switch {
	case errors.Is(err, service.ErrFormGone):
		return o, formGone
	case errors.Is(err, service.ErrNotFound):
		return o, noSuchForm
	}
	return o, err
}
