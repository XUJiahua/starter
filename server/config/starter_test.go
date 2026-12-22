package config

import "testing"

func TestStarterFailClosedProfiles(t *testing.T) {
	safe := Server{System: System{DbType: "sqlite", DisableAutoMigrate: true}}
	if !safe.Starter.IsProduction() {
		t.Fatal("zero profile must be production")
	}
	if err := safe.ValidateStarter(); err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		name   string
		change func(*Server)
	}{
		{"customers require projects", func(s *Server) { s.Starter.Customers = true }},
		{"attachments require projects", func(s *Server) { s.Starter.Attachments = true }},
		{"schema dialect", func(s *Server) { s.System.DbType = "mysql" }},
		{"schema automigrate", func(s *Server) {
			s.Starter.Environment = "development"
			s.System.DbType = "sqlite"
			s.System.DisableAutoMigrate = false
		}},
		{"schema prefix", func(s *Server) {
			s.System.DbType = "sqlite"
			s.Sqlite.Prefix = "custom_"
		}},
		{"schema singular", func(s *Server) {
			s.System.DbType = "pgsql"
			s.Pgsql.Singular = true
		}},
		{"unknown", func(s *Server) { s.Starter.Environment = "prod" }},
		{"automigrate", func(s *Server) { s.System.DisableAutoMigrate = false }},
		{"dialect", func(s *Server) { s.Starter.Projects = true; s.System.DbType = "mysql" }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			s := safe
			tc.change(&s)
			if s.ValidateStarter() == nil {
				t.Fatal("unsafe configuration accepted")
			}
		})
	}
}

func TestStarterOpaqueAuthenticationDoesNotRequireLegacyJWT(t *testing.T) {
	s := Server{System: System{DbType: "sqlite", DisableAutoMigrate: true}}
	if err := s.ValidateStarter(); err != nil {
		t.Fatal(err)
	}
}
