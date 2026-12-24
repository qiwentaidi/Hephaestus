package collect

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"hephaestus-backend/pkg/types"
)

const mysqlConnectTimeout = "10s"

// mysqlBootstrapDatabases lists the default databases tried when opening a
// MySQL connection for testing or collection. information_schema is readable
// by every authenticated MySQL account, while connecting to mysql fails with
// Error 1044 for least-privilege accounts that only have access to their own
// application databases. An empty database is also a valid MySQL connection
// target and avoids selecting any schema at all.
var mysqlBootstrapDatabases = []string{"information_schema", "", "mysql"}

func mysqlDSN(conn types.DatabaseConnection, database string) string {
	return fmt.Sprintf("%s:%s@tcp(%s:%d)/%s?charset=utf8&timeout=%s",
		conn.Username, conn.Password, conn.Host, conn.Port, database, mysqlConnectTimeout)
}

func openMySQL(ctx context.Context, conn types.DatabaseConnection) (*sql.DB, error) {
	return openMySQLWith(ctx, conn, func(dsn string) (*sql.DB, error) {
		return sql.Open("mysql", dsn)
	})
}

func openMySQLWith(ctx context.Context, conn types.DatabaseConnection, opener func(string) (*sql.DB, error)) (*sql.DB, error) {
	var errs []error
	for _, database := range mysqlBootstrapDatabases {
		db, err := opener(mysqlDSN(conn, database))
		if err != nil {
			errs = append(errs, fmt.Errorf("默认数据库 %q 打开失败: %w", database, err))
			continue
		}
		if err := db.PingContext(ctx); err != nil {
			_ = db.Close()
			errs = append(errs, fmt.Errorf("默认数据库 %q 连接失败: %w", database, err))
			continue
		}
		return db, nil
	}
	return nil, errors.Join(errs...)
}
