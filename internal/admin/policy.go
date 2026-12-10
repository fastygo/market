package admin

import (
	"context"
	"strings"

	"go.laravel.com/auth"

	"github.com/fastygo/market/models"
)

// DefaultPassword is the demo password; it never signs in in production.
const DefaultPassword = "password"

// MinProductionPassword is the shortest password accepted in production.
const MinProductionPassword = 12

// StrongEnough reports whether password may be used in production.
func StrongEnough(password string) bool {
	return password != DefaultPassword && !strings.HasPrefix(password, "change-me") && len([]rune(password)) >= MinProductionPassword
}

// DefaultPasswordRefused reports whether a login with password is refused (production + demo password).
func DefaultPasswordRefused(production bool, password string) bool {
	return production && password == DefaultPassword
}

func staff(u *models.AdminUser) bool { return u.Role == "admin" || u.Role == "editor" }

// Role checks without the request (unit tests, templates).

// CanViewAny reports whether u may list r.
func CanViewAny(u *models.AdminUser, _ Resource) bool { return staff(u) }

// CanCreate reports whether u may create rows of r.
func CanCreate(u *models.AdminUser, r Resource) bool { return !r.ReadOnly && staff(u) }

// CanUpdate reports whether u may change rows of r.
func CanUpdate(u *models.AdminUser, r Resource) bool { return !r.ReadOnly && staff(u) }

// CanDelete reports whether u may delete rows of r (admins only).
func CanDelete(u *models.AdminUser, r Resource) bool { return !r.ReadOnly && u.Role == "admin" }

// CanManageContentTypes reports whether u may define content types (admins only).
func CanManageContentTypes(u *models.AdminUser) bool { return u.Role == "admin" }

// CanUploadMedia reports whether u may upload media.
func CanUploadMedia(u *models.AdminUser) bool { return staff(u) }

// Abilities for auth.Authorize (403 when denied).

// EnterPanel lets staff into the panel.
func EnterPanel(_ context.Context, u *models.AdminUser) error {
	return auth.Allow(staff(u))
}

// ViewAny is the list ability of r.
func ViewAny(r Resource) auth.Ability[models.AdminUser] {
	return func(_ context.Context, u *models.AdminUser) error { return auth.Allow(CanViewAny(u, r)) }
}

// Create is the create ability of r.
func Create(r Resource) auth.Ability[models.AdminUser] {
	return func(_ context.Context, u *models.AdminUser) error { return auth.Allow(CanCreate(u, r)) }
}

// Update is the update ability of r.
func Update(r Resource) auth.Ability[models.AdminUser] {
	return func(_ context.Context, u *models.AdminUser) error { return auth.Allow(CanUpdate(u, r)) }
}

// Delete is the delete ability of r.
func Delete(r Resource) auth.Ability[models.AdminUser] {
	return func(_ context.Context, u *models.AdminUser) error { return auth.Allow(CanDelete(u, r)) }
}

// ManageContentTypes is the content type ability.
func ManageContentTypes(_ context.Context, u *models.AdminUser) error {
	return auth.Allow(CanManageContentTypes(u))
}

// UploadMedia is the media upload ability.
func UploadMedia(_ context.Context, u *models.AdminUser) error {
	return auth.Allow(CanUploadMedia(u))
}
