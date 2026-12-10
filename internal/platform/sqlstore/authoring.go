package sqlstore

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"time"

	"github.com/fastygo/market/internal/authoring"
	"github.com/fastygo/market/internal/content"
)

// Authoring implements authoring.Store on SQL (ADR-0040): products are entries of kind product
// with product_details; cover and gallery files are media rows under MediaDir.
type Authoring struct {
	MediaDir string
}

var _ authoring.Store = (*Authoring)(nil)

type authoringRow struct {
	ID              string `db:"id"`
	SellerID        string `db:"seller"`
	Title           string `db:"title"`
	Slug            string `db:"slug"`
	Status          string `db:"status"`
	Description     string `db:"description"`
	DescriptionHTML string `db:"description_html"`
	DescriptionVers int    `db:"description_version"`
}

func (r authoringRow) toDomain() authoring.Item {
	return authoring.Item{
		ID: r.ID, SellerID: r.SellerID, Title: r.Title, Slug: r.Slug, Status: r.Status,
		Description: r.Description, DescriptionHTML: r.DescriptionHTML, Version: r.DescriptionVers,
	}
}

const itemSelect = `SELECT p.id, COALESCE(p.seller_id, '') AS seller, p.title, p.slug, ` + pbProductStatus + ` AS status,
	p.content AS description, p.content_html AS description_html,
	COALESCE(d.description_version, 0) AS description_version
FROM entries p LEFT JOIN product_details d ON d.entry_id = p.id
WHERE p.kind = 'product' AND p.seller_id IN (SELECT seller_id FROM seller_members WHERE user_id = {:u})`

func (a *Authoring) SellerMember(ctx context.Context, userID string) (bool, error) {
	n, err := count(ctx, `SELECT COUNT(*) FROM seller_members WHERE user_id = {:u}`, P{"u": userID})
	if err != nil {
		return false, fmt.Errorf("authoring: member: %w", err)
	}
	return n > 0, nil
}

func (a *Authoring) List(ctx context.Context, userID string) ([]authoring.Item, error) {
	var rows []authoringRow
	err := all(ctx, &rows, itemSelect+` ORDER BY p.updated_at DESC`, P{"u": userID})
	if err != nil {
		return nil, fmt.Errorf("authoring: list: %w", err)
	}
	out := make([]authoring.Item, 0, len(rows))
	for _, r := range rows {
		if rec, err := findByID(ctx, "products", r.ID); err == nil {
			out = append(out, fullItem(ctx, rec))
			continue
		}
		out = append(out, r.toDomain())
	}
	return out, nil
}

func (a *Authoring) Get(ctx context.Context, userID, productID string) (authoring.Item, error) {
	var row authoringRow
	err := one(ctx, &row, itemSelect+` AND p.id = {:id} LIMIT 1`, P{"u": userID, "id": productID})
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return authoring.Item{}, authoring.ErrNotFound
		}
		return authoring.Item{}, fmt.Errorf("authoring: get: %w", err)
	}
	if rec, err := findByID(ctx, "products", row.ID); err == nil {
		return fullItem(ctx, rec), nil
	}
	return row.toDomain(), nil
}

func (a *Authoring) SaveDescription(ctx context.Context, userID, productID, markdown string, version int) (authoring.Item, error) {
	body, err := content.Prepare(markdown)
	if err == content.ErrTooLarge {
		return authoring.Item{}, authoring.ErrTooLarge
	}
	if err != nil {
		return authoring.Item{}, authoring.ErrInvalid
	}
	html, err := content.Render(markdown)
	if err == content.ErrTooLarge {
		return authoring.Item{}, authoring.ErrTooLarge
	}
	if err != nil {
		return authoring.Item{}, authoring.ErrInvalid
	}
	var out authoring.Item
	err = runTx(ctx, "tx", func(ctx context.Context) error {
		if err := ensureMember(ctx, userID, productID); err != nil {
			return err
		}
		rec, err := findByID(ctx, "products", productID)
		if err != nil {
			return authoring.ErrNotFound
		}
		current := rec.GetInt("description_version")
		if current != version {
			return authoring.ErrConflict
		}
		rec.Set("description", body)
		rec.Set("description_html", html)
		rec.Set("description_version", current+1)
		if err := save(ctx, rec); err != nil {
			return err
		}
		out = itemFromRecord(rec)
		return nil
	})
	return out, err
}

func (a *Authoring) AddImage(ctx context.Context, userID, productID, filename string, r io.Reader) (authoring.Image, error) {
	var out authoring.Image
	data, err := io.ReadAll(io.LimitReader(r, authoring.MaxImageBytes+1))
	if err != nil {
		return out, fmt.Errorf("authoring: read image: %w", err)
	}
	if int64(len(data)) > authoring.MaxImageBytes || len(data) == 0 {
		return out, authoring.ErrTooLarge
	}
	mime, ok := authoring.DetectImage(data)
	if !ok {
		return out, authoring.ErrBadImage
	}
	name := authoring.SafeImageName(filename, mime)
	var stored mediaFile
	err = runTx(ctx, "tx", func(ctx context.Context) error {
		if err := ensureMember(ctx, userID, productID); err != nil {
			return err
		}
		rec, err := findByID(ctx, "products", productID)
		if err != nil {
			return authoring.ErrNotFound
		}
		existing := rec.GetStringSlice("images")
		if len(existing) >= authoring.MaxImages {
			return authoring.ErrQuota
		}
		if err := checkImageBytes(ctx, rec, int64(len(data))); err != nil {
			return err
		}
		if stored, err = storeMedia(ctx, a.MediaDir, "products", productID, "images", name, mime, data); err != nil {
			return err
		}
		var ids []string
		_ = json.Unmarshal([]byte(rec.GetString("images_ids")), &ids)
		rec.Set("images_ids", append(ids, stored.ID))
		if err := save(ctx, rec); err != nil {
			return err
		}
		out = authoring.Image{Name: stored.Path, URL: mediaURL(stored.Path)}
		return nil
	})
	if err != nil {
		removeMediaFiles(a.MediaDir, stored.Path)
	}
	return out, err
}

// checkImageBytes enforces the gallery size quota (the media rows of the gallery).
func checkImageBytes(ctx context.Context, rec *rec, add int64) error {
	var ids []string
	_ = json.Unmarshal([]byte(rec.GetString("images_ids")), &ids)
	var total int64
	if len(ids) > 0 {
		p := P{}
		if err := one(ctx, &total, "SELECT COALESCE(SUM(size), 0) FROM media WHERE id IN ("+placeholders(p, "m", ids)+")", p); err != nil {
			return err
		}
	}
	if total+add > authoring.MaxImageBytesTotal {
		return authoring.ErrQuota
	}
	return nil
}

func ensureMember(ctx context.Context, userID, productID string) error {
	n, err := count(ctx, `SELECT COUNT(*) FROM seller_members m
		JOIN entries p ON p.seller_id = m.seller_id
		WHERE m.user_id = {:u} AND p.id = {:id} AND p.kind = 'product'`, P{"u": userID, "id": productID})
	if err != nil {
		return fmt.Errorf("authoring: member check: %w", err)
	}
	if n == 0 {
		// Distinguish unknown product from a product the user cannot edit.
		_, ferr := findByID(ctx, "products", productID)
		if ferr != nil {
			return authoring.ErrNotFound
		}
		return authoring.ErrDenied
	}
	return nil
}

func itemFromRecord(rec *rec) authoring.Item {
	return authoring.Item{
		ID: rec.Id, SellerID: rec.GetString("seller"), Title: rec.GetString("title"),
		Slug: rec.GetString("slug"), Status: rec.GetString("status"),
		Description: rec.GetString("description"), DescriptionHTML: rec.GetString("description_html"),
		Version: rec.GetInt("description_version"),
	}
}

// fileURL is the public URL of a product file (cover or gallery path).
func fileURL(_ context.Context, _ *rec, name string) string { return mediaURL(name) }

// SetSaleMode implements the seller switch of an item (members only).
func (a *Authoring) SetSaleMode(ctx context.Context, userID, itemID, mode string) (int, error) {
	if err := ensureMember(ctx, userID, itemID); err != nil {
		return 0, err
	}
	var queued int
	err := runTx(ctx, "tx", func(ctx context.Context) error {
		n, err := setSaleMode(ctx, itemID, mode, time.Now())
		queued = n
		return err
	})
	return queued, err
}
