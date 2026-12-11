//go:build !headless

package seeders

import (
	"context"
	"fmt"
	"os"
	"path/filepath"

	"go.laravel.com/db"

	"github.com/fastygo/market/internal/admin"
	"github.com/fastygo/market/internal/boot"
	"github.com/fastygo/market/services"
)

// seedFirstAdmin creates the first panel account when there is none.
func seedFirstAdmin(ctx context.Context, s *services.Services) error {
	has, err := db.Table("admin_users").Exists(ctx)
	if err != nil || has {
		return err
	}
	password := s.AdminPassword
	if s.Production && !admin.StrongEnough(password) {
		if password, err = generatedAdminPassword(s.DataDir, s.AdminEmail); err != nil {
			return err
		}
	}
	_, err = admin.UpsertLocalUser(ctx, s.AdminEmail, "Admin", password, "admin")
	return err
}

// generatedAdminPassword makes a random first-admin password and saves it next to the
// database for the operator to read once.
func generatedAdminPassword(dir, email string) (string, error) {
	password, err := RandomPassword(24)
	if err != nil {
		return "", err
	}
	path := filepath.Join(dir, "initial-admin-password")
	if err := boot.WritePrivate(path, email+"\n"+password+"\n"); err != nil {
		return "", fmt.Errorf("could not write %s: %w", path, err)
	}
	fmt.Fprintf(os.Stderr, "ADMIN_PASSWORD is not set to a strong value, so the first admin %s got a random "+
		"password. Read it from %s (owner-only), then change it with `market admin:user %s` and delete the file.\n", email, path, email)
	return password, nil
}
