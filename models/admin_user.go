// Package models holds the application's models.
package models

import (
	"context"

	"go.laravel.com/auth"
	"go.laravel.com/db"
	"go.laravel.com/model"
)

// AdminUser is a panel account (table admin_users). Roles: admin (everything), editor (no
// deletes, no content types). Timestamps are ISO-8601 text, like every starter table.
//
// The columns are the Rust twin's: the bcrypt hash lives in password_hash and there is no
// remember_token column. The Go auth guard reads the Password and RememberToken fields by name,
// so the fields stay; RememberToken is not stored (the panel has no "remember me").
type AdminUser struct {
	ID            string  `json:"id" db:",ulid"`
	Email         string  `json:"email"`
	Name          string  `json:"name"`
	Role          string  `json:"role"`
	Provider      string  `json:"provider"`
	ExternalID    *string `json:"external_id"`
	Password      string  `json:"-" db:"password_hash"`
	RememberToken *string `json:"-" db:"-"`
	CreatedAt     string  `json:"created_at"`
	UpdatedAt     string  `json:"updated_at"`
}

// CurrentAdmin is the signed-in admin, or nil.
func CurrentAdmin(ctx context.Context) *AdminUser {
	return auth.User[AdminUser](ctx)
}

// AdminUsers is the auth user provider: the framework's model provider, with the password hash
// written to password_hash and no remember token column.
type AdminUsers struct {
	auth.ModelUsers[AdminUser]
}

// UpdatePassword stores a rehashed password in password_hash.
func (AdminUsers) UpdatePassword(ctx context.Context, user *AdminUser, hash string) error {
	if err := model.Update(ctx, user, db.Values{"password_hash": hash}); err != nil {
		return err
	}
	user.Password = hash
	return nil
}

// UpdateRememberToken keeps the token on the struct only: sign-in never asks to be remembered.
func (AdminUsers) UpdateRememberToken(_ context.Context, user *AdminUser, token string) error {
	user.RememberToken = &token
	return nil
}
