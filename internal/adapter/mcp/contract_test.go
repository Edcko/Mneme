package mcp

import (
	"github.com/Edcko/Mneme/internal/ingest"
	"github.com/Edcko/Mneme/internal/query"
)

var (
	_ Queries  = (*query.Service)(nil)
	_ Ingester = (*ingest.Service)(nil)
)
