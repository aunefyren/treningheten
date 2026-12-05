package database

import "gorm.io/gorm"

// tagPattern is the LIKE pattern that matches one tag slug inside a TagList column, which
// stores the list as a JSON array string (["race","treadmill"]). The quotes keep "run" from
// matching "long-run". Slugs come only from models.ValidTags (checked by
// models.ParseTagFilter), so they hold no LIKE wildcards. A plain LIKE on a text column runs
// on SQLite, MySQL and Postgres alike, unlike the databases' JSON operators.
func tagPattern(tag string) string {
	return `%"` + tag + `"%`
}

// whereTag narrows a query to rows whose tags column (e.g. "o.tags") carries tag; an empty
// tag leaves the query as it is.
func whereTag(query *gorm.DB, column string, tag string) *gorm.DB {
	if tag == "" {
		return query
	}
	return query.Where(column+" LIKE ?", tagPattern(tag))
}
