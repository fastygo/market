//go:build headless

package admin

// Headless reports a build without the panel (the headless build tag): no panel routes, views or
// preset resources, and no first admin from db:seed.
const Headless = true
