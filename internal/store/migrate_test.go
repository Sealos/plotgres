package store

import (
	"strings"
	"testing"
	"testing/fstest"
)

func TestEmbeddedMigrationsAreValid(t *testing.T) {
	migrations, err := loadMigrations(embeddedMigrations)
	if err != nil {
		t.Fatal(err)
	}
	if len(migrations) == 0 {
		t.Fatal("no migrations are embedded")
	}
}

func TestLoadMigrationsRejects(t *testing.T) {
	tests := map[string]struct {
		files []string
		want  string
	}{
		"bad name":         {[]string{"1_users.sql"}, "must be named like"},
		"gap":              {[]string{"0001_a.sql", "0003_b.sql"}, "should have number 0002"},
		"duplicate number": {[]string{"0001_a.sql", "0001_b.sql"}, "should have number 0002"},
		"zero":             {[]string{"0000_a.sql"}, "should have number 0001"},
	}
	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			files := fstest.MapFS{}
			for _, file := range test.files {
				files[file] = &fstest.MapFile{}
			}
			_, err := loadMigrations(files)
			if err == nil || !strings.Contains(err.Error(), test.want) {
				t.Errorf("error = %v, want %q", err, test.want)
			}
		})
	}
}
