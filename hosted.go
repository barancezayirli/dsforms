package main

import (
	"context"
	"html/template"
	"net/http"
	"time"

	"github.com/barancezayirli/formward/internal/config"
	"github.com/barancezayirli/formward/internal/handler"
	"github.com/barancezayirli/formward/internal/orgs"
	"github.com/barancezayirli/formward/internal/service"
	"github.com/barancezayirli/formward/internal/underway"
)

// The front door of the hosted service: one address for many organizations, each with
// routes() and a database of its own (design of phase 2, §3).

// hostedDeps is what the front door is made of.
type hostedDeps struct {
	cfg       config.Config
	main      *service.Main
	templates map[string]*template.Template
	webhook   handler.WebhookSender
	work      *underway.Work
	sending   context.Context // ends the emails that a stop can't wait for; nil is none
	limits    orgs.Limits
	now       func() time.Time // for what is open; nil is time.Now
}

// door answers for the whole service.
type door struct {
	http.Handler
	orgs *orgs.Orgs
}

// newDoor opens no organization yet, and doesn't listen.
func newDoor(d hostedDeps) *door { panic("todo") }
