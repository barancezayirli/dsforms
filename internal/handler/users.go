package handler

import (
	"errors"
	"fmt"
	"log"
	"net/http"
	"strings"
	"time"

	"github.com/barancezayirli/formward/internal/auth"
	"github.com/barancezayirli/formward/internal/flash"
	"github.com/barancezayirli/formward/internal/store"
	"github.com/go-chi/chi/v5"
	"golang.org/x/crypto/bcrypt"
)

// UsersStore is what user administration needs from storage.
//
// It overlaps AuthStore on CheckPassword and CreateSession, deliberately:
// changing your own password reauthenticates and reissues a session, so the two
// really do share those two operations.
type UsersStore interface {
	CheckPassword(username, password string) (store.User, error)
	CreateSession(userID string, expiry time.Duration) (string, error)
	CreateUser(username, password string) error
	DeleteUser(id string) error
	GetUserByID(id string) (store.User, error)
	ListUsers() ([]store.User, error)
	UpdatePassword(userID, newPassword string) error
}

// UsersHandler handles user management pages.
type UsersHandler struct {
	Base
	Store UsersStore
}

// UserWithYou embeds store.User and adds an IsYou flag for list display.
type UserWithYou struct {
	store.User
	IsYou bool
}

type usersListData struct {
	PageData
	Users []UserWithYou
	Error string
}

type usersNewData struct {
	PageData
	Error        string
	FormUsername string
}

type accountData struct {
	PageData
	Error string
}

// ListUsers renders the user list page.
func (h *UsersHandler) ListUsers(w http.ResponseWriter, r *http.Request) {
	currentUser, _ := auth.UserFromContext(r.Context())

	users, err := h.Store.ListUsers()
	if err != nil {
		log.Printf("list users error: %v", err)
		http.Error(w, "internal error", http.StatusInternalServerError)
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

	if err := h.Templates["users.html"].ExecuteTemplate(w, "base", data); err != nil {
		log.Printf("users template error: %v", err)
		http.Error(w, "internal error", http.StatusInternalServerError)
	}
}

// NewUserPage renders the new user form page.
func (h *UsersHandler) NewUserPage(w http.ResponseWriter, r *http.Request) {

	data := usersNewData{
		PageData: h.Shell(w, r, "New User", "users"),
	}

	if err := h.Templates["users_new.html"].ExecuteTemplate(w, "base", data); err != nil {
		log.Printf("users_new template error: %v", err)
		http.Error(w, "internal error", http.StatusInternalServerError)
	}
}

// CreateUser handles POST to create a new user.
func (h *UsersHandler) CreateUser(w http.ResponseWriter, r *http.Request) {

	username := strings.TrimSpace(r.FormValue("username"))
	password := r.FormValue("password")
	confirmPassword := r.FormValue("confirm_password")

	renderError := func(errMsg string) {
		data := usersNewData{
			PageData:     h.Shell(w, r, "New User", "users"),
			Error:        errMsg,
			FormUsername: username,
		}
		if err := h.Templates["users_new.html"].ExecuteTemplate(w, "base", data); err != nil {
			log.Printf("users_new template error: %v", err)
			http.Error(w, "internal error", http.StatusInternalServerError)
		}
	}

	if username == "" {
		renderError("Username is required.")
		return
	}

	if password != confirmPassword {
		renderError("Passwords do not match.")
		return
	}

	// The store enforces this too, and that is the guarantee — this exists so the
	// operator gets a specific sentence rather than a generic failure.
	if len(password) < store.MinPasswordLength {
		renderError(fmt.Sprintf("Password must be at least %d characters.", store.MinPasswordLength))
		return
	}

	if err := h.Store.CreateUser(username, password); err != nil {
		// Detect UNIQUE constraint violation as a duplicate username
		if strings.Contains(err.Error(), "UNIQUE constraint") || strings.Contains(err.Error(), "duplicate") {
			renderError("Username already exists.")
			return
		}
		log.Printf("create user error: %v", err)
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}

	http.Redirect(w, r, "/admin/users", http.StatusFound)
}

// DeleteUser handles POST to delete a user by ID.
func (h *UsersHandler) DeleteUser(w http.ResponseWriter, r *http.Request) {
	currentUser, _ := auth.UserFromContext(r.Context())
	id := chi.URLParam(r, "id")

	// Check the user exists first
	if _, err := h.Store.GetUserByID(id); err != nil {
		http.Error(w, "user not found", http.StatusNotFound)
		return
	}

	// Prevent self-deletion
	if id == currentUser.ID {
		flash.Set(w, h.SecretKey, "error", "You cannot delete your own account.")
		http.Redirect(w, r, "/admin/users", http.StatusFound)
		return
	}

	if err := h.Store.DeleteUser(id); err != nil {
		errStr := err.Error()
		if strings.Contains(errStr, "cannot delete the last user") {
			flash.Set(w, h.SecretKey, "error", "Cannot delete the last user.")
			http.Redirect(w, r, "/admin/users", http.StatusFound)
			return
		}
		log.Printf("delete user %s error: %v", id, err)
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}

	flash.Set(w, h.SecretKey, "success", "User deleted.")
	http.Redirect(w, r, "/admin/users", http.StatusFound)
}

// AccountPage renders the current user's account/password page.
func (h *UsersHandler) AccountPage(w http.ResponseWriter, r *http.Request) {

	data := accountData{
		PageData: h.Shell(w, r, "Account", "account"),
	}

	if err := h.Templates["account.html"].ExecuteTemplate(w, "base", data); err != nil {
		log.Printf("account template error: %v", err)
		http.Error(w, "internal error", http.StatusInternalServerError)
	}
}

// UpdatePassword handles POST to change the current user's password.
func (h *UsersHandler) UpdatePassword(w http.ResponseWriter, r *http.Request) {
	currentUser, _ := auth.UserFromContext(r.Context())

	currentPassword := r.FormValue("current_password")
	newPassword := r.FormValue("new_password")
	confirmPassword := r.FormValue("confirm_password")

	renderError := func(errMsg string) {
		data := accountData{
			PageData: h.Shell(w, r, "Account", "account"),
			Error:    errMsg,
		}
		if err := h.Templates["account.html"].ExecuteTemplate(w, "base", data); err != nil {
			log.Printf("account template error: %v", err)
			http.Error(w, "internal error", http.StatusInternalServerError)
		}
	}

	if newPassword != confirmPassword {
		renderError("Passwords do not match.")
		return
	}

	if len(newPassword) < store.MinPasswordLength {
		renderError(fmt.Sprintf("New password must be at least %d characters.", store.MinPasswordLength))
		return
	}

	if _, err := h.Store.CheckPassword(currentUser.Username, currentPassword); err != nil {
		if errors.Is(err, bcrypt.ErrMismatchedHashAndPassword) {
			renderError("Current password is incorrect.")
			return
		}
		log.Printf("check current password for user %s error: %v", currentUser.ID, err)
		renderError("Something went wrong and your password was not changed. Try again; if it keeps happening, check the server log.")
		return
	}

	if err := h.Store.UpdatePassword(currentUser.ID, newPassword); err != nil {
		log.Printf("update password for user %s error: %v", currentUser.ID, err)
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}

	// UpdatePassword ended every session of this user, so this browser gets a
	// new one.
	newToken, err := h.Store.CreateSession(currentUser.ID, 30*24*time.Hour)
	if err != nil {
		// The password is stored, so this is not shown as a failed change.
		log.Printf("create session after password change for %s error: %v", currentUser.ID, err)
		flash.Set(w, h.SecretKey, "success", "Your password was changed. Sign in with the new one.")
		http.Redirect(w, r, "/admin/login", http.StatusFound)
		return
	}

	cookie := auth.CreateSessionCookie(newToken, h.BaseURL)
	http.SetCookie(w, cookie)

	flash.Set(w, h.SecretKey, "success", "Password updated.")
	http.Redirect(w, r, "/admin/account", http.StatusFound)
}
