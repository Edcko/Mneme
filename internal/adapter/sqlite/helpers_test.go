package sqlite

import (
	"github.com/Edcko/Mneme/v2/internal/graph"
	"github.com/Edcko/Mneme/v2/internal/query"
)

func queryFilter(text string, t graph.EntityType) query.EntityFilter {
	return query.EntityFilter{Text: text, Type: t, Limit: 50}
}

func queryFilterProject(project string, limit int) query.EntityFilter {
	return query.EntityFilter{Project: project, Limit: limit}
}

func queryFilterLimit(limit int) query.EntityFilter {
	return query.EntityFilter{Limit: limit}
}
