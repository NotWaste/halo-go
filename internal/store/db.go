package store

import (
	"context"
	"errors"
	"fmt"
	"net"
	"strconv"
	"strings"
	"time"

	"github.com/go-sql-driver/mysql"
	gormmysql "gorm.io/driver/mysql"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	"github.com/NotWaste/halo-go/internal/config"
)

var ErrReadOnly = errors.New("store: database opened read-only")

func Open(c config.DBConfig) (*gorm.DB, error) {
	loc, err := time.LoadLocation(c.Timezone)
	if err != nil {
		return nil, err
	}
	mc := mysql.NewConfig()
	mc.User = c.User
	mc.Passwd = c.Password
	mc.Net = "tcp"
	mc.Addr = net.JoinHostPort(c.Host, strconv.Itoa(c.Port))
	mc.DBName = c.Name
	mc.ParseTime = true
	mc.ClientFoundRows = true // RowsAffected counts matched rows, so no-op updates are not "not found"
	mc.Loc = loc
	mc.Timeout = 5 * time.Second
	mc.ReadTimeout = 15 * time.Second
	mc.WriteTimeout = 15 * time.Second
	mc.Params = map[string]string{"charset": "utf8mb4"}
	switch c.TLS {
	case "", "false":
	case "true", "skip-verify":
		mc.TLSConfig = c.TLS
	default:
		return nil, fmt.Errorf("invalid db tls %q (false, true, skip-verify)", c.TLS)
	}
	if c.ReadOnly {
		// Sent as SET on every new connection; MariaDB then rejects writes server-side.
		mc.Params["tx_read_only"] = "1"
	}

	db, err := gorm.Open(gormmysql.New(gormmysql.Config{DSNConfig: mc}), &gorm.Config{
		SkipDefaultTransaction: true,
		Logger:                 logger.Discard,
		NowFunc:                func() time.Time { return time.Now().In(loc) },
	})
	if err != nil {
		return nil, fmt.Errorf("open db: %w", err)
	}
	if c.ReadOnly {
		if err := guardWrites(db); err != nil {
			return nil, err
		}
	}

	sqlDB, err := db.DB()
	if err != nil {
		return nil, err
	}
	sqlDB.SetMaxOpenConns(c.MaxOpen)
	sqlDB.SetMaxIdleConns(c.MaxIdle)
	sqlDB.SetConnMaxLifetime(c.ConnLifetime)
	sqlDB.SetConnMaxIdleTime(time.Minute)

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := sqlDB.PingContext(ctx); err != nil {
		sqlDB.Close()
		return nil, fmt.Errorf("ping db: %w", err)
	}
	return db, nil
}

// guardWrites rejects GORM writes in-process; raw SQL is allowed only when it is a read.
func guardWrites(db *gorm.DB) error {
	deny := func(tx *gorm.DB) { tx.AddError(ErrReadOnly) }
	denyRawWrite := func(tx *gorm.DB) {
		if sql := strings.TrimSpace(tx.Statement.SQL.String()); sql != "" && !isReadSQL(sql) {
			tx.AddError(ErrReadOnly)
		}
	}
	cb := db.Callback()
	for _, err := range []error{
		cb.Create().Before("*").Register("halo:readonly", deny),
		cb.Update().Before("*").Register("halo:readonly", deny),
		cb.Delete().Before("*").Register("halo:readonly", deny),
		cb.Raw().Before("*").Register("halo:readonly", denyRawWrite),
		cb.Row().Before("*").Register("halo:readonly", denyRawWrite),
	} {
		if err != nil {
			return err
		}
	}
	return nil
}

func isReadSQL(sql string) bool {
	word, _, _ := strings.Cut(strings.TrimLeft(sql, "( \t\r\n"), " ")
	switch strings.ToUpper(word) {
	case "SELECT", "SHOW", "WITH", "EXPLAIN", "DESCRIBE", "DESC":
		return true
	}
	return false
}
