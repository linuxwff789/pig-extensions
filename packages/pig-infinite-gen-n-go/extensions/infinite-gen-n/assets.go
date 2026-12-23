package infinitegenn

import "embed"

// assetsFS carries the upstream prompt bundles, the 11-topic knowledge base and
// the 25-specialist roster inside the Go extension binary.
//
//go:embed assets
var assetsFS embed.FS
