package sqlstore_test

import (
	"errors"
	"slices"
	"testing"

	"go.laravel.com/db"

	"github.com/fastygo/market/internal/editorial"
	"github.com/fastygo/market/internal/platform/sqlstore"
)

func TestEditorialFlows(t *testing.T) {
	ctx := newCtx(t)
	e := &sqlstore.Editorial{Locale: "ru"}
	if _, err := db.Exec(ctx, `INSERT INTO users (id, email, name, token_key) VALUES ('ed1', 'author@example.com', ?, 'k')`, "\u0410\u0432\u0442\u043e\u0440"); err != nil {
		t.Fatal(err)
	}

	t.Run("articles: submit, queue, publish", func(t *testing.T) {
		a, err := e.SaveArticle(ctx, editorial.Article{Title: "\u041a\u0430\u043a \u0432\u044b\u0431\u0440\u0430\u0442\u044c \u0442\u0435\u043c\u0443", Slug: "how-to-choose", Body: "# \u0422\u0435\u043a\u0441\u0442\n\n\u0410\u0431\u0437\u0430\u0446", Kind: "guide"}, "ed1", true)
		if err != nil {
			t.Fatal(err)
		}
		if a.Status != "in_review" || a.Slug == "" || a.BodyHTML == "" {
			t.Fatalf("saved %+v", a)
		}
		queue, err := e.Articles(ctx, "in_review")
		if err != nil || !slices.ContainsFunc(queue, func(x editorial.Article) bool { return x.ID == a.ID }) {
			t.Fatalf("queue %v %v", len(queue), err)
		}
		if _, err := e.Article(ctx, a.Slug); !errors.Is(err, editorial.ErrNotFound) {
			t.Fatalf("an article in review is not public: %v", err)
		}
		if err := e.ModerateArticle(ctx, a.ID, "published", ""); err != nil {
			t.Fatal(err)
		}
		pub, err := e.Article(ctx, a.Slug)
		if err != nil || pub.PublishedAt.IsZero() || pub.Kind != "guide" {
			t.Fatalf("published %+v %v", pub, err)
		}
		mine, _ := e.MyArticles(ctx, "ed1")
		if len(mine) != 1 {
			t.Fatalf("my articles %d", len(mine))
		}
		if err := e.ModerateArticle(ctx, a.ID, "bogus", ""); !errors.Is(err, editorial.ErrInvalid) {
			t.Fatalf("bad status: %v", err)
		}
	})

	t.Run("pages", func(t *testing.T) {
		if err := e.SavePage(ctx, editorial.Page{Slug: "delivery", Title: "\u0414\u043e\u0441\u0442\u0430\u0432\u043a\u0430", Body: "\u041c\u0433\u043d\u043e\u0432\u0435\u043d\u043d\u043e", Kind: "info", Status: "published"}, "ed1"); err != nil {
			t.Fatal(err)
		}
		p, err := e.Page(ctx, "delivery")
		if err != nil || p.Title != "\u0414\u043e\u0441\u0442\u0430\u0432\u043a\u0430" || p.BodyHTML == "" {
			t.Fatalf("page %+v %v", p, err)
		}
		all, _ := e.Pages(ctx)
		if !slices.ContainsFunc(all, func(x editorial.Page) bool { return x.Slug == "delivery" }) {
			t.Fatal("Pages lists the new page")
		}
		if err := e.SavePage(ctx, editorial.Page{Slug: "Bad Slug", Title: "x"}, "ed1"); !errors.Is(err, editorial.ErrInvalid) {
			t.Fatalf("bad slug: %v", err)
		}
	})

	t.Run("collections take product slugs", func(t *testing.T) {
		if err := e.SaveCollection(ctx, editorial.Collection{Title: "\u041f\u043e\u0434\u0431\u043e\u0440\u043a\u0430", Slug: "picks", Status: "published", ProductIDs: []string{"aurora-theme", "nordic-theme", "no-such"}}); err != nil {
			t.Fatal(err)
		}
		cols, _ := e.PublishedCollections(ctx)
		i := slices.IndexFunc(cols, func(c editorial.Collection) bool {
			return c.Title == "\u041f\u043e\u0434\u0431\u043e\u0440\u043a\u0430"
		})
		if i < 0 {
			t.Fatal("published collection missing")
		}
		c, err := e.Collection(ctx, cols[i].Slug)
		if err != nil || len(c.ProductIDs) != 2 {
			t.Fatalf("collection %+v %v", c, err)
		}
	})

	t.Run("reviews need a purchase and keep the rating", func(t *testing.T) {
		var p struct {
			ID     string `db:"id"`
			Seller string `db:"seller_id"`
		}
		if err := db.SelectOneInto(ctx, &p, `SELECT id, seller_id FROM entries WHERE kind = 'product' AND slug = 'aurora-theme'`); err != nil {
			t.Fatal(err)
		}
		if err := e.AddReview(ctx, editorial.Review{ProductID: p.ID, UserID: "ed1", Rating: 5, Body: "\u041e\u0442\u043b\u0438\u0447\u043d\u043e"}); !errors.Is(err, editorial.ErrDenied) {
			t.Fatalf("review without a purchase: %v", err)
		}
		entitle(t, ctx, "rv1", "ed1", p.Seller, p.ID, "CODE-RV1")
		if err := e.AddReview(ctx, editorial.Review{ProductID: p.ID, UserID: "ed1", Rating: 4, Body: "\u0425\u043e\u0440\u043e\u0448\u043e", AuthorName: "\u0410\u0432\u0442\u043e\u0440"}); err != nil {
			t.Fatal(err)
		}
		held, _ := e.Reviews(ctx, "pending")
		if len(held) != 1 {
			t.Fatalf("held reviews %d", len(held))
		}
		if err := e.ModerateReview(ctx, held[0].ID, "published", "\u0421\u043f\u0430\u0441\u0438\u0431\u043e"); err != nil {
			t.Fatal(err)
		}
		pub, _ := e.ProductReviews(ctx, p.ID)
		if len(pub) != 1 || pub[0].Reply != "\u0421\u043f\u0430\u0441\u0438\u0431\u043e" {
			t.Fatalf("product reviews %+v", pub)
		}
		var rating struct {
			Avg   float64 `db:"rating_avg"`
			Count int     `db:"rating_count"`
		}
		if err := db.SelectOneInto(ctx, &rating, `SELECT rating_avg, rating_count FROM product_details WHERE entry_id = ?`, p.ID); err != nil {
			t.Fatal(err)
		}
		if rating.Count != 1 || rating.Avg != 4 {
			t.Fatalf("rating %+v", rating)
		}
	})

	t.Run("ui messages", func(t *testing.T) {
		n, err := e.ImportMessages(ctx, "ru", map[string]string{"ui.site.home": "\u0413\u043b\u0430\u0432\u043d\u0430\u044f", "ui.site.catalog": "\u041a\u0430\u0442\u0430\u043b\u043e\u0433"})
		if err != nil || n != 2 {
			t.Fatalf("import %d %v", n, err)
		}
		m, _ := e.Messages(ctx, "ru")
		if m["ui.site.home"] != "\u0413\u043b\u0430\u0432\u043d\u0430\u044f" {
			t.Fatalf("messages %v", m)
		}
		c, err := e.Counts(ctx)
		if err != nil {
			t.Fatal(err)
		}
		_ = c
	})
}
