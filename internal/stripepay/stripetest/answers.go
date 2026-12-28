package stripetest

import (
	"encoding/json"
	"fmt"
	"maps"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

// obj is one object of Stripe as its answers have it. What is asked of others by id stands
// there as the id; a name with "_" before it is ours, and in no answer.
type obj = map[string]any

// refusal is an answer that says no.
type refusal struct {
	status                       int
	kind, code, decline, message string
	param                        string // the field it is about
	tried                        bool   // it was refused at its work and not for its form, so its key is used up for a day
}

func refuse(status int, kind, code, message string) *refusal {
	return &refusal{status: status, kind: kind, code: code, message: message}
}

func missing(what, id string) *refusal {
	return refuse(404, "invalid_request_error", "resource_missing", fmt.Sprintf("No such %s: '%s'", what, id))
}

func bad(format string, args ...any) *refusal {
	return refuse(400, "invalid_request_error", "", fmt.Sprintf(format, args...))
}

func (r *refusal) json(again bool) (int, []byte, bool) {
	e := obj{"type": r.kind, "message": r.message}
	if r.code != "" {
		e["code"] = r.code
	}
	if r.param != "" {
		e["param"] = r.param
	}
	if r.decline != "" {
		e["decline_code"] = r.decline
	}
	body, _ := json.Marshal(obj{"error": e})
	return r.status, body, again
}

// asked is one request on its way through.
type request struct {
	s    *Stripe
	id   string // what stands for * in the address
	form url.Values
}

func (r request) get(name string) string { return r.form.Get(name) }
func (r request) yes(name string) bool   { return r.form.Get(name) == "true" }
func (r request) number(name string) int64 {
	n, _ := strconv.ParseInt(r.form.Get(name), 10, 64)
	return n
}

// settings is what stands under a name, such as metadata[place].
func (r request) settings(name string) obj {
	out := obj{}
	for k, v := range r.form {
		if rest, ok := strings.CutPrefix(k, name+"["); ok {
			out[strings.TrimSuffix(rest, "]")] = v[0]
		}
	}
	return out
}

// marks puts the settings of a request on an object, and takes off those that are empty now.
func (r request) marks(o obj) { mark(o, r.settings("metadata")) }

func mark(o, settings obj) {
	had, _ := o["metadata"].(obj)
	now := maps.Clone(had) // whoever has the old ones keeps them
	if now == nil {
		now = obj{}
	}
	for k, v := range settings {
		if now[k] = v; v == "" {
			delete(now, k)
		}
	}
	o["metadata"] = now
}

// rows is a list in a request, such as items[0][price], each row by its names.
func (r request) rows(name string) []map[string]string {
	byRow := map[int]map[string]string{}
	for k, v := range r.form {
		rest, ok := strings.CutPrefix(k, name+"[")
		if !ok {
			continue
		}
		at, field, _ := strings.Cut(rest, "][")
		n, err := strconv.Atoi(strings.TrimSuffix(at, "]"))
		if err != nil {
			continue
		}
		if byRow[n] == nil {
			byRow[n] = map[string]string{}
		}
		byRow[n][strings.TrimSuffix(field, "]")] = v[0]
	}
	var out []map[string]string
	for n := range len(byRow) {
		out = append(out, byRow[n])
	}
	return out
}

// route is one address, with every name that a request to it was tried with.
type route struct {
	names string
	do    func(request) (any, *refusal)
}

var oneOf = regexp.MustCompile(`\[\d+\]`)

// does is a request that nothing goes wrong with. keeps says that its key gets this answer again
// for a day: not where it was refused before anything was tried.
func (s *Stripe) does(method, where string, form url.Values) (status int, body []byte, keeps bool) {
	s.t.Helper()
	rest, ok := strings.CutPrefix(where, "/v1/")
	found, id := route{}, ""
	if ok {
		if found, ok = routes[method+" "+rest]; !ok {
			parts := strings.Split(rest, "/")
			for n := 1; n < len(parts) && !ok; n++ {
				id = parts[n]
				with := slices.Clone(parts)
				with[n] = "*"
				found, ok = routes[method+" "+strings.Join(with, "/")]
			}
		}
	}
	if !ok {
		s.t.Errorf("stripetest: %s %s was not tried with the real Stripe", method, where)
		status, body, _ := bad("Unrecognized request URL").json(false)
		return status, body, false
	}
	allowed := append(strings.Fields(found.names), "expand[]", "limit", "starting_after")
	for name := range form {
		plain := oneOf.ReplaceAllString(name, "[]")
		if strings.Contains(plain, "metadata") { // any setting of one's own
			plain = plain[:strings.LastIndex(plain, "[")]
		}
		if !slices.Contains(allowed, plain) {
			s.t.Errorf("stripetest: %s %s with %q was not tried with the real Stripe", method, where, name)
		}
	}
	got, no := found.do(request{s, id, form})
	if no != nil {
		status, body, _ := no.json(false)
		return status, body, no.tried || status == 402
	}
	var expand []string
	for name, all := range form {
		if strings.HasPrefix(name, "expand[") {
			expand = append(expand, all...)
		}
	}
	for _, one := range expand {
		if strings.Count(one, ".") > 3 {
			status, body, _ := bad("You cannot expand more than 4 levels of a property. Property: %s", one).json(false)
			return status, body, false
		}
	}
	body, err := json.Marshal(s.show(got, expand))
	if err != nil {
		s.t.Fatal(err)
	}
	return 200, body, true
}

// show is an object as an answer has it, with those in full that expand names.
func (s *Stripe) show(v any, expand []string) any {
	switch v := v.(type) {
	case obj:
		if v["object"] == "customer" && v["deleted"] == true { // no more than this is left of one: https://docs.stripe.com/api/customers/delete
			return obj{"id": v["id"], "object": "customer", "deleted": true}
		}
		out := obj{}
		for k, one := range v {
			if strings.HasPrefix(k, "_") {
				continue
			}
			var below []string
			full := false
			for _, path := range expand {
				if first, rest, more := strings.Cut(path, "."); first == k {
					full = true
					if more {
						below = append(below, rest)
					}
				}
			}
			if id, ok := one.(string); ok && full {
				if one, ok = s.objects[id]; !ok {
					one = id
				}
			}
			out[k] = s.show(one, below)
		}
		for _, path := range expand {
			if first, _, _ := strings.Cut(path, "."); !has(v, first) {
				s.t.Errorf("stripetest: there is no %q to expand in a %v", path, v["object"])
			}
		}
		return out
	case []obj:
		out := make([]any, 0, len(v))
		for _, one := range v {
			out = append(out, s.show(one, expand))
		}
		return out
	}
	return v
}

func has(o obj, name string) bool { _, ok := o[name]; return ok }

// make keeps a new object.
func (s *Stripe) make(prefix, object string, o obj) obj {
	s.made++
	id := fmt.Sprintf("%s_%014d", prefix, s.made)
	o["id"], o["object"] = id, object
	if object != "refund" && object != "subscription_item" { // they say nothing of it
		o["livemode"] = false
	}
	s.objects[id] = o
	s.order = append(s.order, id)
	s.kinds[object] = append(s.kinds[object], o)
	return o
}

// all are the objects of a kind that is says yes to, the newest first.
func (s *Stripe) all(object string, is func(obj) bool) (out []obj) {
	for _, o := range slices.Backward(s.kinds[object]) {
		if is == nil || is(o) {
			out = append(out, o)
		}
	}
	return out
}

func (s *Stripe) one(object, id, called string) (obj, *refusal) {
	if o := s.objects[id]; o != nil && o["object"] == object {
		return o, nil
	}
	return nil, missing(called, id)
}

// ofCustomer is page for a list that can be asked of one customer. One that it never had is
// refused as a wrong field and not as a thing that is missing, and one that was deleted has
// none, as the real Stripe answered on 2026-12-25.
func (r request) ofCustomer(where string, all []obj) (any, *refusal) {
	if id := r.get("customer"); id != "" {
		c, no := r.s.one("customer", id, "customer")
		if no != nil {
			no.status, no.param = 400, "customer"
			return nil, no
		}
		if c["deleted"] == true {
			all = nil
		}
	}
	return r.page(where, all)
}

// page is one answer of a list, whose rows are the newest first.
func (r request) page(where string, all []obj) (any, *refusal) {
	limit := 10
	if n := r.number("limit"); n > 0 {
		limit = int(min(n, 100))
	}
	if after := r.get("starting_after"); after != "" {
		at := slices.IndexFunc(all, func(o obj) bool { return o["id"] == after })
		if at < 0 {
			return nil, missing("object", after)
		}
		all = all[at+1:]
	}
	return list(where, all[:min(limit, len(all))], len(all) > limit), nil
}

func list(where string, rows []obj, more bool) obj {
	return obj{"object": "list", "data": rows, "has_more": more, "url": "/v1/" + where}
}

// matches says whether each of these names that a request has is so in an object.
func (r request) matches(o obj, names ...string) bool {
	for _, name := range names {
		if want := r.get(name); want != "" && fmt.Sprint(o[name]) != want {
			return false
		}
	}
	return true
}

func (r request) lists(object, where string, by ...string) (any, *refusal) {
	return r.page(where, r.s.all(object, func(o obj) bool { return r.matches(o, by...) }))
}

// byList and byID are the two ways to read what there is.
func byList(object, where, by string) route {
	return route{by, func(r request) (any, *refusal) { return r.lists(object, where, strings.Fields(by)...) }}
}

func byID(object, called string) route {
	return route{"", func(r request) (any, *refusal) {
		o, no := r.s.one(object, r.id, called)
		if no != nil {
			return nil, no
		}
		return o, nil
	}}
}

// tell is one piece of news about an object. It is written as an account writes it whose news
// has an older version than what we ask with, as the real one did: the names of some fields
// are others there.
func (s *Stripe) tell(kind string, o obj) { s.tellFrom(kind, o, nil) }

// tellFrom is news of an object that has changed, with what it had before of what is other now.
func (s *Stripe) tellFrom(kind string, o, before obj) {
	about, _ := s.show(o, nil).(obj)
	switch o["object"] {
	case "invoice":
		sub, _ := o["_subscription"].(string)
		about["subscription"], about["subscription_details"] = sub, obj{"metadata": obj{}}
		if parent, _ := o["parent"].(obj); parent != nil {
			about["subscription_details"] = obj{"metadata": parent["subscription_details"].(obj)["metadata"]}
		}
		about["payment_intent"], about["charge"] = o["_payment"], nil
		if pay := s.objects[text(o["_payment"])]; pay != nil {
			about["charge"] = pay["latest_charge"]
		}
	case "subscription":
		about["current_period_start"], about["current_period_end"] = o["_from"], o["_until"]
	case "charge":
		about["invoice"] = o["_invoice"]
	case "payment_intent":
		about["invoice"] = o["_invoice"]
	}
	e := s.make("evt", "event", obj{"type": kind, "api_version": "2024-06-20", "created": s.now.Unix(), "data": obj{"object": about}})
	if len(before) > 0 {
		e["data"].(obj)["previous_attributes"] = before
	}
	body, err := json.MarshalIndent(s.show(e, nil), "", "  ")
	if err != nil {
		s.t.Fatal(err)
	}
	s.news = append(s.news, News{ID: text(e["id"]), Kind: kind, Body: body})
}

func text(v any) string { t, _ := v.(string); return t }

// whole is a sum or a moment of an object, 0 where it has none.
func whole(v any) int64 { n, _ := v.(int64); return n }

// opt is null for nothing.
func opt[T comparable](v T) any {
	var none T
	if v == none {
		return nil
	}
	return v
}

func (s *Stripe) unix() int64 { return s.now.Unix() }

// turn is the next moment that a month is paid: the 1st at 10:00 UTC and that much past the hour, after t.
func turn(t time.Time, past time.Duration) time.Time {
	at := time.Date(t.Year(), t.Month(), 1, 10, 0, 0, 0, time.UTC).Add(past)
	if !at.After(t) {
		at = at.AddDate(0, 1, 0)
	}
	return at
}
