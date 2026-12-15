package mcp

import (
	"github.com/Edcko/Mneme/v2/internal/ingest"
	"github.com/Edcko/Mneme/v2/internal/query"
)

var (
	_ Queries  = (*query.Service)(nil)
	_ Ingester = (*ingest.Service)(nil)
)
