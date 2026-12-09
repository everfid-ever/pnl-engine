package store

import (
	"context"
	"database/sql/driver"
	"errors"
	"testing"

	"github.com/everfid-ever/pnl-engine/internal/service"
	"github.com/go-sql-driver/mysql"
)

func TestTransientStorageErrorsRemainClassifiable(t *testing.T) {
	for _, original := range []error{driver.ErrBadConn, &mysql.MySQLError{Number: 1205}, &mysql.MySQLError{Number: 1213}, &mysql.MySQLError{Number: 1290}} {
		err := storageError(original)
		if !errors.Is(err, service.ErrUnavailable) || !errors.Is(err, original) {
			t.Fatal(err)
		}
	}
	for _, err := range []error{nil, context.Canceled, context.DeadlineExceeded, service.ErrNotFound, &mysql.MySQLError{Number: 1064}} {
		if storageError(err) != err {
			t.Fatal("changed cancellation/business/nontransient error", err)
		}
	}
}
