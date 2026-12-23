// Package source has the text of a Go file, and does not import it.
package source

import _ "embed"

//go:embed part/p.go
var Part string
