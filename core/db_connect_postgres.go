package core

import (
	"fmt"

	_ "github.com/lib/pq"
	"github.com/pocketbase/dbx"
)

// PostgresDBConnect creates a new PostgreSQL database connection
func PostgresDBConnect(host string, port int, dbName string, user string, password string, sslMode string) (*dbx.DB, error) {
	connStr := fmt.Sprintf(
		"host=%s port=%d dbname=%s user=%s password=%s sslmode=%s",
		host, port, dbName, user, password, sslMode,
	)

	db, err := dbx.Open("postgres", connStr)
	if err != nil {
		return nil, err
	}

	// Configure connection pool settings
	db.DB().SetMaxOpenConns(25)
	db.DB().SetMaxIdleConns(25)

	return db, nil
}
