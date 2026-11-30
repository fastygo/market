package migrations

import (
	"slices"

	"github.com/pocketbase/pocketbase/core"
	m "github.com/pocketbase/pocketbase/migrations"
)

func init() {
	m.Register(upChiefEditorRole, downChiefEditorRole)
}

// upChiefEditorRole adds chief_editor to user_roles.role (ADR-0039): the
// role that opens the sales CRM at /editor/sales. It is granted from the
// CLI only. Additive and idempotent.
func upChiefEditorRole(app core.App) error {
	c, err := app.FindCollectionByNameOrId("user_roles")
	if err != nil {
		return err
	}
	f, ok := c.Fields.GetByName("role").(*core.SelectField)
	if !ok {
		return nil
	}
	if slices.Contains(f.Values, "chief_editor") {
		return nil
	}
	f.Values = append(f.Values, "chief_editor")
	return app.Save(c)
}

// downChiefEditorRole removes the grants and the value.
func downChiefEditorRole(app core.App) error {
	c, err := app.FindCollectionByNameOrId("user_roles")
	if err != nil {
		return err
	}
	if _, err := app.DB().NewQuery("DELETE FROM user_roles WHERE role = 'chief_editor'").Execute(); err != nil {
		return err
	}
	f, ok := c.Fields.GetByName("role").(*core.SelectField)
	if !ok {
		return nil
	}
	f.Values = slices.DeleteFunc(f.Values, func(v string) bool { return v == "chief_editor" })
	return app.Save(c)
}
