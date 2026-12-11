package sqlstore

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/fastygo/market/internal/licensing"
	"github.com/fastygo/market/internal/ordering"
)

// Downloads implements licensing.Store on SQL.
type Downloads struct{}

var _ licensing.Store = (*Downloads)(nil)

type targetRow struct {
	Ent     string `db:"ent"`
	Rel     string `db:"rel"`
	Key     string `db:"storage_key"`
	Version string `db:"version"`
}

func (t targetRow) target() licensing.Target {
	return licensing.Target{EntitlementID: t.Ent, ReleaseID: t.Rel, StorageKey: t.Key, Version: t.Version}
}

// DownloadTarget implements licensing.Store: the newest published release of a product the user
// holds an active entitlement for.
func (d *Downloads) DownloadTarget(ctx context.Context, userID, slug string) (licensing.Target, error) {
	var r targetRow
	err := one(ctx, &r, `SELECT e.id AS ent, r.id AS rel, r.storage_key, r.version
		FROM entitlements e
		JOIN entries p ON p.id = e.product_id AND p.kind = 'product'
		JOIN product_releases r ON r.product_id = p.id AND r.status = 'published' AND r.storage_key != ''
		WHERE e.customer_id = {:u} AND p.slug = {:s} AND e.status = 'active'
		ORDER BY r.released_at DESC NULLS LAST, r.created_at DESC LIMIT 1`, P{"u": userID, "s": slug})
	if errors.Is(err, sql.ErrNoRows) {
		return licensing.Target{}, licensing.ErrNoEntitlement
	}
	return r.target(), err
}

// Recheck implements licensing.Store.
func (d *Downloads) Recheck(ctx context.Context, ent, rel string) (licensing.Target, error) {
	var r targetRow
	err := one(ctx, &r, `SELECT e.id AS ent, r.id AS rel, r.storage_key, r.version
		FROM entitlements e JOIN product_releases r ON r.product_id = e.product_id
		WHERE e.id = {:e} AND r.id = {:r} AND e.status = 'active' AND r.status = 'published' AND r.storage_key != ''`,
		P{"e": ent, "r": rel})
	if errors.Is(err, sql.ErrNoRows) {
		return licensing.Target{}, licensing.ErrNoEntitlement
	}
	return r.target(), err
}

// LogDownload implements licensing.Store.
func (d *Downloads) LogDownload(ctx context.Context, t licensing.Target, ipHash, uaHash string, at time.Time) error {
	return runTx(ctx, "download.log", func(ctx context.Context) error {
		_, err := newRecord(ctx, "downloads", map[string]any{
			"entitlement": t.EntitlementID, "release": t.ReleaseID, "at": stamp(at), "ip_hash": ipHash, "ua_hash": uaHash,
		})
		return err
	})
}

// OfferFor implements ordering.Store: the active offer of a published, listed product for a
// license type and currency.
func (s *Orders) OfferFor(ctx context.Context, productSlug, licenseType, currency string) (string, error) {
	var id string
	err := one(ctx, &id, `SELECT o.id FROM offers o JOIN entries p ON p.id = o.product_id AND p.kind = 'product'
		JOIN product_details d ON d.entry_id = p.id
		WHERE p.slug = {:s} AND p.status = 'published' AND d.listed = 1 AND o.license_type = {:l} AND o.currency = {:c} AND o.active = 1`,
		P{"s": productSlug, "l": licenseType, "c": currency})
	if errors.Is(err, sql.ErrNoRows) {
		return "", ordering.ErrNotFound
	}
	return id, err
}
