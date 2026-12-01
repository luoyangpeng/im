package migrate

import (
	"database/sql"
	"testing"

	_ "github.com/go-sql-driver/mysql"
)

func TestEmbeddedMigrationsValid(t *testing.T) {
	// sql.Open 仅初始化连接池对象而不发起真实网络连接，可用于离线校验 Provider 构造与内嵌 SQL 迁移脚本解析。
	db, err := sql.Open("mysql", "test:test@tcp(127.0.0.1:3306)/im?parseTime=true&loc=UTC")
	if err != nil {
		t.Fatalf("open dummy mysql db: %v", err)
	}
	defer db.Close()

	p, err := NewProvider(db, nil)
	if err != nil {
		t.Fatalf("NewProvider failed: %v", err)
	}
	sources := p.ListSources()
	if len(sources) == 0 {
		t.Fatal("expected at least one embedded migration file")
	}
	for i, src := range sources {
		if src.Version <= 0 {
			t.Fatalf("migration[%d] %s has invalid version %d", i, src.Path, src.Version)
		}
		if i > 0 && src.Version <= sources[i-1].Version {
			t.Fatalf("migrations not strictly ordered: %d after %d", src.Version, sources[i-1].Version)
		}
	}
}
