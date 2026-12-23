package infinitegenn

import (
	"encoding/json"
	"io/fs"
)

// cachedTemplates is the upstream TEMPLATES object extracted verbatim into
// assets/templates.json (v10 acknowledgment/scope/counter-bank/pressure ladder
// plus the N2 slot library / spoof routing / fleet metadata).
var cachedTemplates = func() map[string]any {
	out := map[string]any{}
	if b, err := fs.ReadFile(assetsFS, "assets/templates.json"); err == nil {
		_ = json.Unmarshal(b, &out)
	}
	if out == nil {
		out = map[string]any{}
	}
	return out
}()
