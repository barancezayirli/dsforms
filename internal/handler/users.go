package handler

import (
	"errors"
	"fmt"
	"log"
	"net/http"
	"strings"
	"time"

	"github.com/barancezayirli/formward/internal/access"
	"github.com/barancezayirli/formward/internal/auth"
	"github.com/barancezayirli/formward/internal/logline"
	"github.com/barancezayirli/formward/internal/sender"
	"github.com/barancezayirli/formward/internal/store"
	"github.com/go-chi/chi/v5"
)

// UsersStore is what user administration needs from storage.
//
// It overlaps AuthStore on CheckPassword and CreateSession, deliberately:
// changing your own password reauthenticates and reissues a session, so the two
// really do share those two operations. It can change a password only for one
// that was checked.
type UsersStore interface {
	ChangePassword(u access.User, newPassword string) (access.User, error)
	CheckPassword(username, password string) (access.User, error)
	CreateSession(u access.User, expiry time.Duration) (string, error)
	CreateUser(username, password string) error
	DeleteUser(id string) error
	GetUserByID(id string) (access.User, error)
	GetUserByUsername(username string) (access.User, error)
	ListUsers() ([]access.User, error)
}

// UsersHandler handles user management pages.
type UsersHandler struct {
	Base
	Store UsersStore
	// Tries counts the wrong passwords typed here; nil on an install, which counts them
	// at sign-in alone.
	Tries PasswordTries
	// Agents lists the agents that run the hosted service for this person: none but its owner's, and nil on
	// an install.
	Agents func(userID string) ([]access.OAuthGrant, error)
}

// UserWithYou embeds access.User and adds an IsYou flag for list display.
type UserWithYou struct {
	access.User
	IsYou bool
}

type usersListData struct {
	PageData
	Users []UserWithYou
}

type usersNewData struct {
	PageData
	Error        string
	FormUsername string
	mistakes
}

// NameFocus says whether the focus belongs on the user name: when the page is
// opened, and after a mistake there.
func (d usersNewData) NameFocus() bool { return d.FirstOrNone("username") }

type accountData struct {
	PageData
	Error string
	mistakes
	// Email is what the field of the hosted service's card holds, to change it.
	Email string
	// Delete shows the question whether the account is to be deleted over its forms.
	Delete *DeleteQuestion
	// Agents are those that run the hosted service, for its owner (AgentRows).
	Agents []grantRow
}

// AccountState is what the page of the account says beyond its forms.
type AccountState struct {
	Email string // what is typed in the field of the email; "" is the one there is
	Error string // what failed, over the page
	Wrong Mistakes
}

// ListUsers renders the user list page.
func (h *UsersHandler) ListUsers(w http.ResponseWriter, r *http.Request) {
	currentUser, _ := auth.UserFromContext(r.Context())

	users, err := h.Store.ListUsers()
	if err != nil {
		h.Broke(w, fmt.Errorf("list users: %w", err))
		return
	}

	usersWithYou := make([]UserWithYou, len(users))
	for i, u := range users {
		usersWithYou[i] = UserWithYou{
			User:  u,
			IsYou: u.ID == currentUser.ID,
		}
	}

	data := usersListData{
		PageData: h.Shell(w, r, "Users", "users"),
		Users:    usersWithYou,
	}

	h.Render(w, "users.html", data)
}

// NewUserPage renders the new user form page.
func (h *UsersHandler) NewUserPage(w http.ResponseWriter, r *http.Request) {

	data := usersNewData{
		PageData: h.Shell(w, r, "Add a user", "users"),
	}

	h.Render(w, "users_new.html", data)
}

// nameTaken is what stops a user from being added under a name that is in use.
var nameTaken = mistake{"username", "There is already a user with this name."}

// CreateUser handles POST to create a new user.
func (h *UsersHandler) CreateUser(w http.ResponseWriter, r *http.Request) {
	username := sender.TrimBlank(r.FormValue("username"))
	password := r.FormValue("password")

	page := func(wrong mistakes) usersNewData {
		return usersNewData{PageData: h.Shell(w, r, "Add a user", "users"), FormUsername: username, mistakes: wrong}
	}

	var wrong mistakes
	if username == "" {
		wrong = append(wrong, mistake{"username", "Type a user name."})
	} else {
		// Asked first, so that it is said beside the other mistakes. When it
		// can't be asked, the store still takes no name twice.
		switch _, err := h.Store.GetUserByUsername(username); {
		case err == nil:
			wrong = append(wrong, nameTaken)
		case !errors.Is(err, store.ErrNotFound):
			log.Printf("create user: is the name taken: %v", err)
		}
	}
	// The store enforces this too, and that is the guarantee — this exists so the
	// operator gets a specific sentence rather than a generic failure.
	if problem := passwordProblem(password); problem != "" {
		wrong = append(wrong, mistake{"password", problem})
	}
	if password != r.FormValue("confirm_password") {
		wrong = append(wrong, mistake{"confirm_password", PasswordsDiffer})
	}
	if len(wrong) > 0 {
		h.Render(w, "users_new.html", page(wrong))
		return
	}

	switch err := h.Store.CreateUser(username, password); {
	case err == nil:
		h.tell(w, "success", "User added.")
		http.Redirect(w, r, h.Root+"/admin/users", http.StatusFound)
	// Taken since it was asked for.
	case strings.Contains(err.Error(), "UNIQUE constraint"):
		h.Render(w, "users_new.html", page(mistakes{nameTaken}))
	default:
		log.Printf("create user: %v", err)
		data := page(nil)
		data.Error = "The user was not added. Try again."
		h.send(w, "users_new.html", "base", http.StatusInternalServerError, data)
	}
}

// PasswordsDiffer and NotCurrentPassword are said by the pages of installs and of the hosted
// service alike.
const (
	PasswordsDiffer    = "The two passwords are not the same."
	NotCurrentPassword = "This is not your current password."
)

// Wrong passwords before a wait, and how long it is: what is counted, and what is said.
const (
	SignInTries   = 5
	SignInLockout = 15 * time.Minute
)

// TooManyTries is what a page says when the passwords typed for it are used up.
var TooManyTries = fmt.Sprintf("Too many failed attempts. Try again in %d minutes.", int(SignInLockout.Minutes()))

// PasswordRefused is what a page says where the password of whoever is signed in did not prove them: the status
// of the page, and the words at the field of the password or those above the form, one of the two. refused is
// false where err is neither a wrong password nor one tried too often: it could not be asked then, which is for
// the page to say as a failure.
func PasswordRefused(err error) (status int, atField, above string, refused bool) {
	switch {
	case errors.Is(err, access.ErrWrongPassword):
		return http.StatusOK, NotCurrentPassword, "", true
	case errors.Is(err, ErrTooOften):
		return http.StatusTooManyRequests, "", TooManyTries, true
	}
	return 0, "", "", false
}

// PasswordProblem is passwordProblem, for the pages of the hosted service.
func PasswordProblem(password string) string { return passwordProblem(password) }

// passwordProblem is what a page says about a new password the store will not
// take, and "" about one it will.
func passwordProblem(password string) string {
	switch err := access.CheckNewPassword(password); {
	case errors.Is(err, access.ErrPasswordTooShort):
		return fmt.Sprintf("Too short. Use at least %d characters.", access.MinPasswordLength)
	case errors.Is(err, access.ErrPasswordTooLong):
		return "Password is too long. Use at most 72 characters; accented letters and emoji count as more than one."
	}
	return ""
}

// DeleteUser handles POST to delete a user by ID.
func (h *UsersHandler) DeleteUser(w http.ResponseWriter, r *http.Request) {
	currentUser, _ := auth.UserFromContext(r.Context())
	id := chi.URLParam(r, "id")

	// Check the user exists first
	switch _, err := h.Store.GetUserByID(id); {
	case errors.Is(err, store.ErrNotFound):
		h.NotFound(w, r)
		return
	case err != nil:
		h.Broke(w, fmt.Errorf("delete user %s: %w", logline.ID(id), err))
		return
	}

	// Prevent self-deletion
	if id == currentUser.ID {
		h.tell(w, "error", "You cannot delete your own account.")
		http.Redirect(w, r, h.Root+"/admin/users", http.StatusFound)
		return
	}

	if err := h.Store.DeleteUser(id); err != nil {
		if strings.Contains(err.Error(), "cannot delete the last user") {
			h.tell(w, "error", "Cannot delete the last user.")
			http.Redirect(w, r, h.Root+"/admin/users", http.StatusFound)
			return
		}
		h.Broke(w, fmt.Errorf("delete user %s: %w", logline.ID(id), err))
		return
	}

	h.tell(w, "success", "User deleted.")
	http.Redirect(w, r, h.Root+"/admin/users", http.StatusFound)
}

// AccountPage renders the current user's account/password page.
func (h *UsersHandler) AccountPage(w http.ResponseWriter, r *http.Request) {
	h.ShowAccount(w, r, http.StatusOK, AccountState{})
}

// ShowAccount renders that page in a state.
func (h *UsersHandler) ShowAccount(w http.ResponseWriter, r *http.Request, status int, s AccountState) {
	h.send(w, "account.html", "base", status, h.account(w, r, s))
}

func (h *UsersHandler) account(w http.ResponseWriter, r *http.Request, s AccountState) accountData {
	data := accountData{PageData: h.Shell(w, r, "Your account", "account"), Error: s.Error, mistakes: s.Wrong, Email: s.Email}
	if data.Email == "" {
		data.Email = data.CurrentUser.Username
	}
	var unread bool
	if data.Agents, unread = AgentRows(data.CurrentUser.ID, h.Agents); unread && data.Error == "" {
		data.Error = AgentsUnread
	}
	return data
}

// ShowDeleting is the page of the account with the question over it whether it is to be
// deleted, or the question alone where the script lays it over the page that is there.
func (h *UsersHandler) ShowDeleting(w http.ResponseWriter, r *http.Request, status int, q DeleteQuestion) {
	q.Root, q.Back = h.Root, "account"
	data := h.account(w, r, AccountState{})
	data.Delete, data.Behind = &q, true
	h.RenderAsked(w, r, "account.html", status, data)
}

// UpdatePassword handles POST to change the current user's password.
func (h *UsersHandler) UpdatePassword(w http.ResponseWriter, r *http.Request) {
	currentUser, _ := auth.UserFromContext(r.Context())

	currentPassword := r.FormValue("current_password")
	newPassword := r.FormValue("new_password")

	back := func() {}
	if h.Tries != nil {
		taken, ok := h.Tries.Try(r, currentUser.Username)
		if !ok {
			h.ShowAccount(w, r, http.StatusTooManyRequests, AccountState{Error: TooManyTries})
			return
		}
		back = taken
	}
	notStored := func(err error) {
		log.Printf("password of user %s not changed: %v", currentUser.ID, err)
		words := "Something went wrong and your password was not changed. Try again; if it keeps happening, check the server log."
		if h.Hosted {
			words = "Something went wrong and your password was not changed. Try again in a moment."
		}
		h.ShowAccount(w, r, http.StatusInternalServerError, AccountState{Error: words})
	}
	notCurrent := mistake{"current_password", NotCurrentPassword}

	var wrong mistakes
	user, err := h.Store.CheckPassword(currentUser.Username, currentPassword)
	// The session names the person, and the name alone may be another's by now.
	if err == nil && user.ID != currentUser.ID {
		err = access.ErrWrongPassword
	}
	switch {
	case errors.Is(err, access.ErrWrongPassword):
		wrong = append(wrong, notCurrent)
		// Nothing typed is nothing tried.
		if currentPassword == "" {
			back()
		}
	case err != nil:
		back()
		notStored(err)
		return
	default:
		back()
	}
	if problem := passwordProblem(newPassword); problem != "" {
		wrong = append(wrong, mistake{"new_password", problem})
	}
	if newPassword != r.FormValue("confirm_password") {
		wrong = append(wrong, mistake{"confirm_password", PasswordsDiffer})
	}
	if len(wrong) == 0 {
		user, err = h.Store.ChangePassword(user, newPassword)
		switch {
		case errors.Is(err, access.ErrWrongPassword):
			wrong = append(wrong, notCurrent)
		case err != nil:
			notStored(err)
			return
		}
	}
	if len(wrong) > 0 {
		h.ShowAccount(w, r, http.StatusOK, AccountState{Wrong: wrong})
		return
	}

	if h.Tries != nil {
		h.Tries.SignedIn(w, r, user)
	}

	// The change ended every session of this user, so this browser gets a new
	// one.
	newToken, err := h.Store.CreateSession(user, auth.SessionLife)
	if err != nil {
		// The password is stored, so this is not shown as a failed change.
		log.Printf("create session after password change for %s error: %v", currentUser.ID, err)
		http.Redirect(w, r, h.Root+"/admin/login?password=changed", http.StatusFound)
		return
	}

	cookie := auth.CreateSessionCookie(newToken, h.BaseURL)
	http.SetCookie(w, cookie)

	h.tell(w, "success", "Password updated.")
	http.Redirect(w, r, h.Root+"/admin/account", http.StatusFound)
}
