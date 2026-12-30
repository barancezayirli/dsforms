package handler

// Page is one page of the app.
type Page struct {
	// File is its template, in templates/.
	File string
	// Bare says that it stands without the menu: a whole document of its own,
	// where the others fill in base.html's "content".
	Bare bool
}

// Pages is every page there is, read by main.go and by the tests.
var Pages = []Page{
	{File: "home.html"},
	{File: "dashboard.html"},
	{File: "form_new.html"},
	{File: "form_edit.html"},
	{File: "recipients.html"},
	{File: "form_step.html"},
	{File: "form_step_new.html"},
	{File: "form_step_twenty.html"},
	{File: "form_step_waits.html"},
	{File: "twenty.html"},
	{File: "form_detail.html"},
	{File: "submission_detail.html"},
	{File: "search.html"},
	{File: "quarantine.html"},
	{File: "rules.html"},
	{File: "waitlists.html"},
	{File: "waitlist_new.html"},
	{File: "waitlist_edit.html"},
	{File: "waitlist_detail.html"},
	{File: "broadcast_new.html"},
	{File: "broadcast_detail.html"},
	{File: "users.html"},
	{File: "users_new.html"},
	{File: "account.html"},
	{File: "tokens.html"},
	{File: "token_new.html"},
	{File: "skills.html"},
	{File: "backups.html"},
	{File: "role_no.html"},
	// The hosted service's own, which an install never shows.
	{File: "branding.html"},
	{File: "organization.html"},
	{File: "organization_new.html"},
	{File: "members.html"},
	{File: "members_invite.html"},
	{File: "plan.html"},
	{File: "plan_choose.html"},
	{File: "plan_pay.html"},
	{File: "plan_change.html"},
	{File: "plan_down.html"},
	{File: "plan_extra.html"},
	{File: "plan_billing.html"},
	{File: "plan_fix.html"},
	{File: "ask.html"},
	{File: "login.html", Bare: true},
	{File: "oauth_consent.html", Bare: true},
	{File: "service_approve.html", Bare: true},
	{File: "success.html", Bare: true},
	{File: "form_gone.html", Bare: true},
	{File: "public_form.html", Bare: true},
	{File: "thanks.html", Bare: true},
	{File: "leave.html", Bare: true},
	{File: "404.html", Bare: true},
	{File: "500.html", Bare: true},
	// The hosted service's own, which an install never shows.
	{File: "signup.html", Bare: true},
	{File: "forgot.html", Bare: true},
	{File: "reset.html", Bare: true},
	{File: "account_state.html", Bare: true},
	{File: "organization_name.html", Bare: true},
	{File: "invite.html", Bare: true},
	{File: "web_home.html", Bare: true},
	{File: "web_selfhost.html", Bare: true},
	{File: "web_pricing.html", Bare: true},
	{File: "web_legal.html", Bare: true},
}
