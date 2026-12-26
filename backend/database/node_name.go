package database

// SplitDbNodeName exposes splitDbNode for callers outside the package (the
// session layer routes a "db.schema" tree node to its database's pool).
func SplitDbNodeName(name string) (db, schema string) {
	return splitDbNode(name)
}
