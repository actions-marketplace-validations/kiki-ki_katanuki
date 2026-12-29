// Package presets holds the rules that katanuki ships with.
package presets

import _ "embed"

//go:embed standard.yaml
var Standard []byte
