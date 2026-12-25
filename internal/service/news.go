package service

import "github.com/barancezayirli/formward/internal/pay"

// NoteNews keeps that Stripe told something: its id, its kind and what it is about, which is a
// reason to look and nothing more. News that is known already changes nothing.
func (m *Main) NoteNews(n pay.News) error { panic("todo") }

// NewsToLookAt is the news about this that nobody has looked at yet, the longest noted first.
func (m *Main) NewsToLookAt(about pay.About) ([]pay.News, error) { panic("todo") }

// NewsLookedAt says that what these gave a reason for was done.
func (m *Main) NewsLookedAt(ids ...string) error { panic("todo") }
