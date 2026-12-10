//go:build headless && (crm || kanban || !(crm || kanban || blog || corporate || shop))

package admin

// The headless build tag leaves the admin panel out; crm and kanban are panel apps (their /app
// pages sign in through it), so a headless build of them fails here, on purpose (this package is
// compiled before the presets, so this is the first error). Build a public preset instead, for
// example `go build -tags headless,blog` (with no preset tag every preset is compiled in, crm and
// kanban too, so name them: -tags headless,corporate,blog,shop).
var _ = the_headless_build_tag_leaves_the_admin_panel_out__crm_and_kanban_need_it__use_tags_headless_and_blog_corporate_or_shop
