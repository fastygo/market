# Vendored ui8kit/contract file

`mcp-tools.json` is `api/mcp-tools.json` of [ui8kit/contract](https://github.com/ui8kit/contract) at
commit `a929cbca4099944001e4153e3fb5801fef496566` (managed/v1; tools of `github.com/buildytech/mcp`
tag `v0.3.0`, commit `baba47d`) without its `proposed` part. It is embedded in the binary and served
at `/api/v1/mcp-tools.json`. Do not edit it; copy the file again to move the pin, together with the
`github.com/buildytech/mcp` version in `go.mod` (a test checks that both name the same tools).

The market implements every tool; the write tools answer the tool error `read_only` (content goes
through the market's moderation and money rules in the panel and the cabinets).
