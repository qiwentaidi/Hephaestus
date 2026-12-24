package collect

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"slices"
	"testing"

	mysqlDriver "github.com/go-sql-driver/mysql"

	"hephaestus-backend/pkg/types"
)

type mysqlAttemptConnector struct {
	database string
	attempts *[]string
	fail     func(string) error
}

func (c *mysqlAttemptConnector) Connect(context.Context) (driver.Conn, error) {
	*c.attempts = append(*c.attempts, c.database)
	if c.fail != nil {
		if err := c.fail(c.database); err != nil {
			return nil, err
		}
	}
	return &mysqlAttemptConn{}, nil
}

func (c *mysqlAttemptConnector) Driver() driver.Driver { return mysqlAttemptDriver{} }

type mysqlAttemptDriver struct{}

func (mysqlAttemptDriver) Open(string) (driver.Conn, error) {
	return &mysqlAttemptConn{}, nil
}

type mysqlAttemptConn struct{}

func (*mysqlAttemptConn) Prepare(string) (driver.Stmt, error) {
	return nil, errors.New("prepare not supported")
}

func (*mysqlAttemptConn) Close() error { return nil }

func (*mysqlAttemptConn) Begin() (driver.Tx, error) {
	return nil, errors.New("begin not supported")
}

func newMySQLAttemptOpener(attempts *[]string, fail func(string) error) func(string) (*sql.DB, error) {
	return func(dsn string) (*sql.DB, error) {
		parsed, err := mysqlDriver.ParseDSN(dsn)
		if err != nil {
			return nil, err
		}
		connector := &mysqlAttemptConnector{database: parsed.DBName, attempts: attempts, fail: fail}
		return sql.OpenDB(connector), nil
	}
}

func TestOpenMySQLUsesInformationSchemaWhenMySQLDatabaseIsDenied(t *testing.T) {
	var attempts []string
	opener := newMySQLAttemptOpener(&attempts, func(database string) error {
		if database == "mysql" {
			return errors.New("Error 1044 (42000): Access denied for user 'app'@'%' to database 'mysql'")
		}
		return nil
	})

	db, err := openMySQLWith(context.Background(), types.DatabaseConnection{
		Host: "db.example.com", Port: 3306, Username: "app", Password: "secret",
	}, opener)
	if err != nil {
		t.Fatalf("openMySQLWith returned error for least-privilege account: %v", err)
	}
	defer db.Close()

	if !slices.Equal(attempts, []string{"information_schema"}) {
		t.Fatalf("connection attempts = %v, want only information_schema", attempts)
	}
}

func TestOpenMySQLFallsBackFromUnavailableInformationSchema(t *testing.T) {
	t.Run("without default database", func(t *testing.T) {
		var attempts []string
		opener := newMySQLAttemptOpener(&attempts, func(database string) error {
			if database == "information_schema" {
				return errors.New("information_schema denied")
			}
			return nil
		})

		db, err := openMySQLWith(context.Background(), types.DatabaseConnection{Host: "127.0.0.1", Port: 3306}, opener)
		if err != nil {
			t.Fatalf("openMySQLWith returned error: %v", err)
		}
		defer db.Close()

		if !slices.Equal(attempts, []string{"information_schema", ""}) {
			t.Fatalf("connection attempts = %v, want information_schema then the default-less connection", attempts)
		}
	})

	t.Run("mysql only", func(t *testing.T) {
		var attempts []string
		opener := newMySQLAttemptOpener(&attempts, func(database string) error {
			if database == "information_schema" || database == "" {
				return errors.New("access denied")
			}
			return nil
		})

		db, err := openMySQLWith(context.Background(), types.DatabaseConnection{Host: "127.0.0.1", Port: 3306}, opener)
		if err != nil {
			t.Fatalf("openMySQLWith returned error: %v", err)
		}
		defer db.Close()

		if !slices.Equal(attempts, []string{"information_schema", "", "mysql"}) {
			t.Fatalf("connection attempts = %v, want all bootstrap databases in order", attempts)
		}
	})
}

func TestOpenMySQLReportsAllCandidateErrors(t *testing.T) {
	var attempts []string
	denied := errors.New("Error 1044 (42000): Access denied")
	opener := newMySQLAttemptOpener(&attempts, func(string) error { return denied })

	db, err := openMySQLWith(context.Background(), types.DatabaseConnection{Host: "127.0.0.1", Port: 3306}, opener)
	if db != nil {
		_ = db.Close()
		t.Fatalf("openMySQLWith returned a connection after all candidates failed")
	}
	if err == nil {
		t.Fatal("openMySQLWith returned nil error after all candidates failed")
	}
	if !errors.Is(err, denied) {
		t.Fatalf("error = %v, want candidate connection error", err)
	}
	if !slices.Equal(attempts, mysqlBootstrapDatabases) {
		t.Fatalf("connection attempts = %v, want %v", attempts, mysqlBootstrapDatabases)
	}
}
