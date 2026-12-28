package handler

// FormSection is one part of a form's settings: a page of its own, with one save.
type FormSection struct {
	Name string // as the tab says
	Path string // behind /admin/forms/{id}
}

// FormSections are all of them, in the order of the tabs.
func FormSections() []FormSection { panic("todo") }
