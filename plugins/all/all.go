// Package all imports every plugin that is compiled in. Add new plugins here.
package all

import (
	_ "github.com/mtsonline/tickytally/internal/core"
	_ "github.com/mtsonline/tickytally/plugins/checklist"
	_ "github.com/mtsonline/tickytally/plugins/dates"
	_ "github.com/mtsonline/tickytally/plugins/poll"
	_ "github.com/mtsonline/tickytally/plugins/signup"
	_ "github.com/mtsonline/tickytally/plugins/survey"
)
