package migrations

import "go.laravel.com/db"

var All = []db.Migration{
	{Name: "2026_12_08_000000_create_dispatcher_tables", Run: createDispatcherTables},
	{Name: "2026_12_08_000001_create_cache_table", Run: createCacheTable},
}
