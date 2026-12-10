package sqlstore

import (
	"context"
	"encoding/json"

	"github.com/fastygo/market/internal/authoring"
	"github.com/fastygo/market/internal/codexmap"
)

// itemUses counts the rows that keep an item alive: order lines (any order
// status), licenses and reviews.
const itemUses = `SELECT
	(SELECT COUNT(*) FROM order_lines WHERE product_id = {:p}) +
	(SELECT COUNT(*) FROM entitlements WHERE product_id = {:p}) +
	(SELECT COUNT(*) FROM comments WHERE entry_id = {:p})`

func itemDeletion(ctx context.Context, userID, productID string) (authoring.Deletion, error) {
	if err := ensureMember(ctx, userID, productID); err != nil {
		return authoring.Deletion{}, err
	}
	rec, err := findByID(ctx, "products", productID)
	if err != nil {
		return authoring.Deletion{}, authoring.ErrNotFound
	}
	if !authoring.Deletable(rec.GetString("status")) {
		return authoring.Deletion{Reason: authoring.DeleteStatus}, nil
	}
	n, err := count(ctx, itemUses, P{"p": productID})
	if err != nil {
		return authoring.Deletion{}, err
	}
	if n > 0 {
		return authoring.Deletion{Reason: authoring.DeleteInUse}, nil
	}
	return authoring.Deletion{Allowed: true}, nil
}

// ItemDeletion implements authoring.Store.
func (a *Authoring) ItemDeletion(ctx context.Context, userID, productID string) (authoring.Deletion, error) {
	return itemDeletion(ctx, userID, productID)
}

// DeleteItem implements authoring.Store. Everything happens in one transaction; the cover and
// gallery files are removed after the commit; details, terms, offers and releases go by cascade
// with the entries row, the offers' entries rows explicitly.
func (a *Authoring) DeleteItem(ctx context.Context, userID, productID string) ([]string, error) {
	var keys, files []string
	err := runTx(ctx, "tx", func(ctx context.Context) error {
		d, err := itemDeletion(ctx, userID, productID)
		if err != nil {
			return err
		}
		switch d.Reason {
		case authoring.DeleteStatus:
			return authoring.ErrConflict
		case authoring.DeleteInUse:
			return authoring.ErrInUse
		}
		rels, err := findRecords(ctx, "product_releases", "product = {:p}", "", 0, 0, P{"p": productID})
		if err != nil {
			return err
		}
		for _, r := range rels {
			if k := r.GetString("storage_key"); k != "" {
				keys = append(keys, k)
			}
			if err := deleteRec(ctx, r); err != nil {
				return err
			}
		}
		offers, err := findRecords(ctx, "offers", "product = {:p}", "", 0, 0, P{"p": productID})
		if err != nil {
			return err
		}
		if _, err := execN(ctx, "DELETE FROM entries WHERE kind = 'offer' AND id IN (SELECT id FROM offers WHERE product_id = {:p})", P{"p": productID}); err != nil {
			return err
		}
		var media []struct {
			ID   string `db:"id"`
			Path string `db:"path"`
		}
		if err := all(ctx, &media, "SELECT id, path FROM media WHERE owner_type = 'products' AND owner_id = {:p}", P{"p": productID}); err != nil {
			return err
		}
		for _, o := range offers {
			if err := deleteRec(ctx, o); err != nil {
				return err
			}
		}
		rec, err := findByID(ctx, "products", productID)
		if err != nil {
			return authoring.ErrNotFound
		}
		if err := dropFromCollections(ctx, productID); err != nil {
			return err
		}
		if err := deleteRec(ctx, rec); err != nil {
			return err
		}
		for _, m := range media {
			if _, err := execN(ctx, "DELETE FROM media WHERE id = {:id}", P{"id": m.ID}); err != nil {
				return err
			}
			files = append(files, m.Path)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	removeMediaFiles(a.MediaDir, files...)
	return keys, nil
}

// dropFromCollections removes a product from the editorial collections (entries of kind
// collection, metadata.product_ids).
func dropFromCollections(ctx context.Context, productID string) error {
	var cols []struct {
		ID       string `db:"id"`
		Metadata string `db:"metadata"`
	}
	if err := all(ctx, &cols, `SELECT id, COALESCE(metadata, '') AS metadata FROM entries
		WHERE kind = 'collection' AND metadata LIKE {:pat}`, P{"pat": "%" + productID + "%"}); err != nil {
		return err
	}
	for _, c := range cols {
		var meta map[string]any
		if err := json.Unmarshal([]byte(c.Metadata), &meta); err != nil {
			continue
		}
		ids, _ := meta["product_ids"].([]any)
		kept := make([]any, 0, len(ids))
		for _, id := range ids {
			if id != productID {
				kept = append(kept, id)
			}
		}
		if len(kept) == len(ids) {
			continue
		}
		meta["product_ids"] = kept
		if _, err := execN(ctx, "UPDATE entries SET metadata = {:m}, updated_at = {:t} WHERE id = {:id}",
			P{"m": meta, "t": codexmap.Now(), "id": c.ID}); err != nil {
			return err
		}
	}
	return nil
}
