package mysql

import (
	"strings"
	"testing"

	"github.com/masumedb/masume/internal/cfg"
	"github.com/masumedb/masume/internal/core"
)

func TestBuildMysqlDsnBracketsIPv6Host(t *testing.T) {
	dsn, err := buildMysqlDsn(cfg.Profile{
		Engine: core.EngineMysql, Host: "::1", Port: 3306, User: "root", Database: "shop",
	}, "")
	if err != nil {
		t.Fatalf("buildMysqlDsn failed: %v", err)
	}
	if !strings.Contains(dsn, "[::1]:3306") {
		t.Errorf("buildMysqlDsn = %q, want bracketed [::1]:3306", dsn)
	}
}
