package store

import (
	"context"
	"errors"
	"os"
	"strconv"
	"testing"
	"time"

	"github.com/NotWaste/halo-go/internal/config"
)

// Runs only against a disposable database: HALO_TEST_DB_HOST/PORT/PASSWORD.
func TestReadOnlyGuards(t *testing.T) {
	host, pass := os.Getenv("HALO_TEST_DB_HOST"), os.Getenv("HALO_TEST_DB_PASSWORD")
	if host == "" || pass == "" {
		t.Skip("HALO_TEST_DB_* not set")
	}
	port, _ := strconv.Atoi(os.Getenv("HALO_TEST_DB_PORT"))
	db, err := Open(config.DBConfig{
		Host: host, Port: port, Name: "halodb", User: "root", Password: pass,
		Timezone: "Asia/Shanghai", ReadOnly: true, MaxOpen: 2, MaxIdle: 1, ConnLifetime: time.Minute,
	})
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()

	if err := db.WithContext(ctx).Create(&Option{Key: "halo_go_probe", Value: "x"}).Error; !errors.Is(err, ErrReadOnly) {
		t.Errorf("Create: want ErrReadOnly, got %v", err)
	}
	if err := db.WithContext(ctx).Model(&Post{}).Where("id = ?", -1).Update("visits", 1).Error; !errors.Is(err, ErrReadOnly) {
		t.Errorf("Update: want ErrReadOnly, got %v", err)
	}
	if err := db.WithContext(ctx).Exec("UPDATE posts SET visits = visits WHERE id = -1").Error; !errors.Is(err, ErrReadOnly) {
		t.Errorf("Exec UPDATE: want ErrReadOnly, got %v", err)
	}
	if rows, err := db.WithContext(ctx).Raw("DELETE FROM posts WHERE id = -1").Rows(); !errors.Is(err, ErrReadOnly) {
		if rows != nil {
			rows.Close()
		}
		t.Errorf("Raw DELETE Rows: want ErrReadOnly, got %v", err)
	}
	// Bypass GORM entirely: the server-side read-only session must still reject writes.
	sqlDB, _ := db.DB()
	if _, err := sqlDB.ExecContext(ctx, "UPDATE posts SET visits = visits WHERE id = -1"); err == nil || errors.Is(err, ErrReadOnly) {
		t.Errorf("driver UPDATE: want MariaDB read-only error, got %v", err)
	}
	var n int64
	if err := db.WithContext(ctx).Model(&Post{}).Count(&n).Error; err != nil || n == 0 {
		t.Errorf("read failed: n=%d err=%v", n, err)
	}
	var one int
	if err := db.WithContext(ctx).Raw("SELECT 1").Scan(&one).Error; err != nil || one != 1 {
		t.Errorf("raw select failed: %v", err)
	}
}

func TestIsReadSQL(t *testing.T) {
	for sql, want := range map[string]bool{
		"SELECT 1": true, " (select 1)": true, "with x as (select 1) select * from x": true,
		"UPDATE posts SET a=1": false, "DROP TABLE posts": false, "delete from x": false,
	} {
		if got := isReadSQL(sql); got != want {
			t.Errorf("isReadSQL(%q)=%v", sql, got)
		}
	}
}
