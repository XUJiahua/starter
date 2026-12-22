package config

type Server struct {
	Starter Starter
	System  System
	Sqlite  SchemaNaming
	Pgsql   SchemaNaming
}
type SchemaNaming struct {
	Prefix   string
	Singular bool
}
