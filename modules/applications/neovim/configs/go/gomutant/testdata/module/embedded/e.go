package embedded

import _ "embed"

//go:embed sql/q.sql
var Query string
